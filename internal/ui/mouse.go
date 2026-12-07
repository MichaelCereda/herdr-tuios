package ui

import (
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/MichaelCereda/herdr-tuios/internal/config"
	"github.com/MichaelCereda/herdr-tuios/internal/doc"
)

// selection is a mouse text selection inside one pane, in pane cells.
type selection struct {
	node           string
	x0, y0, x1, y1 int
	dragging       bool
}

type dragDivider struct {
	d     doc.Divider
	frac  float64
	moved bool
}

var (
	lastClick   time.Time
	lastClickAt [2]int
	divDrag     *dragDivider
	sideDrag    bool
)

func in(h hit, x, y int) bool { return h.y == y && x >= h.x0 && x < h.x1 && h.id != "" }

func inRect(r doc.Rect, x, y int) bool { return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H }

func (m *Model) onMouse(msg tea.MouseMsg) tea.Cmd {
	mo := msg.Mouse()
	x, y := mo.X, mo.Y
	_, isClick := msg.(tea.MouseClickMsg)
	_, isRelease := msg.(tea.MouseReleaseMsg)
	_, isMotion := msg.(tea.MouseMotionMsg)
	_, isWheel := msg.(tea.MouseWheelMsg)

	if m.overlay != nil {
		if l, ok := m.overlay.(*list); ok && isClick {
			return l.click(m, x, y, mo.Button)
		}
		if ob, ok := m.overlay.(*onboardingOverlay); ok {
			if isClick && mo.Button == tea.MouseLeft {
				return ob.click(m, x, y)
			}
			return nil // herdr: the welcome is modal
		}
		if mo2, ok := m.overlay.(*menuOverlay); ok && isClick {
			return mo2.click(m, x, y)
		}
		wheel := 0
		if isWheel {
			wheel = map[tea.MouseButton]int{tea.MouseWheelUp: -3, tea.MouseWheelDown: 3}[mo.Button]
		}
		if l, ok := m.overlay.(*list); ok {
			if wheel != 0 {
				l.sel = clampSel(l.sel, wheel/3, len(l.shown))
			}
			return nil
		}
		return m.mouseOverlay(x, y, isClick && mo.Button == tea.MouseLeft, wheel)
	}
	if m.popup != nil {
		return m.popupMouse(msg)
	}
	g := &m.geo
	if cmd, ok := m.mobileMouse(x, y, isClick && mo.Button == tea.MouseLeft, isWheel && mo.Button == tea.MouseWheelUp, isWheel && mo.Button == tea.MouseWheelDown); ok {
		return cmd
	}
	if q, ps := m.panelAt(x, y); ps != nil && divDrag == nil {
		return m.panelMouse(q, ps, msg)
	}
	if isClick && x >= g.sidebarW {
		m.panelFocus = ""
	}
	if isWheel && x < g.sidebarW-1 && !g.compact { // herdr: one entry per notch
		d := map[tea.MouseButton]int{tea.MouseWheelUp: -1, tea.MouseWheelDown: 1}[mo.Button]
		switch {
		case inRect(g.spacesBody, x, y) && (d < 0 || m.spacesMore):
			m.spaceScroll = max(m.spaceScroll+d, 0)
			return nil
		case inRect(g.agentsBody, x, y) && (d < 0 || m.agentsMore):
			m.agentScroll = max(m.agentScroll+d, 0)
			return nil
		case inRect(g.spacesBody, x, y) || inRect(g.agentsBody, x, y):
			return nil
		}
	}

	// Sidebar edge drag.
	if sideDrag {
		if isMotion && x > 4 {
			m.view.SidebarWidth = min(max(x+1, m.cfg.UI.SidebarMinWidth), m.cfg.UI.SidebarMaxWidth)
		}
		if isRelease {
			sideDrag = false
			m.view.save()
		}
		return nil
	}
	if isClick && mo.Button == tea.MouseLeft && g.sidebarW > 0 && !g.compact && x == g.sidebarW-1 {
		sideDrag = true
		return nil
	}

	// Space / tab drag: reorder (herdr's sidebar drag, desktop space.move / tab.move).
	if itemDrag != nil {
		if isMotion {
			m.dragItem(x, y)
		}
		if isRelease {
			switch {
			case itemDrag.kind == "tab" && itemDrag.moved:
				if s := m.space(); s != nil {
					if at, ok := m.tabDropIndex(x, y); ok {
						m.moveTabInsert(s.ID, itemDrag.id, at)
					}
				}
			case itemDrag.kind == "tab":
				m.switchTab(itemDrag.id)
			case !itemDrag.moved:
				m.switchSpace(itemDrag.id)
			}
			itemDrag = nil
		}
		return nil
	}

	// Divider drag.
	if divDrag != nil {
		if isMotion {
			d := divDrag.d
			pos := x
			if !d.Vertical {
				pos = y
			}
			if span := d.To - d.From; span > 2 {
				// Resize this screen's copy while dragging; the shared
				// document is written once, on release.
				divDrag.frac, divDrag.moved = float64(pos-d.From)/float64(span), true
				if t := m.tab(); t != nil {
					t.Root.SetRatio(d.Parent, d.Index, divDrag.frac)
				}
			}
		}
		if isRelease {
			dd := divDrag
			divDrag = nil
			if t := m.tab(); t != nil && dd.moved {
				tid, d, frac := t.ID, dd.d, dd.frac
				_ = m.mutate(func(doc_ *doc.Document) bool {
					for _, s := range doc_.Spaces {
						if tt := s.Tab(tid); tt != nil {
							return tt.Root.SetRatio(d.Parent, d.Index, frac)
						}
					}
					return false
				})
			}
		}
		return nil
	}

	if isClick {
		for i, th := range g.toastHits {
			if inRect(th.r, x, y) {
				if th.addr != "" {
					m.focusTerminal(th.addr)
				}
				if i < len(m.toasts) {
					m.toasts = append(m.toasts[:i], m.toasts[i+1:]...)
				}
				return nil
			}
		}
		// Sidebar.
		if x < g.sidebarW {
			return m.sidebarClick(x, y, mo.Button)
		}
		if g.tabBarY == y {
			for _, h := range g.tabHits {
				if in(h, x, y) {
					if mo.Button == tea.MouseRight {
						m.tabMenu(x, y, h.id)
					} else if mo.Button == tea.MouseMiddle {
						m.switchTab(h.id)
						return m.action("close_tab", 0)
					} else { // herdr: focused on release, unless dragged
						itemDrag = &dragItem{kind: "tab", id: h.id, x: x, y: y}
					}
					return nil
				}
			}
			if in(g.plusTab, x, y) {
				return m.action("new_tab", 0)
			}
			return nil
		}
		for _, d := range g.dividers {
			if inRect(d.Rect, x, y) && mo.Button == tea.MouseLeft {
				divDrag = &dragDivider{d: d}
				return nil
			}
		}
	}

	// Panes.
	t := m.tab()
	if t == nil {
		return nil
	}
	for id, r := range g.innerRects {
		outer := g.paneRects[id]
		if !inRect(outer, x, y) {
			continue
		}
		n := t.Root.Find(id)
		if n == nil {
			return nil
		}
		p := m.panes[n.Terminal]
		px, py := x-r.X, y-r.Y
		if isClick && mo.Button != tea.MouseRight && (m.focusedNode() == nil || m.focusedNode().ID != id) {
			m.setFocus(t.ID, id) // herdr: a right-click leaves focus alone (its menu can swap with the focused pane)
		}
		if isClick && mo.Button == tea.MouseRight && (p == nil || !p.WantsMouse() || mo.Mod&tea.ModShift != 0 || !m.rightClickPassthrough(n.Terminal, mo.Mod)) {
			m.paneMenu(x, y, id)
			return nil
		}
		if !inRect(r, x, y) && !isWheel {
			return nil // on the border
		}
		if p == nil {
			return nil
		}
		// The program wants the mouse (and no selection in progress).
		if p.WantsMouse() && m.sel == nil && mo.Mod&tea.ModShift == 0 {
			if ev := toUV(msg, px, py); ev != nil && p.Mouse(ev) {
				return nil
			}
		}
		if isWheel {
			lines := m.cfg.UI.MouseScrollLines
			up := mo.Button == tea.MouseWheelUp
			if !up && mo.Button != tea.MouseWheelDown {
				return nil // horizontal: a trackpad sends these with every vertical swipe
			}
			if p.AltScreen() {
				key := "\x1b[B"
				if up {
					key = "\x1b[A"
				}
				p.Write([]byte(strings.Repeat(key, lines)))
				return nil
			}
			if up {
				p.Scroll(lines)
			} else {
				p.Scroll(-lines)
			}
			return nil
		}
		// Selection.
		if isClick && mo.Button == tea.MouseLeft {
			now := time.Now()
			double := now.Sub(lastClick) < 400*time.Millisecond && lastClickAt == [2]int{x, y}
			lastClick, lastClickAt = now, [2]int{x, y}
			if mo.Mod&tea.ModCtrl != 0 || mo.Mod&tea.ModSuper != 0 {
				return m.openLinkAt(p.Text(), px, py)
			}
			if double {
				x0, x1 := wordBounds(p.Text(), px, py)
				m.sel = &selection{node: id, x0: x0, y0: py, x1: x1, y1: py}
				return m.finishSelection()
			}
			m.sel = &selection{node: id, x0: px, y0: py, x1: px, y1: py, dragging: true}
			return nil
		}
		if isMotion && m.sel != nil && m.sel.dragging {
			m.sel.x1, m.sel.y1 = min(max(px, 0), r.W-1), min(max(py, 0), r.H-1)
			return nil
		}
		if isRelease && m.sel != nil && m.sel.dragging {
			m.sel.dragging = false
			if m.sel.x0 == m.sel.x1 && m.sel.y0 == m.sel.y1 {
				m.sel = nil
				return nil
			}
			return m.finishSelection()
		}
		return nil
	}
	if isRelease && m.sel != nil && m.sel.dragging {
		m.sel.dragging = false
		return m.finishSelection()
	}
	return nil
}

