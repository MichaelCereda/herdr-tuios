package ui

import (
	"fmt"
	"image/color"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"herdr-tuios/internal/doc"
)

// overlay is a modal surface on top of the panes.
type overlay interface {
	key(m *Model, msg tea.KeyPressMsg) tea.Cmd
	paste(m *Model, s string)
	draw(m *Model, buf uv.Screen)
}

// modal draws a centered (or anchored) box and returns its inner rect.
func (m *Model) modal(buf uv.Screen, w, h int, title string, at *[2]int) doc.Rect {
	th := &m.theme
	w, h = min(w, m.width-2), min(h, m.height-2)
	x, y := (m.width-w)/2, (m.height-h)/2
	if at != nil {
		x, y = min(at[0], m.width-w-1), min(at[1], m.height-h-1)
		x, y = max(x, 0), max(y, 0)
	}
	fill(buf, uv.Rect(x, y, w, h), th.SidebarBg)
	box(buf, doc.Rect{X: x, Y: y, W: w, H: h}, uv.Style{Fg: th.Accent, Bg: th.SidebarBg})
	if title != "" {
		text(buf, x+2, y, w-4, " "+title+" ", uv.Style{Fg: th.Text, Bg: th.SidebarBg, Attrs: uv.AttrBold})
	}
	return doc.Rect{X: x + 2, Y: y + 1, W: w - 4, H: h - 2}
}

// --- text field ---

type field struct {
	r   []rune
	pos int
}

func (f *field) set(s string)   { f.r, f.pos = []rune(s), len([]rune(s)) }
func (f *field) String() string { return string(f.r) }

// key edits readline-style; false when the key isn't an edit.
func (f *field) key(msg tea.KeyPressMsg) bool {
	switch msg.String() {
	case "left", "ctrl+b":
		f.pos = max(f.pos-1, 0)
	case "right", "ctrl+f":
		f.pos = min(f.pos+1, len(f.r))
	case "home", "ctrl+a":
		f.pos = 0
	case "end", "ctrl+e":
		f.pos = len(f.r)
	case "backspace", "ctrl+h":
		if f.pos > 0 {
			f.r = append(f.r[:f.pos-1], f.r[f.pos:]...)
			f.pos--
		}
	case "delete", "ctrl+d":
		if f.pos < len(f.r) {
			f.r = append(f.r[:f.pos], f.r[f.pos+1:]...)
		}
	case "ctrl+u":
		f.r, f.pos = f.r[f.pos:], 0
	case "ctrl+k":
		f.r = f.r[:f.pos]
	case "ctrl+w", "alt+backspace":
		i := f.pos
		for i > 0 && f.r[i-1] == ' ' {
			i--
		}
		for i > 0 && f.r[i-1] != ' ' {
			i--
		}
		f.r, f.pos = append(f.r[:i], f.r[f.pos:]...), i
	case "alt+b", "ctrl+left":
		for f.pos > 0 && f.r[f.pos-1] == ' ' {
			f.pos--
		}
		for f.pos > 0 && f.r[f.pos-1] != ' ' {
			f.pos--
		}
	case "alt+f", "ctrl+right":
		for f.pos < len(f.r) && f.r[f.pos] == ' ' {
			f.pos++
		}
		for f.pos < len(f.r) && f.r[f.pos] != ' ' {
			f.pos++
		}
	default:
		t := msg.Text
		if t == "" || msg.Mod&(tea.ModCtrl|tea.ModAlt) != 0 {
			return false
		}
		f.insert(t)
	}
	return true
}

func (f *field) insert(s string) {
	in := []rune(strings.ReplaceAll(s, "\n", " "))
	f.r = append(f.r[:f.pos], append(in, f.r[f.pos:]...)...)
	f.pos += len(in)
}

func (f *field) draw(buf uv.Screen, x, y, w int, st uv.Style, cur color.Color) {
	s := string(f.r)
	text(buf, x, y, w, s, st)
	cx := x + ansi.StringWidth(string(f.r[:f.pos]))
	if cx < x+w {
		c := " "
		if f.pos < len(f.r) {
			c = string(f.r[f.pos])
		}
		buf.SetCell(cx, y, &uv.Cell{Content: c, Width: 1, Style: uv.Style{Fg: st.Bg, Bg: cur}})
	}
}

// --- prompt ---

