package ui

// The keybinds and Go to overlays, drawn as herdr 0.9.5 draws them
// (client/shell/overlays.rs): same sizes, rows, wording and hints.

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"herdr-tuios/internal/doc"
)

// popupRect is herdr's popup(): w×h centred, at most screen-4 wide and
// screen-2 high.
func (m *Model) popupRect(w, h, widthCap int) (doc.Rect, bool) {
	w, h = min(w, m.width-widthCap), min(h, m.height-2)
	if w < 4 || h < 4 {
		return doc.Rect{}, false
	}
	return doc.Rect{X: (m.width - w) / 2, Y: (m.height - h) / 2, W: w, H: h}, true
}

// panel draws herdr's bordered panel and returns its inside.
func (m *Model) panel(buf uv.Screen, r doc.Rect) doc.Rect {
	th := &m.theme
	c := uv.Cell{Content: " ", Width: 1, Style: uv.Style{Fg: th.Text, Bg: th.PanelBg}}
	for y := r.Y; y < r.Y+r.H; y++ {
		for x := r.X; x < r.X+r.W; x++ {
			buf.SetCell(x, y, &c)
		}
	}
	box(buf, r, uv.Style{Fg: th.Accent, Bg: th.PanelBg})
	return doc.Rect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}
}

// button fills w cells and centres label in them, as herdr's button().
func (m *Model) button(buf uv.Screen, x, y, w int, label string) {
	th := &m.theme
	st := uv.Style{Fg: th.AccentForeground(), Bg: th.Accent, Attrs: uv.AttrBold}
	for i := 0; i < w; i++ {
		buf.SetCell(x+i, y, &uv.Cell{Content: " ", Width: 1, Style: st})
	}
	lw := ansi.StringWidth(label)
	text(buf, x+(w-lw)/2, y, lw, label, st)
}

// --- keybinds ---

type helpOverlay struct {
	query     field
	searching bool
	scroll    int
}

func newHelp(m *Model) overlay { return &helpOverlay{} }

func (m *Model) bindingLabel(action string) string {
	if k := m.keys.keySpec(action); k != "" {
		return k
	}
	return "unset"
}

type helpEntry struct{ key, label string }

// helpGroups are herdr's keybind_help_groups.
func (m *Model) helpGroups() []struct {
	name    string
	entries []helpEntry
} {
	b := m.bindingLabel
	nav := func(a string) string { return navKey(m, a) }
	groups := []struct {
		name    string
		entries []helpEntry
	}{
		{"global", []helpEntry{{strings.Join(m.keys.prefixKeys, " / "), "prefix mode"}, {b("help"), "keybinds"}, {b("settings"), "settings"},
			{b("detach"), "detach"}, {b("reload_config"), "reload config"}, {b("open_notification_target"), "open notification target"}}},
		{"navigation", []helpEntry{{"esc", "back"}, {nav("navigate_workspace_up") + " / " + nav("navigate_workspace_down"), "workspace list"},
			{nav("navigate_pane_left") + " / " + nav("navigate_pane_down") + " / " + nav("navigate_pane_up") + " / " + nav("navigate_pane_right") + " / left / right", "move focus"},
			{"tab / shift+tab", "cycle pane"}, {"enter", "open workspace"}, {"1..9", "switch workspace"}}},
		{"workspaces / tabs", []helpEntry{{b("workspace_picker"), "workspace navigation"}, {b("goto"), "session navigator"},
			{b("new_workspace"), "new workspace"}, {b("new_worktree"), "new worktree"}, {b("open_worktree"), "open worktree"},
			{b("remove_worktree"), "delete worktree checkout"}, {b("rename_workspace"), "rename workspace"}, {b("close_workspace"), "close workspace"},
			{b("previous_workspace"), "previous workspace"}, {b("next_workspace"), "next workspace"}, {b("switch_workspace"), "switch workspace 1-9"},
			{b("previous_agent"), "previous agent"}, {b("next_agent"), "next agent"}, {b("focus_agent"), "focus agent 1-9"},
			{b("new_tab"), "new tab"}, {b("rename_tab"), "rename tab"}, {b("previous_tab"), "previous tab"}, {b("next_tab"), "next tab"},
			{b("move_tab_previous"), "move tab left"}, {b("move_tab_next"), "move tab right"}, {b("switch_tab"), "switch tab 1-9"}, {b("close_tab"), "close tab"}}},
		{"panes", []helpEntry{{b("split_vertical"), "split vertical"}, {b("split_horizontal"), "split horizontal"}, {b("close_pane"), "close pane"},
			{b("rename_pane"), "rename pane"}, {b("edit_scrollback"), "edit scrollback"}, {b("clear_pane"), "clear pane"}, {b("copy_mode"), "copy mode"},
			{b("zoom"), "zoom pane"}, {b("resize_mode"), "resize mode"}, {b("resize_pane_left"), "resize pane left"}, {b("resize_pane_down"), "resize pane down"},
			{b("resize_pane_up"), "resize pane up"}, {b("resize_pane_right"), "resize pane right"}, {b("toggle_sidebar"), "toggle sidebar"},
			{b("focus_pane_left"), "focus pane left"}, {b("focus_pane_down"), "focus pane down"}, {b("focus_pane_up"), "focus pane up"},
			{b("focus_pane_right"), "focus pane right"}, {b("cycle_pane_next"), "cycle pane next"}, {b("cycle_pane_previous"), "cycle pane previous"},
			{b("last_pane"), "last pane"}}},
	}
	var custom []helpEntry
	for _, c := range m.cfg.Commands() {
		d := c.Description
		if d == "" {
			d = "custom command"
		}
		custom = append(custom, helpEntry{c.Key, d})
	}
	if len(custom) > 0 {
		groups = append(groups, struct {
			name    string
			entries []helpEntry
		}{"custom", custom})
	}
	return groups
}

