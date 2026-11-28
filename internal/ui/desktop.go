package ui

// The desktop app's features that herdr-tui doesn't have (herdr-app
// docs/commands.md, docs/labels.md, its agents/peek/machine-add mods):
// pinned agents, mark unread, sub-agents with peek / keep as tab / park,
// settled tabs, select all, machines, core update.

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/MichaelCereda/herdr-tuios/internal/doc"
	"github.com/MichaelCereda/herdr-tuios/internal/hc"
)

var desktopActionTitles = map[string]string{
	"pin_agent":       "Pin agent to the top (or unpin)",
	"mark_unread":     "Mark agent unread",
	"keep_as_tab":     "Keep the peeked terminal as a tab",
	"park_pane":       "Park pane (keeps running, no pane)",
	"settle_tab":      "Settle tab (put away, still running)",
	"unsettle_tabs":   "Bring settled tabs back",
	"select_all":      "Copy the whole screen and scrollback",
	"machines":        "Machines",
	"add_machine":     "Add a machine (ssh)",
	"update_core":     "Update herdr-core",
	"new_menu":        "New… (terminal, agent, space, worktree, machine)",
	"layout_switch":   "Next layout (herdr, terminals, focus, yours)",
	"whats_new":       "What's new",
	"check_updates":   "Check for updates",
	"update":          "Update herdr-tuios and restart (terminals keep running)",
	"feedback":        "Draft feedback",
	"window_minimize": "Minimize the window",
	"window_maximize": "Maximize the window, or back",
	"zoom_in":         "Bigger text (terminals that take it)",
	"zoom_out":        "Smaller text",
	"zoom_reset":      "Normal text size",
	"quit":            "Quit (terminals keep running)",
	"hide_others":     "Hide other apps (macOS)",
	"show_all":        "Show all apps (macOS)",
}

func init() {
	for k, v := range desktopActionTitles {
		actionTitles[k] = v
	}
}

func (m *Model) desktopAction(name string) (tea.Cmd, bool) {
	t := m.focusedTerm()
	switch name {
	case "pin_agent":
		if t != nil {
			m.setPinned(t.Address, t.Label("herdr.pinned") == "")
		}
	case "mark_unread":
		if t != nil {
			m.markUnread(t.Address)
		}
	case "keep_as_tab":
		if m.popup != nil && m.popup.peek {
			addr := m.popup.addr
			m.closePopup()
			m.keepAsTab(addr)
		}
	case "park_pane":
		if n := m.focusedNode(); n != nil {
			m.park(n.Terminal)
		}
	case "settle_tab":
		if s, tb := m.space(), m.tab(); s != nil && tb != nil {
			m.settle(s, tb)
		}
	case "unsettle_tabs":
		m.view.Settled = map[string]bool{}
		m.view.save()
	case "select_all":
		if p := m.focusedPane(); p != nil {
			lines := p.HistoryText()
			for i := range lines {
				lines[i] = strings.TrimRight(lines[i], " ")
			}
			txt := strings.TrimRight(strings.Join(lines, "\n"), "\n")
			m.flash("copied")
			return tea.SetClipboard(txt), true
		}
	case "machines":
		m.overlay = newMachines(m)
	case "new_menu":
		m.overlay = newMenu(m)
	case "whats_new":
		m.whatsNew("")
	case "check_updates":
		return m.checkUpdates(false), true
	case "update":
		m.selfUpdate()
	case "feedback":
		m.feedback()
	case "window_minimize", "window_maximize", "zoom_in", "zoom_out", "zoom_reset", "hide_others", "show_all":
		return m.windowAction(name), true
	case "quit":
		m.detachOnly = true
		return tea.Quit, true
	case "layout_switch":
		if err := m.switchLayout(""); err != nil {
			m.flash(err.Error())
		} else {
			m.flash("layout: " + m.view.Layout)
		}
	case "add_machine":
		m.overlay = newAddMachine(m)
	case "update_core":
		if s, tb := m.space(), m.tab(); s != nil && tb != nil {
			hcBin := hc.Binary() // the hc this app runs on
			if hcBin == "" {
				m.flash("hc not found")
				return nil, true
			}
			addr, err := m.runTerminal(s, tb, []string{"sh", "-c", shellJoin([]string{hcBin}) + " update; echo; echo 'press enter to close'; read _"}, m.newCwd(s),
				map[string]string{"herdr.space": "", "herdr.tab": ""})
			if err != nil {
				m.flash(err.Error())
				return nil, true
			}
			m.openPopup(addr, "80%", "60%", "update herdr-core", true)
		}
	default:
		return nil, false
	}
	return nil, true
}

