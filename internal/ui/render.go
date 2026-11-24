package ui

import (
	"fmt"
	"image/color"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"

	"herdr-tuios/internal/config"
	"herdr-tuios/internal/doc"
	"herdr-tuios/internal/hc"
	"herdr-tuios/internal/pane"
)

type hit struct {
	x0, x1, y int
	id        string
}

// geometry is where everything was laid out, for drawing and the mouse.
type geometry struct {
	sidebarW   int // incl. the separator column
	compact    bool
	mobile     bool
	tabBarY    int
	paneArea   doc.Rect
	paneRects  map[string]doc.Rect // node id → outer rect
	innerRects map[string]doc.Rect // node id → terminal rect
	boxed      bool
	dividers   []doc.Divider
	spaceRows  []hit
	agentRows  []hit
	tabHits    []hit
	plusTab    hit
	newSpace   hit
	menu       hit
	collapse   hit
	sortToggle hit
	agentsTop  int
	toastHits  []struct {
		r    doc.Rect
		addr string
	}
	paneW, paneH int
}

func (m *Model) sync() {
	g := geometry{paneRects: map[string]doc.Rect{}, innerRects: map[string]doc.Rect{}}
	w, h := m.width, m.height
	if w <= 0 || h <= 0 {
		m.geo = g
		return
	}
	g.mobile = w <= m.cfg.UI.MobileWidthThreshold
	if !g.mobile {
		if m.view.SidebarCollapsed {
			if m.cfg.UI.SidebarCollapsedMode != "hidden" {
				g.sidebarW, g.compact = 4, true
			}
		} else {
			sw := m.cfg.UI.SidebarWidth
			if m.view.SidebarWidth > 0 {
				sw = m.view.SidebarWidth
			}
			sw = min(max(sw, m.cfg.UI.SidebarMinWidth), m.cfg.UI.SidebarMaxWidth)
			g.sidebarW = min(sw, w/2)
		}
	}
	t := m.tab()
	showTabs := true
	if s := m.space(); s != nil && m.cfg.UI.HideTabBarSingle && len(s.Tabs) <= 1 {
		showTabs = false
	}
	area := doc.Rect{X: g.sidebarW, Y: 0, W: w - g.sidebarW, H: h}
	g.tabBarY = -1
	if showTabs || g.mobile {
		if m.cfg.UI.TabBarPosition == "bottom" {
			g.tabBarY = h - 1
			area.H--
		} else {
			g.tabBarY = 0
			area.Y++
			area.H--
		}
	}
	area = m.carvePanels(area)
	g.paneArea = area
	visible := map[string]string{} // terminal → node id
	if t != nil {
		panes := t.Root.Panes()
		zoom := m.view.Zoom[t.ID]
		borders := m.cfg.PaneBorders()
		g.boxed = borders == "always" || (borders == "auto" && len(panes) > 1 && !zoom)
		if zoom {
			if n := m.focusedNode(); n != nil {
				g.paneRects[n.ID] = area
			}
		} else {
			t.Root.Layout(area, g.paneRects, &g.dividers)
		}
		for id, r := range g.paneRects {
			inner := r
			if g.boxed {
				inner = doc.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}
			}
			g.innerRects[id] = inner
			if n := t.Root.Find(id); n != nil && n.Terminal != "" {
				visible[n.Terminal] = id
			}
		}
	}
	if n := m.focusedNode(); n != nil {
		if r, ok := g.innerRects[n.ID]; ok {
			g.paneW, g.paneH = r.W, r.H
		}
	}
	if g.paneW == 0 {
		g.paneW, g.paneH = area.W, area.H
	}
	m.geo = g
	// Attach what shows, detach what doesn't.
	for addr, p := range m.panes {
		_, shown := visible[addr]
		if !shown && p.Closed() == "" && p.HasImages() {
			if _, _, n := m.doc.FindTerminal(addr); n != nil {
				continue // keep its pictures; it isn't resized while hidden
			}
		}
		if !shown || p.Closed() != "" {
			p.Detach()
			delete(m.panes, addr)
		}
	}
	for addr, id := range visible {
		r := g.innerRects[id]
		if r.W < 1 || r.H < 1 {
			continue
		}
		if p := m.panes[addr]; p != nil {
			p.Resize(r.W, r.H)
			continue
		}
		if term := m.terms[addr]; term != nil && term.State != "live" {
			continue
		}
		p, err := pane.Attach(m.core, addr, r.W, r.H, m.dirty, m.onClip)
		if err != nil {
			continue
		}
		m.panes[addr] = p
		if fn := m.focusedNode(); fn != nil && fn.Terminal == addr {
			p.Focus(true)
		}
	}
	m.syncPanels()
	if m.popup != nil {
		m.syncPopup()
	}
}