type prompt struct {
	title  string
	f      field
	ok     func(string)
	cancel func()
}

func newPrompt(title, value string, ok func(string)) *prompt {
	p := &prompt{title: title, ok: ok}
	p.f.set(value)
	return p
}

func (p *prompt) key(m *Model, msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "ctrl+c":
		m.overlay = nil
		if p.cancel != nil {
			p.cancel()
		}
	case "enter":
		m.overlay = nil
		p.ok(strings.TrimSpace(p.f.String()))
	default:
		p.f.key(msg)
	}
	return nil
}

func (p *prompt) paste(_ *Model, s string) { p.f.insert(s) }

func (p *prompt) draw(m *Model, buf uv.Screen) {
	th := &m.theme
	r := m.modal(buf, 54, 5, p.title, nil)
	p.f.draw(buf, r.X, r.Y+1, r.W, uv.Style{Fg: th.Text, Bg: th.SidebarBg}, th.Accent)
	textRight(buf, r.X+r.W, r.Y+r.H, r.W, " enter ok · esc cancel ", uv.Style{Fg: th.Muted, Bg: th.SidebarBg})
}

// --- confirm ---

type confirm struct {
	title, detail string
	yes           func()
	no            func()
}

func newConfirm(title, detail string, yes func()) *confirm {
	return &confirm{title: title, detail: detail, yes: yes}
}

func (c *confirm) key(m *Model, msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "y", "Y", "enter":
		m.overlay = nil
		c.yes()
	case "n", "N", "esc", "q", "ctrl+c":
		m.overlay = nil
		if c.no != nil {
			c.no()
		}
	}
	return nil
}

func (c *confirm) paste(*Model, string) {}

func (c *confirm) draw(m *Model, buf uv.Screen) {
	th := &m.theme
	w := max(ansi.StringWidth(c.title), ansi.StringWidth(c.detail)) + 8
	r := m.modal(buf, max(w, 36), 6, "Confirm", nil)
	text(buf, r.X, r.Y+1, r.W, c.title, uv.Style{Fg: th.Text, Bg: th.SidebarBg, Attrs: uv.AttrBold})
	text(buf, r.X, r.Y+2, r.W, c.detail, uv.Style{Fg: th.Muted, Bg: th.SidebarBg})
	textRight(buf, r.X+r.W, r.Y+r.H, r.W, " y/enter yes · n/esc no ", uv.Style{Fg: th.Muted, Bg: th.SidebarBg})
}

// --- lists: help, goto, palette, menus, pickers ---

type item struct {
	label, detail, right, group string
	state                       string // agent state for colour
	run                         func() tea.Cmd
	words                       string
}

type list struct {
	title     string
	items     []item
	shown     []int
	sel, top  int
	search    field
	searching bool
	slash     bool // '/' starts search (otherwise typing searches)
	filters   map[string]string
	filter    string
	at        *[2]int
	width     int
	hint      string
	rowY      map[int]int // shown index → screen row, from the last draw
	box       doc.Rect
	cancel    func()
}

func (l *list) refilter() {
	q := strings.ToLower(l.search.String())
	l.shown = l.shown[:0]
	for i, it := range l.items {
		if l.filter != "" && it.state != l.filter {
			continue
		}
		hay := strings.ToLower(it.label + " " + it.detail + " " + it.right + " " + it.group + " " + it.words)
		ok := true
		for _, w := range strings.Fields(q) {
			if !strings.Contains(hay, w) {
				ok = false
				break
			}
		}
		if ok {
			l.shown = append(l.shown, i)
		}
	}
	l.sel = max(min(l.sel, len(l.shown)-1), 0)
}

func newList(title string, items []item) *list {
	l := &list{title: title, items: items, width: 64}
	l.refilter()
	return l
}

