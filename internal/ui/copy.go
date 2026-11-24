package ui

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"herdr-tuios/internal/pane"
)

// copyState is vi-style copy mode over a pane's history (a snapshot taken
// on entry; the program keeps running).
type copyState struct {
	p          *pane.Pane
	node       string
	lines      [][]rune
	cx, cy     int // cursor: column, line index into lines
	top        int // first visible line
	rows, cols int
	anchor     *[2]int // selection start, when selecting
	lineSel    bool
	searching  bool
	backward   bool
	query      field
	lastQuery  string
}

func (m *Model) enterCopy() {
	n := m.focusedNode()
	if n == nil {
		return
	}
	p := m.panes[n.Terminal]
	if p == nil {
		return
	}
	hist := p.HistoryText()
	cs := &copyState{p: p, node: n.ID}
	for _, l := range hist {
		cs.lines = append(cs.lines, []rune(strings.TrimRight(l, " ")))
	}
	cs.cols, cs.rows = p.Size()
	sb := p.ScrollbackLen()
	cs.top = max(sb-p.ScrollOffset(), 0)
	cs.cy = min(cs.top+cs.rows-1, len(cs.lines)-1)
	// Start on the last line with text in view.
	for cs.cy > cs.top && len(cs.lines[cs.cy]) == 0 {
		cs.cy--
	}
	m.copy = cs
	m.mode = modeCopy
}

func (m *Model) exitCopy() {
	if m.copy != nil {
		m.copy.p.ResetScroll()
	}
	m.copy = nil
	m.mode = modeTerminal
}

func (c *copyState) line() []rune {
	if c.cy < 0 || c.cy >= len(c.lines) {
		return nil
	}
	return c.lines[c.cy]
}

func (c *copyState) clamp() {
	c.cy = min(max(c.cy, 0), max(len(c.lines)-1, 0))
	c.cx = min(max(c.cx, 0), max(len(c.line())-1, 0))
	if c.cy < c.top {
		c.top = c.cy
	}
	if c.cy >= c.top+c.rows {
		c.top = c.cy - c.rows + 1
	}
	c.top = min(max(c.top, 0), max(len(c.lines)-c.rows, 0))
	// Show it: scroll the pane so lines[top] is its first row.
	off := len(c.lines) - c.rows - c.top
	c.p.Scroll(off - c.p.ScrollOffset())
}

func class(r rune, big bool) int {
	switch {
	case unicode.IsSpace(r):
		return 0
	case big || unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_':
		return 1
	}
	return 2
}

// next/prev positions across lines, for word motions.
func (c *copyState) at(x, y int) rune {
	if y < 0 || y >= len(c.lines) {
		return ' '
	}
	l := c.lines[y]
	if x < 0 || x >= len(l) {
		return ' '
	}
	return l[x]
}

func (c *copyState) step(x, y, d int) (int, int, bool) {
	x += d
	if x < 0 {
		if y == 0 {
			return 0, 0, false
		}
		y--
		return max(len(c.lines[y]), 0), y, true
	}
	if x > len(c.lines[y]) {
		if y >= len(c.lines)-1 {
			return x - 1, y, false
		}
		return 0, y + 1, true
	}
	return x, y, true
}

func (c *copyState) wordForward(big bool) {
	x, y := c.cx, c.cy
	cl := class(c.at(x, y), big)
	ok := true
	for ok && class(c.at(x, y), big) == cl && cl != 0 {
		x, y, ok = c.step(x, y, 1)
	}
	for ok && class(c.at(x, y), big) == 0 {
		x, y, ok = c.step(x, y, 1)
	}
	c.cx, c.cy = x, y
}

func (c *copyState) wordEnd(big bool) {
	x, y, ok := c.step(c.cx, c.cy, 1)
	for ok && class(c.at(x, y), big) == 0 {
		x, y, ok = c.step(x, y, 1)
	}
	cl := class(c.at(x, y), big)
	for ok {
		nx, ny, ok2 := c.step(x, y, 1)
		if !ok2 || class(c.at(nx, ny), big) != cl {
			break
		}
		x, y = nx, ny
	}
	c.cx, c.cy = x, y
}