type clipMsg string

// View draws the frame.
func (m *Model) View() tea.View {
	var v tea.View
	v.AltScreen = true
	v.MouseMode = tea.MouseModeAllMotion
	if !config.True(m.cfg.UI.MouseCapture, true) {
		v.MouseMode = tea.MouseModeNone
	}
	v.ReportFocus = true
	if m.quitting || m.width <= 0 {
		return v
	}
	buf := uv.NewScreenBuffer(m.width, m.height)
	th := &m.theme
	fill(buf, uv.Rect(0, 0, m.width, m.height), th.PanelBg)
	g := &m.geo
	if g.sidebarW > 0 {
		m.drawSidebar(buf)
	}
	if g.tabBarY >= 0 {
		m.drawTabBar(buf)
	}
	cursor := m.drawPanes(buf)
	if c := m.drawPanels(buf); c != nil || m.panelFocus != "" {
		cursor = c
	}
	if m.popup != nil {
		if c := m.drawPopup(buf); c != nil {
			cursor = c
		}
	}
	m.drawToasts(buf)
	if m.errText != "" && time.Now().Before(m.errUntil) {
		r := g.paneArea
		text(buf, r.X+1, r.Y+r.H-1, r.W-2, " "+m.errText+" ", uv.Style{Fg: th.PanelBg, Bg: th.Yellow})
	}
	if m.overlay != nil {
		m.overlay.draw(m, buf)
		cursor = nil
	}
	if m.mode == modeCopy {
		cursor = m.drawCopy(buf)
	}
	v.Content = buf.Render()
	v.Cursor = cursor
	v.WindowTitle = m.windowTitle()
	return v
}

func fill(buf uv.Screen, r uv.Rectangle, bg color.Color) {
	c := uv.Cell{Content: " ", Width: 1, Style: uv.Style{Bg: bg}}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			buf.SetCell(x, y, &c)
		}
	}
}

// text writes s at x,y within maxW cells; returns the width used.
func text(buf uv.Screen, x, y, maxW int, s string, st uv.Style) int {
	if maxW <= 0 {
		return 0
	}
	used := 0
	gr := uniseg.NewGraphemes(s)
	for gr.Next() {
		g := gr.Str()
		w := ansi.StringWidth(g)
		if w == 0 {
			continue
		}
		if used+w > maxW {
			if used < maxW && maxW > 1 {
				buf.SetCell(x+maxW-1, y, &uv.Cell{Content: "…", Width: 1, Style: st})
			}
			return maxW
		}
		buf.SetCell(x+used, y, &uv.Cell{Content: g, Width: w, Style: st})
		used += w
	}
	return used
}

func textRight(buf uv.Screen, right, y, maxW int, s string, st uv.Style) int {
	w := min(ansi.StringWidth(s), maxW)
	text(buf, right-w, y, w, s, st)
	return w
}