// --- pins (label herdr.pinned, shared with every client) ---

func (m *Model) setPinned(addr string, on bool) {
	v := ""
	if on {
		v = "1"
	}
	if t := m.terms[addr]; t != nil {
		if t.Labels == nil {
			t.Labels = map[string]string{}
		}
		t.Labels["herdr.pinned"] = v
	}
	m.labelAsync(addr, map[string]string{"herdr.pinned": v})
}

// pinnedFirst moves pinned agents to the top, keeping the order otherwise.
func pinnedFirst(ts []*hc.Terminal) {
	sort.SliceStable(ts, func(i, j int) bool {
		return ts[i].Label("herdr.pinned") != "" && ts[j].Label("herdr.pinned") == ""
	})
}

// --- seen / unread (docs/labels.md) ---

// markUnread is the one lower write: herdr.seen = turn-1, and this screen
// won't raise it again for the same turn.
func (m *Model) markUnread(addr string) {
	t := m.terms[addr]
	if t == nil || t.Turn == 0 {
		return
	}
	m.seenSent[addr] = t.Turn
	turn := t.Turn - 1
	if t.Labels == nil {
		t.Labels = map[string]string{}
	}
	t.Labels["herdr.seen"] = itoa(turn)
	if r := m.reported[addr]; r != nil && r.state == "idle" {
		r.state = "done"
	}
	m.labelAsync(addr, map[string]string{"herdr.seen": itoa(turn)})
}

// --- sub-agents: live terminals without a pane whose parent has one ---

// subAgents lists, for each terminal shown in a pane, the agents it
// started that have no pane of their own (workers), depth first.
func (m *Model) subAgents(parent string) []*hc.Terminal {
	var out []*hc.Terminal
	for _, t := range m.terms {
		if t.State != "live" || t.Parent == nil || m.closing[t.Address] {
			continue
		}
		p := *t.Parent
		if i := strings.LastIndexByte(t.Address, '/'); i >= 0 && !strings.Contains(p, "/") {
			p = t.Address[:i+1] + p
		}
		if p != parent {
			continue
		}
		if _, _, n := m.doc.FindTerminal(t.Address); n != nil {
			continue
		}
		if isAgent(t) || m.reported[t.Address] != nil || t.Status != nil {
			out = append(out, t)
		}
		out = append(out, m.subAgents(t.Address)...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedMS < out[j].CreatedMS })
	return out
}

// peek shows a running terminal over the tab (the desktop's peek mod);
// prefix+x closes it (the terminal keeps running), keep_as_tab keeps it.
func (m *Model) peek(addr string) {
	t := m.terms[addr]
	if t == nil {
		return
	}
	m.openPopup(addr, "85%", "85%", "peek · "+m.agentName(t)+" "+addr, false)
	m.popup.peek = true
	m.markSeen(addr)
}

// keepAsTab gives a running terminal a tab of its own (terminal.keep).
func (m *Model) keepAsTab(addr string) {
	s := m.space()
	if s == nil {
		return
	}
	var nt *doc.Tab
	if err := m.mutate(func(d *doc.Document) bool {
		ds := d.Space(s.ID)
		if ds == nil {
			return false
		}
		nt = ds.NewTab("")
		return true
	}); err != nil || nt == nil {
		return
	}
	tid := nt.ID
	go func() {
		_ = m.core.Call("terminal.label", map[string]any{"terminal": addr, "labels": map[string]string{
			"herdr.space": local(s.ID), "herdr.tab": local(tid), "where": where(s, nt)}}, nil)
		_ = m.core.Call("terminal.keep", map[string]any{"terminal": addr, "keep": true}, nil)
	}()
	if t := m.terms[addr]; t != nil {
		if t.Labels == nil {
			t.Labels = map[string]string{}
		}
		t.Labels["herdr.space"], t.Labels["herdr.tab"] = local(s.ID), local(tid)
	}
	m.view.Tabs[s.ID] = tid
	m.adopt()
}