func (c *copyState) wordBack(big bool) {
	x, y, ok := c.step(c.cx, c.cy, -1)
	for ok && class(c.at(x, y), big) == 0 {
		x, y, ok = c.step(x, y, -1)
	}
	cl := class(c.at(x, y), big)
	for ok {
		nx, ny, ok2 := c.step(x, y, -1)
		if !ok2 || class(c.at(nx, ny), big) != cl {
			break
		}
		x, y = nx, ny
	}
	c.cx, c.cy = x, y
}

// search finds q from the cursor; smart case.
func (c *copyState) search(q string, back bool) bool {
	if q == "" {
		return false
	}
	fold := strings.ToLower(q) == q
	match := func(l []rune) string {
		s := string(l)
		if fold {
			return strings.ToLower(s)
		}
		return s
	}
	n := len(c.lines)
	for i := 0; i <= n; i++ {
		y := c.cy
		if back {
			y = (c.cy - i + n) % n
		} else {
			y = (c.cy + i) % n
		}
		s := match(c.lines[y])
		var idx int
		if back {
			end := len(s)
			if i == 0 {
				end = min(byteOff(c.lines[y], c.cx), len(s))
			}
			idx = strings.LastIndex(s[:end], q)
		} else {
			start := 0
			if i == 0 {
				start = min(byteOff(c.lines[y], c.cx+1), len(s))
			}
			idx = strings.Index(s[start:], q)
			if idx >= 0 {
				idx += start
			}
		}
		if idx >= 0 {
			c.cy, c.cx = y, len([]rune(s[:idx]))
			return true
		}
	}
	return false
}

func byteOff(r []rune, n int) int {
	n = min(max(n, 0), len(r))
	return len(string(r[:n]))
}

func (c *copyState) selection() (x0, y0, x1, y1 int, ok bool) {
	if c.anchor == nil {
		return 0, 0, 0, 0, false
	}
	x0, y0, x1, y1 = order(c.anchor[0], c.anchor[1], c.cx, c.cy)
	if c.lineSel {
		x0, x1 = 0, 1<<30
	}
	return x0, y0, x1, y1, true
}

func (c *copyState) text() string {
	x0, y0, x1, y1, ok := c.selection()
	if !ok {
		return ""
	}
	var out []string
	for y := y0; y <= y1 && y < len(c.lines); y++ {
		l := c.lines[y]
		a, b := 0, len(l)
		if y == y0 {
			a = min(x0, len(l))
		}
		if y == y1 {
			b = min(x1+1, len(l))
		}
		if a > b {
			a = b
		}
		out = append(out, string(l[a:b]))
	}
	return strings.Join(out, "\n")
}