func (m *Model) drawSidebar(buf uv.Screen) {
	th := &m.theme
	g := &m.geo
	sw := g.sidebarW - 1
	bg := th.SidebarBg
	fill(buf, uv.Rect(0, 0, sw, m.height), bg)
	for y := 0; y < m.height; y++ {
		buf.SetCell(sw, y, &uv.Cell{Content: "│", Width: 1, Style: uv.Style{Fg: th.Border, Bg: th.PanelBg}})
	}
	if g.compact {
		m.drawRail(buf, sw)
		return
	}
	muted := uv.Style{Fg: th.Muted, Bg: bg}
	head := uv.Style{Fg: th.Muted, Bg: bg, Attrs: uv.AttrBold}
	split := m.height / 2
	g.agentsTop = split + 1
	// Spaces.
	text(buf, 1, 0, sw-1, "spaces", head)
	y := 2
	lastMachine := ""
	spaceRowsCfg := parseRows(m.cfg.UI.Sidebar.Spaces.Rows, defaultSpaceRows)
	for i, row := range m.sidebarSpaces() {
		s := row.s
		if y >= split-2 {
			break
		}
		if mach := m.machineOf(s.ID); mach != lastMachine {
			lastMachine = mach
			label := "◆ " + mach
			for _, mi := range m.machines {
				if mi.Name == mach && mi.State != "" && mi.State != "connected" {
					label += " · " + mi.State
				}
			}
			text(buf, 1, y, sw-2, label, uv.Style{Fg: th.Accent, Bg: bg})
			y++
			if y >= split-2 {
				break
			}
		}
		active := s.ID == m.view.Active
		rowBg := bg
		if active {
			rowBg = th.ActiveRowBg
			if m.mode == modeNavigate {
				rowBg = th.SelectionBg
			}
			fill(buf, uv.Rect(0, y, sw, len(spaceRowsCfg)), rowBg)
		}
		indent := 0
		if row.child {
			indent = 2
		}
		st := m.spaceState(s)
		glyph := stateGlyph(st, m.cfg.UI.StatusIndicators)
		if st == "" {
			glyph = "·"
		}
		name := spaceName(s)
		if row.child {
			name = "↳ " + name
		}
		if row.parent && m.view.Collapsed[s.ID] {
			name += " ▸"
		}
		nst := uv.Style{Fg: th.Text}
		if active {
			nst.Attrs = uv.AttrBold
		}
		git := m.gitLine(s)
		branch, status := git, ""
		if i := strings.IndexByte(git, ' '); i >= 0 {
			branch, status = git[:i], git[i+1:]
		}
		vals := map[string]cell{
			"state_icon": {glyph, uv.Style{Fg: th.stateColor(st)}}, "state_text": {dotted(st), uv.Style{Fg: th.Muted}},
			"workspace": {name, nst}, "branch": {branch, uv.Style{Fg: th.Muted}}, "git_status": {status, uv.Style{Fg: th.Muted}},
		}
		for k, v := range m.meta[s.ID] {
			vals["$"+k] = cell{v, uv.Style{Fg: th.Muted}}
		}
		lines := drawRows(buf, 1+indent, y, sw-2-indent, spaceRowsCfg, vals, rowBg)
		if i < 9 && active {
			textRight(buf, sw, y, 3, fmt.Sprint(i+1), uv.Style{Fg: th.Muted, Bg: rowBg})
		}
		for l := 0; l < lines; l++ {
			g.spaceRows = append(g.spaceRows, hit{0, sw, y + l, s.ID})
		}
		y += lines + m.cfg.UI.Sidebar.Spaces.RowGap
	}
	// Footer of the spaces block.
	text(buf, 1, split-1, 4, "new", muted)
	g.newSpace = hit{0, 5, split - 1, "new"}
	attn := m.attentionTarget()
	dot := uv.Style{Fg: th.Muted, Bg: bg}
	if attn != nil {
		dot.Fg = th.stateColor(m.stateOf(attn))
	}
	textRight(buf, sw, split-1, 6, "menu", muted)
	text(buf, sw-6, split-1, 1, "●", dot)
	g.menu = hit{sw - 6, sw, split - 1, "menu"}
	for x := 0; x < sw; x++ {
		buf.SetCell(x, split, &uv.Cell{Content: "─", Width: 1, Style: uv.Style{Fg: th.Border, Bg: bg}})
	}
	// Agents.
	sortName := "grouped"
	if m.agentSort() == "priority" {
		sortName = "priority"
	}
	text(buf, 1, split+1, sw-10, "agents", head)
	textRight(buf, sw, split+1, 9, sortName, muted)
	g.sortToggle = hit{sw - 9, sw, split + 1, "sort"}
	y = split + 3
	lastSpace := ""
	for _, a := range m.agentList() {
		if y >= m.height-1 {
			break
		}
		sp, tb, n := m.doc.FindTerminal(a.Address)
		if m.agentSort() != "priority" && sp != nil && sp.ID != lastSpace && lastSpace != "" {
			y++ // gap between spaces
			if y >= m.height-1 {
				break
			}
		}
		if sp != nil {
			lastSpace = sp.ID
		}
		st := m.stateOf(a)
		focused := false
		if fn := m.focusedNode(); fn != nil && n != nil && fn.ID == n.ID {
			focused = true
		}
		rows := parseRows(m.cfg.UI.Sidebar.Agents.Rows, defaultAgentRows)
		if r, ok := m.cfg.UI.Sidebar.Agents.RowsByAgent[m.agentName(a)]; ok {
			rows = parseRows(r, defaultAgentRows)
		}
		rowBg := bg
		if focused {
			rowBg = th.ActiveRowBg
			fill(buf, uv.Rect(0, y, sw, len(rows)), rowBg)
		}
		ws, tab, pn := "", "", ""
		if sp != nil && tb != nil {
			ws = spaceName(sp)
			tab = tabLabel(sp, tb)
		}
		if n != nil {
			pn = n.Title
		}
		vals := map[string]cell{
			"state_icon":              {stateGlyph(st, m.cfg.UI.StatusIndicators), uv.Style{Fg: th.stateColor(st)}},
			"state_text":              {dotted(st), uv.Style{Fg: th.Muted}},
			"workspace":               {ws, uv.Style{Fg: th.Text}},
			"tab":                     {dotted(tab), uv.Style{Fg: th.Muted}},
			"pane":                    {pn, uv.Style{Fg: th.Muted}},
			"agent":                   {m.agentName(a), uv.Style{Fg: th.Muted}},
			"terminal_title":          {a.Title, uv.Style{Fg: th.Muted}},
			"terminal_title_stripped": {stripTitle(a.Title), uv.Style{Fg: th.Muted}},
		}
		if sp != nil {
			if mach := m.machineOf(sp.ID); mach != "" {
				vals["machine"] = cell{mach, uv.Style{Fg: th.Accent}}
			}
		}
		for k, v := range m.meta[a.Address] {
			vals["$"+k] = cell{v, uv.Style{Fg: th.Muted}}
		}
		lines := drawRows(buf, 1, y, sw-2, rows, vals, rowBg)
		for l := 0; l < lines; l++ {
			g.agentRows = append(g.agentRows, hit{0, sw, y + l, a.Address})
		}
		y += lines + m.cfg.UI.Sidebar.Agents.RowGap
	}
	text(buf, sw-1, m.height-1, 1, "«", muted)
	g.collapse = hit{sw - 2, sw, m.height - 1, "collapse"}
}

