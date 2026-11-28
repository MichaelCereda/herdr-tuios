package ui

import (
	"fmt"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/MichaelCereda/herdr-tuios/internal/pane"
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
	hist := p.HistoryGrid()
	cs := &copyState{p: p, node: n.ID}
	for _, l := range hist {
		cs.lines = append(cs.lines, []rune(strings.TrimRight(l, " ")))
	}
	cs.cols, cs.rows = p.Size()
	sb := p.ScrollbackLen()
	cs.top = max(sb-p.ScrollOffset(), 0)
	// As herdr: start where the terminal's cursor is.
	cx, cy := p.Cursor()
	cs.cy = min(sb+cy, len(cs.lines)-1)
	cs.cx = cx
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
	c.cx = min(max(c.cx, 0), max(c.cols-1, 0)) // herdr: the cursor moves on the grid, past the text too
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
// matchStatus is herdr's " current/total" after "n/N repeat": "" with no
// search, " 0/0" when nothing matched.
func (c *copyState) matchStatus() string {
	q := c.lastQuery
	if q == "" {
		return ""
	}
	total, cur := 0, -1
	for y := range c.lines {
		for _, x := range c.matchesOn(y) {
			if y == c.cy && x == c.cx {
				cur = total
			}
			total++
		}
	}
	if cur < 0 {
		return " 0/" + fmt.Sprint(total)
	}
	return fmt.Sprintf(" %d/%d", cur+1, total)
}

// matchesOn is where the last search query starts on line y (smart case).
func (c *copyState) matchesOn(y int) []int {
	q := c.lastQuery
	if q == "" || y < 0 || y >= len(c.lines) {
		return nil
	}
	s, qr := c.lines[y], []rune(q)
	if strings.ToLower(q) == q {
		s = []rune(strings.ToLower(string(s)))
	}
	var out []int
	for x := 0; x+len(qr) <= len(s); x++ {
		if string(s[x:x+len(qr)]) == q {
			out = append(out, x)
		}
	}
	return out
}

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
		out = append(out, strings.ReplaceAll(string(l[a:b]), string(pane.WideTail), ""))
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
		if k == "esc" && (c.anchor != nil || c.lastQuery != "") { // herdr: esc clears first
			if c.lastQuery != "" { // and a search's view goes back to the bottom
				c.top = max(len(c.lines)-c.rows, 0)
				c.cy = min(max(c.cy, c.top), c.top+c.rows-1) // the cursor stays in view, same column
				c.p.Scroll(-c.p.ScrollOffset())
			}
			c.anchor, c.lastQuery = nil, ""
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
			txt = strings.ReplaceAll(string(c.line()), string(pane.WideTail), "")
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
			cc.Style.Attrs |= bg.Attrs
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
	// herdr: matches on surface1, the current one like the cursor.
	n := len([]rune(c.lastQuery))
	for y := c.top; y < c.top+r.H; y++ {
		for _, x := range c.matchesOn(y) {
			st := uv.Style{Fg: th.Text, Bg: th.Surface1}
			if y == c.cy && x == c.cx {
				st = uv.Style{Fg: th.PanelBg, Bg: th.Accent, Attrs: uv.AttrBold}
			}
			for k := 0; k < n; k++ {
				paint(x+k, y-c.top, st)
			}
		}
	}
	paint(c.cx, c.cy-c.top, uv.Style{Fg: th.PanelBg, Bg: th.Accent, Attrs: uv.AttrBold})
	return nil
}
