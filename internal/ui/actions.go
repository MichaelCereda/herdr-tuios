package ui

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/MichaelCereda/herdr-tuios/internal/config"
	"github.com/MichaelCereda/herdr-tuios/internal/doc"
	"github.com/MichaelCereda/herdr-tuios/internal/hc"
)

// runTerminal starts a program (or the default shell) in a new core
// terminal labeled for its space and tab.
func (m *Model) runTerminal(space *doc.Space, tab *doc.Tab, argv []string, cwd string, extra map[string]string) (string, error) {
	// Labels carry ids as the terminal's own machine knows them.
	labels := map[string]string{"herdr.space": local(space.ID), "herdr.tab": local(tab.ID), "herdr.seen": "0", "where": where(space, tab)}
	machine := m.machineOf(space.ID)
	if _, known := m.origin[space.ID]; !known {
		machine = m.onMachine
	}
	for k, v := range extra {
		if v == "" {
			delete(labels, k)
		} else {
			labels[k] = v
		}
	}
	params := map[string]any{
		"cwd": cwd, "labels": labels, "keep": true, "no_parent": true,
		"env": map[string]string{"TERM": "xterm-256color", "COLORTERM": "truecolor", "TERM_PROGRAM": "herdr",
			// Programs in panes can drive this app: `herdr-tuios pane split` etc.
			"HERDR_TUIOS": "1", "HERDR_SOCKET_PATH": ControlSocket(), "HERDR_BIN_PATH": selfPath()},
	}
	for k, v := range m.pendingEnv { // workspace/tab/pane create --env
		params["env"].(map[string]string)[k] = v
	}
	if machine != "" {
		params["on"] = machine
		delete(params["env"].(map[string]string), "HERDR_SOCKET_PATH") // that socket is here, not there
		delete(params["env"].(map[string]string), "HERDR_BIN_PATH")
	}
	if len(argv) > 0 {
		params["argv"] = argv
	} else if sh := m.shellArgv(); len(sh) > 0 && machine == "" {
		params["argv"] = sh
	}
	if m.geo.paneW > 0 {
		params["size"] = map[string]int{"cols": m.geo.paneW, "rows": m.geo.paneH}
	}
	if d := m.display(); d != nil {
		params["display"] = d
	}
	var res struct {
		Address string `json:"address"`
	}
	if err := m.core.Call("terminal.run", params, &res); err != nil {
		return "", err
	}
	return res.Address, nil
}

// shellArgv honors [terminal] default_shell / shell_mode; empty lets the
// core pick the machine's shell.
func (m *Model) shellArgv() []string {
	sh := m.cfg.Terminal.DefaultShell
	if sh == "" {
		return nil
	}
	argv := []string{sh}
	switch m.cfg.Terminal.ShellMode {
	case "login":
		argv = append(argv, "-l")
	case "", "auto":
		if runtime.GOOS == "darwin" {
			argv = append(argv, "-l")
		}
	}
	return argv
}

func where(s *doc.Space, t *doc.Tab) string { return spaceName(s) + " / " + tabLabel(s, t) }

// tabLabel is a tab's name, else its place in its space (1, 2, …).
func tabLabel(s *doc.Space, t *doc.Tab) string {
	if t.Name != "" {
		return t.Name
	}
	for i, x := range s.Tabs {
		if x.ID == t.ID {
			return fmt.Sprint(i + 1)
		}
	}
	return "?"
}

// newCwd picks the folder for a new pane, tab or space ([terminal] new_cwd).
func (m *Model) newCwd(space *doc.Space) string {
	switch p := m.cfg.Terminal.NewCwd; p {
	case "home":
		h, _ := os.UserHomeDir()
		return h
	case "current":
		return m.startDir
	case "", "follow":
		if t := m.focusedTerm(); t != nil && t.Folder() != "" {
			return t.Folder()
		}
		if space != nil && space.Folder != "" {
			return space.Folder
		}
		return m.startDir
	default:
		if strings.HasPrefix(p, "~") {
			h, _ := os.UserHomeDir()
			p = h + p[1:]
		}
		return p
	}
}

// newSpaceEnv and addPaneEnv start their terminal with extra environment.
func (m *Model) newSpaceEnv(name, folder string, env map[string]string) {
	m.pendingEnv = env
	defer func() { m.pendingEnv = nil }()
	m.newSpace(name, folder)
}

func (m *Model) addPaneEnv(spaceID, tabID, from, axis string, argv []string, cwd string, env map[string]string) string {
	m.pendingEnv = env
	defer func() { m.pendingEnv = nil }()
	return m.addPane(spaceID, tabID, from, axis, argv, cwd)
}