func (l *list) key(m *Model, msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	switch k {
	case "esc", "ctrl+c":
		if l.searching && l.slash {
			l.searching = false
			l.search.set("")
			l.refilter()
			return nil
		}
		m.overlay = nil
		if l.cancel != nil {
			l.cancel()
		}
		return nil
	case "up", "ctrl+p", "shift+tab":
		l.sel = max(l.sel-1, 0)
		return nil
	case "down", "ctrl+n", "tab":
		l.sel = max(min(l.sel+1, len(l.shown)-1), 0)
		return nil
	case "pgup":
		l.sel = max(l.sel-10, 0)
		return nil
	case "pgdown":
		l.sel = max(min(l.sel+10, len(l.shown)-1), 0)
		return nil
	case "enter":
		if l.sel >= 0 && l.sel < len(l.shown) {
			it := l.items[l.shown[l.sel]]
			m.overlay = nil
			if it.run != nil {
				return it.run()
			}
		}
		return nil
	}
	if l.slash && !l.searching {
		switch {
		case k == "/":
			l.searching = true
		case k == "j":
			l.sel = max(min(l.sel+1, len(l.shown)-1), 0)
		case k == "k":
			l.sel = max(l.sel-1, 0)
		case k == "q":
			m.overlay = nil
		case l.filters[k] != "" || (k == "a" && l.filters != nil):
			l.filter = l.filters[k]
			l.refilter()
		}
		return nil
	}
	if l.search.key(msg) {
		l.refilter()
	}
	return nil
}

func (l *list) paste(_ *Model, s string) {
	l.search.insert(s)
	l.searching = true
	l.refilter()
}

func (l *list) draw(m *Model, buf uv.Screen) {
	th := &m.theme
	h := min(len(l.items)+5, m.height-4)
	if l.at != nil {
		h = min(len(l.items)+2, m.height-2)
	}
	r := m.modal(buf, l.width, max(h, 6), l.title, l.at)
	l.box = doc.Rect{X: r.X - 2, Y: r.Y - 1, W: r.W + 4, H: r.H + 2}
	l.rowY = map[int]int{}
	bg := th.SidebarBg
	rows := r.H
	y0 := r.Y
	if l.at == nil {
		// search line
		label := "› "
		st := uv.Style{Fg: th.Muted, Bg: bg}
		text(buf, r.X, r.Y, 2, label, st)
		if l.searching || !l.slash {
			l.search.draw(buf, r.X+2, r.Y, r.W-2, uv.Style{Fg: th.Text, Bg: bg}, th.Accent)
		} else {
			hint := "/ search"
			if l.hint != "" {
				hint = l.hint
			}
			text(buf, r.X+2, r.Y, r.W-2, hint, st)
		}
		y0 += 2
		rows -= 3
	}
	if l.sel < l.top {
		l.top = l.sel
	}
	if l.sel >= l.top+rows {
		l.top = l.sel - rows + 1
	}
	lastGroup := ""
	y := y0
	for i := l.top; i < len(l.shown) && y < y0+rows; i++ {
		it := l.items[l.shown[i]]
		if it.group != "" && it.group != lastGroup && l.at == nil {
			text(buf, r.X, y, r.W, it.group, uv.Style{Fg: th.Muted, Bg: bg, Attrs: uv.AttrBold})
			lastGroup = it.group
			y++
			if y >= y0+rows {
				break
			}
		}
		rowBg := bg
		l.rowY[i] = y
		if i == l.sel {
			rowBg = th.ActiveRowBg
			fill(buf, uv.Rect(r.X-1, y, r.W+2, 1), rowBg)
		}
		x := r.X
		if it.state != "" {
			text(buf, x, y, 1, stateGlyph(it.state, m.cfg.UI.StatusIndicators), uv.Style{Fg: th.stateColor(it.state), Bg: rowBg})
			x += 2
		}
		rw := 0
		if it.right != "" {
			rw = textRight(buf, r.X+r.W, y, r.W/2, it.right, uv.Style{Fg: th.Muted, Bg: rowBg}) + 1
		}
		used := text(buf, x, y, r.X+r.W-x-rw, it.label, uv.Style{Fg: th.Text, Bg: rowBg})
		if it.detail != "" {
			text(buf, x+used+2, y, r.X+r.W-x-used-2-rw, it.detail, uv.Style{Fg: th.Muted, Bg: rowBg})
		}
		y++
	}
	if len(l.shown) == 0 {
		text(buf, r.X, y0, r.W, "nothing matches", uv.Style{Fg: th.Muted, Bg: bg})
	}
}

// --- concrete lists ---

func allActions() []string {
	var out []string
	for a := range actionTitles {
		out = append(out, a)
	}
	sort.Strings(out)
	return out
}