func navKey(m *Model, action string) string {
	for k, a := range m.keys.nav {
		if a == action {
			return k
		}
	}
	return "unset"
}

type helpLine struct {
	group      bool
	key, label string
}

func (o *helpOverlay) lines(m *Model) ([]helpLine, int) {
	q := strings.ToLower(o.query.String())
	var out []helpLine
	kw := 8
	for _, g := range m.helpGroups() {
		var es []helpEntry
		for _, e := range g.entries {
			if q == "" || strings.Contains(strings.ToLower(e.key+" "+e.label+" "+g.name), q) {
				es = append(es, e)
			}
		}
		if len(es) == 0 {
			continue
		}
		out = append(out, helpLine{group: true, label: g.name})
		for _, e := range es {
			kw = max(kw, len([]rune(e.key)))
			out = append(out, helpLine{key: e.key, label: e.label})
		}
	}
	return out, kw
}

func (o *helpOverlay) key(m *Model, msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	if o.searching {
		switch k {
		case "esc":
			o.searching = false
		case "enter":
			o.searching = false
		default:
			o.query.key(msg)
			o.scroll = 0
		}
		return nil
	}
	switch k {
	case "esc", "enter", "q":
		m.overlay = nil
	case "/":
		o.searching = true
	case "j", "down":
		o.scroll++
	case "k", "up":
		o.scroll = max(o.scroll-1, 0)
	case "pgdown", "space":
		o.scroll += 10
	case "pgup":
		o.scroll = max(o.scroll-10, 0)
	}
	return nil
}

func (o *helpOverlay) paste(_ *Model, s string) { o.searching = true; o.query.insert(s) }

