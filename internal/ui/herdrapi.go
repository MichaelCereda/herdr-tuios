package ui

// herdr's socket API (protocol 22, herdr 0.9.5), spoken by herdr-tuios: one
// JSON request per line {id, method, params}, one reply {id, result:{type,
// …}} or {id, error:{code, message}}; subscriptions then push bare event
// envelopes {event, data}. herdr's own CLI, its plugins and its agent
// integrations work against this socket unchanged (HERDR_SOCKET_PATH).
//
// Ids: workspaces, tabs and panes keep this app's ids (spaces, tabs, and
// terminal addresses for panes), and herdr's positional forms are accepted
// too: w2, w2:t1, w2:p3.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MichaelCereda/herdr-tuios/internal/doc"
	"github.com/MichaelCereda/herdr-tuios/internal/hc"
)

const herdrProtocol = 22

// apiErr is a herdr error body.
type apiErr struct{ code, msg string }

func (e apiErr) Error() string { return e.msg }

func notFound(what string) error   { return apiErr{"not_found", what + " not found"} }
func badParams(msg string) error   { return apiErr{"invalid_params", msg} }
func unsupported(msg string) error { return apiErr{"unsupported", msg} }
func res(typ string, kv ...any) map[string]any {
	m := map[string]any{"type": typ}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	return m
}

// --- id resolution ---

func (m *Model) wsByID(id string) (*doc.Space, int) {
	for i, s := range m.doc.Spaces {
		if s.ID == id || fmt.Sprintf("w%d", i+1) == id {
			return s, i
		}
	}
	return nil, -1
}

func (m *Model) tabByID(id string) (*doc.Space, *doc.Tab) {
	for i, s := range m.doc.Spaces {
		for j, t := range s.Tabs {
			if t.ID == id || fmt.Sprintf("w%d:t%d", i+1, j+1) == id {
				return s, t
			}
		}
	}
	return nil, nil
}

// paneByID finds a pane by terminal address, node id or herdr's wN:pK.
func (m *Model) paneByID(id string) (*doc.Space, *doc.Tab, *doc.Node) {
	if id == "" || id == "current" {
		if n := m.focusedNode(); n != nil {
			return m.space(), m.tab(), n
		}
		return nil, nil, nil
	}
	if s, t, n := m.doc.FindTerminal(id); n != nil {
		return s, t, n
	}
	for i, s := range m.doc.Spaces {
		k := 0
		for _, t := range s.Tabs {
			for _, n := range t.Root.Panes() {
				k++
				if n.ID == id || fmt.Sprintf("w%d:p%d", i+1, k) == id {
					return s, t, n
				}
			}
		}
	}
	return nil, nil, nil
}

func (m *Model) mustPane(p params, key string) (*doc.Space, *doc.Tab, *doc.Node, error) {
	id := p.s(key)
	s, t, n := m.paneByID(id)
	if n == nil {
		return nil, nil, nil, notFound("pane " + id)
	}
	return s, t, n, nil
}

// agentTarget finds an agent by pane id, pane name or agent name.
func (m *Model) agentTarget(target string) (*doc.Space, *doc.Tab, *doc.Node, error) {
	if s, t, n := m.paneByID(target); n != nil {
		return s, t, n, nil
	}
	for _, a := range m.agentList() {
		s, t, n := m.doc.FindTerminal(a.Address)
		if n != nil && (n.Title == target || m.agentName(a) == target) {
			return s, t, n, nil
		}
	}
	return nil, nil, nil, notFound("agent " + target)
}

// --- info objects ---

func apiState(st string) string {
	if st == "" {
		return "unknown"
	}
	return st
}

func (m *Model) wsInfo(s *doc.Space) map[string]any {
	_, i := m.wsByID(s.ID)
	panes := 0
	for _, t := range s.Tabs {
		panes += len(t.Root.Panes())
	}
	active := ""
	if t := s.Tab(m.view.Tabs[s.ID]); t != nil {
		active = t.ID
	} else if len(s.Tabs) > 0 {
		active = s.Tabs[0].ID
	}
	out := map[string]any{"workspace_id": s.ID, "number": i + 1, "label": spaceName(s), "focused": s.ID == m.view.Active,
		"pane_count": panes, "tab_count": len(s.Tabs), "active_tab_id": active, "agent_status": apiState(m.spaceState(s))}
	if tok := m.meta[s.ID]; len(tok) > 0 {
		out["tokens"] = tok
	}
	if c := m.checkoutNow(s.Folder); c.main != "" {
		out["worktree"] = map[string]any{"checkout_path": c.top, "is_linked_worktree": c.main != c.top, "repo_key": c.main,
			"repo_name": baseName(c.main), "repo_root": c.main}
	}
	return out
}

func baseName(p string) string {
	p = strings.TrimRight(p, "/")
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[i+1:]
	}
	return p
}

func (m *Model) tabInfo(s *doc.Space, t *doc.Tab) map[string]any {
	cur := m.tab()
	return map[string]any{"tab_id": t.ID, "workspace_id": s.ID, "number": indexTab(s, t.ID) + 1, "label": tabLabel(s, t),
		"focused": s.ID == m.view.Active && cur != nil && cur.ID == t.ID, "pane_count": len(t.Root.Panes()),
		"agent_status": apiState(m.tabState(t))}
}

func (m *Model) paneInfo(s *doc.Space, t *doc.Tab, n *doc.Node) map[string]any {
	fn := m.focusedNode()
	out := map[string]any{"pane_id": n.Terminal, "terminal_id": n.Terminal, "workspace_id": s.ID, "tab_id": t.ID,
		"focused": fn != nil && fn.ID == n.ID && s.ID == m.view.Active, "revision": 0, "agent_status": "unknown"}
	if n.Title != "" {
		out["label"] = n.Title
	}
	if term := m.terms[n.Terminal]; term != nil {
		out["agent_status"] = apiState(m.stateOf(term))
		out["cwd"] = term.Cwd
		out["foreground_cwd"] = term.Folder()
		if isAgent(term) || m.reported[n.Terminal] != nil {
			out["agent"] = m.agentName(term)
		}
		if term.Title != "" {
			out["terminal_title"] = term.Title
			out["terminal_title_stripped"] = stripTitle(term.Title)
		}
		if term.Status != nil && term.Status.Title != "" {
			out["title"] = term.Status.Title
		}
		out["revision"] = term.Turn
	}
	if r := m.reported[n.Terminal]; r != nil {
		out["agent"] = r.agent
		if r.session != nil {
			out["agent_session"] = r.session
		}
	}
	if tok := m.meta[n.Terminal]; len(tok) > 0 {
		out["tokens"] = tok
	}
	if p := m.panes[n.Terminal]; p != nil {
		_, rows := p.Size()
		out["scroll"] = map[string]any{"max_offset_from_bottom": p.ScrollbackLen(), "offset_from_bottom": p.ScrollOffset(), "viewport_rows": rows}
	} else {
		rows := 0
		if term := m.terms[n.Terminal]; term != nil {
			rows = term.Rows
		}
		out["scroll"] = map[string]any{"max_offset_from_bottom": 0, "offset_from_bottom": 0, "viewport_rows": rows}
	}
	return out
}

func (m *Model) agentInfo(s *doc.Space, t *doc.Tab, n *doc.Node) map[string]any {
	out := m.paneInfo(s, t, n)
	if n.Title != "" {
		out["name"] = n.Title
	}
	out["interactive_ready"] = out["agent_status"] != "working"
	out["state_change_seq"] = out["revision"]
	if out["agent_status"] == "done" || out["agent_status"] == "idle" {
		out["completion_seq"] = out["revision"]
	}
	return out
}

// layoutSnapshot is a tab's pane rectangles and splits.
func (m *Model) layoutSnapshot(s *doc.Space, t *doc.Tab) map[string]any {
	area := m.geo.paneArea
	if area.W <= 0 {
		area = doc.Rect{W: 120, H: 40}
	}
	rects := map[string]doc.Rect{}
	var divs []doc.Divider
	zoomed := m.view.Zoom[t.ID]
	fid := m.view.Focus[t.ID]
	if zoomed && t.Root.Find(fid) != nil {
		rects[fid] = area
	} else {
		t.Root.Layout(area, rects, &divs)
	}
	rect := func(r doc.Rect) map[string]any {
		return map[string]any{"x": r.X, "y": r.Y, "width": r.W, "height": r.H}
	}
	var panes []any
	focused := ""
	for _, n := range t.Root.Panes() {
		r, ok := rects[n.ID]
		if !ok {
			continue
		}
		isF := n.ID == fid
		if isF {
			focused = n.Terminal
		}
		panes = append(panes, map[string]any{"pane_id": n.Terminal, "focused": isF, "rect": rect(r)})
	}
	if focused == "" {
		if ps := t.Root.Panes(); len(ps) > 0 {
			focused = ps[0].Terminal
		}
	}
	var splits []any
	for _, d := range divs {
		parent := t.Root.Find(d.Parent)
		if parent == nil {
			continue
		}
		var before, sum float64
		for i, c := range parent.Children {
			w := c.Weight
			if w <= 0 {
				w = 1
			}
			if i <= d.Index {
				before += w
			}
			sum += w
		}
		dir := "down"
		if d.Vertical {
			dir = "right"
		}
		splits = append(splits, map[string]any{"id": fmt.Sprintf("%s:%d", d.Parent, d.Index), "direction": dir, "ratio": before / sum, "rect": rect(d.Rect)})
	}
	if panes == nil {
		panes = []any{}
	}
	if splits == nil {
		splits = []any{}
	}
	return map[string]any{"workspace_id": s.ID, "tab_id": t.ID, "area": rect(area), "focused_pane_id": focused,
		"panes": panes, "splits": splits, "zoomed": zoomed}
}

// layoutNode describes our n-ary tree as herdr's binary one.
func (m *Model) layoutNode(n *doc.Node) map[string]any {
	if n.Type == doc.Block {
		out := map[string]any{"type": "pane", "pane_id": n.Terminal}
		if n.Title != "" {
			out["label"] = n.Title
		}
		if t := m.terms[n.Terminal]; t != nil {
			out["cwd"] = t.Folder()
		}
		return out
	}
	kids := n.Children
	if len(kids) == 0 {
		return map[string]any{"type": "pane"}
	}
	if len(kids) == 1 {
		return m.layoutNode(kids[0])
	}
	dir := "right"
	if n.Type == doc.Column {
		dir = "down"
	}
	var sum float64
	for _, c := range kids {
		sum += weightOf(c)
	}
	rest := &doc.Node{ID: n.ID, Type: n.Type, Children: kids[1:]}
	return map[string]any{"type": "split", "direction": dir, "ratio": weightOf(kids[0]) / sum,
		"first": m.layoutNode(kids[0]), "second": m.layoutNode(rest)}
}