// drawRail is the collapsed sidebar: one state mark per space.
func (m *Model) drawRail(buf uv.Screen, sw int) {
	th := &m.theme
	g := &m.geo
	for i, s := range m.doc.Spaces {
		y := 1 + i*2
		if y >= m.height-2 {
			break
		}
		st := m.spaceState(s)
		bg := th.SidebarBg
		if s.ID == m.view.Active {
			bg = th.ActiveRowBg
			fill(buf, uv.Rect(0, y, sw, 1), bg)
		}
		glyph := stateGlyph(st, m.cfg.UI.StatusIndicators)
		if st == "" {
			glyph = string([]rune(spaceName(s))[0:1])
		}
		text(buf, 1, y, 1, glyph, uv.Style{Fg: th.stateColor(st), Bg: bg})
		g.spaceRows = append(g.spaceRows, hit{0, sw, y, s.ID})
	}
	text(buf, 1, m.height-1, 1, "»", uv.Style{Fg: th.Muted, Bg: th.SidebarBg})
	g.collapse = hit{0, sw, m.height - 1, "collapse"}
}

func spaceName(s *doc.Space) string {
	if s.Name != "" {
		return s.Name
	}
	if s.Folder != "" {
		return filepath.Base(s.Folder)
	}
	return "space"
}