func (o *helpOverlay) draw(m *Model, buf uv.Screen) {
	th := &m.theme
	q, ok := m.popupRect(76, 22, 4)
	if !ok {
		return
	}
	i := m.panel(buf, q)
	bg := th.PanelBg
	text(buf, i.X, i.Y, i.W, "keybinds", uv.Style{Fg: th.Text, Bg: bg, Attrs: uv.AttrBold})
	close := " esc close "
	if o.searching {
		close = " esc back "
	}
	m.button(buf, i.X+i.W-13, i.Y, 13, close)
	if o.searching {
		text(buf, i.X, i.Y+1, 3, " / ", uv.Style{Fg: th.Text, Bg: bg})
		o.query.draw(buf, i.X+3, i.Y+1, i.W-3, uv.Style{Fg: th.Text, Bg: bg}, th.Accent)
	} else {
		text(buf, i.X, i.Y+1, i.W, " / press / to filter by command or shortcut", uv.Style{Fg: th.Overlay0, Bg: bg})
	}
	body := doc.Rect{X: i.X, Y: i.Y + 3, W: i.W, H: i.H - 5}
	lines, kw := o.lines(m)
	if len(lines) == 0 {
		text(buf, body.X, body.Y, body.W, " no matching keybinds", uv.Style{Fg: th.Overlay0, Bg: bg})
	}
	// herdr leaves a blank row between groups.
	var rows []helpLine
	for n, l := range lines {
		if l.group && n > 0 {
			rows = append(rows, helpLine{})
		}
		rows = append(rows, l)
	}
	maxScroll := max(len(rows)-body.H, 0)
	o.scroll = min(o.scroll, maxScroll)
	tw := body.W
	if maxScroll > 0 {
		tw--
		herdrScrollbar(buf, body.X+body.W-1, body.Y, body.H, maxScroll, maxScroll-o.scroll, "▐", "▐",
			uv.Style{Fg: th.Overlay0, Bg: bg}, uv.Style{Fg: th.Overlay1, Bg: bg})
	}
	for n := 0; n < body.H && n+o.scroll < len(rows); n++ {
		l := rows[n+o.scroll]
		y := body.Y + n
		switch {
		case l.group:
			text(buf, body.X, y, tw, " "+l.label, uv.Style{Fg: th.Accent, Bg: bg, Attrs: uv.AttrBold})
		case l.key != "":
			pk := fmt.Sprintf(" %-*s ", kw, l.key)
			x := text(buf, body.X, y, tw, pk, uv.Style{Fg: th.Mauve, Bg: bg, Attrs: uv.AttrBold})
			text(buf, body.X+x, y, tw-x, l.label, uv.Style{Fg: th.Text, Bg: bg})
		}
	}
	text(buf, i.X, i.Y+i.H-1, i.W, " search / · scroll j/k/↑↓/pgup/pgdn · close esc/enter", uv.Style{Fg: th.Overlay0, Bg: bg})
}

// --- Go to (herdr's navigator) ---

type navRow struct {
	space   *doc.Space
	header  bool
	label   string
	right   string // header: branch
	addr    string
	state   string
	current bool
	detail  string
	meta    string
	kind    string
	agent   string
}

type navOverlay struct {
	query     field
	searching bool
	filter    string
	sel       int
	scroll    int
}

func newGoto(m *Model) overlay {
	o := &navOverlay{}
	for i, r := range o.rows(m) {
		if r.current {
			o.sel = i
		}
	}
	return o
}

func (o *navOverlay) rows(m *Model) []navRow {
	q := strings.ToLower(o.query.String())
	fn := m.focusedNode()
	var out []navRow
	for _, s := range m.doc.Spaces {
		var panes []navRow
		for _, t := range s.Tabs {
			for k, n := range t.Root.Panes() {
				term := m.terms[n.Terminal]
				if term == nil {
					continue
				}
				name := "terminal"
				agent := "shell"
				if isAgent(term) {
					name, agent = m.agentName(term), m.agentName(term)
				}
				if n.Title != "" {
					name = n.Title
				}
				label := fmt.Sprintf("%s · %d", name, k+1)
				if t.Name != "" {
					label = t.Name + " · " + label
				}
				st := m.stateOf(term)
				if o.filter != "" && st != o.filter {
					continue
				}
				if q != "" && !strings.Contains(strings.ToLower(label+" "+spaceName(s)+" "+n.Terminal), q) {
					continue
				}
				kind := "terminal"
				if st != "" {
					kind = st
				}
				panes = append(panes, navRow{space: s, label: label, addr: n.Terminal, state: st, current: fn != nil && fn.ID == n.ID,
					detail: where(s, t) + " / " + m.herdrPaneID(s, n), meta: term.Folder(), kind: kind, agent: agent})
			}
		}
		if len(panes) == 0 && (q != "" || o.filter != "") {
			continue
		}
		branch := m.gitLine(s)
		if i := strings.IndexByte(branch, ' '); i >= 0 {
			branch = branch[:i]
		}
		out = append(out, navRow{space: s, header: true, label: spaceName(s), right: branch, detail: spaceName(s), meta: s.Folder})
		out = append(out, panes...)
	}
	return out
}

