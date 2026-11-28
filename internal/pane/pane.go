// Package pane is one attached core terminal: a tuios vt emulator fed by
// an hc attach stream, with input encoding and drawing.
package pane

import (
	"bytes"
	"encoding/json"
	"image/color"
	"sync"
	"sync/atomic"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"tuios.dev/vt"

	"github.com/MichaelCereda/herdr-tuios/internal/hc"
)

// Scrollback kept per pane, in lines.
const Scrollback = 10000

// Pane is one attached terminal.
type Pane struct {
	Addr string

	mu      sync.Mutex
	term    vt.Terminal
	stream  *hc.Stream
	cols    int
	rows    int
	closed  string // why the stream ended, "" while live
	scroll  int    // lines scrolled back; 0 follows the output
	dirty   func()
	onClip  func(content string) // OSC 52 set from the program
	clips   []string             // queued during Write, delivered after unlock
	hasData bool
	kitty   *kittyState // kitty graphics, when the outer terminal has them
}

// Attach opens a stream to addr sized cols×rows. dirty is called (from
// another goroutine) whenever the screen changes; onClip (may be nil) when
// the program sets the clipboard. Neither runs under the pane's lock.
func Attach(c *hc.Client, addr string, cols, rows int, dirty func(), onClip func(string)) (*Pane, error) {
	cols, rows = max(cols, 1), max(rows, 1)
	p := &Pane{Addr: addr, cols: cols, rows: rows, dirty: dirty, onClip: onClip}
	p.term = vt.NewWithScrollback(cols, rows, Scrollback)
	p.term.SetCallbacks(vt.Callbacks{
		// Runs inside term.Write, with p.mu held: only queue.
		ClipboardSet: func(_, content string) { p.clips = append(p.clips, content) },
	})
	p.setupKitty()
	s, _, err := c.Attach(addr, cols, rows, 2000, Display())
	if err != nil {
		p.term.Close()
		return nil, err
	}
	p.stream = s
	go p.pump()
	return p, nil
}

func (p *Pane) pump() {
	for f := range p.stream.Frames {
		switch f.Kind {
		case hc.KindData:
			p.mu.Lock()
			_, _ = p.term.Write(f.Payload)
			resp := p.term.TakeResponses()
			p.hasData = true
			clips := p.clips
			p.clips = nil
			gfx := p.takeKitty()
			p.mu.Unlock()
			if len(gfx) > 0 {
				if g := graphics.Load(); g != nil && g.Out != nil {
					g.Out(bytes.Join(gfx, nil))
				}
			}
			if p.onClip != nil {
				for _, c := range clips {
					p.onClip(c)
				}
			}
			if len(resp) > 0 {
				_ = p.stream.WriteAutomatic(resp)
			}
			_ = p.stream.Credit(len(f.Payload))
		case hc.KindClose:
			var why struct {
				Reason string `json:"reason"`
			}
			_ = json.Unmarshal(f.Payload, &why)
			p.mu.Lock()
			p.closed = why.Reason
			if p.closed == "" {
				p.closed = "detached"
			}
			p.mu.Unlock()
		}
		if p.dirty != nil {
			p.dirty()
		}
	}
	p.mu.Lock()
	if p.closed == "" {
		p.closed = "disconnected"
	}
	p.mu.Unlock()
	if p.dirty != nil {
		p.dirty()
	}
}

// Closed is why the stream ended, "" while attached.
func (p *Pane) Closed() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.closed
}

// Detach closes the stream; the program keeps running.
func (p *Pane) Detach() {
	if p.Closed() == "" {
		_ = p.stream.Close()
	}
	p.mu.Lock()
	p.term.Close()
	p.mu.Unlock()
	p.releaseKitty()
}

// Resize changes the pane's size; the core follows the last active viewer.
func (p *Pane) Resize(cols, rows int) {
	cols, rows = max(cols, 1), max(rows, 1)
	p.mu.Lock()
	same := cols == p.cols && rows == p.rows
	if !same {
		p.cols, p.rows = cols, rows
		p.term.Resize(cols, rows)
	}
	p.mu.Unlock()
	if !same {
		_ = p.stream.Resize(cols, rows)
	}
}

// Focus tells the program about focus when it asked for focus reports.
func (p *Pane) Focus(on bool) {
	_ = p.stream.Focus(on)
	p.mu.Lock()
	report := p.term.FocusReportingEnabled()
	p.mu.Unlock()
	if report {
		if on {
			_ = p.stream.Write([]byte("\x1b[I"))
		} else {
			_ = p.stream.Write([]byte("\x1b[O"))
		}
	}
}

