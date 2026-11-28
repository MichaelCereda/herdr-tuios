package ui

// Narrow terminals (≤ mobile_width_threshold): herdr's mobile layout
// (client/shell/mobile.rs): a two-row header with a "switch" button, and
// navigate mode as a full-screen switcher.

import (
	"fmt"
	"image/color"
	"strings"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/MichaelCereda/herdr-tuios/internal/doc"
)

const mobileButtonWidth = 10

func (m *Model) compactTabStatus(s *doc.Space) string {
	t := s.Tab(m.view.Tabs[s.ID])
	if t == nil && len(s.Tabs) > 0 {
		t = s.Tabs[0]
	}
	label := "1"
	if t != nil {
		label = tabLabel(s, t)
	}
	if len(s.Tabs) <= 1 {
		return "tab " + label
	}
	return fmt.Sprintf("tab %s · %d/%d", label, indexTab(s, t.ID)+1, len(s.Tabs))
}

func (m *Model) drawMobileHeader(buf uv.Screen) {
	th := &m.theme
	w := m.width
	for y := 0; y < 2; y++ {
		for x := 0; x < w; x++ {
			buf.SetCell(x, y, &uv.Cell{Content: " ", Width: 1, Style: uv.Style{Bg: th.PanelBg}})
		}
	}
	bw := min(mobileButtonWidth, w)
	bx := w - bw
	// The switch button.
	for y := 0; y < 2; y++ {
		for x := bx; x < w; x++ {
			buf.SetCell(x, y, &uv.Cell{Content: " ", Width: 1, Style: uv.Style{Bg: th.Surface0}})
		}
		buf.SetCell(bx, y, &uv.Cell{Content: "│", Width: 1, Style: uv.Style{Fg: th.SurfaceDim, Bg: th.Surface0}})
	}
	text(buf, bx+1+(bw-1-6)/2, 1, bw-1, "switch", uv.Style{Fg: th.Text, Bg: th.Surface0, Attrs: uv.AttrBold})
	for _, a := range m.agentList() {
		if m.stateOf(a) == "blocked" {
			text(buf, w-1, 0, 1, stateGlyph("blocked", m.cfg.UI.StatusIndicators), uv.Style{Fg: th.Red, Bg: th.Surface0})
			break
		}
	}
	m.geo.mobileSwitch = doc.Rect{X: bx, Y: 0, W: bw, H: 2}
	sw := max(bx-1, 0)
	s := m.space()
	if s == nil {
		text(buf, 0, 0, sw, " no workspace", uv.Style{Fg: th.Text, Bg: th.PanelBg})
		return
	}
	ts := m.compactTabStatus(s)
	tw := min(ansi.StringWidth(ts)+1, sw)
	nw := sw - tw
	st := m.spaceState(s)
	text(buf, 0, 0, min(nw, 3), " "+stateGlyph(st, m.cfg.UI.StatusIndicators)+" ", uv.Style{Fg: th.stateColor(st), Bg: th.PanelBg})
	text(buf, 3, 0, max(nw-3, 0), truncEnd(spaceName(s), nw-4), uv.Style{Fg: th.Text, Bg: th.PanelBg, Attrs: uv.AttrBold})
	text(buf, sw-tw+1, 0, tw-1, ts, uv.Style{Fg: th.Overlay1, Bg: th.PanelBg})
	m.drawAgentSummary(buf, 0, 1, sw)
}

func truncEnd(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if ansi.StringWidth(s) <= w {
		return s
	}
	return ansi.Truncate(s, w-1, "") + "…"
}

func (m *Model) drawAgentSummary(buf uv.Screen, x, y, w int) {
	th := &m.theme
	counts := map[string]int{}
	total := 0
	for _, a := range m.agentList() {
		counts[apiState(m.stateOf(a))]++
		total++
	}
	if total == 0 {
		text(buf, x, y, w, " no agents", uv.Style{Fg: th.Overlay1, Bg: th.PanelBg})
		return
	}
	if counts["blocked"]+counts["done"]+counts["working"] == 0 {
		text(buf, x, y, w, " all idle", uv.Style{Fg: th.Overlay1, Bg: th.PanelBg})
		return
	}
	cx, shown := x+1, 0
	for _, st := range []string{"blocked", "done", "working", "idle"} {
		n := counts[st]
		if n == 0 {
			continue
		}
		sym := ""
		if m.cfg.UI.StatusIndicators == "symbols" {
			sym = stateGlyph(st, "symbols") + " "
		} else if st == "blocked" {
			sym = "◉ "
		} else if st == "done" {
			sym = "● "
		}
		t := fmt.Sprintf("%s%d %s", sym, n, st)
		sep := ""
		if shown > 0 {
			sep = " · "
		}
		if x+w-cx < ansi.StringWidth(sep+t) {
			if x+w-cx >= 2 {
				text(buf, cx, y, 2, " …", uv.Style{Fg: th.Overlay0, Bg: th.PanelBg})
			}
			return
		}
		cx += text(buf, cx, y, x+w-cx, sep, uv.Style{Fg: th.Overlay0, Bg: th.PanelBg})
		col, attrs := th.Overlay1, uint8(0)
		if shown == 0 {
			col, attrs = th.stateColor(st), uv.AttrBold
			if st == "done" {
				col = th.Blue
			}
		}
		cx += text(buf, cx, y, x+w-cx, t, uv.Style{Fg: col, Bg: th.PanelBg, Attrs: attrs})
		shown++
	}
}