func (m *Model) drawTabBar(buf uv.Screen) {
	th := &m.theme
	g := &m.geo
	y := g.tabBarY
	x0 := g.sidebarW
	fill(buf, uv.Rect(x0, y, m.width-x0, 1), th.PanelBg)
	s, cur := m.space(), m.tab()
	x := x0 + 2
	if g.mobile && s != nil {
		x += text(buf, x, y, 16, spaceName(s), uv.Style{Fg: th.Accent, Bg: th.PanelBg, Attrs: uv.AttrBold}) + 2
	}
	if s != nil {
		for i, t := range s.Tabs {
			label := t.Name
			if label == "" {
				label = fmt.Sprint(i + 1)
			}
			st := m.tabState(t)
			style := uv.Style{Fg: th.Muted, Bg: th.PanelBg}
			if cur != nil && t.ID == cur.ID {
				style = uv.Style{Fg: th.Text, Bg: th.ActiveRowBg, Attrs: uv.AttrBold}
			}
			start := x
			if st != "" && st != "idle" {
				x += text(buf, x, y, 2, stateGlyph(st, m.cfg.UI.StatusIndicators)+" ", uv.Style{Fg: th.stateColor(st), Bg: style.Bg})
			}
			x += text(buf, x, y, m.width-x, " "+label+" ", style)
			if cur != nil && t.ID == cur.ID && m.view.Zoom[t.ID] {
				x += text(buf, x, y, 2, "⤢ ", uv.Style{Fg: th.Accent, Bg: th.PanelBg})
			}
			g.tabHits = append(g.tabHits, hit{start, x, y, t.ID})
			x += 2
		}
	}
	text(buf, x, y, 2, "+", uv.Style{Fg: th.Muted, Bg: th.PanelBg})
	g.plusTab = hit{x - 1, x + 2, y, "+"}
	// Right side: mode, then status entries.
	right := m.width - 1
	if m.mode != modeTerminal {
		right -= textRight(buf, right, y, 12, " "+m.mode.String()+" ", uv.Style{Fg: th.PanelBg, Bg: th.Accent, Attrs: uv.AttrBold}) + 1
	}
	sep := " "
	if m.cfg.UI.TabBarRightSeparator != nil {
		sep = *m.cfg.UI.TabBarRightSeparator
	}
	var parts []string
	for i, e := range m.cfg.UI.TabBarRight {
		switch e.Type {
		case "zoom":
			if cur != nil && m.view.Zoom[cur.ID] {
				parts = append(parts, "zoom")
			}
		case "hostname":
			parts = append(parts, m.core.Hello.Core.Name)
		case "datetime":
			parts = append(parts, strftime(time.Now(), e.Format))
		case "text":
			parts = append(parts, e.Text)
		case "command":
			if i < len(m.statusText) && m.statusText[i] != "" {
				parts = append(parts, m.statusText[i])
			}
		}
	}
	if len(parts) > 0 {
		textRight(buf, right, y, right-x-3, strings.Join(parts, sep), uv.Style{Fg: th.Muted, Bg: th.PanelBg})
	}
}

// drawPanes draws every visible pane; returns the focused pane's cursor.
func (m *Model) drawPanes(buf uv.Screen) *tea.Cursor {
	th := &m.theme
	g := &m.geo
	t := m.tab()
	if t == nil {
		r := g.paneArea
		text(buf, r.X+2, r.Y+1, r.W-4, "No tabs. Press "+m.keys.describe("new_tab")+" for a new tab, "+m.keys.describe("new_workspace")+" for a space.", uv.Style{Fg: th.Muted, Bg: th.PanelBg})
		return nil
	}
	focused := m.focusedNode()
	var cursor *tea.Cursor
	ids := make([]string, 0, len(g.paneRects))
	for id := range g.paneRects {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		r := g.paneRects[id]
		inner := g.innerRects[id]
		n := t.Root.Find(id)
		if n == nil {
			continue
		}
		isFocus := focused != nil && focused.ID == id
		term := m.terms[n.Terminal]
		if g.boxed {
			bc := th.Border
			if isFocus {
				bc = th.Accent
			}
			if term != nil {
				if st := m.stateOf(term); st == "blocked" {
					bc = th.Red
				}
			}
			box(buf, r, uv.Style{Fg: bc, Bg: th.PanelBg})
			title := m.paneTitle(n, term)
			if title != "" {
				ts := uv.Style{Fg: th.Muted, Bg: th.PanelBg}
				if isFocus {
					ts = uv.Style{Fg: th.Text, Bg: th.PanelBg, Attrs: uv.AttrBold}
				}
				text(buf, r.X+2, r.Y, r.W-4, " "+title+" ", ts)
			}
		}
		p := m.panes[n.Terminal]
		if p == nil {
			msg := "…"
			if term != nil && term.State != "live" {
				msg = "finished"
			}
			text(buf, inner.X+1, inner.Y, inner.W-1, msg, uv.Style{Fg: th.Muted, Bg: th.PanelBg})
			continue
		}
		cx, cy, ok := p.Draw(buf, uv.Rect(inner.X, inner.Y, inner.W, inner.H))
		if off := p.ScrollOffset(); off > 0 {
			textRight(buf, inner.X+inner.W, inner.Y, inner.W, fmt.Sprintf(" ↑%d ", off), uv.Style{Fg: th.PanelBg, Bg: th.Yellow})
		}
		if g.boxed && config.True(m.cfg.UI.PaneScrollbars, true) {
			scrollbar(buf, r.X+r.W-1, inner.Y, inner.H, p.ScrollbackLen(), p.ScrollOffset(), uv.Style{Fg: th.Muted, Bg: th.PanelBg})
		}
		if m.sel != nil && m.sel.node == id {
			m.drawSelection(buf, inner)
		}
		if isFocus && ok && m.mode != modeCopy {
			cursor = tea.NewCursor(inner.X+cx, inner.Y+cy)
		}
	}
	return cursor
}