// newSpace makes a space; without a name it is called after where its
// first terminal is (spacenames.go), as herdr and the desktop app do.
func (m *Model) newSpace(name, folder string) {
	var ns *doc.Space
	var nt *doc.Tab
	err := m.mutate(func(d *doc.Document) bool {
		ns, nt = d.NewSpace(name, folder)
		return true
	})
	if err != nil {
		m.flash(err.Error())
		return
	}
	sid, tid := ns.ID, nt.ID // read after mutate: ids may have been qualified
	m.view.Active = sid
	m.view.Tabs[sid] = tid
	m.view.touch(sid)
	label := name
	if label == "" {
		label = m.placeName(m.machineOf(sid), folder)
	}
	m.emit("workspace.created", map[string]any{"workspace_id": sid, "cwd": folder, "label": label})
	m.addPane(sid, tid, "", doc.Row, nil, folder)
}

func (m *Model) newTab(name string) { m.newTabArgv(name, nil) }

// newTabArgv makes a tab whose terminal runs argv (a shell when nil) and
// returns that terminal's address.
func (m *Model) newTabArgv(name string, argv []string) string {
	s := m.space()
	if s == nil {
		m.newSpace("", m.startDir)
		return ""
	}
	cwd := m.newCwd(s)
	var nt *doc.Tab
	if err := m.mutate(func(d *doc.Document) bool {
		ds := d.Space(s.ID)
		if ds == nil {
			return false
		}
		nt = ds.NewTab(name)
		return true
	}); err != nil || nt == nil {
		if err != nil {
			m.flash(err.Error())
		}
		return ""
	}
	tid := nt.ID
	m.view.Tabs[s.ID] = tid
	m.emit("tab.created", map[string]any{"workspace_id": s.ID, "tab_id": tid, "label": name})
	return m.addPane(s.ID, tid, "", doc.Row, argv, cwd)
}

// addPane starts a terminal and puts it in the tab, split from `from`
// (or after the last pane) along axis.
func (m *Model) addPane(spaceID, tabID, from, axis string, argv []string, cwd string) string {
	s := m.doc.Space(spaceID)
	if s == nil {
		return ""
	}
	t := s.Tab(tabID)
	if t == nil {
		return ""
	}
	addr, err := m.runTerminal(s, t, argv, cwd, nil)
	if err != nil {
		m.flash(err.Error())
		return ""
	}
	p := doc.NewPane(addr)
	if err := m.mutate(func(d *doc.Document) bool {
		ds := d.Space(spaceID)
		if ds == nil {
			return false
		}
		dt := ds.Tab(tabID)
		if dt == nil {
			return false
		}
		if _, _, n := d.FindTerminal(addr); n != nil { // the desktop adopted it first
			p = n
			return false
		}
		if from != "" && dt.Root.Find(from) != nil {
			dt.Root.Split(from, p, axis, false)
		} else {
			dt.Root.Add(p, axis)
		}
		return true
	}); err != nil {
		m.flash(err.Error())
	}
	m.view.Zoom[tabID] = false
	m.view.Focus[tabID] = p.ID
	m.view.save()
	m.terms[addr] = &hc.Terminal{Address: addr, State: "live", Labels: map[string]string{"herdr.space": spaceID, "herdr.tab": tabID}}
	m.emit("pane.created", map[string]any{"pane_id": addr, "workspace_id": spaceID, "tab_id": tabID, "cwd": cwd})
	return p.ID
}

func (m *Model) split(axis string) {
	s, t, n := m.space(), m.tab(), m.focusedNode()
	if s == nil || t == nil {
		m.newTab("")
		return
	}
	from := ""
	if n != nil {
		from = n.ID
	}
	m.addPane(s.ID, t.ID, from, axis, nil, m.newCwd(s))
}

// closePane ends the focused pane's program and removes it.
func (m *Model) closeNode(tabID, nodeID string) {
	t := m.findTab(tabID)
	if t == nil {
		return
	}
	n := t.Root.Find(nodeID)
	if n == nil {
		return
	}
	addr := n.Terminal
	m.closing[addr] = true
	m.emit("pane.closed", map[string]any{"pane_id": addr, "tab_id": tabID})
	m.removeTerminalFromDoc(addr)
	if addr != "" {
		m.detach(addr)
		go func() { _ = m.core.Call("terminal.kill", map[string]any{"terminal": addr}, nil) }()
	}
}