// park takes a terminal's pane away and turns core keep off; it keeps
// running (a sub-agent shows under its parent again).
func (m *Model) park(addr string) {
	m.removeTerminalFromDoc(addr)
	go func() {
		_ = m.core.Call("terminal.label", map[string]any{"terminal": addr, "labels": map[string]string{"herdr.space": "", "herdr.tab": ""}}, nil)
		_ = m.core.Call("terminal.keep", map[string]any{"terminal": addr, "keep": false}, nil)
	}()
	if t := m.terms[addr]; t != nil && t.Labels != nil {
		delete(t.Labels, "herdr.space")
		delete(t.Labels, "herdr.tab")
	}
}

// terminalAddr matches a live terminal address in terminal text: t7, or
// vps/t7 for another machine's.
var terminalAddr = regexp.MustCompile(`\b(?:[A-Za-z0-9._-]+/)?t[0-9][0-9a-z]*\b`)

func (m *Model) addressAt(line string, x int) string {
	for _, loc := range terminalAddr.FindAllStringIndex(line, -1) {
		a, b := len([]rune(line[:loc[0]])), len([]rune(line[:loc[1]]))
		if x >= a && x < b {
			if addr := line[loc[0]:loc[1]]; m.terms[addr] != nil {
				return addr
			}
		}
	}
	return ""
}

// --- settled tabs (per screen) ---

func (m *Model) settle(s *doc.Space, tb *doc.Tab) {
	if m.view.Settled == nil {
		m.view.Settled = map[string]bool{}
	}
	m.view.Settled[tb.ID] = true
	m.view.save()
	// Show a tab that's still in the lists.
	for _, o := range s.Tabs {
		if !m.view.Settled[o.ID] {
			m.switchTab(o.ID)
			return
		}
	}
}

// settledHidden says whether the tab bar leaves a tab out: settled and not
// the shown one.
func (m *Model) settledHidden(tb *doc.Tab) bool {
	cur := m.tab()
	return m.view.Settled[tb.ID] && (cur == nil || cur.ID != tb.ID)
}

// unsettleFor brings a settled tab back when an agent in it needs you.
func (m *Model) unsettleFor(addr, state string) {
	if state != "blocked" && state != "done" {
		return
	}
	if _, tb, n := m.doc.FindTerminal(addr); n != nil && m.view.Settled[tb.ID] {
		delete(m.view.Settled, tb.ID)
		m.view.save()
	}
}

// --- agent row menu (the desktop agents list's pin / unread / peek) ---

func (m *Model) agentMenu(x, y int, addr string) {
	t := m.terms[addr]
	if t == nil {
		return
	}
	pin := "Pin to the top"
	if t.Label("herdr.pinned") != "" {
		pin = "Unpin"
	}
	items := []menuItem{
		{label: pin, run: func() tea.Cmd { m.setPinned(addr, t.Label("herdr.pinned") == ""); return nil }},
		{label: "Mark unread", run: func() tea.Cmd { m.markUnread(addr); return nil }},
	}
	if _, _, n := m.doc.FindTerminal(addr); n == nil {
		items = append(items,
			menuItem{label: "Peek", run: func() tea.Cmd { m.peek(addr); return nil }},
			menuItem{label: "Keep as tab", run: func() tea.Cmd { m.keepAsTab(addr); return nil }})
	} else {
		items = append(items, menuItem{label: "Park", run: func() tea.Cmd { m.park(addr); return nil }})
	}
	m.openMenu(x, y, items)
}

// --- machines (Settings → Machines, the machine-add mod) ---

func newMachines(m *Model) overlay {
	m.loadMachines()
	var items []item
	for _, mc := range m.machines {
		name := mc.Name
		state := mc.State
		if state == "" {
			state = "connected"
		}
		items = append(items, item{label: name, right: state, run: func() tea.Cmd {
			m.overlay = newConfirm("Remove machine "+name+"?", "Its terminals keep running there; this only forgets it here.", func() {
				_ = m.core.Call("machine.rm", map[string]any{"machine": name}, nil)
				m.loadMachines()
			})
			return nil
		}})
	}
	items = append(items, item{label: "+ Add a machine", run: func() tea.Cmd { m.overlay = newAddMachine(m); return nil }})
	return newList("Machines", items)
}