// Write sends raw bytes as typed input.
func (p *Pane) Write(b []byte) {
	p.mu.Lock()
	p.scroll = 0
	p.mu.Unlock()
	_ = p.stream.Write(b)
}

// Key encodes and sends a key press in the mode the program asked for.
func (p *Pane) Key(msg tea.KeyPressMsg) {
	p.mu.Lock()
	flags := p.term.KittyKeyboardFlags()
	mok := p.term.ModifyOtherKeys()
	appCursor := p.term.ApplicationCursorKeys()
	p.mu.Unlock()
	var raw []byte
	if enc := vt.EncodePaneKey(vtKeyFromBubbletea(msg), flags, mok); enc != "" {
		raw = []byte(enc)
	} else if legacyDropsKey(msg) {
		return
	} else {
		raw = getRawKeyBytesWithMode(msg, appCursor)
	}
	p.Write(raw)
}

// Paste sends text, bracketed when the program asked for it.
func (p *Pane) Paste(text string) {
	p.mu.Lock()
	bracketed := p.term.BracketedPasteEnabled()
	p.mu.Unlock()
	text = vt.SanitizePaste(text)
	if bracketed {
		text = ansi.BracketedPasteStart + text + ansi.BracketedPasteEnd
	}
	p.Write([]byte(text))
}

// WantsMouse reports whether the program asked for mouse events.
func (p *Pane) WantsMouse() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.term.HasMouseMode()
}

// Mouse forwards an event in pane coordinates; false when not wanted.
func (p *Pane) Mouse(m uv.MouseEvent) bool {
	p.mu.Lock()
	if !p.term.HasMouseMode() {
		p.mu.Unlock()
		return false
	}
	if _, motion := m.(uv.MouseMotionEvent); motion && !p.term.HasAllMotionMode() && !p.term.HasCellMotionMode() {
		p.mu.Unlock()
		return true
	}
	seq := p.term.EncodeMouseEvent(m)
	p.mu.Unlock()
	if seq != "" {
		_ = p.stream.Write([]byte(seq))
	}
	return true
}

// AltScreen reports whether a full-screen program owns the pane.
func (p *Pane) AltScreen() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.term.IsAltScreen()
}

// Scroll moves the view by n lines (positive: back in history).
func (p *Pane) Scroll(n int) {
	p.mu.Lock()
	p.scroll = min(max(p.scroll+n, 0), p.term.ScrollbackLen())
	p.mu.Unlock()
	if p.dirty != nil {
		p.dirty()
	}
}

// ScrollOffset is how far back the view is.
func (p *Pane) ScrollOffset() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.scroll
}

// ResetScroll follows the output again.
func (p *Pane) ResetScroll() {
	p.mu.Lock()
	p.scroll = 0
	p.mu.Unlock()
}

// Size is the emulator size.
func (p *Pane) Size() (int, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cols, p.rows
}

// Line returns row y of the view (scrolled), for drawing and copy mode.
func (p *Pane) line(y int) func(x int) *uv.Cell {
	sb := p.term.ScrollbackLen()
	idx := sb + y - p.scroll
	if idx < sb {
		if idx < 0 {
			return func(int) *uv.Cell { return nil }
		}
		l := p.term.ScrollbackLine(idx)
		return func(x int) *uv.Cell {
			if x < len(l) {
				return &l[x]
			}
			return nil
		}
	}
	row := idx - sb
	return func(x int) *uv.Cell { return p.term.CellAt(x, row) }
}

