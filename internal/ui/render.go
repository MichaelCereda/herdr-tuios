package ui

import (
	"fmt"
	"image/color"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"

	"github.com/MichaelCereda/herdr-tuios/internal/config"
	"github.com/MichaelCereda/herdr-tuios/internal/doc"
	"github.com/MichaelCereda/herdr-tuios/internal/hc"
	"github.com/MichaelCereda/herdr-tuios/internal/pane"
)

type hit struct {
	x0, x1, y int
	id        string
}

// geometry is where everything was laid out, for drawing and the mouse.
type geometry struct {
	sidebarW    int // incl. the separator column
	compact     bool
	mobile      bool
	tabBarY     int
	paneArea    doc.Rect
	paneRects   map[string]doc.Rect // node id → outer rect
	innerRects  map[string]doc.Rect // node id → terminal rect
	gutters     map[string]bool     // node id → has a scrollbar gutter right of its terminal
	boxed       bool
	dividers    []doc.Divider
	spaceRows   []hit
	agentRows   []hit
	spacesBody  doc.Rect // the scrollable spaces list
	agentsBody  doc.Rect // the scrollable agents list
	machineHits []hit    // machine headers: fold:<m>, new:<m>, login:<m>
	addMachine  hit
	tabHits     []hit
	plusTab     hit
	newSpace    hit
	menu        hit
	collapse    hit
	sortToggle  hit
	agentsTop   int
	toastHits   []struct {
		r    doc.Rect
		addr string
	}
	paneW, paneH              int
	subRows                   []hit // sub-agent rows in the sidebar
	mobileSwitch, mobileClose doc.Rect
	mobileTargets             []mobileTarget
}