func newHelp(m *Model) overlay {
	groups := []struct {
		name    string
		actions []string
	}{
		{"Spaces", []string{"new_workspace", "rename_workspace", "close_workspace", "workspace_picker", "previous_workspace", "next_workspace", "switch_workspace", "new_worktree", "open_worktree", "remove_worktree"}},
		{"Tabs", []string{"new_tab", "rename_tab", "close_tab", "previous_tab", "next_tab", "switch_tab", "move_tab_previous", "move_tab_next"}},
		{"Panes", []string{"split_vertical", "split_horizontal", "close_pane", "zoom", "focus_pane_left", "focus_pane_down", "focus_pane_up", "focus_pane_right", "swap_pane_left", "swap_pane_down", "swap_pane_up", "swap_pane_right", "cycle_pane_next", "cycle_pane_previous", "last_pane", "resize_mode", "rename_pane", "copy_mode", "edit_scrollback", "clear_pane"}},
		{"Agents", []string{"goto", "open_notification_target", "previous_agent", "next_agent", "focus_agent"}},
		{"App", []string{"help", "command_palette", "settings", "toggle_sidebar", "reload_config", "detach"}},
	}
	var items []item
	for _, g := range groups {
		for _, a := range g.actions {
			a := a
			keys := m.keys.describe(a)
			if keys == "" {
				keys = "unbound"
			}
			items = append(items, item{label: actionTitles[a], right: keys, group: g.name, words: a,
				run: func() tea.Cmd { return m.action(a, 1) }})
		}
	}
	for _, c := range m.cfg.Commands() {
		c := c
		label := c.Description
		if label == "" {
			label = c.Command + c.Action
		}
		items = append(items, item{label: label, right: c.Key, group: "Commands", run: func() tea.Cmd { return m.runCommand(&c) }})
	}
	l := newList("Keys", items)
	l.slash = true
	l.width = 72
	l.hint = "/ search · enter run · esc close"
	return l
}

func newGoto(m *Model) overlay {
	var items []item
	cur := 0
	fn := m.focusedNode()
	for _, s := range m.doc.Spaces {
		for _, t := range s.Tabs {
			for _, p := range t.Root.Panes() {
				term := m.terms[p.Terminal]
				if term == nil {
					continue
				}
				addr := p.Terminal
				name := m.paneTitle(p, term)
				st := term.AgentState()
				if fn != nil && fn.ID == p.ID {
					cur = len(items)
				}
				items = append(items, item{label: name, detail: where(s, t), right: addr, group: spaceName(s), state: st,
					run: func() tea.Cmd { m.focusTerminal(addr); return nil }})
			}
		}
	}
	l := newList("Go to", items)
	l.slash = true
	l.sel = cur
	l.hint = "/ search · b blocked · w working · i idle · d done · a all"
	l.filters = map[string]string{"b": "blocked", "w": "working", "i": "idle", "d": "done", "a": ""}
	return l
}

func newPalette(m *Model) overlay {
	var items []item
	for _, a := range allActions() {
		a := a
		if a == "switch_tab" || a == "switch_workspace" || a == "focus_agent" || a == "command_palette" {
			continue
		}
		items = append(items, item{label: actionTitles[a], right: m.keys.describe(a), words: a, run: func() tea.Cmd { return m.action(a, 1) }})
	}
	for _, s := range m.doc.Spaces {
		id := s.ID
		items = append(items, item{label: "Space: " + spaceName(s), detail: s.Folder, state: m.spaceState(s), run: func() tea.Cmd { m.switchSpace(id); return nil }})
	}
	for _, t := range ThemeNames() {
		t := t
		items = append(items, item{label: "Theme: " + t, words: "color colour", run: func() tea.Cmd { m.setTheme(t); return nil }})
	}
	for _, pa := range m.plugins.Actions() {
		pa := pa
		items = append(items, item{label: pa.Title, detail: pa.Plugin, words: pa.Qualified, run: func() tea.Cmd { m.invokePluginAction(pa.Qualified, "palette"); return nil }})
	}
	for _, pl := range m.plugins.Panels() {
		pl := pl
		items = append(items, item{label: "Toggle panel: " + pl.Title, detail: pl.Place, right: pl.Key, run: func() tea.Cmd { m.togglePanel(pl.Qualified); return nil }})
	}
	for _, pp := range m.plugins.Panes() {
		pp := pp
		items = append(items, item{label: "Open " + pp.Title, detail: pp.Plugin, run: func() tea.Cmd { m.openPluginPane(pp.Qualified); return nil }})
	}
	l := newList("Commands", items)
	l.width = 70
	return l
}

