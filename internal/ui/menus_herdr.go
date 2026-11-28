package ui

// Context menus and the global menu as herdr 0.9.5 draws them
// (client/shell/context_menu.rs, global_menu.rs, overlays.rs).

import (
	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/MichaelCereda/herdr-tuios/internal/doc"
)

type menuItem struct {
	label string
	badge bool // global menu: "●" before it
	run   func() tea.Cmd
}

type menuOverlay struct {
	items  []menuItem
	x, y   int  // context menus: where it opens; global: the launcher's right edge and row
	global bool // opens above its launcher, labels indented one cell
	hi     int
	rect   doc.Rect
}

func (o *menuOverlay) key(m *Model, msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "q", "ctrl+c":
		m.overlay = nil
	case "down", "j", "tab":
		o.hi = (o.hi + 1) % len(o.items)
	case "up", "k", "shift+tab":
		o.hi = (o.hi + len(o.items) - 1) % len(o.items)
	case "enter", " ":
		m.overlay = nil
		if it := o.items[o.hi]; it.run != nil {
			return it.run()
		}
	}
	return nil
}

func (o *menuOverlay) paste(*Model, string) {}

func (o *menuOverlay) click(m *Model, x, y int) tea.Cmd {
	if !inRect(o.rect, x, y) {
		m.overlay = nil
		return nil
	}
	i := y - o.rect.Y - 1
	if i >= 0 && i < len(o.items) {
		o.hi = i
		return o.key(m, tea.KeyPressMsg{Code: tea.KeyEnter})
	}
	return nil
}

func (o *menuOverlay) draw(m *Model, buf uv.Screen) {
	th := &m.theme
	w := 0
	for _, it := range o.items {
		lw := ansi.StringWidth(it.label)
		if it.badge {
			lw += 2
		}
		w = max(w, lw)
	}
	var r doc.Rect
	if o.global {
		w = min(w+4, m.width)
		h := min(len(o.items)+2, m.height)
		r = doc.Rect{X: min(max(o.x-w, 0), m.width-w), Y: max(o.y-h, 0), W: w, H: h}
	} else {
		w = min(max(w+4, 14), m.width)
		h := min(len(o.items)+2, m.height)
		r = doc.Rect{X: min(o.x, m.width-w), Y: min(o.y, m.height-h), W: w, H: h}
	}
	o.rect = r
	i := m.panel(buf, r)
	for n, it := range o.items {
		y := i.Y + n
		if y >= i.Y+i.H {
			break
		}
		st := uv.Style{Fg: th.Text, Bg: th.PanelBg}
		if n == o.hi {
			st = uv.Style{Fg: th.AccentForeground(), Bg: th.Accent, Attrs: uv.AttrBold}
		}
		for k := 0; k < i.W; k++ {
			buf.SetCell(i.X+k, y, &uv.Cell{Content: " ", Width: 1, Style: st})
		}
		label := it.label
		if o.global {
			label = " " + label
		}
		x := i.X
		if it.badge {
			bs := uv.Style{Fg: th.Accent, Bg: th.PanelBg, Attrs: uv.AttrBold}
			if n == o.hi {
				bs = st
			}
			x += text(buf, x, y, 2, " ●", bs)
		}
		text(buf, x, y, i.X+i.W-x, label, st)
	}
}

func (m *Model) openMenu(x, y int, items []menuItem) {
	m.overlay = &menuOverlay{items: items, x: x, y: y}
}

func (m *Model) globalMenu(x, y int) {
	g := &m.geo
	items := []menuItem{
		{label: "settings", badge: m.menuAttention(), run: func() tea.Cmd { return m.action("settings", 0) }},
		{label: "keybinds", run: func() tea.Cmd { return m.action("help", 0) }},
		{label: "reload config", run: func() tea.Cmd { return m.action("reload_config", 0) }},
	}
	if m.updateReady { // herdr's "update ready" item
		items = append(items, menuItem{label: "update ready", run: func() tea.Cmd { return m.action("update", 0) }})
	}
	items = append(items, []menuItem{
		{label: "detach", run: func() tea.Cmd { return m.action("detach", 0) }},
	}...)
	// Anchored on herdr's launcher: the footer's right edge, opening upwards.
	m.overlay = &menuOverlay{items: items, x: g.sidebarW - 1, y: g.menu.y, global: true}
}

