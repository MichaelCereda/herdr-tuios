// Package hc is a client for herdr-core: JSON-RPC over framed `hc connect`,
// attach streams with credit flow control, and event subscriptions.
//
// Protocol: herdr-core schema/README.md. Frames are
// [channel u32 LE][kind u8][len u32 LE][payload]; channel 0 is JSON-RPC.
package hc

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"
)

// Frame kinds.
const (
	KindData           = 0
	KindCredit         = 1
	KindClose          = 2
	KindResize         = 3
	KindFocus          = 4
	KindFacts          = 5
	KindAutomaticInput = 6
)

const maxPayload = 16 << 20

// Frame is one framed message on a stream channel.
type Frame struct {
	Kind    byte
	Payload []byte
}

// RPCError is a JSON-RPC error from the core; Kind is its stable `data.kind`.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    struct {
		Kind string `json:"kind"`
		Hint string `json:"hint"`
	} `json:"data"`
}

func (e *RPCError) Error() string {
	if e.Data.Hint != "" {
		return e.Message + " (" + e.Data.Hint + ")"
	}
	return e.Message
}

type reply struct {
	Result json.RawMessage `json:"result"`
	Error  *RPCError       `json:"error"`
}

// Client is one framed connection to a core.
type Client struct {
	cmd    *exec.Cmd
	w      io.WriteCloser
	wmu    sync.Mutex
	nextID atomic.Int64

	mu      sync.Mutex
	pending map[int64]chan reply
	streams map[uint32]*queue
	early   map[uint32][]Frame
	closed  bool
	done    chan struct{}
	err     error

	Hello    HelloResult
	autoIn   map[uint32]bool
	features map[string]bool
}