func weightOf(n *doc.Node) float64 {
	if n.Weight <= 0 {
		return 1
	}
	return n.Weight
}

func (m *Model) layoutDescription(s *doc.Space, t *doc.Tab) map[string]any {
	snap := m.layoutSnapshot(s, t)
	return map[string]any{"workspace_id": s.ID, "tab_id": t.ID, "focused_pane_id": snap["focused_pane_id"],
		"zoomed": snap["zoomed"], "root": m.layoutNode(t.Root)}
}

// --- reported agent state (pane.report_agent from integrations) ---

type reportedAgent struct {
	agent, state, message, source string
	session                       map[string]any
}

// --- the dispatcher (runs in the UI loop) ---

func (m *Model) api(method string, p params) (map[string]any, tea.Cmd, error) {
	switch method {
	case "ping":
		return res("pong", "version", "herdr-tuios "+Version, "protocol", herdrProtocol,
			"capabilities", map[string]any{"live_handoff": false, "detached_server_daemon": true, "health_check": true}), nil, nil
	case "session.snapshot":
		return res("session_snapshot", "snapshot", m.snapshot()), nil, nil

	// --- workspaces ---
	case "workspace.list":
		out := []any{}
		for _, s := range m.doc.Spaces {
			out = append(out, m.wsInfo(s))
		}
		return res("workspace_list", "workspaces", out), nil, nil
	case "workspace.get":
		s, _ := m.wsByID(p.s("workspace_id"))
		if s == nil {
			return nil, nil, notFound("workspace " + p.s("workspace_id"))
		}
		return res("workspace_info", "workspace", m.wsInfo(s)), nil, nil
	case "workspace.create":
		cwd := expandHome(p.s("cwd"))
		if src, _ := m.wsByID(p.s("source_workspace_id")); src != nil && cwd == "" {
			cwd = src.Folder
		}
		if cwd == "" && p.s("machine") == "" {
			cwd = m.startDir
		}
		prev := m.view.Active
		if mach := p.s("machine"); mach != "" {
			known := func() bool {
				for _, n := range m.machineNames() {
					if n == mach {
						return true
					}
				}
				return false
			}
			if !known() {
				m.loadMachines() // added since we started
				if !known() {
					return nil, nil, apiErr{"machine_not_found", "no machine named " + mach}
				}
				m.fetchDocAsync(mach)
			}
			if cwd == "" { // desktop: a machine's terminals start in its home
				cwd = m.remoteHome(mach)
			}
		}
		m.onMachine = p.s("machine")
		m.newSpaceEnv(p.s("label"), cwd, envOf(p))
		m.onMachine = ""
		s := m.doc.Space(m.view.Active)
		if s == nil || m.view.Active == prev {
			return nil, nil, apiErr{"internal", "workspace was not created"}
		}
		if !p.b("focus", true) && prev != "" {
			m.view.Active = prev
		}
		t := s.Tabs[0]
		if len(t.Root.Panes()) == 0 { // its terminal didn't start: don't leave an empty space
			m.closeSpace(s.ID)
			m.view.Active = prev
			return nil, nil, apiErr{"internal", "the workspace's terminal did not start" + m.lastErr()}
		}
		return res("workspace_created", "workspace", m.wsInfo(s), "tab", m.tabInfo(s, t), "root_pane", m.rootPaneInfo(s, t)), nil, nil
	case "workspace.focus":
		s, _ := m.wsByID(p.s("workspace_id"))
		if s == nil {
			return nil, nil, notFound("workspace")
		}
		m.switchSpace(s.ID)
		return res("workspace_info", "workspace", m.wsInfo(s)), nil, nil
	case "workspace.rename":
		s, _ := m.wsByID(p.s("workspace_id"))
		if s == nil {
			return nil, nil, notFound("workspace")
		}
		m.renameSpace(s.ID, p.s("label"))
		m.publish("workspace_renamed", "workspace_id", s.ID, "label", p.s("label"))
		return res("workspace_info", "workspace", m.wsInfo(m.doc.Space(s.ID))), nil, nil
	case "workspace.close":
		s, _ := m.wsByID(p.s("workspace_id"))
		if s == nil {
			return nil, nil, notFound("workspace")
		}
		ids := []string{s.ID}
		if p.b("close_group", false) {
			for _, r := range m.sidebarSpaces() {
				if r.child && m.worktreeMain(r.s.Folder) == s.Folder {
					ids = append(ids, r.s.ID)
				}
			}
		}
		for _, id := range ids {
			m.closeSpace(id)
		}
		return res("ok"), nil, nil
	case "workspace.move":
		s, _ := m.wsByID(p.s("workspace_id"))
		if s == nil {
			return nil, nil, notFound("workspace")
		}
		idx := p.n("insert_index", 0)
		m.moveSpaces([]string{s.ID}, idx)
		return res("workspace_info", "workspace", m.wsInfo(m.doc.Space(s.ID))), nil, nil
	case "workspace.move_block":
		raw, _ := p["workspace_ids"].([]any)
		var ids []string
		for _, x := range raw {
			if s, _ := m.wsByID(fmt.Sprint(x)); s != nil {
				ids = append(ids, s.ID)
			}
		}
		idx := len(m.doc.Spaces)
		if b, i := m.wsByID(p.s("before_workspace_id")); b != nil {
			idx = i
		}
		m.moveSpaces(ids, idx)
		return res("ok"), nil, nil
	case "workspace.report_metadata":
		s, _ := m.wsByID(p.s("workspace_id"))
		if s == nil {
			return nil, nil, notFound("workspace")
		}
		m.reportTokens(s.ID, p)
		return res("workspace_info", "workspace", m.wsInfo(s)), nil, nil

	// --- worktrees ---
	case "worktree.list":
		repo, src := m.repoFor(p)
		if repo == "" {
			return nil, nil, apiErr{"not_a_repository", "not in a git repository"}
		}
		var list []any
		for _, w := range listWorktrees(repo) {
			list = append(list, m.worktreeInfo(repo, w))
		}
		if list == nil {
			list = []any{}
		}
		srcWs := map[string]any{"repo_key": repo, "repo_name": baseName(repo), "repo_root": repo, "source_checkout_path": src, "source_workspace_id": nil}
		for _, s := range m.doc.Spaces {
			if s.Folder == src || s.Folder == repo {
				srcWs["source_workspace_id"] = s.ID
				break
			}
		}
		return res("worktree_list", "source", srcWs,
			"worktrees", list), nil, nil
	case "worktree.create":
		repo, _ := m.repoFor(p)
		if repo == "" {
			return nil, nil, apiErr{"not_a_repository", "not in a git repository"}
		}
		branch := p.s("branch")
		if branch == "" {
			branch = "herdr-" + time.Now().Format("20060102-150405")
		}
		path := expandHome(p.s("path"))
		if path == "" {
			path = m.worktreeDir() + "/" + baseName(repo) + "/" + slugRe.ReplaceAllString(branch, "-")
		}
		base := p.s("base")
		if base == "" {
			base = "HEAD"
		}
		exists := exec.Command("git", "-C", repo, "show-ref", "--verify", "--quiet", "refs/heads/"+branch).Run() == nil
		args := []string{"-C", repo, "worktree", "add"}
		if exists {
			args = append(args, path, branch)
		} else {
			args = append(args, "-b", branch, path, base)
		}
		_ = os.MkdirAll(dirOf(path), 0o755)
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			return nil, nil, apiErr{"git_failed", strings.TrimSpace(string(out))}
		}
		prev := m.view.Active
		m.newSpace(p.s("label"), path)
		s := m.doc.Space(m.view.Active)
		if !p.b("focus", true) {
			m.view.Active = prev
		}
		t := s.Tabs[0]
		wt := m.worktreeInfo(repo, worktreeInfo{path: path, branch: branch})
		m.publish("worktree_created", "workspace", m.wsInfo(s), "worktree", wt)
		return res("worktree_created", "workspace", m.wsInfo(s), "tab", m.tabInfo(s, t), "root_pane", m.rootPaneInfo(s, t), "worktree", wt), nil, nil
	case "worktree.open":
		repo, _ := m.repoFor(p)
		if repo == "" {
			return nil, nil, apiErr{"not_a_repository", "not in a git repository"}
		}
		var target *worktreeInfo
		for _, w := range listWorktrees(repo) {
			w := w
			if (p.s("path") != "" && w.path == expandHome(p.s("path"))) || (p.s("branch") != "" && w.branch == p.s("branch")) {
				target = &w
			}
		}
		if target == nil {
			return nil, nil, notFound("worktree")
		}
		already := false
		var s *doc.Space
		for _, x := range m.doc.Spaces {
			if x.Folder == target.path {
				s, already = x, true
			}
		}
		if s == nil {
			m.newSpace(p.s("label"), target.path)
			s = m.doc.Space(m.view.Active)
		} else if p.b("focus", true) {
			m.switchSpace(s.ID)
		}
		t := s.Tabs[0]
		wt := m.worktreeInfo(repo, *target)
		m.publish("worktree_opened", "workspace", m.wsInfo(s), "worktree", wt, "already_open", already)
		return res("worktree_opened", "already_open", already, "workspace", m.wsInfo(s), "tab", m.tabInfo(s, t), "root_pane", m.rootPaneInfo(s, t), "worktree", wt), nil, nil
	case "worktree.remove":
		s, _ := m.wsByID(p.s("workspace_id"))
		if s == nil {
			return nil, nil, notFound("workspace")
		}
		main, top, ok := repoOf(s.Folder)
		if !ok || main == top {
			return nil, nil, apiErr{"not_a_worktree", "that space is not a linked worktree"}
		}
		args := []string{"-C", main, "worktree", "remove"}
		if p.b("force", false) {
			args = append(args, "--force")
		}
		m.closeSpace(s.ID)
		if out, err := exec.Command("git", append(args, top)...).CombinedOutput(); err != nil {
			return nil, nil, apiErr{"git_failed", strings.TrimSpace(string(out))}
		}
		return res("worktree_removed", "workspace_id", s.ID, "path", top, "forced", p.b("force", false)), nil, nil

	// --- tabs ---
	case "tab.list":
		out := []any{}
		for _, s := range m.doc.Spaces {
			if w := p.s("workspace_id"); w != "" {
				if ws, _ := m.wsByID(w); ws == nil || ws.ID != s.ID {
					continue
				}
			}
			for _, t := range s.Tabs {
				out = append(out, m.tabInfo(s, t))
			}
		}
		return res("tab_list", "tabs", out), nil, nil
	case "tab.get":
		s, t := m.tabByID(p.s("tab_id"))
		if t == nil {
			return nil, nil, notFound("tab")
		}
		return res("tab_info", "tab", m.tabInfo(s, t)), nil, nil
	case "tab.create":
		if w := p.s("workspace_id"); w != "" {
			s, _ := m.wsByID(w)
			if s == nil {
				return nil, nil, notFound("workspace")
			}
			m.switchSpace(s.ID)
		}
		s := m.space()
		if s == nil {
			return nil, nil, notFound("workspace")
		}
		prev := m.view.Tabs[s.ID]
		cwd := expandHome(p.s("cwd"))
		if cwd == "" {
			cwd = m.newCwd(s)
		}
		var nt *doc.Tab
		_ = m.mutate(func(d *doc.Document) bool {
			if ds := d.Space(s.ID); ds != nil {
				nt = ds.NewTab(p.s("label"))
				return true
			}
			return false
		})
		if nt == nil {
			return nil, nil, apiErr{"internal", "could not add a tab"}
		}
		m.view.Tabs[s.ID] = nt.ID
		m.addPaneEnv(s.ID, nt.ID, "", doc.Row, nil, cwd, envOf(p))
		if !p.b("focus", true) && prev != "" {
			m.view.Tabs[s.ID] = prev
		}
		s, t := m.tabByID(nt.ID)
		m.publish("tab_created", "tab", m.tabInfo(s, t))
		return res("tab_created", "tab", m.tabInfo(s, t), "root_pane", m.rootPaneInfo(s, t)), nil, nil
	case "tab.focus":
		s, t := m.tabByID(p.s("tab_id"))
		if t == nil {
			return nil, nil, notFound("tab")
		}
		m.switchSpace(s.ID)
		m.switchTab(t.ID)
		return res("tab_info", "tab", m.tabInfo(s, t)), nil, nil
	case "tab.rename":
		s, t := m.tabByID(p.s("tab_id"))
		if t == nil {
			return nil, nil, notFound("tab")
		}
		m.renameTab(t.ID, p.s("label"))
		m.publish("tab_renamed", "tab_id", t.ID, "workspace_id", s.ID, "label", p.s("label"))
		s, t = m.tabByID(t.ID)
		return res("tab_info", "tab", m.tabInfo(s, t)), nil, nil
	case "tab.close":
		_, t := m.tabByID(p.s("tab_id"))
		if t == nil {
			return nil, nil, notFound("tab")
		}
		m.closeTab(t.ID)
		return res("ok"), nil, nil
	case "tab.move":
		s, t := m.tabByID(p.s("tab_id"))
		if t == nil {
			return nil, nil, notFound("tab")
		}
		idx := p.n("insert_index", 0)
		_ = m.mutate(func(d *doc.Document) bool {
			ds := d.Space(s.ID)
			if ds == nil {
				return false
			}
			i := indexTab(ds, t.ID)
			tab := ds.Tabs[i]
			ds.Tabs = append(ds.Tabs[:i], ds.Tabs[i+1:]...)
			idx = min(max(idx, 0), len(ds.Tabs))
			ds.Tabs = append(ds.Tabs[:idx], append([]*doc.Tab{tab}, ds.Tabs[idx:]...)...)
			return true
		})
		m.relabelWhere(s.ID)
		s, t = m.tabByID(t.ID)
		return res("tab_info", "tab", m.tabInfo(s, t)), nil, nil

	// --- panes ---
	case "pane.list":
		out := []any{}
		ws := p.s("workspace_id")
		for _, s := range m.doc.Spaces {
			if ws != "" {
				if x, _ := m.wsByID(ws); x == nil || x.ID != s.ID {
					continue
				}
			}
			for _, t := range s.Tabs {
				for _, n := range t.Root.Panes() {
					out = append(out, m.paneInfo(s, t, n))
				}
			}
		}
		return res("pane_list", "panes", out), nil, nil
	case "pane.get":
		s, t, n, err := m.mustPane(p, "pane_id")
		if err != nil {
			return nil, nil, err
		}
		return res("pane_info", "pane", m.paneInfo(s, t, n)), nil, nil
	case "pane.current":
		id := p.s("caller_pane_id")
		s, t, n := m.paneByID(id)
		if n == nil {
			return nil, nil, notFound("pane")
		}
		return res("pane_current", "pane", m.paneInfo(s, t, n)), nil, nil
	case "pane.split":
		id := p.s("target_pane_id")
		if id == "" {
			id = p.s("pane_id")
		}
		s, t, n := m.paneByID(id)
		if n == nil {
			return nil, nil, notFound("pane " + id)
		}
		axis := doc.Row
		if p.s("direction") == "down" {
			axis = doc.Column
		}
		cwd := expandHome(p.s("cwd"))
		if cwd == "" {
			if term := m.terms[n.Terminal]; term != nil {
				cwd = term.Folder()
			}
		}
		var argv []string
		if c := p.s("command"); c != "" {
			argv = []string{"sh", "-c", c}
		}
		prev := m.view.Focus[t.ID]
		nid := m.addPaneEnv(s.ID, t.ID, n.ID, axis, argv, cwd, envOf(p))
		if r, ok := p["ratio"].(float64); ok {
			m.setRatioOf(t.ID, n.ID, r)
		}
		if p.s("right_click") == "pane" {
			if nn := m.findTab(t.ID).Root.Find(nid); nn != nil {
				m.labelAsync(nn.Terminal, map[string]string{"herdr.right-click": "program"})
			}
		}
		if !p.b("focus", true) {
			m.view.Focus[t.ID] = prev
		}
		s, t = m.tabByID(t.ID)
		nn := t.Root.Find(nid)
		if nn == nil {
			return nil, nil, apiErr{"internal", "split failed"}
		}
		return res("pane_info", "pane", m.paneInfo(s, t, nn)), nil, nil
	case "pane.close":
		_, t, n, err := m.mustPane(p, "pane_id")
		if err != nil {
			return nil, nil, err
		}
		m.closeNode(t.ID, n.ID)
		return res("ok"), nil, nil
	case "pane.rename":
		s, t, n, err := m.mustPane(p, "pane_id")
		if err != nil {
			return nil, nil, err
		}
		m.renamePane(t.ID, n.ID, p.s("label"))
		s, t = m.tabByID(t.ID)
		return res("pane_info", "pane", m.paneInfo(s, t, t.Root.Find(n.ID))), nil, nil
	case "pane.focus":
		s, t, n, err := m.mustPane(p, "pane_id")
		if err != nil {
			return nil, nil, err
		}
		m.focusTerminal(n.Terminal)
		return res("pane_info", "pane", m.paneInfo(s, t, n)), nil, nil
	case "pane.focus_direction":
		s, t, n := m.paneByID(p.s("pane_id"))
		if n == nil {
			return nil, nil, notFound("pane")
		}
		dx, dy, err := dirDelta(p.s("direction"))
		if err != nil {
			return nil, nil, badParams(err.Error())
		}
		m.focusTerminal(n.Terminal)
		before := m.focusedNode().ID
		m.focusDir(dx, dy)
		after := m.focusedNode()
		out := map[string]any{"changed": after.ID != before, "source_pane_id": n.Terminal, "layout": m.layoutSnapshot(s, t)}
		if after.ID != before {
			out["focused_pane_id"] = after.Terminal
		} else {
			out["reason"] = "no_neighbor"
		}
		return res("pane_focus_direction", "focus", out), nil, nil
	case "pane.neighbor":
		s, t, n := m.paneByID(p.s("pane_id"))
		if n == nil {
			return nil, nil, notFound("pane")
		}
		dx, dy, err := dirDelta(p.s("direction"))
		if err != nil {
			return nil, nil, badParams(err.Error())
		}
		out := map[string]any{"pane_id": n.Terminal, "direction": p.s("direction"), "layout": m.layoutSnapshot(s, t)}
		if id := m.neighborIn(t, n.ID, dx, dy); id != "" {
			out["neighbor_pane_id"] = t.Root.Find(id).Terminal
		}
		return res("pane_neighbor", "neighbor", out), nil, nil
	case "pane.edges":
		s, t, n := m.paneByID(p.s("pane_id"))
		if n == nil {
			return nil, nil, notFound("pane")
		}
		out := map[string]any{"pane_id": n.Terminal, "layout": m.layoutSnapshot(s, t)}
		for name, d := range map[string][2]int{"left": {-1, 0}, "right": {1, 0}, "up": {0, -1}, "down": {0, 1}} {
			out[name] = m.neighborIn(t, n.ID, d[0], d[1]) == ""
		}
		return res("pane_edges", "edges", out), nil, nil
	case "pane.layout":
		s, t, n := m.paneByID(p.s("pane_id"))
		if n == nil {
			return nil, nil, notFound("pane")
		}
		return res("pane_layout", "layout", m.layoutSnapshot(s, t)), nil, nil
	case "pane.zoom":
		s, t, n := m.paneByID(p.s("pane_id"))
		if n == nil {
			return nil, nil, notFound("pane")
		}
		was := m.view.Zoom[t.ID]
		focusChanged := m.view.Focus[t.ID] != n.ID
		m.view.Focus[t.ID] = n.ID
		want := !was
		switch p.s("mode") {
		case "on":
			want = true
		case "off":
			want = false
		}
		out := map[string]any{"pane_id": n.Terminal, "focused_pane_id": n.Terminal, "focus_changed": focusChanged}
		switch {
		case len(t.Root.Panes()) < 2 && want:
			out["reason"] = "single_pane"
			want = false
		case want == was && want:
			out["reason"] = "already_zoomed"
		case want == was:
			out["reason"] = "already_unzoomed"
		}
		m.view.Zoom[t.ID] = want
		m.view.save()
		out["zoomed"], out["zoom_changed"], out["changed"] = want, want != was, want != was || focusChanged
		out["layout"] = m.layoutSnapshot(s, t)
		return res("pane_zoom", "zoom", out), nil, nil
	case "pane.resize":
		s, t, n := m.paneByID(p.s("pane_id"))
		if n == nil {
			return nil, nil, notFound("pane")
		}
		dx, dy, err := dirDelta(p.s("direction"))
		if err != nil {
			return nil, nil, badParams(err.Error())
		}
		amount := 0.05
		if a, ok := p["amount"].(float64); ok && a > 0 {
			amount = a
		}
		axis, delta := doc.Row, amount*float64(dx)
		if dy != 0 {
			axis, delta = doc.Column, amount*float64(dy)
		}
		changed := false
		_ = m.mutate(func(d *doc.Document) bool {
			for _, ds := range d.Spaces {
				if dt := ds.Tab(t.ID); dt != nil {
					changed = dt.Root.Resize(n.ID, axis, delta)
					return changed
				}
			}
			return false
		})
		s, t = m.tabByID(t.ID)
		out := map[string]any{"changed": changed, "pane_id": n.Terminal, "focused_pane_id": n.Terminal, "layout": m.layoutSnapshot(s, t)}
		if !changed {
			out["reason"] = "unchanged"
		}
		return res("pane_resize", "resize", out), nil, nil
	case "pane.swap":
		var s *doc.Space
		var t *doc.Tab
		var a, b *doc.Node
		reason := ""
		if src := p.s("source_pane_id"); src != "" {
			s, t, a = m.paneByID(src)
			s2, t2, bb := m.paneByID(p.s("target_pane_id"))
			b = bb
			if a == nil || b == nil {
				reason = "not_found"
			} else if t2.ID != t.ID || s2.ID != s.ID {
				reason = "cross_tab"
			}
		} else {
			s, t, a = m.paneByID(p.s("pane_id"))
			if a == nil {
				return nil, nil, notFound("pane")
			}
			dx, dy, err := dirDelta(p.s("direction"))
			if err != nil {
				return nil, nil, badParams(err.Error())
			}
			if id := m.neighborIn(t, a.ID, dx, dy); id != "" {
				b = t.Root.Find(id)
			} else {
				reason = "no_neighbor"
			}
		}
		if a == nil {
			return nil, nil, notFound("pane")
		}
		out := map[string]any{"source_pane_id": a.Terminal, "focused_pane_id": a.Terminal}
		if b != nil && b.ID == a.ID {
			reason = "same_pane"
		}
		if reason == "" {
			out["target_pane_id"] = b.Terminal
			m.swapNodes(t.ID, a.ID, b.ID)
		}
		out["changed"] = reason == ""
		if reason != "" {
			out["reason"] = reason
		}
		s, t = m.tabByID(t.ID)
		out["layout"] = m.layoutSnapshot(s, t)
		return res("pane_swap", "swap", out), nil, nil
	case "pane.move":
		return m.apiPaneMove(p)
	case "pane.read":
		// Blocking core read: handled off the loop (see apiOffLoop).
		return nil, nil, apiErr{"internal", "pane.read runs off the loop"}
	case "pane.send_text":
		_, _, n, err := m.mustPane(p, "pane_id")
		if err != nil {
			return nil, nil, err
		}
		m.sendBytes(n.Terminal, []byte(p.s("text")))
		return res("ok"), nil, nil
	case "pane.send_keys", "pane.send_input":
		_, _, n, err := m.mustPane(p, "pane_id")
		if err != nil {
			return nil, nil, err
		}
		var b []byte
		if txt := p.s("text"); txt != "" {
			b = append(b, txt...)
		}
		keys, _ := p["keys"].([]any)
		for _, k := range keys {
			b = append(b, namedKey(fmt.Sprint(k))...)
		}
		m.sendBytes(n.Terminal, b)
		return res("ok"), nil, nil
	case "pane.input.set":
		_, _, n, err := m.mustPane(p, "pane_id")
		if err != nil {
			return nil, nil, err
		}
		v := ""
		if p.s("right_click") == "pane" {
			v = "program"
		}
		m.labelAsync(n.Terminal, map[string]string{"herdr.right-click": v})
		return res("ok"), nil, nil
	case "pane.scroll":
		s, t, n, err := m.mustPane(p, "pane_id")
		if err != nil {
			return nil, nil, err
		}
		if pp := m.panes[n.Terminal]; pp != nil {
			pp.Scroll(p.n("offset_from_bottom", 0) - pp.ScrollOffset())
		}
		return res("pane_info", "pane", m.paneInfo(s, t, n)), nil, nil
	case "pane.clear":
		_, _, n, err := m.mustPane(p, "pane_id")
		if err != nil {
			return nil, nil, err
		}
		if pp := m.panes[n.Terminal]; pp != nil {
			pp.ClearHistory()
		}
		m.sendBytes(n.Terminal, []byte("\x0c"))
		return res("ok"), nil, nil
	case "pane.edit_scrollback":
		_, t, n, err := m.mustPane(p, "pane_id")
		if err != nil {
			return nil, nil, err
		}
		m.focusTerminal(n.Terminal)
		_ = t
		m.editScrollback()
		return res("ok"), nil, nil
	case "pane.report_agent", "pane.report_agent_session":
		_, _, n, err := m.mustPane(p, "pane_id")
		if err != nil {
			return nil, nil, err
		}
		r := m.reported[n.Terminal]
		if r == nil {
			r = &reportedAgent{}
			m.reported[n.Terminal] = r
		}
		r.agent, r.source = p.s("agent"), p.s("source")
		if st := p.s("state"); st != "" {
			before := m.stateOf(m.terms[n.Terminal])
			next := mapReported(st)
			// herdr: a finished turn is done until someone looks at it.
			if next == "idle" && (r.state == "working" || r.state == "done") {
				if fn := m.focusedNode(); fn == nil || fn.Terminal != n.Terminal {
					next = "done"
				}
			}
			r.state, r.message = next, p.s("message")
			if t := m.terms[n.Terminal]; t != nil {
				if after := m.stateOf(t); after != before {
					return res("ok"), m.statusChanged(t, before, after), nil
				}
			}
		}
		if id := p.s("agent_session_id"); id != "" {
			r.session = map[string]any{"agent": r.agent, "kind": "id", "source": r.source, "value": id}
		} else if path := p.s("agent_session_path"); path != "" {
			r.session = map[string]any{"agent": r.agent, "kind": "path", "source": r.source, "value": path}
		}
		if argv, ok := p["resume_argv"].([]any); ok && len(argv) > 0 {
			b, _ := json.Marshal(argv)
			m.labelAsync(n.Terminal, map[string]string{"herdr.resume": string(b)})
		}
		return res("ok"), nil, nil
	case "pane.release_agent", "pane.clear_agent_authority":
		_, _, n, err := m.mustPane(p, "pane_id")
		if err != nil {
			return nil, nil, err
		}
		delete(m.reported, n.Terminal)
		return res("ok"), nil, nil
	case "pane.report_metadata":
		s, t, n, err := m.mustPane(p, "pane_id")
		if err != nil {
			return nil, nil, err
		}
		m.reportTokens(n.Terminal, p)
		if title := p.s("title"); title != "" {
			m.renamePane(t.ID, n.ID, title)
		}
		return res("pane_info", "pane", m.paneInfo(s, t, n)), nil, nil
	case "pane.process_info":
		_, _, n := m.paneByID(p.s("pane_id"))
		if n == nil {
			return nil, nil, notFound("pane")
		}
		out := map[string]any{"pane_id": n.Terminal}
		if t := m.terms[n.Terminal]; t != nil {
			out["shell_pid"] = t.PID
			if t.Foreground != nil {
				out["foreground_processes"] = []any{map[string]any{"pid": t.Foreground.PID, "name": t.Foreground.Name,
					"argv": t.Foreground.Argv, "cwd": t.Foreground.Cwd, "argv0": first(t.Foreground.Argv), "cmdline": strings.Join(t.Foreground.Argv, " ")}}
				out["foreground_process_group_id"] = t.Foreground.PID
			}
		}
		return res("pane_process_info", "process_info", out), nil, nil
	case "pane.selection.read":
		return m.apiSelection(p)
	case "pane.copy_search":
		return m.apiCopySearch(p)
	case "pane.copy_motion":
		return m.apiCopyMotion(p)
	case "pane.link.resolve", "pane.link.activate":
		return m.apiLink(method, p)

	// --- agents ---
	case "agent.list":
		out := []any{}
		for _, a := range m.viewAgents() {
			if s, t, n := m.doc.FindTerminal(a.Address); n != nil {
				out = append(out, m.agentInfo(s, t, n))
			}
		}
		return res("agent_list", "agents", out), nil, nil
	case "agent.get":
		s, t, n, err := m.agentTarget(p.s("target"))
		if err != nil {
			return nil, nil, err
		}
		return res("agent_info", "agent", m.agentInfo(s, t, n)), nil, nil
	case "agent.focus":
		s, t, n, err := m.agentTarget(p.s("target"))
		if err != nil {
			return nil, nil, err
		}
		m.focusTerminal(n.Terminal)
		return res("agent_info", "agent", m.agentInfo(s, t, n)), nil, nil
	case "agent.rename":
		s, t, n, err := m.agentTarget(p.s("target"))
		if err != nil {
			return nil, nil, err
		}
		m.renamePane(t.ID, n.ID, p.s("name"))
		s, t = m.tabByID(t.ID)
		return res("agent_info", "agent", m.agentInfo(s, t, t.Root.Find(n.ID))), nil, nil
	case "agent.send_keys":
		_, _, n, err := m.agentTarget(p.s("target"))
		if err != nil {
			return nil, nil, err
		}
		// As herdr: keys go only to a running agent that has a name.
		if t := m.terms[n.Terminal]; n.Title == "" || t == nil || m.stateOf(t) == "" {
			return nil, nil, apiErr{"agent_not_ready", "agent " + n.Terminal + " is not an active named agent"}
		}
		keys, _ := p["keys"].([]any)
		var b []byte
		for _, k := range keys {
			b = append(b, namedKey(fmt.Sprint(k))...)
		}
		m.sendBytes(n.Terminal, b)
		return res("ok"), nil, nil
	case "agent.start":
		s, t, n, err := m.mustPane(p, "pane_id")
		if err != nil {
			return nil, nil, err
		}
		argv := []string{p.s("kind")}
		if a, ok := p["args"].([]any); ok {
			for _, x := range a {
				argv = append(argv, fmt.Sprint(x))
			}
		}
		m.renamePane(t.ID, n.ID, p.s("name"))
		m.sendBytes(n.Terminal, []byte(shellJoin(argv)+"\r"))
		s, t = m.tabByID(t.ID)
		return res("agent_started", "agent", m.agentInfo(s, t, t.Root.Find(n.ID)), "argv", argv), nil, nil
	case "agent.explain":
		_, _, n, err := m.agentTarget(p.s("target"))
		if err != nil {
			return nil, nil, err
		}
		return res("agent_explain", "explain", m.explain(n.Terminal)), nil, nil
	case "agent.view.set":
		m.agentView = &agentView{source: p.s("source"), label: p.s("label"), filter: p["filter"], sort: p["sort"]}
		return res("agent_view", "active", true, "label", p.s("label"), "source", p.s("source")), nil, nil
	case "agent.view.clear":
		if m.agentView != nil && (p.s("source") == "" || p.s("source") == m.agentView.source) {
			m.agentView = nil
		}
		return res("agent_view", "active", m.agentView != nil), nil, nil

	// --- layout ---
	case "layout.export":
		s, t := m.layoutTarget(p)
		if t == nil {
			return nil, nil, notFound("tab")
		}
		return res("layout_export", "layout", m.layoutDescription(s, t)), nil, nil
	case "layout.apply":
		return m.apiLayoutApply(p)
	case "layout.set_split_ratio":
		s, t := m.layoutTarget(p)
		if t == nil {
			return nil, nil, notFound("tab")
		}
		path, _ := p["path"].([]any)
		ratio, _ := p["ratio"].(float64)
		if !m.setBinaryRatio(t.ID, path, ratio) {
			return nil, nil, badParams("no split at that path")
		}
		s, t = m.tabByID(t.ID)
		return res("layout_split_ratio_set", "layout", m.layoutDescription(s, t)), nil, nil

	// --- notifications, window, client ---
	case "notification.show":
		title, body := p.s("title"), p.s("body")
		switch p.s("sound") {
		case "done":
			go playFile(m.cfg.UI.Sound.Done, "done")
		case "request":
			go playFile(m.cfg.UI.Sound.Request, "blocked")
		}
		if m.cfg.UI.Toast.Delivery == "off" {
			return res("notification_show", "shown", false, "reason", "disabled"), nil, nil
		}
		cmd := m.deliver(title, body, "", "done")
		return res("notification_show", "shown", true, "reason", "shown"), cmd, nil
	case "client.window_title.set":
		m.titleOverride = p.s("title")
		return res("client_window_title", "changed", true, "reason", "set"), nil, nil
	case "client.window_title.clear":
		changed := m.titleOverride != ""
		m.titleOverride = ""
		return res("client_window_title", "changed", changed, "reason", "cleared"), nil, nil
	case "client_shell.surface.set":
		return res("client_shell_surface_set", "active", p.b("active", true), "projection_revision", 0), nil, nil
	case "popup.close":
		m.closePopup()
		return res("ok"), nil, nil
	case "command.invoke":
		name := p.s("command_id")
		if _, ok := actionTitles[name]; !ok && !m.plugins.HasAction(name) {
			return nil, nil, notFound("command " + name)
		}
		if id := p.s("pane_id"); id != "" {
			m.focusTerminal(id)
		}
		return res("ok"), m.action(name, 1), nil
	case "product_announcement.dismiss", "release_notes.dismiss", "server.ssh_agent.register":
		return res("ok"), nil, nil

	// --- server ---
	case "server.reload_config":
		m.reloadConfig()
		return res("config_reload", "status", "applied", "diagnostics", []string{}), nil, nil
	case "server.stop":
		// The terminals live in herdr-core; stopping this app ends nothing.
		m.detachOnly = true
		return res("ok"), tea.Quit, nil
	case "server.live_handoff":
		return nil, nil, unsupported("live handoff is not needed: herdr-core keeps every program running across updates")
	case "server.agent_manifests", "server.reload_agent_manifests":
		if method == "server.reload_agent_manifests" {
			harnessOnce = sync.Once{}
		}
		var list []any
		reg := registry()
		if reg != nil {
			for _, id := range reg.IDs() {
				list = append(list, map[string]any{"agent": id, "source": "tuios.dev/harness", "source_kind": "bundled", "local_override_shadowing_remote": false,
					"active_version": nil, "cached_remote_version": nil, "remote_last_checked_unix": nil, "remote_update_result": nil})
			}
		}
		if method == "server.reload_agent_manifests" {
			return res("agent_manifest_reload", "manifests", list), nil, nil
		}
		return res("agent_manifest_status", "manifests", list, "last_check_unix", nil, "last_result", nil), nil, nil

	// --- integrations: herdr's own installers when herdr is here ---
	case "integration.list", "integration.install", "integration.uninstall":
		return m.apiIntegration(method, p)

	// --- plugins ---
	case "plugin.list":
		out := []any{}
		for _, pl := range m.plugins.List() {
			if id := p.s("plugin_id"); id != "" && id != pl.ID {
				continue
			}
			out = append(out, m.pluginInfo(pl.ID))
		}
		return res("plugin_list", "plugins", out), nil, nil
	case "plugin.link":
		mf, err := m.plugins.Link(expandHome(p.s("path")))
		if err != nil {
			return nil, nil, badParams(err.Error())
		}
		m.plugins.Load()
		if !p.b("enabled", true) {
			m.plugins.SetEnabled(mf.ID, false)
		}
		m.rebuildKeys()
		return res("plugin_linked", "plugin", m.pluginInfo(mf.ID)), nil, nil
	case "plugin.unlink":
		err := m.plugins.Unlink(p.s("plugin_id"))
		m.plugins.Load()
		m.rebuildKeys()
		return res("plugin_unlinked", "plugin_id", p.s("plugin_id"), "removed", err == nil), nil, nil
	case "plugin.enable", "plugin.disable":
		id := p.s("plugin_id")
		if m.plugins.PluginOf(id+".") == nil {
			return nil, nil, notFound("plugin " + id)
		}
		m.plugins.SetEnabled(id, method == "plugin.enable")
		m.rebuildKeys()
		typ := "plugin_enabled"
		if method == "plugin.disable" {
			typ = "plugin_disabled"
		}
		return res(typ, "plugin", m.pluginInfo(id)), nil, nil
	case "plugin.action.list":
		out := []any{}
		for _, a := range m.plugins.Actions() {
			pl := m.plugins.PluginOf(a.Qualified)
			if id := p.s("plugin_id"); id != "" && (pl == nil || pl.ID != id) {
				continue
			}
			out = append(out, m.actionInfo(a.Qualified))
		}
		return res("plugin_action_list", "actions", out), nil, nil
	case "plugin.action.invoke":
		q := p.s("action_id")
		if id := p.s("plugin_id"); id != "" && !strings.HasPrefix(q, id+".") {
			q = id + "." + q
		}
		if !m.plugins.HasAction(q) {
			return nil, nil, notFound("plugin action " + q)
		}
		ctx := m.pluginContext(map[string]any{"invocation_source": "api", "correlation_id": fmt.Sprint(time.Now().UnixNano())})
		if s := m.space(); s != nil {
			ctx["worktree"] = m.wsInfo(s)["worktree"]
		}
		m.invokePluginAction(q, "api")
		now := time.Now().UnixMilli()
		return res("plugin_action_invoked", "action", m.actionInfo(q), "context", ctx,
			"log", map[string]any{"log_id": fmt.Sprint(now), "plugin_id": m.plugins.PluginOf(q).ID, "action_id": q, "command": []string{},
				"started_unix_ms": now, "status": "running"}), nil, nil
	case "plugin.log.list":
		out := []any{}
		for i, l := range m.plugins.Logs() {
			if id := p.s("plugin_id"); id != "" && id != l.Plugin {
				continue
			}
			status := "succeeded"
			if l.Code != 0 {
				status = "failed"
			}
			entry := map[string]any{"log_id": strconv.Itoa(i), "plugin_id": l.Plugin, "command": []string{}, "started_unix_ms": l.At.UnixMilli(),
				"finished_unix_ms": l.At.UnixMilli(), "status": status, "exit_code": l.Code, "stdout": l.Output, "stderr": ""}
			if l.Kind == "action" {
				entry["action_id"] = l.ID
			} else if l.Kind == "event" {
				entry["event"] = l.ID
			}
			out = append(out, entry)
		}
		if lim := p.n("limit", 0); lim > 0 && len(out) > lim {
			out = out[len(out)-lim:]
		}
		return res("plugin_log_list", "logs", out), nil, nil
	case "plugin.pane.open":
		q := p.s("plugin_id") + "." + p.s("entrypoint")
		m.openPluginPane(q)
		addr := ""
		if m.popup != nil {
			addr = m.popup.addr
		} else if n := m.focusedNode(); n != nil {
			addr = n.Terminal
		}
		info := map[string]any{"pane_id": addr, "terminal_id": addr, "workspace_id": m.view.Active, "tab_id": "", "focused": true, "revision": 0, "agent_status": "unknown"}
		if s, t, n := m.doc.FindTerminal(addr); n != nil {
			info = m.paneInfo(s, t, n)
		}
		return res("plugin_pane_opened", "plugin_pane", map[string]any{"plugin_id": p.s("plugin_id"), "entrypoint": p.s("entrypoint"), "pane": info}), nil, nil
	case "plugin.pane.focus":
		id := p.s("pane_id")
		m.focusTerminal(id)
		return res("plugin_pane_focused", "plugin_pane", map[string]any{"plugin_id": "", "entrypoint": "", "pane": map[string]any{"pane_id": id, "terminal_id": id, "workspace_id": m.view.Active, "tab_id": "", "focused": true, "revision": 0, "agent_status": "unknown"}}), nil, nil
	case "plugin.pane.close":
		id := p.s("pane_id")
		if m.popup != nil && (id == "" || m.popup.addr == id) {
			m.closePopup()
		} else if _, t, n := m.doc.FindTerminal(id); n != nil {
			m.closeNode(t.ID, n.ID)
		}
		return res("plugin_pane_closed", "pane_id", id), nil, nil
	}
	return m.extension(method, p)
}