// removeTerminalFromDoc drops a terminal's pane; an emptied tab goes, and
// an emptied space goes.
func (m *Model) removeTerminalFromDoc(addr string) {
	_ = m.mutate(func(d *doc.Document) bool {
		s, t, n := d.FindTerminal(addr)
		if n == nil {
			return false
		}
		t.Root.Remove(n.ID)
		if len(t.Root.Panes()) == 0 {
			s.RemoveTab(t.ID)
			if len(s.Tabs) == 0 {
				d.RemoveSpace(s.ID)
			}
		}
		return true
	})
}

func (m *Model) findTab(tabID string) *doc.Tab {
	for _, s := range m.doc.Spaces {
		if t := s.Tab(tabID); t != nil {
			return t
		}
	}
	return nil
}

func (m *Model) closeTab(tabID string) {
	t := m.findTab(tabID)
	if t == nil {
		return
	}
	var addrs []string
	for _, p := range t.Root.Panes() {
		addrs = append(addrs, p.Terminal)
	}
	_ = m.mutate(func(d *doc.Document) bool {
		for _, s := range d.Spaces {
			if s.Tab(tabID) != nil {
				s.RemoveTab(tabID)
				if len(s.Tabs) == 0 {
					d.RemoveSpace(s.ID)
				}
				return true
			}
		}
		return false
	})
	m.emit("tab.closed", map[string]any{"tab_id": tabID})
	m.killAll(addrs)
}

func (m *Model) closeSpace(spaceID string) {
	s := m.doc.Space(spaceID)
	if s == nil {
		return
	}
	var addrs []string
	for _, t := range s.Tabs {
		for _, p := range t.Root.Panes() {
			addrs = append(addrs, p.Terminal)
		}
	}
	_ = m.mutate(func(d *doc.Document) bool {
		if d.Space(spaceID) == nil {
			return false
		}
		d.RemoveSpace(spaceID)
		return true
	})
	m.emit("workspace.closed", map[string]any{"workspace_id": spaceID})
	m.killAll(addrs)
	if m.view.Active == spaceID && len(m.doc.Spaces) > 0 {
		m.view.Active = m.doc.Spaces[0].ID
	}
}

func (m *Model) killAll(addrs []string) {
	for _, a := range addrs {
		m.detach(a)
		m.closing[a] = true
	}
	go func() {
		for _, a := range addrs {
			_ = m.core.Call("terminal.kill", map[string]any{"terminal": a}, nil)
		}
	}()
}

func (m *Model) detach(addr string) {
	if p := m.panes[addr]; p != nil {
		p.Detach()
		delete(m.panes, addr)
	}
}

// emit tells plugins hooked on a herdr event, and API subscribers.
func (m *Model) emit(name string, data map[string]any) {
	m.plugins.Event(name, data, m.pluginEnv(nil))
	kind := strings.Replace(name, ".", "_", 1)
	str := func(k string) string { s, _ := data[k].(string); return s }
	switch name {
	case "workspace.created":
		if s := m.doc.Space(str("workspace_id")); s != nil {
			m.publish(kind, "workspace", m.wsInfo(s))
		}
	case "tab.created":
		if s, t := m.tabByID(str("tab_id")); t != nil {
			m.publish(kind, "tab", m.tabInfo(s, t))
		}
	case "pane.created":
		if s, t, n := m.doc.FindTerminal(str("pane_id")); n != nil {
			m.publish(kind, "pane", m.paneInfo(s, t, n))
		}
	case "pane.agent_status_changed":
		m.publishStatus(str("pane_id"))
	case "tab.closed", "tab.focused":
		ws := ""
		if s, _ := m.tabByID(str("tab_id")); s != nil {
			ws = s.ID
		}
		if ws == "" {
			ws = m.view.Active
		}
		m.publish(kind, "tab_id", str("tab_id"), "workspace_id", ws)
	case "pane.closed", "pane.focused", "pane.exited":
		ws := m.view.Active
		if s, _, n := m.doc.FindTerminal(str("pane_id")); n != nil {
			ws = s.ID
		}
		m.publish(kind, "pane_id", str("pane_id"), "workspace_id", ws)
	default:
		var kv []any
		for k, v := range data {
			kv = append(kv, k, v)
		}
		m.publish(kind, kv...)
	}
}

func (m *Model) renameSpace(id, name string) {
	_ = m.mutate(func(d *doc.Document) bool {
		if s := d.Space(id); s != nil && s.Name != name {
			s.Name = name
			return true
		}
		return false
	})
	m.relabelWhere(id)
}