// HelloResult is the core's handshake reply.
type HelloResult struct {
	Generation int      `json:"generation"`
	Version    string   `json:"version"`
	Methods    []string `json:"methods"`
	Features   []string `json:"features"`
	Core       struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"core"`
}

// Binary finds hc: $HERDR_TUIOS_HC, PATH, then the usual install places.
func Binary() string {
	if p := os.Getenv("HERDR_TUIOS_HC"); p != "" {
		return p
	}
	if p, err := exec.LookPath("hc"); err == nil {
		return p
	}
	if p, err := exec.LookPath("herdr-core"); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	for _, p := range []string{home + "/.local/bin/hc", home + "/.local/bin/herdr-core", "/opt/homebrew/bin/hc", "/usr/local/bin/hc"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "hc"
}

// Connect starts `hc connect` (which finds or starts the core named by
// HC_SESSION) and switches the connection to framed mode.
func Connect() (*Client, error) {
	cmd := exec.Command(Binary(), "connect")
	if target := os.Getenv("HERDR_TUIOS_REMOTE"); target != "" {
		// A core on another machine: `ssh box hc connect` speaks the same protocol.
		cmd = exec.Command("ssh", "-T", "-o", "ServerAliveInterval=15", target, "sh", "-lc", "'hc connect || ~/.local/bin/hc connect'")
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr limitedBuf
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("cannot run `hc connect`: is herdr-core installed? %w", err)
	}
	r := bufio.NewReaderSize(stdout, 1<<16)
	if _, err := stdin.Write([]byte(`{"jsonrpc":"2.0","id":0,"method":"hello","params":{"framed":true,"generation":1}}` + "\n")); err != nil {
		_ = cmd.Process.Kill()
		return nil, err
	}
	line, err := r.ReadBytes('\n')
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, fmt.Errorf("hc connect: %v %s", err, stderr.String())
	}
	var rep reply
	if err := json.Unmarshal(line, &rep); err != nil {
		_ = cmd.Process.Kill()
		return nil, fmt.Errorf("bad hello reply: %w", err)
	}
	if rep.Error != nil {
		_ = cmd.Process.Kill()
		return nil, fmt.Errorf("core refused hello: %w", rep.Error)
	}
	c := &Client{
		cmd: cmd, w: stdin,
		pending: map[int64]chan reply{}, streams: map[uint32]*queue{},
		early: map[uint32][]Frame{}, autoIn: map[uint32]bool{}, features: map[string]bool{},
		done: make(chan struct{}),
	}
	_ = json.Unmarshal(rep.Result, &c.Hello)
	for _, f := range c.Hello.Features {
		c.features[f] = true
	}
	go c.readLoop(r)
	return c, nil
}

// Done is closed when the connection ends.
func (c *Client) Done() <-chan struct{} { return c.done }

// Err is why the connection ended.
func (c *Client) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Close ends the connection; terminals keep running in the core.
func (c *Client) Close() error {
	_ = c.w.Close()
	if c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
	return nil
}

func (c *Client) readLoop(r *bufio.Reader) {
	var hdr [9]byte
	var err error
	for {
		if _, err = io.ReadFull(r, hdr[:]); err != nil {
			break
		}
		ch := binary.LittleEndian.Uint32(hdr[0:4])
		kind := hdr[4]
		n := binary.LittleEndian.Uint32(hdr[5:9])
		if n > maxPayload {
			err = fmt.Errorf("frame too big: %d", n)
			break
		}
		payload := make([]byte, n)
		if _, err = io.ReadFull(r, payload); err != nil {
			break
		}
		if ch == 0 {
			c.onRPC(payload)
			continue
		}
		c.mu.Lock()
		q, ok := c.streams[ch]
		if !ok {
			c.early[ch] = append(c.early[ch], Frame{kind, payload})
			c.mu.Unlock()
			continue
		}
		if kind == KindClose {
			delete(c.streams, ch)
		}
		c.mu.Unlock()
		// Never blocks: a slow consumer can't hold up RPC replies or
		// other streams.
		q.push(Frame{kind, payload}, kind == KindClose)
	}
	if err == nil || errors.Is(err, io.EOF) {
		err = errors.New("core connection closed")
	}
	c.mu.Lock()
	c.closed = true
	c.err = err
	for id, p := range c.pending {
		p <- reply{Error: &RPCError{Code: -1, Message: err.Error()}}
		delete(c.pending, id)
	}
	for ch, q := range c.streams {
		q.push(Frame{}, true)
		delete(c.streams, ch)
	}
	c.mu.Unlock()
	close(c.done)
}

func (c *Client) onRPC(payload []byte) {
	var msg struct {
		ID *int64 `json:"id"`
		reply
	}
	if json.Unmarshal(payload, &msg) != nil || msg.ID == nil {
		return
	}
	c.mu.Lock()
	p := c.pending[*msg.ID]
	delete(c.pending, *msg.ID)
	c.mu.Unlock()
	if p != nil {
		p <- msg.reply
	}
}

func (c *Client) send(ch uint32, kind byte, payload []byte) error {
	buf := make([]byte, 9+len(payload))
	binary.LittleEndian.PutUint32(buf[0:4], ch)
	buf[4] = kind
	binary.LittleEndian.PutUint32(buf[5:9], uint32(len(payload)))
	copy(buf[9:], payload)
	c.wmu.Lock()
	defer c.wmu.Unlock()
	_, err := c.w.Write(buf)
	return err
}

// Call runs one method and decodes its result into out (nil to ignore).
func (c *Client) Call(method string, params any, out any) error {
	return c.CallTimeout(method, params, out, 30*time.Second)
}

// CallTimeout is Call with a deadline; 0 waits forever.
func (c *Client) CallTimeout(method string, params any, out any, timeout time.Duration) error {
	if params == nil {
		params = map[string]any{}
	}
	id := c.nextID.Add(1)
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	if err != nil {
		return err
	}
	p := make(chan reply, 1)
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return c.err
	}
	c.pending[id] = p
	c.mu.Unlock()
	if err := c.send(0, KindData, body); err != nil {
		return err
	}
	var timer <-chan time.Time
	if timeout > 0 {
		t := time.NewTimer(timeout)
		defer t.Stop()
		timer = t.C
	}
	select {
	case r := <-p:
		if r.Error != nil {
			return fmt.Errorf("%s: %w", method, r.Error)
		}
		if out != nil && len(r.Result) > 0 {
			return json.Unmarshal(r.Result, out)
		}
		return nil
	case <-timer:
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return fmt.Errorf("%s: no reply from core", method)
	}
}

// Stream is one channel: an attached terminal or an event subscription.
type Stream struct {
	c       *Client
	Channel uint32
	Frames  <-chan Frame
	auto    bool
}

func (c *Client) openStream(ch uint32) *Stream {
	c.mu.Lock()
	defer c.mu.Unlock()
	q := newQueue()
	for _, f := range c.early[ch] { // frames that beat the reply go first
		q.push(f, f.Kind == KindClose)
	}
	delete(c.early, ch)
	c.streams[ch] = q
	return &Stream{c: c, Channel: ch, Frames: q.out}
}

// queue hands frames to a consumer without ever blocking the reader: an
// unbounded buffer drained by its own goroutine. Credit bounds data.
type queue struct {
	mu     sync.Mutex
	buf    []Frame
	closed bool
	wake   chan struct{}
	out    chan Frame
}

func newQueue() *queue {
	q := &queue{wake: make(chan struct{}, 1), out: make(chan Frame)}
	go q.run()
	return q
}

// push adds a frame; last closes the stream after it (a zero Frame with
// last only closes).
func (q *queue) push(f Frame, last bool) {
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return
	}
	if f.Payload != nil || f.Kind != 0 {
		q.buf = append(q.buf, f)
	}
	q.closed = last
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *queue) run() {
	for {
		q.mu.Lock()
		if len(q.buf) == 0 {
			done := q.closed
			q.mu.Unlock()
			if done {
				close(q.out)
				return
			}
			<-q.wake
			continue
		}
		f := q.buf[0]
		q.buf = q.buf[1:]
		q.mu.Unlock()
		q.out <- f
	}
}

// Write sends typed input.
func (s *Stream) Write(p []byte) error {
	if len(p) == 0 {
		return nil
	}
	return s.c.send(s.Channel, KindData, p)
}

// WriteAutomatic sends terminal-generated replies (not human typing).
func (s *Stream) WriteAutomatic(p []byte) error {
	if len(p) == 0 {
		return nil
	}
	if s.auto {
		return s.c.send(s.Channel, KindAutomaticInput, p)
	}
	return s.c.send(s.Channel, KindData, p)
}

// Resize tells the core this viewer's size.
func (s *Stream) Resize(cols, rows int) error {
	var b [4]byte
	binary.LittleEndian.PutUint16(b[0:2], uint16(cols))
	binary.LittleEndian.PutUint16(b[2:4], uint16(rows))
	return s.c.send(s.Channel, KindResize, b[:])
}

// Focus reports focus gained or lost.
func (s *Stream) Focus(on bool) error {
	b := []byte{0}
	if on {
		b[0] = 1
	}
	return s.c.send(s.Channel, KindFocus, b)
}

// Facts reports this viewer's display (colours, cell size) to the core.
func (s *Stream) Facts(d *Display) error {
	b, _ := json.Marshal(d)
	return s.c.send(s.Channel, KindFacts, b)
}

// Credit returns n consumed bytes to the core.
func (s *Stream) Credit(n int) error {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], uint32(n))
	return s.c.send(s.Channel, KindCredit, b[:])
}

// Close detaches; the program keeps running.
func (s *Stream) Close() error { return s.c.send(s.Channel, KindClose, nil) }

// Display is what this viewer's terminal looks like.
type Display struct {
	Fg     string `json:"fg,omitempty"`
	Bg     string `json:"bg,omitempty"`
	Cursor string `json:"cursor,omitempty"`
	Cell   []int  `json:"cell,omitempty"`
}

// Attach opens a raw stream to a live terminal.
func (c *Client) Attach(terminal string, cols, rows, history int, display *Display) (*Stream, json.RawMessage, error) {
	params := map[string]any{"terminal": terminal, "cols": cols, "rows": rows, "history": history}
	if display != nil {
		params["display"] = display
	}
	var res struct {
		Channel        uint32          `json:"channel"`
		Terminal       json.RawMessage `json:"terminal"`
		AutomaticInput bool            `json:"automatic_input"`
	}
	if err := c.Call("terminal.attach", params, &res); err != nil {
		return nil, nil, err
	}
	s := c.openStream(res.Channel)
	s.auto = res.AutomaticInput && c.features["automatic_input"]
	return s, res.Terminal, nil
}

// Subscribe opens an event stream; snapshot holds `seq` and `terminals`.
func (c *Client) Subscribe(params map[string]any) (*Stream, json.RawMessage, error) {
	var raw json.RawMessage
	if err := c.Call("events.subscribe", params, &raw); err != nil {
		return nil, nil, err
	}
	var res struct {
		Channel uint32 `json:"channel"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, nil, err
	}
	s := c.openStream(res.Channel)
	_ = s.Credit(1 << 20)
	return s, raw, nil
}

type limitedBuf struct {
	mu sync.Mutex
	b  []byte
}

func (l *limitedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if room := 65536 - len(l.b); room > 0 {
		if len(p) < room {
			room = len(p)
		}
		l.b = append(l.b, p[:room]...)
	}
	return len(p), nil
}

func (l *limitedBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return string(l.b)
}