// --- helpers used above ---

func first(s []string) string {
	if len(s) > 0 {
		return s[0]
	}
	return ""
}

func dirOf(p string) string {
	if i := strings.LastIndexByte(p, '/'); i > 0 {
		return p[:i]
	}
	return "."
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~") {
		h, _ := os.UserHomeDir()
		return h + p[1:]
	}
	return p
}

func envOf(p params) map[string]string {
	out := map[string]string{}
	if e, ok := p["env"].(map[string]any); ok {
		for k, v := range e {
			out[k] = fmt.Sprint(v)
		}
	}
	return out
}

func shellJoin(argv []string) string {
	var b []string
	for _, a := range argv {
		if a == "" || strings.ContainsAny(a, " \t'\"$`\\|&;<>()*?[]#~") {
			a = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
		b = append(b, a)
	}
	return strings.Join(b, " ")
}

func mapReported(st string) string {
	switch st {
	case "working", "blocked", "done", "idle":
		return st
	case "needs_input", "waiting":
		return "blocked"
	}
	return "idle"
}

func (m *Model) labelAsync(addr string, labels map[string]string) {
	go func() { _ = m.core.Call("terminal.label", map[string]any{"terminal": addr, "labels": labels}, nil) }()
}

func (m *Model) reportTokens(id string, p params) {
	if m.meta[id] == nil {
		m.meta[id] = map[string]string{}
	}
	if toks, ok := p["tokens"].(map[string]any); ok {
		for k, v := range toks {
			if v == nil {
				delete(m.meta[id], k)
			} else {
				m.meta[id][k] = fmt.Sprint(v)
			}
		}
	}
	for _, key := range []string{"clear", "clear_tokens"} {
		if clear, ok := p[key].([]any); ok {
			for _, k := range clear {
				delete(m.meta[id], fmt.Sprint(k))
			}
		}
	}
	if ttl := p.n("ttl_ms", 0); ttl > 0 {
		snapshot := map[string]string{}
		for k, v := range m.meta[id] {
			snapshot[k] = v
		}
		go func() {
			time.Sleep(time.Duration(ttl) * time.Millisecond)
			m.post(metaExpireMsg{id, snapshot})
		}()
	}
}

type metaExpireMsg struct {
	id   string
	vals map[string]string
}

func (m *Model) moveSpaces(ids []string, idx int) {
	_ = m.mutate(func(d *doc.Document) bool {
		set := map[string]bool{}
		for _, id := range ids {
			set[id] = true
		}
		var moved, rest []*doc.Space
		before := 0
		for i, s := range d.Spaces {
			if set[s.ID] {
				moved = append(moved, s)
				if i < idx {
					before++
				}
			} else {
				rest = append(rest, s)
			}
		}
		if len(moved) == 0 {
			return false
		}
		at := min(max(idx-before, 0), len(rest))
		d.Spaces = append(append(append([]*doc.Space{}, rest[:at]...), moved...), rest[at:]...)
		return true
	})
}

func (m *Model) repoFor(p params) (string, string) {
	folder := expandHome(p.s("cwd"))
	if folder == "" {
		if s, _ := m.wsByID(p.s("workspace_id")); s != nil {
			folder = s.Folder
		} else if s := m.space(); s != nil {
			folder = s.Folder
		}
	}
	main, top, ok := repoOf(folder)
	if !ok {
		return "", ""
	}
	return main, top
}

func (m *Model) worktreeInfo(repo string, w worktreeInfo) map[string]any {
	out := map[string]any{"path": w.path, "label": baseName(w.path), "is_bare": false, "is_detached": w.branch == "",
		"is_linked_worktree": w.path != repo, "is_prunable": false}
	if w.branch != "" {
		out["branch"], out["label"] = w.branch, w.branch
	}
	for _, s := range m.doc.Spaces {
		if s.Folder == w.path {
			out["open_workspace_id"] = s.ID
		}
	}
	return out
}

func (m *Model) neighborIn(t *doc.Tab, id string, dx, dy int) string {
	if cur := m.tab(); cur != nil && cur.ID == t.ID {
		return m.neighbor(id, dx, dy)
	}
	saved := m.geo.paneRects
	rects := map[string]doc.Rect{}
	t.Root.Layout(doc.Rect{W: 200, H: 60}, rects, nil)
	m.geo.paneRects = rects
	defer func() { m.geo.paneRects = saved }()
	return m.neighbor(id, dx, dy)
}

func (m *Model) layoutTarget(p params) (*doc.Space, *doc.Tab) {
	if id := p.s("tab_id"); id != "" {
		return m.tabByID(id)
	}
	if id := p.s("pane_id"); id != "" {
		s, t, _ := m.paneByID(id)
		return s, t
	}
	return m.space(), m.tab()
}

// setBinaryRatio sets the split at a path through herdr's binary view
// (false: first, true: second) of our n-ary tree.
func (m *Model) setBinaryRatio(tabID string, path []any, ratio float64) bool {
	ok := false
	_ = m.mutate(func(d *doc.Document) bool {
		for _, s := range d.Spaces {
			t := s.Tab(tabID)
			if t == nil {
				continue
			}
			node, from := t.Root, 0
			for _, step := range path {
				second, _ := step.(bool)
				if node.Type == doc.Block || len(node.Children)-from < 2 {
					return false
				}
				if second {
					from++
					if len(node.Children)-from == 1 {
						node, from = node.Children[from], 0
					}
				} else {
					node, from = node.Children[from], 0
				}
			}
			if node.Type == doc.Block || len(node.Children)-from < 2 {
				return false
			}
			// The split is child[from] against the rest of the siblings.
			var rest float64
			for _, c := range node.Children[from+1:] {
				rest += weightOf(c)
			}
			total := weightOf(node.Children[from]) + rest
			ratio = min(max(ratio, 0.05), 0.95)
			node.Children[from].Weight = total * ratio
			scale := total * (1 - ratio) / rest
			for _, c := range node.Children[from+1:] {
				c.Weight = weightOf(c) * scale
			}
			ok = true
			return true
		}
		return false
	})
	return ok
}

func (m *Model) apiPaneMove(p params) (map[string]any, tea.Cmd, error) {
	s0, t0, n, err := m.mustPane(p, "pane_id")
	if err != nil {
		return nil, nil, err
	}
	dest, _ := p["destination"].(map[string]any)
	if dest == nil {
		return nil, nil, badParams("destination is required")
	}
	dp := params(dest)
	prevPane, prevTab, prevWs := n.Terminal, t0.ID, s0.ID
	out := map[string]any{"previous_pane_id": prevPane, "previous_tab_id": prevTab, "previous_workspace_id": prevWs}
	var targetSpace, targetTab string
	switch dp.s("type") {
	case "tab":
		ts, tt := m.tabByID(dp.s("tab_id"))
		if tt == nil {
			return nil, nil, notFound("tab")
		}
		if tt.ID == t0.ID {
			out["changed"], out["reason"] = false, "same_tab"
			out["pane"], out["focused_pane_id"] = m.paneInfo(s0, t0, n), n.Terminal
			out["target_layout"] = m.layoutSnapshot(s0, t0)
			return res("pane_move", "move_result", out), nil, nil
		}
		targetSpace, targetTab = ts.ID, tt.ID
	case "new_tab":
		ws := s0
		if w := dp.s("workspace_id"); w != "" {
			if ws, _ = m.wsByID(w); ws == nil {
				return nil, nil, notFound("workspace")
			}
		}
		var nt *doc.Tab
		_ = m.mutate(func(d *doc.Document) bool {
			if ds := d.Space(ws.ID); ds != nil {
				nt = ds.NewTab(dp.s("label"))
				return true
			}
			return false
		})
		if nt == nil {
			return nil, nil, apiErr{"internal", "could not add a tab"}
		}
		targetSpace, targetTab = ws.ID, nt.ID
		defer func() {
			if s, t := m.tabByID(nt.ID); t != nil {
				out["created_tab"] = m.tabInfo(s, t)
			}
		}()
	case "new_workspace":
		var ns *doc.Space
		var nt *doc.Tab
		_ = m.mutate(func(d *doc.Document) bool {
			ns, nt = d.NewSpace(dp.s("label"), s0.Folder)
			nt.Name = dp.s("tab_label")
			return true
		})
		targetSpace, targetTab = ns.ID, nt.ID
		defer func() {
			if s := m.doc.Space(ns.ID); s != nil {
				out["created_workspace"] = m.wsInfo(s)
				out["created_tab"] = m.tabInfo(s, s.Tabs[0])
			}
		}()
	default:
		return nil, nil, badParams("destination.type must be tab, new_tab or new_workspace")
	}
	axis := doc.Row
	if dp.s("split") == "down" {
		axis = doc.Column
	}
	addr := n.Terminal
	targetPane := dp.s("target_pane_id")
	_ = m.mutate(func(d *doc.Document) bool {
		_, st, sn := d.FindTerminal(addr)
		if sn == nil {
			return false
		}
		st.Root.Remove(sn.ID)
		if len(st.Root.Panes()) == 0 {
			for _, ds := range d.Spaces {
				if ds.Tab(st.ID) != nil {
					ds.RemoveTab(st.ID)
					if len(ds.Tabs) == 0 {
						d.RemoveSpace(ds.ID)
					}
				}
			}
		}
		ds := d.Space(targetSpace)
		if ds == nil {
			return false
		}
		dt := ds.Tab(targetTab)
		if dt == nil {
			return false
		}
		moved := doc.NewPane(addr)
		moved.ID, moved.Title = sn.ID, sn.Title
		if _, _, tn := d.FindTerminal(targetPane); tn != nil && dt.Root.Find(tn.ID) != nil {
			dt.Root.Split(tn.ID, moved, axis, false)
		} else {
			dt.Root.Add(moved, axis)
		}
		return true
	})
	if s := m.doc.Space(targetSpace); s != nil {
		if t := s.Tab(targetTab); t != nil {
			m.labelAsync(addr, map[string]string{"herdr.space": local(s.ID), "herdr.tab": local(t.ID), "where": where(s, t)})
		}
	}
	if p.b("focus", true) {
		m.focusTerminal(addr)
	}
	s, t, nn := m.doc.FindTerminal(addr)
	if nn == nil {
		return nil, nil, apiErr{"internal", "move failed"}
	}
	if m.doc.Space(prevWs) == nil {
		out["closed_workspace_id"] = prevWs
	} else if _, pt := m.tabByID(prevTab); pt == nil {
		out["closed_tab_id"] = prevTab
	} else {
		ps, pt := m.tabByID(prevTab)
		out["source_layout"] = m.layoutSnapshot(ps, pt)
	}
	out["changed"], out["pane"], out["focused_pane_id"] = true, m.paneInfo(s, t, nn), addr
	out["target_layout"] = m.layoutSnapshot(s, t)
	m.publish("pane_moved", "pane", m.paneInfo(s, t, nn), "previous_pane_id", prevPane, "previous_tab_id", prevTab, "previous_workspace_id", prevWs)
	return res("pane_move", "move_result", out), nil, nil
}

// apiLayoutApply builds a tab from herdr's binary layout description:
// panes with pane_id reuse that terminal, others start one.
func (m *Model) apiLayoutApply(p params) (map[string]any, tea.Cmd, error) {
	root, _ := p["root"].(map[string]any)
	if root == nil {
		return nil, nil, badParams("root is required")
	}
	var s *doc.Space
	var t *doc.Tab
	if id := p.s("tab_id"); id != "" {
		if s, t = m.tabByID(id); t == nil {
			return nil, nil, notFound("tab")
		}
	} else {
		ws := m.space()
		if w := p.s("workspace_id"); w != "" {
			ws, _ = m.wsByID(w)
		}
		if ws == nil {
			return nil, nil, notFound("workspace")
		}
		var nt *doc.Tab
		_ = m.mutate(func(d *doc.Document) bool {
			if ds := d.Space(ws.ID); ds != nil {
				nt = ds.NewTab(p.s("tab_label"))
				return true
			}
			return false
		})
		s, t = m.tabByID(nt.ID)
	}
	var old []string
	for _, n := range t.Root.Panes() {
		old = append(old, n.Terminal)
	}
	used := map[string]bool{}
	var build func(x map[string]any) (*doc.Node, error)
	build = func(x map[string]any) (*doc.Node, error) {
		xp := params(x)
		if xp.s("type") == "split" {
			a, err := build(asMap(x["first"]))
			if err != nil {
				return nil, err
			}
			b, err := build(asMap(x["second"]))
			if err != nil {
				return nil, err
			}
			typ := doc.Row
			if xp.s("direction") == "down" {
				typ = doc.Column
			}
			r, _ := x["ratio"].(float64)
			if r <= 0 || r >= 1 {
				r = 0.5
			}
			a.Weight, b.Weight = r, 1-r
			return &doc.Node{ID: doc.NewID("n"), Type: typ, Children: []*doc.Node{a, b}}, nil
		}
		addr := ""
		if id := xp.s("pane_id"); id != "" {
			if _, _, n := m.paneByID(id); n != nil {
				addr = n.Terminal
			}
		}
		if addr == "" {
			var argv []string
			if c, ok := x["command"].([]any); ok {
				for _, a := range c {
					argv = append(argv, fmt.Sprint(a))
				}
			}
			cwd := expandHome(xp.s("cwd"))
			if cwd == "" {
				cwd = s.Folder
			}
			a, err := m.runTerminal(s, t, argv, cwd, envOf(xp))
			if err != nil {
				return nil, err
			}
			addr = a
		}
		used[addr] = true
		n := doc.NewPane(addr)
		n.Title = xp.s("label")
		return n, nil
	}
	tree, err := build(root)
	if err != nil {
		return nil, nil, apiErr{"spawn_failed", err.Error()}
	}
	tid := t.ID
	_ = m.mutate(func(d *doc.Document) bool {
		// Reused panes leave where they were.
		for addr := range used {
			if _, st, sn := d.FindTerminal(addr); sn != nil && st.ID != tid {
				st.Root.Remove(sn.ID)
			}
		}
		for _, ds := range d.Spaces {
			if dt := ds.Tab(tid); dt != nil {
				nr := &doc.Node{ID: tid, Type: doc.Row, Children: []*doc.Node{tree}}
				dt.Root = nr
				dt.Root.Walk(func(*doc.Node, *doc.Node) {})
				return true
			}
		}
		return false
	})
	for _, a := range old {
		if !used[a] {
			m.closing[a] = true
			m.killAll([]string{a})
		}
	}
	s, t = m.tabByID(tid)
	if p.b("focus", true) {
		m.switchSpace(s.ID)
		m.switchTab(t.ID)
	}
	m.publish("layout_updated", "layout", m.layoutSnapshot(s, t))
	return res("layout_apply", "layout", m.layoutDescription(s, t)), nil, nil
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	if m == nil {
		return map[string]any{}
	}
	return m
}

func (m *Model) apiSelection(p params) (map[string]any, tea.Cmd, error) {
	_, _, n, err := m.mustPane(p, "pane_id")
	if err != nil {
		return nil, nil, err
	}
	pp := m.panes[n.Terminal]
	if pp == nil {
		return nil, nil, apiErr{"unavailable", "pane is not shown"}
	}
	a, c := asMap(p["anchor"]), asMap(p["cursor"])
	rows := pp.Text()
	x0, y0, x1, y1 := order(params(a).n("col", 0), params(a).n("row", 0), params(c).n("col", 0), params(c).n("row", 0))
	var out []string
	for y := y0; y <= y1 && y < len(rows); y++ {
		r := []rune(rows[y])
		lo, hi := 0, len(r)
		if y == y0 {
			lo = min(x0, len(r))
		}
		if y == y1 {
			hi = min(x1+1, len(r))
		}
		out = append(out, strings.TrimRight(string(r[lo:max(lo, hi)]), " "))
	}
	return res("pane_selection", "pane_id", n.Terminal, "text", strings.Join(out, "\n")), nil, nil
}

func (m *Model) apiCopySearch(p params) (map[string]any, tea.Cmd, error) {
	_, _, n, err := m.mustPane(p, "pane_id")
	if err != nil {
		return nil, nil, err
	}
	pp := m.panes[n.Terminal]
	if pp == nil {
		return nil, nil, apiErr{"unavailable", "pane is not shown"}
	}
	q := p.s("query")
	lines := pp.HistoryText()
	fold := strings.ToLower(q) == q
	var matches []any
	for y, l := range lines {
		hay := l
		if fold {
			hay = strings.ToLower(l)
		}
		for off := 0; q != ""; {
			i := strings.Index(hay[off:], q)
			if i < 0 {
				break
			}
			start := len([]rune(hay[:off+i]))
			matches = append(matches, map[string]any{"start": map[string]any{"row": y, "col": start},
				"end": map[string]any{"row": y, "col": start + len([]rune(q)) - 1}})
			off += i + len(q)
		}
	}
	if matches == nil {
		matches = []any{}
	}
	return res("pane_copy_search", "pane_id", n.Terminal, "content_revision", 0, "matches", matches, "total", len(matches)), nil, nil
}

func (m *Model) apiCopyMotion(p params) (map[string]any, tea.Cmd, error) {
	_, _, n, err := m.mustPane(p, "pane_id")
	if err != nil {
		return nil, nil, err
	}
	pp := m.panes[n.Terminal]
	if pp == nil {
		return nil, nil, apiErr{"unavailable", "pane is not shown"}
	}
	cur := params(asMap(p["cursor"]))
	cs := &copyState{p: pp}
	for _, l := range pp.HistoryText() {
		cs.lines = append(cs.lines, []rune(strings.TrimRight(l, " ")))
	}
	if len(cs.lines) == 0 {
		cs.lines = [][]rune{{}}
	}
	cs.cy, cs.cx = min(cur.n("row", 0), len(cs.lines)-1), cur.n("col", 0)
	switch p.s("motion") {
	case "line_end":
		cs.cx = max(len(cs.line())-1, 0)
	case "first_non_blank":
		cs.cx = 0
		for cs.cx < len(cs.line()) && cs.line()[cs.cx] == ' ' {
			cs.cx++
		}
	case "next_word_start":
		cs.wordForward(false)
	case "next_big_word_start":
		cs.wordForward(true)
	case "previous_word_start":
		cs.wordBack(false)
	case "previous_big_word_start":
		cs.wordBack(true)
	case "next_word_end":
		cs.wordEnd(false)
	case "next_big_word_end":
		cs.wordEnd(true)
	case "previous_paragraph":
		for cs.cy--; cs.cy > 0 && len(cs.line()) != 0; cs.cy-- {
		}
	case "next_paragraph":
		for cs.cy++; cs.cy < len(cs.lines)-1 && len(cs.line()) != 0; cs.cy++ {
		}
	}
	cs.cy = min(max(cs.cy, 0), len(cs.lines)-1)
	return res("pane_copy_motion", "pane_id", n.Terminal, "content_revision", 0, "cursor", map[string]any{"row": cs.cy, "col": max(cs.cx, 0)}), nil, nil
}

func (m *Model) apiLink(method string, p params) (map[string]any, tea.Cmd, error) {
	_, _, n, err := m.mustPane(p, "pane_id")
	if err != nil {
		return nil, nil, err
	}
	pp := m.panes[n.Terminal]
	if pp == nil {
		return nil, nil, apiErr{"unavailable", "pane is not shown"}
	}
	rows := pp.Text()
	row, col := p.n("viewport_row", 0), p.n("col", 0)
	var regions []any
	url := ""
	if row < len(rows) {
		line := rows[row]
		for _, loc := range urlRe.FindAllStringIndex(line, -1) {
			a, b := len([]rune(line[:loc[0]])), len([]rune(line[:loc[1]]))
			regions = append(regions, map[string]any{"row": row, "start_col": a, "end_col": b - 1})
			if col >= a && col < b {
				url = line[loc[0]:loc[1]]
			}
		}
	}
	if method == "pane.link.resolve" {
		if regions == nil {
			regions = []any{}
		}
		return res("pane_link_resolved", "regions", regions), nil, nil
	}
	if url == "" {
		return res("pane_link_activated", "handled", false), nil, nil
	}
	return res("pane_link_activated", "handled", true, "url", url), m.openLinkAt(rows, col, row), nil
}

func (m *Model) explain(addr string) map[string]any {
	t := m.terms[addr]
	out := map[string]any{"pane_id": addr}
	if t == nil {
		return out
	}
	out["agent_status"] = apiState(m.stateOf(t))
	switch {
	case t.Status != nil:
		out["source"] = "osc7501"
		out["report"] = t.Status
	case m.reported[addr] != nil:
		out["source"] = "pane.report_agent"
		out["report"] = map[string]any{"agent": m.reported[addr].agent, "state": m.reported[addr].state}
	case m.detected[addr] != nil:
		out["source"] = "screen"
		d := m.detected[addr]
		out["harness"] = d.id
		var res struct {
			Text string `json:"text"`
		}
		if m.core.Call("terminal.read", map[string]any{"terminal": addr}, &res) == nil && registry() != nil {
			_, rule, reports := registry().Explain(d.id, tail(res.Text, max(registry().ScreenLines(d.id), 8)))
			out["rule"] = rule
			out["rules"] = reports
		}
	default:
		out["source"] = "none"
	}
	if t.Foreground != nil {
		out["foreground"] = t.Foreground
		out["harness_id"] = harnessID(t)
	}
	return out
}

func (m *Model) apiIntegration(method string, p params) (map[string]any, tea.Cmd, error) {
	herdr, err := exec.LookPath("herdr")
	targets := []string{"pi", "omp", "claude", "codex", "copilot", "devin", "droid", "kimi", "opencode", "kilo", "hermes", "qodercli", "qwen", "cursor", "mastracode", "antigravity_cli", "grok"}
	if method == "integration.list" {
		states := integrationStates()
		var out []any
		for _, t := range targets {
			cmd := strings.ReplaceAll(t, "_cli", "")
			_, lerr := exec.LookPath(cmd)
			st := states[strings.ReplaceAll(t, "_", "-")]
			if st == "" {
				st = "not_installed"
			}
			out = append(out, map[string]any{"target": t, "label": t, "command": cmd, "available": lerr == nil, "state": st})
		}
		return res("integration_list", "integrations", out), nil, nil
	}
	if err != nil {
		return nil, nil, unsupported("integrations are installed with herdr's installer; install herdr, or rely on OSC 7501 and screen detection")
	}
	verb := "install"
	if method == "integration.uninstall" {
		verb = "uninstall"
	}
	out, cerr := exec.Command(herdr, "integration", verb, p.s("target")).CombinedOutput()
	if cerr != nil {
		return nil, nil, apiErr{"integration_failed", strings.TrimSpace(string(out))}
	}
	return res("integration_"+verb, "target", p.s("target"), "details", map[string]any{"messages": strings.Split(strings.TrimSpace(string(out)), "\n")}), nil, nil
}

func (m *Model) pluginInfo(id string) map[string]any {
	for _, pl := range m.plugins.List() {
		if pl.ID != id {
			continue
		}
		cmdList := func(es []string) []string { return es }
		var actions, panes, links, events []any
		for _, a := range pl.Actions {
			actions = append(actions, map[string]any{"id": a.ID, "title": a.Title, "command": cmdList(a.Command), "contexts": a.Contexts})
		}
		for _, x := range pl.Panes {
			panes = append(panes, map[string]any{"id": x.ID, "title": x.Title, "command": x.Command, "placement": orDefault(x.Placement, "overlay"),
				"width": x.Width, "height": x.Height})
		}
		for _, x := range pl.Links {
			links = append(links, map[string]any{"id": x.ID, "title": x.Title, "pattern": x.Pattern, "action": x.Action})
		}
		for _, x := range pl.Events {
			events = append(events, map[string]any{"on": x.On, "command": x.Command})
		}
		return map[string]any{"plugin_id": pl.ID, "name": pl.Name, "version": pl.Version, "description": pl.Description,
			"enabled": !pl.Disabled, "plugin_root": pl.Root, "manifest_path": pl.Root + "/herdr-plugin.toml", "min_herdr_version": pl.MinHerdr,
			"actions": orEmpty(actions), "panes": orEmpty(panes), "link_handlers": orEmpty(links), "events": orEmpty(events),
			"source": map[string]any{"kind": "local"}, "warnings": []string{}}
	}
	return map[string]any{"plugin_id": id, "name": id, "version": "", "enabled": false, "plugin_root": "", "manifest_path": ""}
}

func (m *Model) actionInfo(q string) map[string]any {
	for _, a := range m.plugins.Actions() {
		if a.Qualified == q {
			pl := m.plugins.PluginOf(q)
			return map[string]any{"action_id": q, "plugin_id": pl.ID, "title": a.Title, "command": []string{}, "contexts": a.Contexts}
		}
	}
	return map[string]any{"action_id": q, "plugin_id": "", "title": q, "command": []string{}}
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func orEmpty(x []any) []any {
	if x == nil {
		return []any{}
	}
	return x
}

func (m *Model) snapshot() map[string]any {
	var ws, tabs, panes, layouts, agents []any
	for _, s := range m.doc.Spaces {
		ws = append(ws, m.wsInfo(s))
		for _, t := range s.Tabs {
			tabs = append(tabs, m.tabInfo(s, t))
			layouts = append(layouts, m.layoutSnapshot(s, t))
			for _, n := range t.Root.Panes() {
				panes = append(panes, m.paneInfo(s, t, n))
			}
		}
	}
	for _, a := range m.agentList() {
		if s, t, n := m.doc.FindTerminal(a.Address); n != nil {
			agents = append(agents, m.agentInfo(s, t, n))
		}
	}
	out := map[string]any{"version": "herdr-tuios " + Version, "protocol": herdrProtocol, "workspaces": orEmpty(ws), "tabs": orEmpty(tabs),
		"panes": orEmpty(panes), "layouts": orEmpty(layouts), "agents": orEmpty(agents)}
	if s := m.space(); s != nil {
		out["focused_workspace_id"] = s.ID
	}
	if t := m.tab(); t != nil {
		out["focused_tab_id"] = t.ID
	}
	if n := m.focusedNode(); n != nil {
		out["focused_pane_id"] = n.Terminal
	}
	return out
}

// --- agent views (agent.view.set): a filter and sort for the panel ---

type agentView struct {
	source, label string
	filter, sort  any
}

func (m *Model) viewAgents() []*hc.Terminal {
	all := m.agentList()
	v := m.agentView
	if v == nil {
		return all
	}
	var out []*hc.Terminal
	for _, a := range all {
		if v.filter == nil || m.matchView(a, asMap(v.filter)) {
			out = append(out, a)
		}
	}
	if s := asMap(v.sort); s["field"] != nil {
		field, desc := fmt.Sprint(s["field"]), params(s).s("order") == "desc"
		sort.SliceStable(out, func(i, j int) bool {
			a, b := m.viewField(out[i], field), m.viewField(out[j], field)
			if field == "agent_status" {
				a, b = strconv.Itoa(9-rank(a)), strconv.Itoa(9-rank(b))
			}
			if desc {
				return a > b
			}
			return a < b
		})
	}
	return out
}

func (m *Model) viewField(t *hc.Terminal, field string) string {
	switch field {
	case "agent":
		return m.agentName(t)
	case "agent_status", "status":
		return apiState(m.stateOf(t))
	case "workspace_id":
		if s, _, _ := m.doc.FindTerminal(t.Address); s != nil {
			return s.ID
		}
	case "tab_id":
		if _, tb, _ := m.doc.FindTerminal(t.Address); tb != nil {
			return tb.ID
		}
	case "cwd":
		return t.Folder()
	case "title", "terminal_title":
		return t.Title
	}
	if strings.HasPrefix(field, "$") || strings.HasPrefix(field, "token:") {
		k := strings.TrimPrefix(strings.TrimPrefix(field, "$"), "token:")
		return m.meta[t.Address][k]
	}
	return ""
}

func (m *Model) matchView(t *hc.Terminal, f map[string]any) bool {
	fp := params(f)
	field := ""
	if fm, ok := f["field"].(map[string]any); ok {
		for _, v := range fm {
			field = fmt.Sprint(v)
		}
	} else {
		field = fp.s("field")
	}
	switch fp.s("op") {
	case "all":
		for _, x := range f["filters"].([]any) {
			if !m.matchView(t, asMap(x)) {
				return false
			}
		}
		return true
	case "any":
		for _, x := range f["filters"].([]any) {
			if m.matchView(t, asMap(x)) {
				return true
			}
		}
		return false
	case "not":
		return !m.matchView(t, asMap(f["filter"]))
	case "eq":
		return m.viewField(t, field) == fmt.Sprint(f["value"])
	case "in":
		v := m.viewField(t, field)
		for _, x := range f["values"].([]any) {
			if fmt.Sprint(x) == v {
				return true
			}
		}
		return false
	case "exists":
		return m.viewField(t, field) != ""
	}
	return true
}

// --- events: subscriptions and waits ---

type subscriber struct {
	types   map[string]params // event type (herdr's dotted name) → filter
	ch      chan map[string]any
	dropped bool
}

var subs struct {
	sync.Mutex
	list []*subscriber
}

// publish sends an event to subscribers (kind like "pane_created").
func (m *Model) publish(kind string, kv ...any) {
	data := map[string]any{"type": kind}
	for i := 0; i+1 < len(kv); i += 2 {
		data[kv[i].(string)] = kv[i+1]
	}
	env := map[string]any{"event": kind, "data": data}
	dotted := strings.Replace(kind, "_", ".", 1)
	subs.Lock()
	defer subs.Unlock()
	for _, s := range subs.list {
		f, ok := s.types[dotted]
		if !ok {
			continue
		}
		if id := f.s("pane_id"); id != "" && data["pane_id"] != nil && fmt.Sprint(data["pane_id"]) != id {
			continue
		}
		if st := f.s("agent_status"); st != "" && data["agent_status"] != nil && fmt.Sprint(data["agent_status"]) != st {
			continue
		}
		select {
		case s.ch <- env:
		default:
			s.dropped = true
		}
	}
}

func (m *Model) publishStatus(addr string) {
	s, _, n := m.doc.FindTerminal(addr)
	t := m.terms[addr]
	if n == nil || t == nil {
		return
	}
	m.publish("pane_agent_status_changed", "pane_id", addr, "workspace_id", s.ID, "agent_status", apiState(m.stateOf(t)), "agent", m.agentName(t))
}

// integrationStates reads herdr's installer status (when herdr is here):
// target → not_installed | current | outdated.
func integrationStates() map[string]string {
	out := map[string]string{}
	herdr, err := exec.LookPath("herdr")
	if err != nil {
		return out
	}
	b, _ := exec.Command(herdr, "integration", "status").Output()
	for _, l := range strings.Split(string(b), "\n") {
		name, rest, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		name = strings.TrimSuffix(strings.TrimSpace(name), " (experimental)")
		rest = strings.TrimSpace(rest)
		switch {
		case strings.HasPrefix(rest, "outdated"):
			out[name] = "outdated"
		case strings.HasPrefix(rest, "not installed"):
			out[name] = "not_installed"
		case rest != "":
			out[name] = "current"
		}
	}
	return out
}