// newAddMachine is the desktop's machine-add: the Hosts in ~/.ssh/config
// (and the files it includes) to pick from, or a typed target. Hosts that
// need an answer (a password, a new host key, installing herdr-core there)
// get a terminal running `hc machine add` to answer it in.
func newAddMachine(m *Model) overlay {
	m.loadMachines()
	home, _ := os.UserHomeDir()
	var items []item
	for _, h := range sshHosts(filepath.Join(home, ".ssh", "config"), nil, 0) {
		if m.machineAdded(h.alias) {
			continue
		}
		alias := h.alias
		items = append(items, item{label: alias, right: strings.Trim(h.user+"@"+h.hostname, "@"), run: func() tea.Cmd { m.addMachine(alias); return nil }})
	}
	items = append(items, item{label: "Type how ssh reaches it…", run: func() tea.Cmd {
		m.overlay = newPrompt("add machine (how ssh reaches it: host, user@ip, user@ip:port)", "", m.addMachine)
		return nil
	}})
	return newList("Add a machine (ssh)", items)
}

func (m *Model) machineAdded(target string) bool {
	for _, mc := range m.machines {
		if mc.Target == target || mc.Name == target || mc.Host == target {
			return true
		}
	}
	return false
}

func (m *Model) addMachine(target string) {
	target = strings.TrimSpace(target)
	if target == "" {
		return
	}
	m.flash("adding " + target + "…")
	go func() {
		err := m.core.Call("machine.add", map[string]any{"target": target}, nil)
		m.post(machineAddedMsg{target, err})
	}()
}

type machineAddedMsg struct {
	target string
	err    error
}

var needsAnswerRe = regexp.MustCompile(`(?i)password|passphrase|host key|permission denied|login|not installed|too old`)

// needsAnswer: adding stopped on something a person has to answer.
func needsAnswer(err error) bool {
	var e *hc.RPCError
	if errors.As(err, &e) {
		switch e.Data.Kind {
		case "hc_missing", "incompatible", "login_needed", "auth_failed", "host_key":
			return true
		}
	}
	return needsAnswerRe.MatchString(err.Error())
}

func (m *Model) onMachineAdded(msg machineAddedMsg) {
	if msg.err != nil && needsAnswer(msg.err) {
		s, tb := m.space(), m.tab()
		if s != nil && tb != nil {
			addr, err := m.runTerminal(s, tb, []string{hc.Binary(), "machine", "add", msg.target}, "", map[string]string{"herdr.space": "", "herdr.tab": ""})
			if err == nil {
				m.openPopup(addr, "80%", "60%", "add "+msg.target+": answer here", true)
				m.popup.onClose = func() {
					m.loadMachines()
					if m.machineAdded(msg.target) {
						m.machineReady(msg.target)
					}
				}
				return
			}
		}
	}
	if msg.err != nil {
		m.flash("machine " + msg.target + ": " + msg.err.Error())
		return
	}
	m.loadMachines()
	m.machineReady(msg.target)
}

// machineReady loads a new machine's spaces and says what it still needs:
// a Mac asks on its own screen before agents read Desktop / Documents /
// Downloads; a Linux box without linger ends programs at logout.
func (m *Model) machineReady(target string) {
	for _, n := range m.machineNames() {
		if n != "" {
			m.fetchDocAsync(n)
		}
	}
	var mc machineInfo
	for _, x := range m.machines {
		if x.Target == target || x.Name == target || x.Host == target {
			mc = x
		}
	}
	var notes []string
	if mc.KeepsRunning != nil && !*mc.KeepsRunning {
		notes = append(notes, "## Agents on "+mc.Name+" stop when you disconnect",
			"The server ends your programs when your last login closes. Run this on "+mc.Name+" once:",
			"  sudo loginctl enable-linger -- "+orDefault(mc.LingerUser, "<user>"), "")
	}
	if mc.Name != "" {
		var res struct {
			Stdout string `json:"stdout"`
		}
		if m.core.Call("machine.exec", map[string]any{"on": mc.Name, "line": `uname; command -v herdr-core || echo "$HOME/.local/bin/herdr-core"`}, &res) == nil {
			b, _ := base64.StdEncoding.DecodeString(res.Stdout)
			if out := strings.Fields(string(b)); len(out) == 2 && out[0] == "Darwin" {
				notes = append(notes, "## "+mc.Name+" is a Mac: allow its folders once",
					"macOS asks on the Mac's own screen before an agent reads Desktop, Documents or Downloads, and waits until someone answers. Give herdr-core Full Disk Access there (System Settings → Privacy & Security → Full Disk Access, press + and pick):",
					"  "+out[1])
			}
		}
	}
	if len(notes) > 0 {
		m.overlay = &textOverlay{title: "machine added: " + orDefault(mc.Name, target), lines: notes}
		return
	}
	m.flash("machine added: " + target)
}