// mobileItem is one entry of the switcher; run opens it.
type mobileItem struct {
	lines [][]seg
	bg    color.Color
	run   func()
}

type seg struct {
	t  string
	st uv.Style
}

func (m *Model) mobileItems(width int) []mobileItem {
	th := &m.theme
	section := func(l string) mobileItem {
		return mobileItem{lines: [][]seg{{{" " + l + " ", uv.Style{Fg: th.Overlay1, Bg: th.PanelBg, Attrs: uv.AttrBold, Underline: 1}}}}}
	}
	action := func(l string, run func()) mobileItem {
		return mobileItem{lines: [][]seg{{{l, uv.Style{Fg: th.Accent, Bg: th.PanelBg, Attrs: uv.AttrBold}}}}, run: run}
	}
	var items []mobileItem
	if ag := m.agentList(); len(ag) > 0 {
		items = append(items, section("agents"))
		fn := m.focusedNode()
		for _, a := range ag {
			s, t, n := m.doc.FindTerminal(a.Address)
			if n == nil {
				continue
			}
			addr := a.Address
			bg := th.PanelBg
			if fn != nil && fn.ID == n.ID {
				bg = th.SurfaceDim
			}
			st := m.stateOf(a)
			var detail []string
			if len(s.Tabs) > 1 || t.Name != "" {
				detail = append(detail, tabLabel(s, t))
			}
			ds := apiState(st)
			if ds == "unknown" {
				ds = "idle"
			}
			detail = append(detail, ds, m.agentName(a))
			items = append(items, mobileItem{bg: bg, run: func() { m.focusTerminal(addr); m.mode = modeTerminal }, lines: [][]seg{
				{{"  ", uv.Style{Bg: bg}}, {stateGlyph(st, m.cfg.UI.StatusIndicators), uv.Style{Fg: th.stateColor(st), Bg: bg}}, {" ", uv.Style{Bg: bg}},
					{truncEnd(m.machineLabel(s)+" · "+spaceName(s), width-5), uv.Style{Fg: th.Text, Bg: bg, Attrs: uv.AttrBold}}},
				{{truncEnd("  "+strings.Join(detail, " · "), width), uv.Style{Fg: th.Overlay0, Bg: bg}}},
			}})
		}
	}
	items = append(items, section("spaces"), action("  + new workspace", func() { m.mode = modeTerminal; m.action("new_workspace", 0) }))
	for _, r := range m.sidebarSpaces() {
		s := r.s
		id := s.ID
		connector, prefix := "", "  "
		if r.child {
			connector, prefix = "└─ ", "       "
		}
		branch := m.gitLine(s)
		if i := strings.IndexByte(branch, ' '); i >= 0 {
			branch = branch[:i]
		}
		if branch == "" {
			branch = "shell"
		}
		st := m.spaceState(s)
		bgc := th.PanelBg
		if s.ID == m.view.Active { // navigate mode selects the active space: herdr's "selected" row
			bgc = th.Surface0
		}
		items = append(items, mobileItem{bg: bgc, run: func() { m.switchSpace(id); m.mode = modeTerminal }, lines: [][]seg{
			{{"  " + connector, uv.Style{Fg: th.Overlay0, Bg: bgc}}, {stateGlyph(st, m.cfg.UI.StatusIndicators), uv.Style{Fg: th.stateColor(st), Bg: bgc}},
				{" ", uv.Style{Bg: bgc}}, {truncEnd(m.machineLabel(s)+" · "+spaceName(s), width-5), uv.Style{Fg: th.Text, Bg: bgc, Attrs: uv.AttrBold}}},
			{{truncEnd(prefix+branch+" · "+m.compactTabStatus(s), width), uv.Style{Fg: th.Overlay0, Bg: bgc}}},
		}})
	}
	if s := m.space(); s != nil {
		items = append(items, section("tabs"), action("  + new tab", func() { m.mode = modeTerminal; m.action("new_tab", 0) }))
		cur := m.tab()
		for i, t := range s.Tabs {
			tid := t.ID
			bg := th.PanelBg
			if cur != nil && cur.ID == t.ID {
				bg = th.SurfaceDim
			}
			label := "tab " + tabLabel(s, t)
			if t.Name != "" {
				label = fmt.Sprintf("%d · %s", i+1, t.Name)
			}
			items = append(items, mobileItem{bg: bg, run: func() { m.switchTab(tid); m.mode = modeTerminal },
				lines: [][]seg{{{"  " + truncEnd(label, width-3), uv.Style{Fg: th.Text, Bg: bg, Attrs: uv.AttrBold}}}}})
		}
	}
	items = append(items, section("menu"))
	for _, mi := range []struct{ l, a string }{{"settings", "settings"}, {"keybinds", "help"}, {"reload config", "reload_config"}, {"detach", "detach"}} {
		a := mi.a
		items = append(items, mobileItem{run: func() { m.mode = modeTerminal; m.mobileCmd = m.action(a, 0) },
			lines: [][]seg{{{"  " + mi.l, uv.Style{Fg: th.Overlay1, Bg: th.PanelBg}}}}})
	}
	return items
}