func (m *Model) copyKey(msg tea.KeyPressMsg) tea.Cmd {
	c := m.copy
	if c == nil {
		m.mode = modeTerminal
		return nil
	}
	if c.searching {
		switch msg.String() {
		case "esc", "ctrl+c":
			c.searching = false
		case "enter":
			c.searching = false
			c.lastQuery = c.query.String()
			if !c.search(c.lastQuery, c.backward) {
				m.flash("not found: " + c.lastQuery)
			}
			c.clamp()
		default:
			c.query.key(msg)
		}
		return nil
	}
	k := msg.String()
	page := max(c.rows-1, 1)
	switch k {
	case "q", "esc", "ctrl+c":
		if c.anchor != nil && k == "esc" {
			c.anchor = nil
			return nil
		}
		m.exitCopy()
		return nil
	case "h", "left":
		c.cx--
	case "l", "right":
		c.cx++
	case "j", "down", "ctrl+n":
		c.cy++
	case "k", "up", "ctrl+p":
		c.cy--
	case "w":
		c.wordForward(false)
	case "W":
		c.wordForward(true)
	case "b":
		c.wordBack(false)
	case "B":
		c.wordBack(true)
	case "e":
		c.wordEnd(false)
	case "E":
		c.wordEnd(true)
	case "0", "home":
		c.cx = 0
	case "^":
		c.cx = 0
		for c.cx < len(c.line()) && unicode.IsSpace(c.line()[c.cx]) {
			c.cx++
		}
	case "$", "end":
		c.cx = len(c.line()) - 1
	case "g":
		c.cy, c.cx = 0, 0
	case "G":
		c.cy = len(c.lines) - 1
	case "H":
		c.cy = c.top
	case "M":
		c.cy = c.top + c.rows/2
	case "L":
		c.cy = c.top + c.rows - 1
	case "ctrl+u":
		c.cy -= page / 2
		c.top -= page / 2
	case "ctrl+d":
		c.cy += page / 2
		c.top += page / 2
	case "ctrl+b", "pgup":
		c.cy -= page
		c.top -= page
	case "ctrl+f", "pgdown":
		c.cy += page
		c.top += page
	case "{":
		for c.cy--; c.cy > 0 && len(c.line()) != 0; c.cy-- {
		}
	case "}":
		for c.cy++; c.cy < len(c.lines)-1 && len(c.line()) != 0; c.cy++ {
		}
	case "v", " ":
		if c.anchor != nil && !c.lineSel {
			c.anchor = nil
		} else {
			c.anchor, c.lineSel = &[2]int{c.cx, c.cy}, false
		}
	case "V":
		if c.anchor != nil && c.lineSel {
			c.anchor = nil
		} else {
			c.anchor, c.lineSel = &[2]int{c.cx, c.cy}, true
		}
	case "y", "enter":
		txt := c.text()
		if txt == "" {
			txt = string(c.line())
		}
		m.exitCopy()
		m.flash("copied")
		m.plugins.SetSelection(txt)
		return tea.SetClipboard(txt)
	case "/":
		c.searching, c.backward = true, false
		c.query.set("")
	case "?":
		c.searching, c.backward = true, true
		c.query.set("")
	case "n":
		c.search(c.lastQuery, c.backward)
	case "N":
		c.search(c.lastQuery, !c.backward)
	}
	c.clamp()
	return nil
}

// drawCopy overlays the copy cursor, selection and search line.
func (m *Model) drawCopy(buf uv.Screen) *tea.Cursor {
	c := m.copy
	if c == nil {
		return nil
	}
	r, ok := m.geo.innerRects[c.node]
	if !ok {
		return nil
	}
	th := &m.theme
	paint := func(x, y int, bg uv.Style) {
		if x < 0 || y < 0 || x >= r.W || y >= r.H {
			return
		}
		if cell := buf.CellAt(r.X+x, r.Y+y); cell != nil {
			cc := *cell
			if cc.Content == "" {
				cc.Content, cc.Width = " ", 1
			}
			cc.Style.Bg = bg.Bg
			if bg.Fg != nil {
				cc.Style.Fg = bg.Fg
			}
			buf.SetCell(r.X+x, r.Y+y, &cc)
		}
	}
	if x0, y0, x1, y1, ok := c.selection(); ok {
		for y := max(y0, c.top); y <= y1 && y < c.top+r.H; y++ {
			a, b := 0, r.W-1
			if y == y0 {
				a = x0
			}
			if y == y1 {
				b = min(x1, r.W-1)
			}
			for x := a; x <= b; x++ {
				paint(x, y-c.top, uv.Style{Bg: th.SelectionBg})
			}
		}
	}
	paint(c.cx, c.cy-c.top, uv.Style{Fg: th.PanelBg, Bg: th.Accent})
	if c.searching {
		y := r.Y + r.H - 1
		fill(buf, uv.Rect(r.X, y, r.W, 1), th.SidebarBg)
		lead := "/"
		if c.backward {
			lead = "?"
		}
		text(buf, r.X, y, 1, lead, uv.Style{Fg: th.Accent, Bg: th.SidebarBg})
		c.query.draw(buf, r.X+1, y, r.W-1, uv.Style{Fg: th.Text, Bg: th.SidebarBg}, th.Accent)
	}
	return nil
}