// subAgentRow draws a worker under its parent agent in the sidebar.
func (m *Model) subAgentRow(buf uv.Screen, y, sw int, t *hc.Terminal, depth int) {
	th := &m.theme
	st := m.stateOf(t)
	x := 1 + 2*depth
	x += text(buf, x, y, sw-x, "└ ", uv.Style{Fg: th.Overlay0})
	x += text(buf, x, y, sw-x, stateGlyph(st, m.cfg.UI.StatusIndicators)+" ", uv.Style{Fg: th.stateColor(st)})
	x += text(buf, x, y, sw-x, m.agentName(t), uv.Style{Fg: th.Subtext0})
	text(buf, x, y, sw-x, " "+t.Address, uv.Style{Fg: th.Overlay0})
}

// lastErr is the last flashed error, for an API reply (": msg" or "").
func (m *Model) lastErr() string {
	if m.errText == "" {
		return ""
	}
	return ": " + m.errText
}

// rootPaneInfo is a new tab's first pane for an API reply (nil if its
// terminal didn't start, instead of a crash).
func (m *Model) rootPaneInfo(s *doc.Space, t *doc.Tab) any {
	if ps := t.Root.Panes(); len(ps) > 0 {
		return m.paneInfo(s, t, ps[0])
	}
	return nil
}

// newSpaceHere makes a space from keys or clicks on the focused space's
// machine (desktop space.new), in its home there; locally in the start folder.
func (m *Model) newSpaceHere(name string) {
	mach := ""
	if s := m.space(); s != nil {
		mach = m.machineOf(s.ID)
	}
	if mach == "" {
		m.newSpace(name, m.startDir)
		return
	}
	m.onMachine = mach
	defer func() { m.onMachine = "" }()
	m.newSpace(name, m.remoteHome(mach))
}

// --- drag to reorder spaces and tabs ---

type dragItem struct {
	kind, id string
	moved    bool
	x, y     int // where it was pressed
}

var itemDrag *dragItem

func (m *Model) dragItem(x, y int) {
	g := &m.geo
	switch itemDrag.kind {
	case "space":
		for _, h := range g.spaceRows {
			if !in(h, x, y) || h.id == itemDrag.id {
				continue
			}
			from, to := -1, -1
			for i, s := range m.doc.Spaces {
				switch s.ID {
				case itemDrag.id:
					from = i
				case h.id:
					to = i
				}
			}
			if from < 0 || to < 0 {
				return
			}
			if to > from {
				to++ // insert after the row it's dragged onto
			}
			m.moveSpaces([]string{itemDrag.id}, to)
			itemDrag.moved = true
			return
		}
	case "tab": // herdr: a drag starts after one cell and drops on release
		if max(abs(x-itemDrag.x), abs(y-itemDrag.y)) >= 1 {
			if _, ok := m.tabDropIndex(x, y); ok {
				itemDrag.moved = true
			}
		}
	}
}

// tabDropIndex is herdr's tab_drop_index_at: the insert position for a
// drop at x on the tab row, by the tabs' midpoints.
func (m *Model) tabDropIndex(x, y int) (int, bool) {
	s := m.space()
	g := &m.geo
	if s == nil || len(g.tabHits) == 0 || y != g.tabBarY {
		return 0, false
	}
	first, last := g.tabHits[0], g.tabHits[len(g.tabHits)-1]
	fi, li := indexTab(s, first.id), indexTab(s, last.id)
	if x <= first.x0 {
		return fi, true
	}
	if x >= last.x1 {
		return li + 1, true
	}
	for _, h := range g.tabHits {
		i := indexTab(s, h.id)
		if x < h.x0+(h.x1-h.x0)/2 {
			return i, true
		}
		if x < h.x1 {
			return i + 1, true
		}
	}
	return li + 1, true
}