func (m *Model) rightClickPassthrough(addr string, mod tea.KeyMod) bool {
	if t := m.terms[addr]; t != nil && t.Label("herdr.right-click") == "program" {
		return true
	}
	switch strings.ToLower(m.cfg.UI.RightClickPassthroughModifier) {
	case "ctrl":
		return mod&tea.ModCtrl != 0
	case "alt", "option":
		return mod&tea.ModAlt != 0
	case "super", "cmd":
		return mod&tea.ModSuper != 0
	}
	return false
}

func (m *Model) sidebarClick(x, y int, b tea.MouseButton) tea.Cmd {
	g := &m.geo
	for _, h := range g.spaceRows {
		if in(h, x, y) {
			if b == tea.MouseRight {
				m.spaceMenu(x, y, h.id)
			} else {
				if b == tea.MouseLeft { // herdr: selected on release, unless it was dragged
					itemDrag = &dragItem{kind: "space", id: h.id}
				} else {
					m.switchSpace(h.id)
				}
			}
			return nil
		}
	}
	for _, h := range g.agentRows {
		if in(h, x, y) {
			if b == tea.MouseRight {
				m.agentMenu(x, y, h.id)
				return nil
			}
			m.focusTerminal(h.id)
			return nil
		}
	}
	for _, h := range g.subRows {
		if in(h, x, y) {
			if b == tea.MouseRight {
				m.agentMenu(x, y, h.id)
			} else {
				m.peek(h.id)
			}
			return nil
		}
	}
	if b == tea.MouseLeft {
		for i := len(g.machineHits) - 1; i >= 0; i-- { // the + and connect sit on the header's fold area
			if in(g.machineHits[i], x, y) {
				return m.machineClick(g.machineHits[i].id)
			}
		}
	}
	switch {
	case in(g.addMachine, x, y):
		m.overlay = newAddMachine(m)
		return nil
	case in(g.newSpace, x, y):
		return m.action("new_workspace", 0)
	case in(g.menu, x, y):
		m.globalMenu(x, y)
	case in(g.collapse, x, y):
		return m.action("toggle_sidebar", 0)
	case in(g.sortToggle, x, y):
		m.toggleAgentSort()
	}
	return nil
}