func (m *Model) paneTitle(n *doc.Node, t *hc.Terminal) string {
	if n.Title != "" {
		return n.Title
	}
	if t == nil {
		return n.Terminal
	}
	name := m.agentName(t)
	if t.Title != "" && t.Title != name {
		return name + " · " + t.Title
	}
	return name
}

// scrollbar draws a thumb on a pane's right border showing where the view
// sits in its history (nothing without history).
func scrollbar(buf uv.Screen, x, y, h, history, offset int, st uv.Style) {
	if history == 0 || h < 3 {
		return
	}
	total := history + h
	size := max(h*h/total, 1)
	top := (total - h - offset) * (h - size) / max(total-h, 1)
	for i := 0; i < size; i++ {
		buf.SetCell(x, y+top+i, &uv.Cell{Content: "┃", Width: 1, Style: st})
	}
}

func box(buf uv.Screen, r doc.Rect, st uv.Style) {
	if r.W < 2 || r.H < 2 {
		return
	}
	set := func(x, y int, s string) { buf.SetCell(x, y, &uv.Cell{Content: s, Width: 1, Style: st}) }
	for x := r.X + 1; x < r.X+r.W-1; x++ {
		set(x, r.Y, "─")
		set(x, r.Y+r.H-1, "─")
	}
	for y := r.Y + 1; y < r.Y+r.H-1; y++ {
		set(r.X, y, "│")
		set(r.X+r.W-1, y, "│")
	}
	set(r.X, r.Y, "┌")
	set(r.X+r.W-1, r.Y, "┐")
	set(r.X, r.Y+r.H-1, "└")
	set(r.X+r.W-1, r.Y+r.H-1, "┘")
}

func (m *Model) drawToasts(buf uv.Screen) {
	th := &m.theme
	r := m.geo.paneArea
	y := r.Y + 1
	for _, t := range m.toasts {
		w := min(max(ansi.StringWidth(t.title), ansi.StringWidth(t.body))+4, r.W-2, 50)
		x := r.X + r.W - w - 1
		br := doc.Rect{X: x, Y: y, W: w, H: 4}
		m.geo.toastHits = append(m.geo.toastHits, struct {
			r    doc.Rect
			addr string
		}{br, t.addr})
		fill(buf, uv.Rect(x, y, w, 4), th.SidebarBg)
		box(buf, br, uv.Style{Fg: th.stateColor(t.state), Bg: th.SidebarBg})
		text(buf, x+2, y+1, w-4, t.title, uv.Style{Fg: th.Text, Bg: th.SidebarBg, Attrs: uv.AttrBold})
		text(buf, x+2, y+2, w-4, t.body, uv.Style{Fg: th.Muted, Bg: th.SidebarBg})
		y += 4
	}
}

func (m *Model) windowTitle() string {
	if m.titleOverride != "" {
		return m.titleOverride
	}
	tpl := "{hostname}: {workspace}"
	if m.cfg.UI.WindowTitle != nil {
		tpl = *m.cfg.UI.WindowTitle
	}
	if tpl == "" {
		return ""
	}
	ws, tab, pn, tt := "", "", "", ""
	if s := m.space(); s != nil {
		ws = spaceName(s)
	}
	if t := m.tab(); t != nil {
		tab = t.Name
	}
	if n := m.focusedNode(); n != nil {
		term := m.terms[n.Terminal]
		pn = m.paneTitle(n, term)
		if term != nil {
			tt = term.Title
		}
	}
	r := strings.NewReplacer("{{", "{", "}}", "}", "{hostname}", m.core.Hello.Core.Name, "{workspace}", ws, "{tab}", tab, "{pane}", pn, "{terminal_title}", tt)
	return r.Replace(tpl)
}

// strftime handles the common % directives.
func strftime(t time.Time, f string) string {
	if f == "" {
		f = "%H:%M"
	}
	r := strings.NewReplacer("%Y", "2006", "%m", "01", "%d", "02", "%H", "15", "%M", "04", "%S", "05",
		"%a", "Mon", "%b", "Jan", "%e", "_2", "%I", "03", "%p", "PM", "%y", "06", "%A", "Monday", "%B", "January")
	return t.Format(r.Replace(f))
}

func dotted(s string) string {
	if s == "" {
		return ""
	}
	return "· " + s
}