func (m *Model) renameTab(id, name string) {
	var sid string
	_ = m.mutate(func(d *doc.Document) bool {
		for _, s := range d.Spaces {
			if t := s.Tab(id); t != nil && t.Name != name {
				t.Name, sid = name, s.ID
				return true
			}
		}
		return false
	})
	if sid != "" {
		m.relabelWhere(sid)
	}
}

func (m *Model) renamePane(tabID, nodeID, name string) {
	_ = m.mutate(func(d *doc.Document) bool {
		for _, s := range d.Spaces {
			if t := s.Tab(tabID); t != nil {
				if n := t.Root.Find(nodeID); n != nil && n.Title != name {
					n.Title = name
					return true
				}
			}
		}
		return false
	})
}

// relabelWhere refreshes the `where` label other clients show.
func (m *Model) relabelWhere(spaceID string) {
	s := m.doc.Space(spaceID)
	if s == nil {
		return
	}
	type lab struct{ addr, where string }
	var all []lab
	for _, t := range s.Tabs {
		for _, p := range t.Root.Panes() {
			all = append(all, lab{p.Terminal, where(s, t)})
		}
	}
	go func() {
		for _, l := range all {
			_ = m.core.Call("terminal.label", map[string]any{"terminal": l.addr, "labels": map[string]string{"where": l.where}}, nil)
		}
	}()
}

func (m *Model) switchSpace(id string) {
	if m.doc.Space(id) == nil || id == m.view.Active {
		return
	}
	m.view.Active = id
	m.view.touch(id)
	m.view.save()
	m.emit("workspace.focused", map[string]any{"workspace_id": id})
	if n := m.focusedNode(); n != nil {
		m.markSeen(n.Terminal)
	}
}

func (m *Model) switchTab(id string) {
	s := m.space()
	if s == nil || s.Tab(id) == nil {
		return
	}
	m.view.Tabs[s.ID] = id
	m.view.save()
	m.emit("tab.focused", map[string]any{"workspace_id": s.ID, "tab_id": id})
	if n := m.focusedNode(); n != nil {
		m.markSeen(n.Terminal)
	}
}

func (m *Model) stepTab(d int) {
	s, t := m.space(), m.tab()
	if s == nil || t == nil || len(s.Tabs) < 2 {
		return
	}
	i := (indexTab(s, t.ID) + d + len(s.Tabs)) % len(s.Tabs)
	m.switchTab(s.Tabs[i].ID)
}

func indexTab(s *doc.Space, id string) int {
	for i, t := range s.Tabs {
		if t.ID == id {
			return i
		}
	}
	return 0
}

func (m *Model) moveTab(d int) {
	s, t := m.space(), m.tab()
	if s == nil || t == nil {
		return
	}
	_ = m.mutate(func(dd *doc.Document) bool {
		ds := dd.Space(s.ID)
		if ds == nil {
			return false
		}
		i := indexTab(ds, t.ID)
		j := i + d
		if j < 0 || j >= len(ds.Tabs) {
			return false
		}
		ds.Tabs[i], ds.Tabs[j] = ds.Tabs[j], ds.Tabs[i]
		return true
	})
	m.relabelWhere(s.ID)
}

// stepSpace moves through spaces in sidebar order.
func (m *Model) stepSpace(d int) {
	rows := m.sidebarSpaces()
	if len(rows) < 2 {
		return
	}
	i := 0
	for j, r := range rows {
		if r.s.ID == m.view.Active {
			i = j
		}
	}
	i = (i + d + len(rows)) % len(rows)
	m.switchSpace(rows[i].s.ID)
}

// focusDir moves focus to the nearest pane in a direction.
func (m *Model) focusDir(dx, dy int) {
	t, cur := m.tab(), m.focusedNode()
	if t == nil || cur == nil {
		return
	}
	if id := m.neighbor(cur.ID, dx, dy); id != "" {
		m.setFocus(t.ID, id)
	}
}