// machineLabel is herdr's endpoint label: "Local" here, else the machine.
func (m *Model) machineLabel(s *doc.Space) string {
	if mach := m.machineOf(s.ID); mach != "" {
		return mach
	}
	return "Local"
}

// drawMobileSwitcher is navigate mode on a narrow screen.
func (m *Model) drawMobileSwitcher(buf uv.Screen) {
	th := &m.theme
	w, h := m.width, m.height
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			buf.SetCell(x, y, &uv.Cell{Content: " ", Width: 1, Style: uv.Style{Bg: th.PanelBg}})
		}
	}
	bw := min(mobileButtonWidth, w)
	bx := w - bw
	text(buf, 0, 0, bx, " switch", uv.Style{Fg: th.Text, Bg: th.PanelBg, Attrs: uv.AttrBold})
	for y := 0; y < 2; y++ {
		for x := bx; x < w; x++ {
			buf.SetCell(x, y, &uv.Cell{Content: " ", Width: 1, Style: uv.Style{Bg: th.Surface0}})
		}
		buf.SetCell(bx, y, &uv.Cell{Content: "│", Width: 1, Style: uv.Style{Fg: th.SurfaceDim, Bg: th.Surface0}})
	}
	text(buf, bx+1+(bw-1-5)/2, 0, 5, "close", uv.Style{Fg: th.Overlay1, Bg: th.Surface0, Attrs: uv.AttrBold})
	text(buf, bx+bw/2, 1, 1, "×", uv.Style{Fg: th.Text, Bg: th.Surface0, Attrs: uv.AttrBold})
	m.geo.mobileClose = doc.Rect{X: bx, Y: 0, W: bw, H: 2}
	text(buf, 0, 2, w, strings.Repeat("─", w), uv.Style{Fg: th.SurfaceDim, Bg: th.PanelBg})
	items := m.mobileItems(w - 1)
	total := 0
	for _, it := range items {
		total += len(it.lines)
	}
	vh := h - 3
	maxScroll := max(total-vh, 0)
	m.mobileScroll = min(max(m.mobileScroll, 0), maxScroll)
	if maxScroll > 0 {
		herdrScrollbar(buf, 0, 3, vh, maxScroll, maxScroll-m.mobileScroll, "▕", "▐", uv.Style{Fg: th.Overlay0, Bg: th.PanelBg}, uv.Style{Fg: th.Overlay1, Bg: th.PanelBg})
	}
	m.geo.mobileTargets = m.geo.mobileTargets[:0]
	row := 0
	for _, it := range items {
		for li, line := range it.lines {
			y := 3 + row - m.mobileScroll
			row++
			if y < 3 || y >= h {
				continue
			}
			if it.bg != nil {
				for x := 1; x < w; x++ {
					buf.SetCell(x, y, &uv.Cell{Content: " ", Width: 1, Style: uv.Style{Bg: it.bg}})
				}
			}
			x := 1
			for _, s := range line {
				x += text(buf, x, y, w-x, s.t, s.st)
			}
			if it.run != nil && li == 0 {
				m.geo.mobileTargets = append(m.geo.mobileTargets, mobileTarget{doc.Rect{X: 1, Y: y, W: w - 1, H: len(it.lines)}, it.run})
			}
		}
	}
}

type mobileTarget struct {
	r   doc.Rect
	run func()
}

// mobileMouse handles clicks in the mobile header and switcher.
func (m *Model) mobileMouse(x, y int, click, wheelUp, wheelDown bool) (tea.Cmd, bool) {
	g := &m.geo
	if !g.mobile {
		return nil, false
	}
	if m.mode != modeNavigate {
		if click && inRect(g.mobileSwitch, x, y) {
			m.mode, m.mobileScroll = modeNavigate, 0
			return nil, true
		}
		return nil, false
	}
	switch {
	case wheelUp:
		m.mobileScroll = max(m.mobileScroll-2, 0)
	case wheelDown:
		m.mobileScroll += 2
	case click && inRect(g.mobileClose, x, y):
		m.mode = modeTerminal
	case click:
		for _, t := range g.mobileTargets {
			if inRect(t.r, x, y) {
				t.run()
				cmd := m.mobileCmd
				m.mobileCmd = nil
				return cmd, true
			}
		}
	}
	return nil, true
}