func (m *Model) setTheme(name string) {
	m.cfg.Theme.Name = name
	m.theme = themeFrom(m.cfg, m.dark)
	m.view.Theme = name
	m.view.save()
}

func newSettings(m *Model) overlay {
	var items []item
	items = append(items, item{label: "Theme", right: m.theme.Name, group: "Look", run: func() tea.Cmd {
		var th []item
		for _, t := range ThemeNames() {
			t := t
			th = append(th, item{label: t, run: func() tea.Cmd { m.setTheme(t); m.overlay = newSettings(m); return nil }})
		}
		m.overlay = newList("Theme", th)
		return nil
	}})
	items = append(items, item{label: "Status indicators", right: m.cfg.UI.StatusIndicators, group: "Look", run: func() tea.Cmd {
		if m.cfg.UI.StatusIndicators == "symbols" {
			m.cfg.UI.StatusIndicators = "dots"
		} else {
			m.cfg.UI.StatusIndicators = "symbols"
		}
		m.view.Indicators = m.cfg.UI.StatusIndicators
		m.view.save()
		m.overlay = newSettings(m)
		return nil
	}})
	items = append(items, item{label: "Agent panel order", right: m.agentSort(), group: "Look", run: func() tea.Cmd {
		m.toggleAgentSort()
		m.overlay = newSettings(m)
		return nil
	}})
	sound := "on"
	if !m.soundOn() {
		sound = "off"
	}
	items = append(items, item{label: "Sounds", right: sound, group: "Notifications", run: func() tea.Cmd {
		on := !m.soundOn()
		m.view.Sound = &on
		m.view.save()
		m.overlay = newSettings(m)
		return nil
	}})
	items = append(items, item{label: "Pop-up notifications", right: m.cfg.UI.Toast.Delivery, group: "Notifications", run: func() tea.Cmd {
		order := []string{"off", "herdr", "terminal", "system"}
		cur := 0
		for i, o := range order {
			if o == m.cfg.UI.Toast.Delivery {
				cur = i
			}
		}
		m.cfg.UI.Toast.Delivery = order[(cur+1)%len(order)]
		m.view.Toast = m.cfg.UI.Toast.Delivery
		m.view.save()
		m.overlay = newSettings(m)
		return nil
	}})
	path := m.cfg.Path
	if path == "" {
		path = "(defaults)"
	}
	items = append(items, item{label: "Config file", right: path, group: "Files", run: func() tea.Cmd { return nil }})
	items = append(items, item{label: "Plugins", right: fmt.Sprintf("%d loaded", len(m.plugins.List())), group: "Files", run: func() tea.Cmd {
		m.overlay = newPluginList(m)
		return nil
	}})
	l := newList("Settings", items)
	l.slash = true
	l.hint = "enter change · esc close"
	return l
}

func (m *Model) toggleAgentSort() {
	if m.agentSort() == "priority" {
		m.view.AgentSort = "spaces"
	} else {
		m.view.AgentSort = "priority"
	}
	m.view.save()
}

func newPluginList(m *Model) overlay {
	var items []item
	for _, p := range m.plugins.List() {
		p := p
		state := "enabled"
		if p.Disabled {
			state = "disabled"
		}
		items = append(items, item{label: p.Name + " " + p.Version, detail: p.Description, right: state, run: func() tea.Cmd {
			m.plugins.SetEnabled(p.ID, p.Disabled)
			m.overlay = newPluginList(m)
			return nil
		}})
	}
	l := newList("Plugins", items)
	l.slash = true
	l.hint = "enter enable/disable · esc close"
	if len(items) == 0 {
		l.hint = "none: put plugins in " + m.plugins.Dir()
	}
	return l
}

// menu opens a small list at a screen position.
func (m *Model) menu(x, y int, items []item) {
	l := newList("", items)
	l.at = &[2]int{x, y}
	w := 0
	for _, it := range items {
		w = max(w, ansi.StringWidth(it.label)+ansi.StringWidth(it.right)+6)
	}
	l.width = w + 4
	m.overlay = l
}