func (o *navOverlay) key(m *Model, msg tea.KeyPressMsg) tea.Cmd {
	rows := o.rows(m)
	k := msg.String()
	if o.searching {
		switch k {
		case "esc":
			o.searching = false
		case "enter":
			o.searching = false
			return o.open(m, rows)
		case "up", "ctrl+p":
			o.sel = max(o.sel-1, 0)
		case "down", "ctrl+n":
			o.sel = min(o.sel+1, len(rows)-1)
		default:
			if o.query.key(msg) {
				o.sel = 0
			}
		}
		return nil
	}
	switch k {
	case "esc", "q":
		m.overlay = nil
	case "enter":
		return o.open(m, rows)
	case "/":
		o.searching, o.filter = true, ""
	case "j", "down":
		o.sel = min(o.sel+1, len(rows)-1)
	case "k", "up":
		o.sel = max(o.sel-1, 0)
	case "right", "l": // next workspace header
		for i := o.sel + 1; i < len(rows); i++ {
			if rows[i].header {
				o.sel = i
				break
			}
		}
	case "left", "h":
		for i := o.sel - 1; i >= 0; i-- {
			if rows[i].header {
				o.sel = i
				break
			}
		}
	case "a":
		o.filter, o.sel = "", 0
	case "b", "w", "i", "d":
		o.filter, o.sel = map[string]string{"b": "blocked", "w": "working", "i": "idle", "d": "done"}[k], 0
	}
	return nil
}

func (o *navOverlay) open(m *Model, rows []navRow) tea.Cmd {
	if o.sel < 0 || o.sel >= len(rows) {
		return nil
	}
	r := rows[o.sel]
	m.overlay = nil
	if r.header {
		m.switchSpace(r.space.ID)
	} else {
		m.focusTerminal(r.addr)
	}
	return nil
}

func (o *navOverlay) paste(_ *Model, s string) { o.searching = true; o.query.insert(s) }