func (m *Model) sync() {
	g := geometry{paneRects: map[string]doc.Rect{}, innerRects: map[string]doc.Rect{}, gutters: map[string]bool{}}
	w, h := m.width, m.height
	if w <= 0 || h <= 0 {
		m.geo = g
		return
	}
	g.mobile = w <= m.cfg.UI.MobileWidthThreshold
	if !g.mobile && !m.view.SidebarHidden {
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
	if m.view.TabBar == "hidden" {
		showTabs = false
	}
	area := doc.Rect{X: g.sidebarW, Y: 0, W: w - g.sidebarW, H: h}
	g.tabBarY = -1
	if g.mobile { // herdr's two-row mobile header replaces the tab bar
		area.Y += 2
		area.H -= 2
	} else if showTabs {
		if m.cfg.UI.TabBarPosition == "bottom" && m.view.TabBar != "top" || m.view.TabBar == "bottom" {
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
		g.boxed = borders == "always" || (borders == "auto" && len(panes) > 1)
		if zoom {
			if n := m.focusedNode(); n != nil {
				g.paneRects[n.ID] = area
			}
		} else {
			gap := 1
			if g.boxed {
				gap = 0 // frames touch, as in herdr
			}
			t.Root.LayoutGap(area, gap, g.paneRects, &g.dividers)
		}
		for id, r := range g.paneRects {
			inner := r
			if g.boxed {
				inner = doc.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}
			}
			n := t.Root.Find(id)
			// herdr reserves a scrollbar gutter inside the pane unless the
			// program is on the alternate screen (ui/panes.rs).
			if inner.W > 4 && config.True(m.cfg.UI.PaneScrollbars, true) {
				if p := m.panes[n.Terminal]; n == nil || p == nil || !p.AltScreen() {
					inner.W--
					g.gutters[id] = true
				}
			}
			g.innerRects[id] = inner
			if n != nil && n.Terminal != "" {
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
	m.refreshSpaceNames()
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
	fill(buf, uv.Rect(0, 0, m.width, m.height), nil) // the terminal's own background, as herdr
	g := &m.geo
	if g.sidebarW > 0 {
		m.drawSidebar(buf)
	}
	if g.tabBarY >= 0 {
		m.drawTabBar(buf)
	}
	cursor := m.drawPanes(buf)
	m.drawModeBar(buf)
	if g.mobile {
		m.drawMobileHeader(buf)
		if m.mode == modeNavigate {
			m.drawMobileSwitcher(buf)
			cursor = nil
		}
	}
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
		m.overlayCursor = nil
		m.omouse = overlayMouse{}
		m.overlay.draw(m, buf)
		cursor = m.overlayCursor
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
		buf.SetCell(sw, y, &uv.Cell{Content: "│", Width: 1, Style: uv.Style{Fg: th.SurfaceDim}})
	}
	if g.compact {
		m.drawRail(buf, sw)
		return
	}
	muted := uv.Style{Fg: th.Overlay0, Bg: bg}
	head := uv.Style{Fg: th.Overlay0, Bg: bg, Attrs: uv.AttrBold}
	sepFg = th.Overlay0
	split := m.height / 2
	g.agentsTop = split + 1
	// Spaces.
	text(buf, 0, 0, sw, " spaces", head)
	y := 2
	spaceRowsCfg := parseRows(m.cfg.UI.Sidebar.Spaces.Rows, defaultSpaceRows)
	entries := m.sidebarEntries(m.sidebarSpaces())
	// herdr's workspace body: below the header, above the footer; a ▕
	// scrollbar in its last column when the spaces don't fit.
	bodyEnd := split - 1
	g.spacesBody = doc.Rect{X: 0, Y: 2, W: sw, H: bodyEnd - 2}
	g.spaceRows, g.machineHits = g.spaceRows[:0], g.machineHits[:0]
	fullW := sw
	if m.spaceScroll > 0 || m.spacesMore { // the last draw's answer: rows narrow by the bar
		sw--
	}
	m.spaceScroll = min(m.spaceScroll, max(len(entries)-1, 0))
	activeAt := -1
	for i, e := range entries {
		if e.kind == "space" && e.row.s.ID == m.view.Active {
			activeAt = i
		}
	}
	reveal := m.view.Active != m.spaceRevealed
	if reveal && activeAt >= 0 && activeAt < m.spaceScroll {
		m.spaceScroll = activeAt
		for m.spaceScroll > 0 && entries[m.spaceScroll-1].kind != "space" { // keep its machine's header
			m.spaceScroll--
		}
	}
	more, drawnTo := false, -1
	for i, e := range entries {
		if i < m.spaceScroll {
			continue
		}
		if e.kind != "space" {
			if e.kind == "machine" && y > 2 {
				y++ // a gap before each machine after the first
			}
			if y+1 > bodyEnd {
				more = true
				break
			}
			drawnTo = i
			m.drawMachineEntry(buf, y, sw, e)
			y++
			continue
		}
		row := e.row
		s := row.s
		active := s.ID == m.view.Active
		rowBg := bg
		if active {
			rowBg = th.ActiveRowBg
			if m.mode == modeNavigate {
				rowBg = th.SelectionBg
			}
		}
		st := m.spaceState(s)
		glyph := stateGlyph(st, m.cfg.UI.StatusIndicators)
		if st == "" {
			glyph = "·"
		}
		name := spaceName(s)
		nst := uv.Style{Fg: th.Subtext0} // herdr: text+bold when focused, else subtext0
		sec := uv.Style{Fg: th.Overlay0}
		if active {
			nst = uv.Style{Fg: th.Text, Attrs: uv.AttrBold}
			sec.Fg = th.Mauve
		}
		git := m.gitLine(s)
		branch, status := git, ""
		if i := strings.IndexByte(git, ' '); i >= 0 {
			branch, status = git[:i], git[i+1:]
		}
		vals := map[string]cell{
			"state_icon": {glyph, uv.Style{Fg: th.stateColor(st)}}, "state_text": {st, uv.Style{Fg: th.stateColor(st)}},
			"workspace": {name, nst}, "branch": {branch, sec}, "git_status": {status, uv.Style{Fg: th.Overlay1}},
		}
		for k, v := range m.meta[s.ID] {
			vals["$"+k] = cell{v, uv.Style{Fg: th.Overlay0}}
		}
		x0, w0 := 1, sw-2
		var lead func(i, n int) string
		if row.child { // herdr: a worktree child shows its branch, no git details, under ├─ / └─
			if s.Name == "" && branch != "" {
				vals["workspace"] = cell{strings.TrimPrefix(branch, "worktree/"), nst}
			}
			delete(vals, "branch")
			delete(vals, "git_status")
			x0, w0 = 0, sw-1
			lead = func(i, n int) string {
				switch {
				case i == 0 && row.last:
					return "   └─ "
				case i == 0:
					return "   ├─ "
				case row.last:
					return "        "
				}
				return "   │    "
			}
		}
		h := max(len(shownRows(spaceRowsCfg, vals)), 1)
		if y+h > bodyEnd {
			more = true
			break
		}
		drawnTo = i
		if active {
			fill(buf, uv.Rect(0, y, sw, h), rowBg)
		}
		lines := drawRows(buf, x0, y, w0, spaceRowsCfg, vals, rowBg, lead)
		if row.parent { // herdr's group marker at the row's right edge; folding is the menu's Collapse/Expand
			toggle := "▾"
			if m.view.Collapsed[s.ID] {
				toggle = "▸"
			}
			text(buf, sw-1, y, 1, toggle, uv.Style{Fg: th.Accent, Bg: rowBg})
		}
		for l := 0; l < lines; l++ {
			g.spaceRows = append(g.spaceRows, hit{0, sw, y + l, s.ID})
		}
		next := i + 1
		if next >= len(entries) || entries[next].kind != "space" || !entries[next].row.child { // herdr: no gap inside a worktree group
			y += m.cfg.UI.Sidebar.Spaces.RowGap
		}
		y += lines
	}
	m.spacesMore = more
	if reveal && activeAt > drawnTo && more { // herdr reveals the focused space when it changes
		m.spaceScroll++
		m.spacesMore = true
		fill(buf, uv.Rect(0, 2, fullW, bodyEnd-2), bg)
		m.drawSidebar(buf)
		return
	}
	m.spaceRevealed = m.view.Active
	if m.spaceScroll > 0 || more {
		below := len(entries) - 1 - drawnTo
		herdrScrollbar(buf, fullW-1, 2, bodyEnd-2, m.spaceScroll+below, below, "▕", "▕",
			uv.Style{Fg: th.SurfaceDim, Bg: bg}, uv.Style{Fg: th.Overlay0, Bg: bg})
	}
	sw = fullW
	// Footer of the spaces block.
	g.newSpace = hit{}
	if len(m.machines) == 0 { // with machines, "new" is per machine: each header's +
		text(buf, 0, split-1, 4, " new", muted)
		g.newSpace = hit{0, 5, split - 1, "new"}
	}
	textRight(buf, sw, split-1, 6, "menu", muted)
	if m.menuAttention() { // as herdr: something in the menu wants a look
		text(buf, sw-6, split-1, 2, "● ", uv.Style{Fg: th.Accent, Bg: bg, Attrs: uv.AttrBold})
	}
	g.menu = hit{sw - 6, sw, split - 1, "menu"}
	for x := 0; x < sw; x++ {
		buf.SetCell(x, split, &uv.Cell{Content: "─", Width: 1, Style: uv.Style{Fg: th.SurfaceDim, Bg: bg}})
	}
	// Agents.
	sortName := "grouped"
	if m.agentSort() == "priority" {
		sortName = "priority"
	}
	text(buf, 0, split+1, sw-10, " agents", head)
	textRight(buf, sw, split+1, 9, sortName, uv.Style{Fg: th.Overlay0, Bg: bg, Attrs: uv.AttrBold})
	g.sortToggle = hit{sw - 9, sw, split + 1, "sort"}
	y = split + 3
	lastSpace := ""
	agentEnd := m.height - 1
	g.agentsBody = doc.Rect{X: 0, Y: y, W: sw, H: agentEnd - y}
	agents := m.agentList()
	m.agentScroll = min(m.agentScroll, max(len(agents)-1, 0))
	aw := sw
	if m.agentScroll > 0 || m.agentsMore {
		sw--
	}
	amore, adrawn := false, -1
	for ai, a := range agents {
		if ai < m.agentScroll {
			continue
		}
		if y >= agentEnd {
			amore = true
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
		}
		ws, tab, pn := "", "", ""
		if sp != nil && tb != nil {
			ws = spaceName(sp)
			if len(sp.Tabs) > 1 || tb.Name != "" { // as herdr
				tab = tabLabel(sp, tb)
			}
		}
		if n != nil {
			pn = n.Title
		}
		name := uv.Style{Fg: th.Subtext0, Attrs: uv.AttrBold}
		if focused {
			name.Fg = th.Text
		}
		second := uv.Style{Fg: th.Overlay0}
		vals := map[string]cell{
			"state_icon":              {stateGlyph(st, m.cfg.UI.StatusIndicators), uv.Style{Fg: th.stateColor(st)}},
			"state_text":              {apiState(st), uv.Style{Fg: th.stateColor(st)}},
			"workspace":               {ws, name},
			"tab":                     {tab, second},
			"pane":                    {pn, second},
			"agent":                   {m.agentName(a), second},
			"terminal_title":          {a.Title, second},
			"terminal_title_stripped": {stripTitle(a.Title), second},
		}
		if sp != nil {
			if mach := m.machineOf(sp.ID); mach != "" {
				vals["machine"] = cell{mach, uv.Style{Fg: th.Accent}}
			}
		}
		for k, v := range m.meta[a.Address] {
			vals["$"+k] = cell{v, uv.Style{Fg: th.Overlay0}}
		}
		if y+max(len(shownRows(rows, vals)), 1) > agentEnd {
			amore = true
			break
		}
		adrawn = ai
		if focused {
			fill(buf, uv.Rect(0, y, sw, max(len(shownRows(rows, vals)), 1)), rowBg)
		}
		lines := drawRows(buf, 1, y, sw-2, rows, vals, rowBg, nil)
		for l := 0; l < lines; l++ {
			g.agentRows = append(g.agentRows, hit{0, sw, y + l, a.Address})
		}
		y += lines + m.cfg.UI.Sidebar.Agents.RowGap
		// Workers it started without a pane (desktop: sub-agents under their parent).
		for _, sub := range m.subAgents(a.Address) {
			if y >= m.height-1 {
				break
			}
			depth := 1
			for p := sub.Parent; p != nil && *p != a.Address; {
				depth++
				pt := m.terms[*p]
				if pt == nil || depth > 4 {
					break
				}
				p = pt.Parent
			}
			m.subAgentRow(buf, y, sw, sub, depth)
			g.subRows = append(g.subRows, hit{0, sw, y, sub.Address})
			y++
		}
	}
	m.agentsMore = amore
	if m.agentScroll > 0 || amore {
		below := len(agents) - 1 - adrawn
		herdrScrollbar(buf, aw-1, g.agentsBody.Y, g.agentsBody.H, m.agentScroll+below, below, "▕", "▕",
			uv.Style{Fg: th.SurfaceDim, Bg: bg}, uv.Style{Fg: th.Overlay0, Bg: bg})
	}
	sw = aw
	g.addMachine = hit{}
	if config.True(m.cfg.UI.Sidebar.AddMachine, true) && sw > 16 {
		text(buf, 0, m.height-1, sw-3, " + add machine", muted)
		g.addMachine = hit{0, 15, m.height - 1, "add_machine"}
	}
	text(buf, sw-1, m.height-1, 1, "«", muted)
	g.collapse = hit{sw - 2, sw, m.height - 1, "collapse"}
}

// drawRail is the collapsed sidebar: one state mark per space.
func (m *Model) drawRail(buf uv.Screen, sw int) {
	th := &m.theme
	g := &m.geo
	for i, s := range m.doc.Spaces {
		y := i
		if y >= m.height-2 {
			break
		}
		st := m.spaceState(s)
		bg := th.SidebarBg
		num := uv.Style{Fg: th.Overlay0, Bg: bg}
		if s.ID == m.view.Active {
			bg = th.ActiveRowBg
			fill(buf, uv.Rect(0, y, sw, 1), bg)
			num = uv.Style{Fg: th.Text, Bg: bg, Attrs: uv.AttrBold}
		}
		glyph := stateGlyph(st, m.cfg.UI.StatusIndicators)
		text(buf, 0, y, 1, fmt.Sprint((i+1)%10), num)
		text(buf, 2, y, 1, glyph, uv.Style{Fg: th.stateColor(st), Bg: bg})
		g.spaceRows = append(g.spaceRows, hit{0, sw, y, s.ID})
	}
	for x := 0; x < sw; x++ { // the spaces/agents rule runs through the rail, as in herdr
		buf.SetCell(x, m.height/2, &uv.Cell{Content: "─", Width: 1, Style: uv.Style{Fg: th.SurfaceDim, Bg: th.SidebarBg}})
	}
	rs := uv.Style{Fg: th.Overlay0, Bg: th.SidebarBg}
	if m.menuAttention() {
		rs = uv.Style{Fg: th.Accent, Bg: th.SidebarBg, Attrs: uv.AttrBold}
	}
	text(buf, 1, m.height-1, 1, "»", rs)
	g.collapse = hit{0, sw, m.height - 1, "collapse"}
}

func (m *Model) drawTabBar(buf uv.Screen) {
	th := &m.theme
	g := &m.geo
	y := g.tabBarY
	x0 := g.sidebarW
	fill(buf, uv.Rect(x0, y, m.width-x0, 1), th.PanelBg)
	s, cur := m.space(), m.tab()
	x := x0
	if g.mobile && s != nil {
		x += text(buf, x+1, y, 16, spaceName(s), uv.Style{Fg: th.Accent, Bg: th.PanelBg, Attrs: uv.AttrBold}) + 2
	}
	// As herdr: each tab is max(label+4, 8) cells with the label centred,
	// one cell apart, then " + ".
	if s != nil {
		for i, t := range s.Tabs {
			if m.settledHidden(t) { // desktop: settled tabs leave the bar until shown or needed
				continue
			}
			label := t.Name
			if label == "" {
				label = fmt.Sprint(i + 1)
			}
			if m.view.Zoom[t.ID] {
				label += " Z"
			}
			lw := ansi.StringWidth(label)
			w := max(lw+4, 8)
			style := uv.Style{Fg: th.Overlay0, Bg: th.Surface0}
			if t.Name != "" {
				style.Fg = th.Overlay1
			}
			if cur != nil && t.ID == cur.ID {
				style = uv.Style{Fg: th.AccentForeground(), Bg: th.Accent}
				if t.Name != "" {
					style.Attrs = uv.AttrBold
				}
			}
			if x+w > m.width-4 {
				break
			}
			left := (w - lw) / 2
			text(buf, x, y, w, strings.Repeat(" ", left)+label+strings.Repeat(" ", w-lw-left), style)
			g.tabHits = append(g.tabHits, hit{x, x + w, y, t.ID})
			x += w + 1
		}
	}
	text(buf, x, y, 3, " + ", uv.Style{Fg: th.Overlay1, Bg: th.PanelBg})
	x++
	g.plusTab = hit{x - 1, x + 2, y, "+"}
	// Right side: mode, then status entries.
	right := m.width - 1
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
		textRight(buf, right, y, right-x-3, strings.Join(parts, sep), uv.Style{Fg: th.Overlay0, Bg: th.PanelBg})
	}
}

// drawPanes draws every visible pane; returns the focused pane's cursor.
func (m *Model) drawPanes(buf uv.Screen) *tea.Cursor {
	th := &m.theme
	g := &m.geo
	t := m.tab()
	if t == nil {
		r := g.paneArea
		text(buf, r.X+2, r.Y+1, r.W-4, "No tabs. Press "+m.keys.describe("new_tab")+" for a new tab, "+m.keys.describe("new_workspace")+" for a space.", uv.Style{Fg: th.Overlay0, Bg: th.PanelBg})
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
			bc := th.Overlay0 // herdr: overlay0 frames, accent when focused
			if isFocus {
				bc = th.Accent
			}
			if term != nil {
				if st := m.stateOf(term); st == "blocked" {
					bc = th.Red
				}
			}
			box(buf, r, uv.Style{Fg: bc})
			title := n.Title
			if title == "" && m.cfg.UI.ShowAgentLabelsOnPaneBorders && term != nil && isAgent(term) {
				title = m.agentName(term)
			}
			if title != "" {
				ts := uv.Style{Fg: th.Overlay0, Bg: th.PanelBg}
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
			text(buf, inner.X+1, inner.Y, inner.W-1, msg, uv.Style{Fg: th.Overlay0, Bg: th.PanelBg})
			continue
		}
		cx, cy, ok := p.Draw(buf, uv.Rect(inner.X, inner.Y, inner.W, inner.H))
		if g.gutters[id] {
			// herdr: the focused pane's thumb is ▐ in overlay1; others ▕ on a dimmer track.
			track, thumb, glyph := uv.Style{Fg: th.Overlay0}, uv.Style{Fg: th.Overlay1}, "▐"
			if !isFocus {
				track, thumb, glyph = uv.Style{Fg: th.SurfaceDim}, uv.Style{Fg: th.Overlay0}, "▕"
			}
			if h := p.ScrollbackLen(); h > 0 && inner.H > 0 {
				herdrScrollbar(buf, inner.X+inner.W, inner.Y, inner.H, h, p.ScrollOffset(), "▕", glyph, track, thumb)
			}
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

// herdrScrollbar is herdr's scrollbar_thumb + track: maxOffset rows of
// history beyond a viewport of h rows, offset rows up from the bottom.
func herdrScrollbar(buf uv.Screen, x, y, h, maxOffset, offset int, track, thumb string, trackSt, thumbSt uv.Style) {
	if maxOffset <= 0 || h <= 0 {
		return
	}
	total := maxOffset + h
	length := min(max(int(float64(h*h)/float64(total)+0.5), 1), h)
	maxTop := h - length
	top := 0
	if maxTop > 0 {
		top = min(max(int(float64((maxOffset-offset)*maxTop)/float64(maxOffset)+0.5), 0), maxTop)
	}
	for i := 0; i < h; i++ {
		buf.SetCell(x, y+i, &uv.Cell{Content: track, Width: 1, Style: trackSt})
	}
	for i := top; i < top+length; i++ {
		buf.SetCell(x, y+i, &uv.Cell{Content: thumb, Width: 1, Style: thumbSt})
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
		text(buf, x+2, y+2, w-4, t.body, uv.Style{Fg: th.Overlay0, Bg: th.SidebarBg})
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

// drawModeBar is herdr's hint line over the last row of the pane area
// while a mode is on.
func (m *Model) drawModeBar(buf uv.Screen) {
	if m.mode == modeTerminal {
		return
	}
	th := &m.theme
	a := m.geo.paneArea
	y := a.Y + a.H - 1
	base := uv.Style{Fg: th.Overlay0, Bg: th.PanelBg}
	key := uv.Style{Fg: th.Accent, Bg: th.PanelBg, Attrs: uv.AttrBold}
	modeBg := th.Accent
	if m.mode == modeResize {
		modeBg = th.Mauve
	}
	ms := uv.Style{Fg: th.AccentForeground(), Bg: modeBg, Attrs: uv.AttrBold}
	rhs := func(action string) string {
		for _, b := range m.keys.bindings {
			if b.action == action && b.prefix && len(b.keys) > 0 {
				return b.keys[0]
			}
		}
		return "unset"
	}
	type seg struct {
		t  string
		st uv.Style
	}
	var segs []seg
	switch m.mode {
	case modePrefix:
		segs = []seg{{" PREFIX ", ms}, {" ", base}, {"esc", key}, {" cancel  ", base}, {m.keys.prefixKeys[0], key}, {" send prefix  ", base},
			{rhs("workspace_picker"), key}, {" workspace nav  ", base}, {rhs("help"), key}, {" keybinds", base}}
	case modeNavigate:
		segs = []seg{{" NAVIGATE ", ms}, {" esc back  ", base}, {"↑/↓", key}, {" workspace  ", base}, {"tab", key}, {" pane  ", base},
			{rhs("help"), key}, {" keybinds", base}}
	case modeResize:
		segs = []seg{{" RESIZE ", ms}, {"  ", base}, {"h/l", key}, {" width  ", base}, {"j/k", key}, {" height  ", base}, {"esc", key}, {" done", base}}
	case modeCopy:
		c := m.copy
		if c != nil && c.searching { // herdr: the search prompt takes the bar
			fill(buf, uv.Rect(a.X, y, a.W, 1), th.PanelBg)
			text(buf, a.X, y, a.W, " COPY ", ms)
			marker := "/"
			if c.backward {
				marker = "?"
			}
			if a.W >= 8 {
				text(buf, a.X+7, y, 1, marker, key)
			}
			footer := "  enter search  esc cancel"
			fw := 0
			if a.W >= 50 {
				fw = len(footer)
			}
			fx, fwid := a.X+8, a.W-8-fw
			text(buf, fx, y, fwid, c.query.String(), uv.Style{Fg: th.Text, Bg: th.PanelBg})
			if cx := fx + ansi.StringWidth(string(c.query.r[:c.query.pos])); cx < fx+fwid {
				cell := " "
				if c.query.pos < len(c.query.r) {
					cell = string(c.query.r[c.query.pos])
				}
				text(buf, cx, y, 1, cell, uv.Style{Fg: th.PanelBg, Bg: th.Text})
			}
			if fw > 0 {
				text(buf, a.X+a.W-fw, y, fw, footer, base)
			}
			return
		}
		sel, exitK, exitL, status := "select", "q/esc", " exit", ""
		if c != nil {
			status = c.matchStatus()
			if c.anchor != nil || c.lastQuery != "" {
				exitK, exitL = "esc", " clear  q exit"
			}
			if c.anchor != nil {
				sel = "selecting"
			}
		}
		segs = []seg{{" COPY ", ms}, {" ", base}, {"h/j/k/l w/b/e { }", key}, {" move  ", base}, {"/ ?", key}, {" search  ", base},
			{"n/N", key}, {" repeat" + status + "  ", base}, {"v/space", key}, {" " + sel + "  ", base}, {"y/enter", key}, {" copy  ", base},
			{exitK, key}, {exitL, base}}
	}
	fill(buf, uv.Rect(a.X, y, a.W, 1), th.PanelBg)
	x := a.X
	for _, s := range segs {
		if x >= a.X+a.W {
			break
		}
		x += text(buf, x, y, a.X+a.W-x, s.t, s.st)
	}
}

// menuAttention is herdr's global_menu_attention: an integration (or this
// app) has an update. The answer is cached; integrations change rarely.
func (m *Model) menuAttention() bool {
	if m.attnChecked.IsZero() || time.Since(m.attnChecked) > 10*time.Minute {
		m.attnChecked = time.Now()
		go func() {
			out := false
			for _, st := range integrationStates() {
				out = out || st == "outdated"
			}
			m.post(attentionMsg(out))
		}()
	}
	return m.attention
}

type attentionMsg bool