// spaceMenu is herdr's workspace menu: what it offers depends on git.
func (m *Model) spaceMenu(x, y int, id string) {
	s := m.doc.Space(id)
	if s == nil {
		return
	}
	c := m.checkoutOf(s.Folder)
	hasKids := false
	for _, o := range m.doc.Spaces { // folded children count too
		if o.ID != s.ID && o.Folder != s.Folder && m.worktreeMain(o.Folder) == s.Folder {
			hasKids = true
		}
	}
	act := func(a string) func() tea.Cmd { return func() tea.Cmd { m.switchSpace(id); return m.action(a, 0) } }
	set := func(o overlay) func() tea.Cmd { return func() tea.Cmd { m.overlay = o; return nil } }
	wt := func(f func(*Model, string) overlay) func() tea.Cmd {
		return func() tea.Cmd { return set(f(m, id))() }
	}
	rename := menuItem{label: "Rename", run: act("rename_workspace")}
	closeIt := menuItem{label: "Close", run: act("close_workspace")}
	var items []menuItem
	switch {
	case c.main == "":
		items = []menuItem{rename, closeIt}
	case c.main != c.top:
		items = []menuItem{rename, closeIt, {label: "Delete worktree checkout...", run: wt(newWorktreeRemove)}}
	case hasKids:
		toggle := "Collapse"
		if m.view.Collapsed[id] {
			toggle = "Expand"
		}
		items = []menuItem{rename, {label: "Close group", run: act("close_workspace")}, {label: "New worktree", run: wt(newWorktreeCreate)},
			{label: "Open worktree...", run: wt(newWorktreeOpen)},
			{label: toggle, run: func() tea.Cmd { m.view.Collapsed[id] = !m.view.Collapsed[id]; m.view.save(); return nil }}}
	default:
		items = []menuItem{rename, closeIt, {label: "New worktree", run: wt(newWorktreeCreate)}, {label: "Open worktree...", run: wt(newWorktreeOpen)}}
	}
	m.openMenu(x, y, append(items, m.pluginMenu("workspace")...))
}

func (m *Model) tabMenu(x, y int, id string) {
	act := func(a string) func() tea.Cmd { return func() tea.Cmd { m.switchTab(id); return m.action(a, 0) } }
	m.openMenu(x, y, append([]menuItem{{label: "New tab", run: act("new_tab")}, {label: "Rename", run: act("rename_tab")},
		{label: "Close", run: act("close_tab")}}, m.pluginMenu("tab")...))
}

func (m *Model) paneMenu(x, y int, id string) {
	t := m.tab()
	if t == nil {
		return
	}
	n := t.Root.Find(id)
	if n == nil {
		return
	}
	tid := t.ID
	focus := func(f func() tea.Cmd) func() tea.Cmd {
		return func() tea.Cmd { m.setFocus(tid, id); return f() }
	}
	items := []menuItem{{label: "Rename pane", run: focus(func() tea.Cmd { return m.action("rename_pane", 0) })}}
	if n.Title != "" {
		items = append(items, menuItem{label: "Clear pane name", run: func() tea.Cmd { m.renamePane(tid, id, ""); return nil }})
	}
	if fn := m.focusedNode(); fn != nil && fn.ID != id {
		fid := fn.ID
		items = append(items, menuItem{label: "Swap with focused pane", run: func() tea.Cmd { m.swapNodes(tid, fid, id); return nil }})
	}
	passthrough := false
	if term := m.terms[n.Terminal]; term != nil {
		passthrough = term.Label("herdr.right-click") == "program"
	}
	rc := "Send right-clicks to pane"
	if passthrough {
		rc = "Use Herdr right-click menu"
	}
	addr := n.Terminal
	items = append(items,
		menuItem{label: "Split right", run: focus(func() tea.Cmd { m.split(doc.Row); return nil })},
		menuItem{label: "Split down", run: focus(func() tea.Cmd { m.split(doc.Column); return nil })},
		menuItem{label: "Zoom", run: focus(func() tea.Cmd { m.toggleZoom(); return nil })},
		menuItem{label: rc, run: func() tea.Cmd {
			v := "program"
			if passthrough {
				v = ""
			}
			m.labelAsync(addr, map[string]string{"herdr.right-click": v})
			if t := m.terms[addr]; t != nil && t.Labels != nil {
				t.Labels["herdr.right-click"] = v
			}
			return nil
		}},
		menuItem{label: "Close pane", run: func() tea.Cmd { m.closeNode(tid, id); return nil }},
	)
	m.openMenu(x, y, append(items, m.pluginMenu("pane")...))
}

// pluginMenu adds plugin actions for a context (none without plugins, so
// the menus are herdr's).
func (m *Model) pluginMenu(context string) []menuItem {
	var out []menuItem
	for _, it := range m.pluginMenuItems(context) {
		it := it
		out = append(out, menuItem{label: it.label, run: it.run})
	}
	return out
}