// Draw copies the visible screen into buf at r and returns the cursor
// position inside r (ok false when hidden or scrolled).
func (p *Pane) Draw(buf uv.Screen, r uv.Rectangle) (cx, cy int, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	w, h := min(r.Dx(), p.cols), min(r.Dy(), p.rows)
	blank := uv.EmptyCell
	gc := p.term.GuestColors()
	resFg, resBg := gc.Fg, gc.Bg
	if resFg == nil {
		resFg = ghosttyFg
	}
	if resBg == nil {
		resBg = ghosttyBg
	}
	for y := 0; y < h; y++ {
		cell := p.line(y)
		for x := 0; x < w; {
			c := cell(x)
			if c == nil || (c.Content == "" && c.Width == 0) {
				buf.SetCell(r.Min.X+x, r.Min.Y+y, &blank)
				x++
				continue
			}
			if c.Width > 1 && x+c.Width > w { // a wide char cut by the edge
				buf.SetCell(r.Min.X+x, r.Min.Y+y, &blank)
				x++
				continue
			}
			if pc, ok := placeholderCell(c); ok {
				c = pc
			}
			if c.Style.Attrs&uv.AttrReverse != 0 {
				// As herdr: resolve reverse video against the pane's own
				// colours, so it doesn't depend on the outer terminal's.
				cc := *c
				fg, bg := cc.Style.Fg, cc.Style.Bg
				if fg == nil {
					fg = resFg
				}
				if bg == nil {
					bg = resBg
				}
				cc.Style.Fg, cc.Style.Bg = bg, fg
				cc.Style.Attrs &^= uv.AttrReverse
				c = &cc
			}
			buf.SetCell(r.Min.X+x, r.Min.Y+y, c)
			x += max(c.Width, 1)
		}
	}
	if p.scroll > 0 || p.term.IsCursorHidden() {
		return 0, 0, false
	}
	pos := p.term.CursorPosition()
	return pos.X, pos.Y, pos.X < w && pos.Y < h
}

// Text returns the view's rows as plain text, scrolled as shown.
func (p *Pane) Text() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]string, p.rows)
	for y := 0; y < p.rows; y++ {
		cell := p.line(y)
		var b []byte
		for x := 0; x < p.cols; x++ {
			c := cell(x)
			switch {
			case c == nil:
				b = append(b, ' ')
			case c.Content == "" && c.Width == 0:
			case c.Content == "":
				b = append(b, ' ')
			default:
				b = append(b, c.Content...)
			}
		}
		out[y] = string(b)
	}
	return out
}

// HistoryText returns all scrollback plus the screen as text lines.
func (p *Pane) HistoryText() []string { return p.history(false) }

// HistoryGrid is HistoryText with a WideTail rune for the second cell of a
// wide character, so rune n of a line is column n.
// ponytail: a cluster with combining marks still shifts columns; fine for copy mode.
func (p *Pane) HistoryGrid() []string { return p.history(true) }

// WideTail marks the cell a wide character spills into (HistoryGrid).
const WideTail = '\x00'

func (p *Pane) history(grid bool) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []string
	sb := p.term.ScrollbackLen()
	for i := 0; i < sb; i++ {
		out = append(out, lineText(p.term.ScrollbackLine(i), grid))
	}
	for y := 0; y < p.rows; y++ {
		var b []byte
		for x := 0; x < p.cols; x++ {
			if c := p.term.CellAt(x, y); c != nil && c.Content != "" {
				b = append(b, c.Content...)
			} else if c == nil || c.Width != 0 {
				b = append(b, ' ')
			} else if grid {
				b = append(b, WideTail)
			}
		}
		out = append(out, string(b))
	}
	return out
}

func lineText(l uv.Line, grid bool) string {
	var b []byte
	for _, c := range l {
		if c.Content != "" {
			b = append(b, c.Content...)
		} else if c.Width != 0 {
			b = append(b, ' ')
		} else if grid {
			b = append(b, WideTail)
		}
	}
	return string(b)
}

// Render is the screen with styles as escape sequences.
func (p *Pane) Render() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.term.Render()
}

// ScrollbackLen is how many history lines exist.
func (p *Pane) ScrollbackLen() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.term.ScrollbackLen()
}

// ClearHistory drops the scrollback.
func (p *Pane) ClearHistory() {
	p.mu.Lock()
	p.term.ClearScrollback()
	p.scroll = 0
	p.mu.Unlock()
}

// Facts sends this viewer's display facts (colours, cell size).
func (p *Pane) Facts(d *hc.Display) {
	if d != nil {
		_ = p.stream.Facts(d)
	}
}

var display atomic.Pointer[hc.Display]

// SetDisplay sets the display facts used when attaching.
func SetDisplay(d *hc.Display) { display.Store(d) }

// Display is the display facts used when attaching (nil: none known).
func Display() *hc.Display { return display.Load() }

// Ghostty's default colours: what a pane's background and foreground are
// until its program sets them (herdr-core emulates Ghostty).
var (
	ghosttyFg = color.RGBA{0xff, 0xff, 0xff, 0xff}
	ghosttyBg = color.RGBA{0x28, 0x2c, 0x34, 0xff}
)

// Cursor is the program's cursor position on its screen.
func (p *Pane) Cursor() (int, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	pos := p.term.CursorPosition()
	return pos.X, pos.Y
}