func (o *navOverlay) draw(m *Model, buf uv.Screen) {
	th := &m.theme
	w, h := min(m.width-4, 116), min(m.height-2, 42)
	if w < 4 || h < 9 {
		return
	}
	q := doc.Rect{X: (m.width - w) / 2, Y: (m.height - h) / 2, W: w, H: h}
	i := m.panel(buf, q)
	bg := th.PanelBg
	text(buf, q.X+2, q.Y, q.W-4, " Go to ", uv.Style{Fg: th.Accent, Bg: bg})
	rows := o.rows(m)
	o.sel = min(max(o.sel, 0), max(len(rows)-1, 0))
	n := 0
	for _, r := range rows {
		if !r.header {
			n++
		}
	}
	count := fmt.Sprintf("%d terminals", n)
	if n == 1 {
		count = "1 terminal"
	}
	search := " / search agents and terminals"
	switch {
	case o.searching:
		search = " / "
	case o.filter != "":
		search = " / " + o.filter
	case o.query.String() != "":
		search = " / " + o.query.String()
	}
	sst := uv.Style{Fg: th.Overlay0, Bg: bg}
	if o.searching {
		sst.Fg = th.Text
	}
	text(buf, i.X, i.Y, i.W-ansi.StringWidth(count)-1, search, sst)
	if o.searching {
		o.query.draw(buf, i.X+3, i.Y, i.W-4-ansi.StringWidth(count), uv.Style{Fg: th.Text, Bg: bg}, th.Accent)
	}
	textRight(buf, i.X+i.W, i.Y, i.W, count, uv.Style{Fg: th.Overlay0, Bg: bg})
	text(buf, i.X, i.Y+1, i.W, strings.Repeat("─", i.W), uv.Style{Fg: th.Surface1, Bg: bg})
	body := doc.Rect{X: i.X, Y: i.Y + 2, W: i.W, H: i.H - 5}
	if len(rows) == 0 {
		text(buf, body.X, body.Y, body.W, " No matching agents or terminals", uv.Style{Fg: th.Overlay0, Bg: bg})
	}
	maxScroll := max(len(rows)-body.H, 0)
	o.scroll = min(max(o.scroll, o.sel-body.H+1), o.sel, maxScroll)
	o.scroll = max(o.scroll, 0)
	rw := body.W
	if maxScroll > 0 {
		rw--
		herdrScrollbar(buf, body.X+body.W-1, body.Y, body.H, maxScroll, maxScroll-o.scroll, "▕", "▐",
			uv.Style{Fg: th.Overlay0, Bg: bg}, uv.Style{Fg: th.Overlay1, Bg: bg})
	}
	for ix := o.scroll; ix < len(rows) && ix-o.scroll < body.H; ix++ {
		r := rows[ix]
		y := body.Y + ix - o.scroll
		st := uv.Style{Fg: th.Text, Bg: bg}
		if ix == o.sel {
			st = uv.Style{Fg: th.AccentForeground(), Bg: th.Accent, Attrs: uv.AttrBold}
			for k := 0; k < rw; k++ {
				buf.SetCell(body.X+k, y, &uv.Cell{Content: " ", Width: 1, Style: st})
			}
		}
		if r.header {
			hs := st
			hs.Attrs |= uv.AttrBold
			text(buf, body.X, y, rw, " "+r.label, hs)
			if r.right != "" {
				textRight(buf, body.X+rw, y, rw/2, r.right, st)
			}
			continue
		}
		connector := "└─ "
		if ix+1 < len(rows) && !rows[ix+1].header {
			connector = "├─ "
		}
		x := body.X + 1
		cs := uv.Style{Fg: th.Overlay0, Bg: st.Bg}
		if ix == o.sel {
			cs = st
		}
		x += text(buf, x, y, rw, connector, cs)
		if r.current {
			x += text(buf, x, y, rw, "◆ ", st)
		}
		ds := uv.Style{Fg: th.stateColor(r.state), Bg: st.Bg}
		if ix == o.sel {
			ds = st
		}
		x += text(buf, x, y, 2, stateGlyph(r.state, m.cfg.UI.StatusIndicators)+" ", ds)
		cols := 0
		switch {
		case rw >= 64:
			cols = 24
		case rw >= 36:
			cols = 12
		}
		text(buf, x, y, body.X+rw-cols-x, r.label, st)
		if cols > 0 {
			ms := uv.Style{Fg: th.Overlay0, Bg: st.Bg}
			if ix == o.sel {
				ms = st
			}
			text(buf, body.X+rw-cols+1, y, cols-1, fmt.Sprintf("%-12s%s", r.kind, r.agent), ms)
		}
	}
	if o.sel < len(rows) {
		r := rows[o.sel]
		text(buf, i.X, i.Y+i.H-3, i.W, " "+r.detail, uv.Style{Fg: th.Subtext0, Bg: bg})
		text(buf, i.X, i.Y+i.H-2, i.W, " "+r.meta, uv.Style{Fg: th.Overlay0, Bg: bg})
	}
	hint := " ↑↓/j/k rows · ←→ workspace · / search · a/b/w/i/d filter · enter open · esc close"
	if o.searching {
		hint = " search type · move ↑↓/ctrl+n/p · open enter · back esc"
	}
	text(buf, i.X, i.Y+i.H-1, i.W, hint, uv.Style{Fg: th.Overlay0, Bg: bg})
}

// herdrPaneID is a pane's positional id as herdr writes it (w1:p4).
func (m *Model) herdrPaneID(s *doc.Space, n *doc.Node) string {
	_, wi := m.wsByID(s.ID)
	k := 0
	for _, t := range s.Tabs {
		for _, p := range t.Root.Panes() {
			k++
			if p.ID == n.ID {
				return fmt.Sprintf("w%d:p%d", wi+1, k)
			}
		}
	}
	return n.Terminal
}