// moveTabInsert is herdr's move_tab: insert before position at.
func (m *Model) moveTabInsert(spaceID, tabID string, at int) {
	s := m.doc.Space(spaceID)
	if s == nil {
		return
	}
	src := indexTab(s, tabID)
	if src < 0 || at > len(s.Tabs) {
		return
	}
	to := at
	if src < at {
		to = at - 1
	}
	m.moveTabTo(spaceID, tabID, min(to, len(s.Tabs)-1))
}

// moveTabTo puts a tab at position j of its space.
func (m *Model) moveTabTo(spaceID, tabID string, j int) {
	_ = m.mutate(func(d *doc.Document) bool {
		ds := d.Space(spaceID)
		if ds == nil {
			return false
		}
		i := indexTab(ds, tabID)
		if i < 0 || j < 0 || j >= len(ds.Tabs) || i == j {
			return false
		}
		t := ds.Tabs[i]
		ds.Tabs = append(ds.Tabs[:i], ds.Tabs[i+1:]...)
		ds.Tabs = append(ds.Tabs[:j], append([]*doc.Tab{t}, ds.Tabs[j:]...)...)
		return true
	})
	m.relabelWhere(spaceID)
}

// --- the desktop's New menu and space.new / tab.new with an agent ---

// startablePrograms are the agents the New menu offers (the desktop's
// programs.json "run"), shown when installed here.
var startablePrograms = []struct {
	name, title string
	run         []string
}{
	{"claude", "Claude Code", []string{"claude"}}, {"codex", "Codex", []string{"codex"}},
	{"opencode", "OpenCode", []string{"opencode"}}, {"gemini", "Gemini", []string{"gemini"}},
	{"amp", "Amp", []string{"amp"}}, {"cursor", "Cursor", []string{"cursor-agent"}},
	{"copilot", "Copilot", []string{"copilot"}}, {"qwen", "Qwen Code", []string{"qwen"}},
	{"crush", "Crush", []string{"crush"}}, {"droid", "Droid", []string{"droid"}},
	{"pi", "Pi", []string{"pi"}}, {"kimi", "Kimi", []string{"kimi"}}, {"grok", "Grok", []string{"grok"}},
}

func newMenu(m *Model) overlay {
	items := []item{{label: "Terminal", right: m.keys.keySpec("new_tab"), run: func() tea.Cmd { m.newTab(""); return nil }}}
	n := 0
	for _, p := range startablePrograms {
		if _, err := exec.LookPath(p.run[0]); err != nil {
			continue
		}
		n++
		argv := p.run
		items = append(items, item{label: "Start " + p.title, right: fmt.Sprint(n), run: func() tea.Cmd { m.newTabArgv("", argv); return nil }})
	}
	items = append(items,
		item{label: "New space", right: m.keys.keySpec("new_workspace"), run: func() tea.Cmd { m.newSpaceHere(""); return nil }},
		item{label: "New worktree…", run: func() tea.Cmd { return m.action("new_worktree", 0) }},
		item{label: "Open worktree…", run: func() tea.Cmd { return m.action("open_worktree", 0) }},
		item{label: "Add a machine…", run: func() tea.Cmd { m.overlay = newAddMachine(m); return nil }})
	return newList("New", items)
}

// sendTask types an agent's first message once it has started (the
// desktop's task argument).
func (m *Model) sendTask(addr, task string) {
	if addr == "" || task == "" {
		return
	}
	go func() {
		time.Sleep(1500 * time.Millisecond)
		_ = m.core.Call("terminal.send", map[string]any{"terminal": addr, "text": task}, nil)
	}()
}

// terminalOfNode is the terminal a node id in the shown tab runs.
func (m *Model) terminalOfNode(id string) string {
	if t := m.tab(); t != nil {
		if n := t.Root.Find(id); n != nil {
			return n.Terminal
		}
	}
	return ""
}