// toUV turns a host mouse message into a pane-local event.
func toUV(msg tea.MouseMsg, x, y int) uv.MouseEvent {
	mo := msg.Mouse()
	ev := uv.Mouse{X: x, Y: y, Button: uv.MouseButton(mo.Button), Mod: uv.KeyMod(mo.Mod)}
	switch msg.(type) {
	case tea.MouseClickMsg:
		return uv.MouseClickEvent(ev)
	case tea.MouseReleaseMsg:
		return uv.MouseReleaseEvent(ev)
	case tea.MouseMotionMsg:
		return uv.MouseMotionEvent(ev)
	case tea.MouseWheelMsg:
		return uv.MouseWheelEvent(ev)
	}
	return nil
}

// selected returns the selection's text.
func (m *Model) selectedText() string {
	s := m.sel
	if s == nil {
		return ""
	}
	t := m.tab()
	if t == nil {
		return ""
	}
	n := t.Root.Find(s.node)
	if n == nil {
		return ""
	}
	p := m.panes[n.Terminal]
	if p == nil {
		return ""
	}
	rows := p.Text()
	x0, y0, x1, y1 := order(s.x0, s.y0, s.x1, s.y1)
	var out []string
	for y := y0; y <= y1 && y < len(rows); y++ {
		r := []rune(rows[y])
		a, b := 0, len(r)
		if y == y0 {
			a = min(x0, len(r))
		}
		if y == y1 {
			b = min(x1+1, len(r))
		}
		if a > b {
			a = b
		}
		out = append(out, strings.TrimRight(string(r[a:b]), " "))
	}
	return strings.Join(out, "\n")
}

