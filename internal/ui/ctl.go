package ui

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MichaelCereda/herdr-tuios/internal/doc"
	"github.com/MichaelCereda/herdr-tuios/internal/hc"
)

// The control socket speaks herdr's socket-API shape: one JSON request per
// line {id, method, params}, one reply {id, result} or {id, error}.

type ctlReq struct {
	ID     any             `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type ctlMsg struct {
	req   ctlReq
	reply chan any
}

type ctlErr struct{ msg string }

func (e ctlErr) Error() string { return e.msg }

func (m *Model) serve() func() {
	path := ControlSocket()
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	if c, err := net.DialTimeout("unix", path, 200*time.Millisecond); err == nil {
		c.Close() // another instance owns it
		return func() {}
	}
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return func() {}
	}
	_ = os.Chmod(path, 0o600)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go m.handleConn(c)
		}
	}()
	return func() { ln.Close(); _ = os.Remove(path) }
}

type params map[string]any

func (p params) s(k string) string {
	switch v := p[k].(type) {
	case string:
		return v
	case float64:
		return fmt.Sprint(v)
	}
	return ""
}

func (p params) b(k string, def bool) bool {
	if v, ok := p[k].(bool); ok {
		return v
	}
	return def
}

func (p params) n(k string, def int) int {
	if v, ok := p[k].(float64); ok {
		return int(v)
	}
	return def
}

func dirDelta(d string) (int, int, error) {
	switch d {
	case "left":
		return -1, 0, nil
	case "right":
		return 1, 0, nil
	case "up":
		return 0, -1, nil
	case "down":
		return 0, 1, nil
	}
	return 0, 0, ctlErr{"direction must be left, right, up or down"}
}

// sendBytes types into a terminal: through the attached stream when shown,
// else straight to the core.
func (m *Model) sendBytes(addr string, b []byte) {
	if p := m.panes[addr]; p != nil {
		p.Write(b)
		return
	}
	cols, rows := 80, 24
	if t := m.terms[addr]; t != nil && t.Cols > 0 {
		cols, rows = t.Cols, t.Rows // keep its size
	}
	go func() {
		c, err := hc.Connect()
		if err != nil {
			return
		}
		defer c.Close()
		s, _, err := c.Attach(addr, cols, rows, 0, nil)
		if err != nil {
			return
		}
		_ = s.Write(b)
		time.Sleep(50 * time.Millisecond)
		_ = s.Close()
	}()
}

func (m *Model) setRatioOf(tabID, nodeID string, ratio float64) {
	_ = m.mutate(func(d *doc.Document) bool {
		for _, s := range d.Spaces {
			if t := s.Tab(tabID); t != nil {
				parent := t.Root.Parent(nodeID)
				if parent == nil {
					return false
				}
				for i, c := range parent.Children {
					if c.ID == nodeID && i+1 < len(parent.Children) {
						return t.Root.SetRatio(parent.ID, i, ratio)
					}
				}
			}
		}
		return false
	})
}

// namedKey encodes herdr's send-keys names (enter, esc, tab, ctrl+c, up …).
func namedKey(k string) []byte {
	switch strings.ToLower(k) {
	case "enter", "return":
		return []byte("\r")
	case "esc", "escape":
		return []byte("\x1b")
	case "tab":
		return []byte("\t")
	case "backspace":
		return []byte("\x7f")
	case "space":
		return []byte(" ")
	case "up":
		return []byte("\x1b[A")
	case "down":
		return []byte("\x1b[B")
	case "right":
		return []byte("\x1b[C")
	case "left":
		return []byte("\x1b[D")
	case "home":
		return []byte("\x1b[H")
	case "end":
		return []byte("\x1b[F")
	case "pageup", "pgup":
		return []byte("\x1b[5~")
	case "pagedown", "pgdown":
		return []byte("\x1b[6~")
	case "delete":
		return []byte("\x1b[3~")
	}
	if strings.HasPrefix(strings.ToLower(k), "ctrl+") && len(k) == 6 {
		c := k[5] | 0x20
		if c >= 'a' && c <= 'z' {
			return []byte{c - 'a' + 1}
		}
	}
	return []byte(k)
}

// dialog opens a plugin-requested dialog; the reply goes out when the
// person answers.
func (m *Model) dialog(method string, p params, reply chan any) bool {
	cancelled := func() { reply <- ctlErr{"cancelled"} }
	switch method {
	case "ui.prompt":
		pr := newPrompt(p.s("title"), p.s("value"), func(v string) { reply <- res("ui_prompt", "value", v) })
		pr.cancel = cancelled
		m.overlay = pr
	case "ui.confirm":
		c := newConfirm(p.s("title"), p.s("detail"), func() { reply <- res("ui_confirm", "confirmed", true) })
		c.no = func() { reply <- res("ui_confirm", "confirmed", false) }
		m.overlay = c
	case "ui.pick":
		raw, _ := p["items"].([]any)
		var items []item
		for i, x := range raw {
			i, label := i, fmt.Sprint(x)
			items = append(items, item{label: label, run: func() tea.Cmd { reply <- res("ui_pick", "index", i, "value", label); return nil }})
		}
		l := newList(p.s("title"), items)
		l.cancel = cancelled
		m.overlay = l
	default:
		return false
	}
	return true
}

var docNameRe = strings.NewReplacer(" ", "-", "/", "-", ":", "-")

// store is a small persisted key/value space per plugin, kept in the core
// (so it survives restarts and is shared by every herdr-tuios on that core).
func (m *Model) store(method string, p params) (any, error) {
	id := strings.ToLower(docNameRe.Replace(p.s("plugin")))
	if id == "" {
		id = "shared"
	}
	name := "ht-" + id
	if len(name) > 32 {
		name = name[:32]
	}
	for try := 0; try < 4; try++ {
		var cur struct {
			Value   map[string]any `json:"value"`
			Version uint64         `json:"version"`
		}
		if err := m.core.Call("doc.get", map[string]any{"name": name}, &cur); err != nil {
			return nil, err
		}
		if cur.Value == nil {
			cur.Value = map[string]any{}
		}
		switch method {
		case "store.list":
			return map[string]any{"values": cur.Value}, nil
		case "store.get":
			return map[string]any{"value": cur.Value[p.s("key")]}, nil
		}
		if p["value"] == nil {
			delete(cur.Value, p.s("key"))
		} else {
			cur.Value[p.s("key")] = p["value"]
		}
		err := m.core.Call("doc.set", map[string]any{"name": name, "value": cur.Value, "version": cur.Version}, nil)
		var rpc *hc.RPCError
		if err == nil {
			return map[string]any{"ok": true}, nil
		}
		if !errors.As(err, &rpc) || rpc.Data.Kind != "conflict" {
			return nil, err
		}
	}
	return nil, errors.New("store kept changing")
}

func (m *Model) handleConn(c net.Conn) {
	defer c.Close()
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	enc := json.NewEncoder(c)
	for sc.Scan() {
		var req ctlReq
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			_ = enc.Encode(map[string]any{"id": "", "error": map[string]any{"code": "invalid_request", "message": err.Error()}})
			continue
		}
		var p params
		_ = json.Unmarshal(req.Params, &p)
		if p == nil {
			p = params{}
		}
		if req.Method == "events.subscribe" {
			m.subscribe(req, p, enc)
			return // the connection belongs to the subscription now
		}
		// Calls that wait on the core or on time run here, off the UI loop.
		if r, err, ok := m.offLoop(req.Method, p); ok {
			_ = enc.Encode(reply(req.ID, r, err))
			continue
		}
		_ = enc.Encode(m.inLoop(req, p))
	}
}

// inLoop runs a request in the UI loop and waits for its answer.
func (m *Model) inLoop(req ctlReq, p params) map[string]any {
	ch := make(chan any, 1)
	m.post(ctlMsg{req, ch})
	wait := 30 * time.Second
	if strings.HasPrefix(req.Method, "ui.") {
		wait = 30 * time.Minute // a person is answering
	}
	select {
	case r := <-ch:
		if err, ok := r.(error); ok {
			return reply(req.ID, nil, err)
		}
		return reply(req.ID, r, nil)
	case <-time.After(wait):
		return reply(req.ID, nil, apiErr{"timeout", "timed out"})
	}
}

func reply(id, res any, err error) map[string]any {
	if id == nil {
		id = ""
	}
	if err != nil {
		code := "error"
		var ae apiErr
		var ce ctlErr
		switch {
		case errors.As(err, &ae):
			code = ae.code
		case errors.As(err, &ce):
			code = "invalid_request"
		}
		return map[string]any{"id": id, "error": map[string]any{"code": code, "message": err.Error()}}
	}
	return map[string]any{"id": id, "result": res}
}

func (m *Model) onCtl(msg ctlMsg) tea.Cmd {
	var p params
	_ = json.Unmarshal(msg.req.Params, &p)
	if p == nil {
		p = params{}
	}
	if m.dialog(msg.req.Method, p, msg.reply) {
		return nil
	}
	r, cmd, err := m.api(msg.req.Method, p)
	if err != nil {
		msg.reply <- err
	} else {
		msg.reply <- r
	}
	return cmd
}