func (m *Model) neighbor(id string, dx, dy int) string {
	rects := m.geo.paneRects
	from, ok := rects[id]
	if !ok {
		return ""
	}
	best, bestScore := "", 1<<30
	cx, cy := from.X+from.W/2, from.Y+from.H/2
	for oid, r := range rects {
		if oid == id {
			continue
		}
		var gap, overlap int
		switch {
		case dx > 0:
			gap = r.X - (from.X + from.W)
			overlap = min(r.Y+r.H, from.Y+from.H) - max(r.Y, from.Y)
		case dx < 0:
			gap = from.X - (r.X + r.W)
			overlap = min(r.Y+r.H, from.Y+from.H) - max(r.Y, from.Y)
		case dy > 0:
			gap = r.Y - (from.Y + from.H)
			overlap = min(r.X+r.W, from.X+from.W) - max(r.X, from.X)
		case dy < 0:
			gap = from.Y - (r.Y + r.H)
			overlap = min(r.X+r.W, from.X+from.W) - max(r.X, from.X)
		}
		if gap < 0 || overlap <= 0 {
			continue
		}
		ox, oy := r.X+r.W/2, r.Y+r.H/2
		score := gap*1000 + abs(ox-cx) + abs(oy-cy)
		if score < bestScore {
			best, bestScore = oid, score
		}
	}
	return best
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func (m *Model) cyclePane(d int) {
	t, cur := m.tab(), m.focusedNode()
	if t == nil || cur == nil {
		return
	}
	panes := t.Root.Panes()
	for i, p := range panes {
		if p.ID == cur.ID {
			m.setFocus(t.ID, panes[(i+d+len(panes))%len(panes)].ID)
			return
		}
	}
}

func (m *Model) swapDir(dx, dy int) {
	t, cur := m.tab(), m.focusedNode()
	if t == nil || cur == nil {
		return
	}
	other := m.neighbor(cur.ID, dx, dy)
	if other == "" {
		return
	}
	m.swapNodes(t.ID, cur.ID, other)
}

func (m *Model) swapNodes(tabID, a, b string) {
	_ = m.mutate(func(d *doc.Document) bool {
		for _, s := range d.Spaces {
			if t := s.Tab(tabID); t != nil {
				return t.Root.Swap(a, b)
			}
		}
		return false
	})
	// Swap exchanges ids too: the focused id already follows its terminal.
}

func (m *Model) resize(dx, dy int) {
	t, cur := m.tab(), m.focusedNode()
	if t == nil || cur == nil {
		return
	}
	axis, delta := doc.Row, 0.05*float64(dx)
	if dy != 0 {
		axis, delta = doc.Column, 0.05*float64(dy)
	}
	_ = m.mutate(func(d *doc.Document) bool {
		for _, s := range d.Spaces {
			if dt := s.Tab(t.ID); dt != nil {
				return dt.Root.Resize(cur.ID, axis, delta)
			}
		}
		return false
	})
}

func (m *Model) toggleZoom() {
	if t := m.tab(); t != nil {
		m.view.Zoom[t.ID] = !m.view.Zoom[t.ID]
		m.view.save()
	}
}

// attentionTarget is the most urgent agent: blocked first, then done.
func (m *Model) attentionTarget() *hc.Terminal {
	var best *hc.Terminal
	for _, a := range m.agentList() {
		st := m.stateOf(a)
		if st != "blocked" && st != "done" {
			continue
		}
		if best == nil || rank(st) > rank(m.stateOf(best)) {
			best = a
		}
	}
	return best
}

// focusTerminal shows the space and tab holding addr and focuses it.
func (m *Model) focusTerminal(addr string) bool {
	s, t, n := m.doc.FindTerminal(addr)
	if n == nil {
		return false
	}
	m.switchSpace(s.ID)
	m.view.Tabs[s.ID] = t.ID
	m.setFocus(t.ID, n.ID)
	return true
}

// runCommand runs a [[keys.command]].
func (m *Model) runCommand(c *config.Command) tea.Cmd {
	switch c.Type {
	case "plugin_action":
		m.invokePluginAction(c.Action, "keybinding")
		return nil
	case "pane":
		s, t := m.space(), m.tab()
		if s == nil || t == nil {
			return nil
		}
		addr, err := m.runTerminal(s, t, []string{"sh", "-c", c.Command}, m.newCwd(s), map[string]string{"herdr.space": "", "herdr.tab": ""})
		if err != nil {
			m.flash(err.Error())
			return nil
		}
		m.openPopup(addr, "100%", "100%", c.Command, true)
		return nil
	case "popup":
		s, t := m.space(), m.tab()
		if s == nil || t == nil {
			return nil
		}
		addr, err := m.runTerminal(s, t, []string{"sh", "-c", c.Command}, m.newCwd(s), map[string]string{"herdr.space": "", "herdr.tab": ""})
		if err != nil {
			m.flash(err.Error())
			return nil
		}
		m.openPopup(addr, c.Width, c.Height, c.Command, true)
		return nil
	default: // shell: detached, in the background
		cmd := exec.Command("sh", "-c", c.Command)
		cmd.Dir = m.newCwd(m.space())
		cmd.Env = append(os.Environ(), m.pluginEnvList(nil)...)
		return func() tea.Msg {
			err := cmd.Run()
			return execDoneMsg{c.Command, err}
		}
	}
}

func selfPath() string {
	p, _ := os.Executable()
	return p
}