func (m *Model) globalMenu(x, y int) {
	items := []item{
		{label: "New space", run: func() tea.Cmd { return m.action("new_workspace", 0) }},
		{label: "Go to…", run: func() tea.Cmd { return m.action("goto", 0) }},
	}
	for _, mi := range m.machines {
		name := mi.Name
		items = append(items, item{label: "New space on " + name, right: mi.State, run: func() tea.Cmd {
			m.overlay = newPrompt("Folder on "+name, "~", func(folder string) {
				if strings.HasPrefix(folder, "~") || folder == "" {
					folder = m.remoteHome(name) + strings.TrimPrefix(folder, "~")
				}
				m.onMachine = name
				m.newSpace("", folder)
				m.onMachine = ""
			})
			return nil
		}})
	}
	items = append(items, []item{
		{label: "Commands…", run: func() tea.Cmd { return m.action("command_palette", 0) }},
		{label: "Settings", run: func() tea.Cmd { return m.action("settings", 0) }},
		{label: "Keybinds", run: func() tea.Cmd { return m.action("help", 0) }},
		{label: "Reload config", run: func() tea.Cmd { return m.action("reload_config", 0) }},
		{label: "Detach", run: func() tea.Cmd { return m.action("detach", 0) }},
	}...)
	m.menu(x, y, items)
}

func (m *Model) spaceMenu(x, y int, id string) {
	s := m.doc.Space(id)
	if s == nil {
		return
	}
	collapse := "Collapse"
	if m.view.Collapsed[id] {
		collapse = "Expand"
	}
	items := []item{
		{label: "Rename", run: func() tea.Cmd {
			m.overlay = newPrompt("Rename space", s.Name, func(v string) { m.renameSpace(id, v) })
			return nil
		}},
		{label: "New tab", run: func() tea.Cmd { m.switchSpace(id); return m.action("new_tab", 0) }},
		{label: "New worktree", run: func() tea.Cmd { m.switchSpace(id); return m.action("new_worktree", 0) }},
		{label: "Open worktree…", run: func() tea.Cmd { m.switchSpace(id); return m.action("open_worktree", 0) }},
		{label: "Delete worktree checkout…", run: func() tea.Cmd { m.switchSpace(id); return m.action("remove_worktree", 0) }},
		{label: collapse, run: func() tea.Cmd { m.view.Collapsed[id] = !m.view.Collapsed[id]; m.view.save(); return nil }},
		{label: "Close", run: func() tea.Cmd { m.switchSpace(id); return m.action("close_workspace", 0) }},
	}
	items = append(items, m.pluginMenuItems("workspace")...)
	m.menu(x, y, items)
}

func (m *Model) tabMenu(x, y int, id string) {
	items := []item{
		{label: "New tab", run: func() tea.Cmd { return m.action("new_tab", 0) }},
		{label: "Rename", run: func() tea.Cmd { m.switchTab(id); return m.action("rename_tab", 0) }},
		{label: "Close", run: func() tea.Cmd { m.switchTab(id); return m.action("close_tab", 0) }},
	}
	items = append(items, m.pluginMenuItems("tab")...)
	m.menu(x, y, items)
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
	items := []item{
		{label: "Rename", run: func() tea.Cmd { m.setFocus(tid, id); return m.action("rename_pane", 0) }},
	}
	if n.Title != "" {
		items = append(items, item{label: "Clear name", run: func() tea.Cmd { m.renamePane(tid, id, ""); return nil }})
	}
	if fn := m.focusedNode(); fn != nil && fn.ID != id {
		fid := fn.ID
		items = append(items, item{label: "Swap with focused", run: func() tea.Cmd { m.swapNodes(tid, fid, id); return nil }})
	}
	items = append(items,
		item{label: "Split right", run: func() tea.Cmd { m.setFocus(tid, id); m.split(doc.Row); return nil }},
		item{label: "Split down", run: func() tea.Cmd { m.setFocus(tid, id); m.split(doc.Column); return nil }},
		item{label: "Zoom", run: func() tea.Cmd { m.setFocus(tid, id); m.toggleZoom(); return nil }},
		item{label: "Copy mode", run: func() tea.Cmd { m.setFocus(tid, id); m.enterCopy(); return nil }},
		item{label: "Close", run: func() tea.Cmd { m.closeNode(tid, id); return nil }},
	)
	items = append(items, m.pluginMenuItems("pane")...)
	m.menu(x, y, items)
}