func order(x0, y0, x1, y1 int) (int, int, int, int) {
	if y1 < y0 || (y1 == y0 && x1 < x0) {
		return x1, y1, x0, y0
	}
	return x0, y0, x1, y1
}

func (m *Model) finishSelection() tea.Cmd {
	txt := m.selectedText()
	if txt == "" {
		return nil
	}
	if config.True(m.cfg.UI.CopyOnSelect, true) {
		m.flash("copied")
		m.plugins.SetSelection(txt)
		return tea.SetClipboard(txt)
	}
	return nil
}

func (m *Model) drawSelection(buf uv.Screen, r doc.Rect) {
	s := m.sel
	x0, y0, x1, y1 := order(s.x0, s.y0, s.x1, s.y1)
	for y := y0; y <= y1 && y < r.H; y++ {
		a, b := 0, r.W-1
		if y == y0 {
			a = x0
		}
		if y == y1 {
			b = x1
		}
		for x := a; x <= b && x < r.W; x++ {
			if c := buf.CellAt(r.X+x, r.Y+y); c != nil {
				cc := *c
				cc.Style.Bg = m.theme.SelectionBg
				buf.SetCell(r.X+x, r.Y+y, &cc)
			}
		}
	}
}

func wordBounds(rows []string, x, y int) (int, int) {
	if y >= len(rows) {
		return x, x
	}
	r := []rune(rows[y])
	if x >= len(r) {
		return x, x
	}
	isW := func(c rune) bool { return !unicode.IsSpace(c) }
	a, b := x, x
	for a > 0 && isW(r[a-1]) {
		a--
	}
	for b < len(r)-1 && isW(r[b+1]) {
		b++
	}
	return a, b
}

// click runs a list item under the mouse.
func (l *list) click(m *Model, x, y int, b tea.MouseButton) tea.Cmd {
	for i, ry := range l.rowY {
		if ry == y && i < len(l.shown) {
			if b != tea.MouseLeft {
				return nil
			}
			l.sel = i
			return l.key(m, tea.KeyPressMsg{Code: tea.KeyEnter})
		}
	}
	if !inRect(l.box, x, y) {
		m.overlay = nil
		if l.cancel != nil {
			l.cancel()
		}
	}
	return nil
}
