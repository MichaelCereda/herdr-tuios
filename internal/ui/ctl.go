package ui

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"herdr-tuios/internal/doc"
	"herdr-tuios/internal/hc"
)

// The control socket speaks herdr's socket-API shape: one JSON request per
// line {id, method, params}, one reply {id, result} or {id, error}.

type ctlReq struct {
	ID     any             `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type ctlMsg struct {
	req   ctlReq
	reply chan any
}

type ctlErr struct{ msg string }

func (e ctlErr) Error() string { return e.msg }

func (m *Model) serve() func() {
	path := ControlSocket()
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	if c, err := net.DialTimeout("unix", path, 200*time.Millisecond); err == nil {
		c.Close() // another instance owns it
		return func() {}
	}
	_ = os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		return func() {}
	}
	_ = os.Chmod(path, 0o600)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go m.handleConn(c)
		}
	}()
	return func() { ln.Close(); _ = os.Remove(path) }
}

func (m *Model) handleConn(c net.Conn) {
	defer c.Close()
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	enc := json.NewEncoder(c)
	for sc.Scan() {
		var req ctlReq
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			_ = enc.Encode(map[string]any{"error": map[string]any{"code": "invalid_request", "message": err.Error()}})
			continue
		}
		// Slow core calls run here, not in the UI loop.
		if res, err, ok := m.direct(req); ok {
			_ = enc.Encode(reply(req.ID, res, err))
			continue
		}
		ch := make(chan any, 1)
		m.post(ctlMsg{req, ch})
		wait := 30 * time.Second
		if strings.HasPrefix(req.Method, "ui.") {
			wait = 30 * time.Minute // a person is answering
		}
		select {
		case r := <-ch:
			if err, ok := r.(error); ok {
				_ = enc.Encode(reply(req.ID, nil, err))
			} else {
				_ = enc.Encode(reply(req.ID, r, nil))
			}
		case <-time.After(wait):
			_ = enc.Encode(reply(req.ID, nil, errors.New("timed out")))
		}
	}
}

func reply(id, res any, err error) map[string]any {
	if err != nil {
		return map[string]any{"id": id, "error": map[string]any{"code": "error", "message": err.Error()}}
	}
	return map[string]any{"id": id, "result": res}
}

type params map[string]any

func (p params) s(k string) string {
	switch v := p[k].(type) {
	case string:
		return v
	case float64:
		return fmt.Sprint(v)
	}
	return ""
}

func (p params) b(k string, def bool) bool {
	if v, ok := p[k].(bool); ok {
		return v
	}
	return def
}

func (p params) n(k string, def int) int {
	if v, ok := p[k].(float64); ok {
		return int(v)
	}
	return def
}

// direct handles requests that only need the core (no UI state).
func (m *Model) direct(req ctlReq) (any, error, bool) {
	var p params
	_ = json.Unmarshal(req.Params, &p)
	switch req.Method {
	case "store.get", "store.set", "store.list":
		res, err := m.store(req.Method, p)
		return res, err, true
	case "ping":
		return map[string]any{"pong": true, "version": "herdr-tuios"}, nil, true
	case "pane.read", "agent.read":
		var res struct {
			Text string `json:"text"`
		}
		err := m.core.Call("terminal.read", map[string]any{"terminal": p.s("pane"), "lines": p.n("lines", 0)}, &res)
		return map[string]any{"text": res.Text}, err, true
	case "agent.prompt":
		var res json.RawMessage
		err := m.core.CallTimeout("terminal.send", map[string]any{"terminal": p.s("pane"), "text": p.s("text"), "wait": p.b("wait", false)}, &res, 0)
		return res, err, true
	case "agent.wait":
		var res json.RawMessage
		err := m.core.CallTimeout("terminal.wait", map[string]any{"terminal": p.s("pane")}, &res, 0)
		return res, err, true
	}
	return nil, nil, false
}

func (m *Model) onCtl(msg ctlMsg) tea.Cmd {
	var p params
	_ = json.Unmarshal(msg.req.Params, &p)
	if m.dialog(msg.req.Method, p, msg.reply) {
		return nil
	}
	res, cmd, err := m.ctl(msg.req.Method, p)
	if err != nil {
		msg.reply <- err
	} else {
		msg.reply <- res
	}
	return cmd
}

func (m *Model) spaceJSON(s *doc.Space) map[string]any {
	var tabs []string
	for _, t := range s.Tabs {
		tabs = append(tabs, t.ID)
	}
	return map[string]any{"workspace_id": s.ID, "label": spaceName(s), "cwd": s.Folder, "focused": s.ID == m.view.Active,
		"agent_status": m.spaceState(s), "tabs": tabs, "git": m.gitLine(s)}
}

func (m *Model) tabJSON(s *doc.Space, t *doc.Tab) map[string]any {
	var panes []string
	for _, p := range t.Root.Panes() {
		panes = append(panes, p.Terminal)
	}
	cur := m.tab()
	return map[string]any{"tab_id": t.ID, "workspace_id": s.ID, "label": t.Name, "focused": cur != nil && cur.ID == t.ID,
		"agent_status": m.tabState(t), "panes": panes, "zoomed": m.view.Zoom[t.ID]}
}

func (m *Model) paneJSON(s *doc.Space, t *doc.Tab, n *doc.Node) map[string]any {
	out := map[string]any{"pane_id": n.Terminal, "workspace_id": s.ID, "tab_id": t.ID, "label": n.Title}
	if fn := m.focusedNode(); fn != nil && fn.ID == n.ID {
		out["focused"] = true
	}
	if term := m.terms[n.Terminal]; term != nil {
		out["cwd"] = term.Folder()
		out["agent"] = m.agentName(term)
		out["agent_status"] = term.AgentState()
		out["title"] = term.Title
		out["state"] = term.State
		if term.Status != nil {
			out["status_message"] = term.Status.Msg
		}
	}
	return out
}

// resolvePane finds a pane by terminal address (or the focused one).
func (m *Model) resolvePane(id string) (*doc.Space, *doc.Tab, *doc.Node, error) {
	if id == "" || id == "current" {
		s, t, n := m.space(), m.tab(), m.focusedNode()
		if n == nil {
			return nil, nil, nil, ctlErr{"no focused pane"}
		}
		return s, t, n, nil
	}
	s, t, n := m.doc.FindTerminal(id)
	if n == nil {
		return nil, nil, nil, ctlErr{"no pane " + id}
	}
	return s, t, n, nil
}

func dirDelta(d string) (int, int, error) {
	switch d {
	case "left":
		return -1, 0, nil
	case "right":
		return 1, 0, nil
	case "up":
		return 0, -1, nil
	case "down":
		return 0, 1, nil
	}
	return 0, 0, ctlErr{"direction must be left, right, up or down"}
}

func (m *Model) ctl(method string, p params) (any, tea.Cmd, error) {
	switch method {
	case "ui.state":
		out := map[string]any{"mode": m.mode.String()}
		if s := m.space(); s != nil {
			out["workspace_id"] = s.ID
		}
		if t := m.tab(); t != nil {
			out["tab_id"] = t.ID
		}
		if n := m.focusedNode(); n != nil {
			out["pane_id"] = n.Terminal
		}
		return out, nil, nil
	case "action.invoke", "app.run":
		name := p.s("action")
		if name == "" {
			name = p.s("command")
		}
		if _, ok := actionTitles[name]; !ok && !m.plugins.HasAction(name) {
			return nil, nil, ctlErr{"unknown action " + name}
		}
		return map[string]any{"ok": true}, m.action(name, p.n("index", 1)), nil
	case "action.list":
		var out []map[string]any
		for _, a := range allActions() {
			out = append(out, map[string]any{"action": a, "title": actionTitles[a], "keys": m.keys.describe(a)})
		}
		return out, nil, nil

	case "workspace.list":
		var out []any
		for _, s := range m.doc.Spaces {
			out = append(out, m.spaceJSON(s))
		}
		return map[string]any{"workspaces": out}, nil, nil
	case "workspace.get":
		s := m.doc.Space(p.s("workspace_id"))
		if s == nil {
			return nil, nil, ctlErr{"no workspace"}
		}
		return m.spaceJSON(s), nil, nil
	case "workspace.create":
		cwd := p.s("cwd")
		if cwd == "" {
			cwd = m.startDir
		}
		prev := m.view.Active
		m.onMachine = p.s("machine")
		m.newSpace(p.s("label"), cwd)
		m.onMachine = ""
		id := m.view.Active
		if !p.b("focus", true) {
			m.view.Active = prev
		}
		return m.spaceJSON(m.doc.Space(id)), nil, nil
	case "workspace.focus":
		m.switchSpace(p.s("workspace_id"))
		return map[string]any{"ok": true}, nil, nil
	case "workspace.rename":
		m.renameSpace(p.s("workspace_id"), p.s("label"))
		return map[string]any{"ok": true}, nil, nil
	case "workspace.close":
		m.closeSpace(p.s("workspace_id"))
		return map[string]any{"ok": true}, nil, nil

	case "tab.list":
		var out []any
		for _, s := range m.doc.Spaces {
			if w := p.s("workspace_id"); w != "" && w != s.ID {
				continue
			}
			for _, t := range s.Tabs {
				out = append(out, m.tabJSON(s, t))
			}
		}
		return map[string]any{"tabs": out}, nil, nil
	case "tab.create":
		if w := p.s("workspace_id"); w != "" {
			m.switchSpace(w)
		}
		s := m.space()
		if s == nil {
			return nil, nil, ctlErr{"no workspace"}
		}
		prev := m.view.Tabs[s.ID]
		cwd := p.s("cwd")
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
			return nil, nil, ctlErr{"could not add a tab"}
		}
		tid := nt.ID
		m.addPane(s.ID, tid, "", doc.Row, nil, cwd)
		m.view.Tabs[s.ID] = tid
		if !p.b("focus", true) && prev != "" {
			m.view.Tabs[s.ID] = prev
		}
		if t := m.doc.Space(s.ID).Tab(tid); t != nil {
			return m.tabJSON(m.doc.Space(s.ID), t), nil, nil
		}
		return nil, nil, ctlErr{"tab vanished"}
	case "tab.get", "tab.focus", "tab.rename", "tab.close":
		id := p.s("tab_id")
		for _, s := range m.doc.Spaces {
			if t := s.Tab(id); t != nil {
				switch method {
				case "tab.focus":
					m.switchSpace(s.ID)
					m.switchTab(id)
				case "tab.rename":
					m.renameTab(id, p.s("label"))
				case "tab.close":
					m.closeTab(id)
					return map[string]any{"ok": true}, nil, nil
				}
				return m.tabJSON(s, t), nil, nil
			}
		}
		return nil, nil, ctlErr{"no tab " + id}

	case "pane.list":
		var out []any
		for _, s := range m.doc.Spaces {
			if w := p.s("workspace_id"); w != "" && w != s.ID {
				continue
			}
			for _, t := range s.Tabs {
				for _, n := range t.Root.Panes() {
					out = append(out, m.paneJSON(s, t, n))
				}
			}
		}
		return map[string]any{"panes": out}, nil, nil
	case "pane.current", "pane.get":
		s, t, n, err := m.resolvePane(p.s("pane_id"))
		if err != nil {
			return nil, nil, err
		}
		return m.paneJSON(s, t, n), nil, nil
	case "pane.split":
		s, t, n, err := m.resolvePane(p.s("pane_id"))
		if err != nil {
			return nil, nil, err
		}
		axis := doc.Row
		if p.s("direction") == "down" {
			axis = doc.Column
		}
		cwd := p.s("cwd")
		if cwd == "" {
			if term := m.terms[n.Terminal]; term != nil {
				cwd = term.Folder()
			}
		}
		var argv []string
		if c := p.s("command"); c != "" {
			argv = []string{"sh", "-c", c}
		}
		prevFocus := m.view.Focus[t.ID]
		id := m.addPane(s.ID, t.ID, n.ID, axis, argv, cwd)
		if r := p["ratio"]; r != nil {
			if f, ok := r.(float64); ok {
				m.setRatioOf(t.ID, n.ID, f)
			}
		}
		if !p.b("focus", true) {
			m.view.Focus[t.ID] = prevFocus
		}
		nn := m.findTab(t.ID).Root.Find(id)
		if nn == nil {
			return nil, nil, ctlErr{"split failed"}
		}
		return m.paneJSON(s, t, nn), nil, nil
	case "pane.focus":
		if d := p.s("direction"); d != "" {
			dx, dy, err := dirDelta(d)
			if err != nil {
				return nil, nil, err
			}
			m.focusDir(dx, dy)
			return map[string]any{"ok": true}, nil, nil
		}
		if !m.focusTerminal(p.s("pane_id")) {
			return nil, nil, ctlErr{"no pane"}
		}
		return map[string]any{"ok": true}, nil, nil
	case "pane.close":
		_, t, n, err := m.resolvePane(p.s("pane_id"))
		if err != nil {
			return nil, nil, err
		}
		m.closeNode(t.ID, n.ID)
		return map[string]any{"ok": true}, nil, nil
	case "pane.rename":
		_, t, n, err := m.resolvePane(p.s("pane_id"))
		if err != nil {
			return nil, nil, err
		}
		m.renamePane(t.ID, n.ID, p.s("label"))
		return map[string]any{"ok": true}, nil, nil
	case "pane.zoom":
		_, t, n, err := m.resolvePane(p.s("pane_id"))
		if err != nil {
			return nil, nil, err
		}
		m.view.Focus[t.ID] = n.ID
		switch {
		case p.b("on", false):
			m.view.Zoom[t.ID] = true
		case p.b("off", false):
			m.view.Zoom[t.ID] = false
		default:
			m.view.Zoom[t.ID] = !m.view.Zoom[t.ID]
		}
		return map[string]any{"zoomed": m.view.Zoom[t.ID]}, nil, nil
	case "pane.resize", "pane.swap":
		_, t, n, err := m.resolvePane(p.s("pane_id"))
		if err != nil {
			return nil, nil, err
		}
		m.view.Focus[t.ID] = n.ID
		if method == "pane.swap" && p.s("target_pane_id") != "" {
			_, _, o, err := m.resolvePane(p.s("target_pane_id"))
			if err != nil {
				return nil, nil, err
			}
			m.swapNodes(t.ID, n.ID, o.ID)
			return map[string]any{"ok": true}, nil, nil
		}
		dx, dy, err := dirDelta(p.s("direction"))
		if err != nil {
			return nil, nil, err
		}
		if method == "pane.swap" {
			m.swapDir(dx, dy)
		} else {
			m.resize(dx, dy)
		}
		return map[string]any{"ok": true}, nil, nil
	case "pane.send_text", "pane.run":
		_, _, n, err := m.resolvePane(p.s("pane_id"))
		if err != nil {
			return nil, nil, err
		}
		txt := p.s("text")
		if method == "pane.run" {
			txt = p.s("command") + "\r"
		}
		m.sendBytes(n.Terminal, []byte(txt))
		return map[string]any{"ok": true}, nil, nil
	case "pane.send_keys":
		_, _, n, err := m.resolvePane(p.s("pane_id"))
		if err != nil {
			return nil, nil, err
		}
		keys, _ := p["keys"].([]any)
		var b []byte
		for _, k := range keys {
			s, _ := k.(string)
			b = append(b, namedKey(s)...)
		}
		m.sendBytes(n.Terminal, b)
		return map[string]any{"ok": true}, nil, nil

	case "agent.list":
		var out []any
		for _, a := range m.agentList() {
			s, t, n := m.doc.FindTerminal(a.Address)
			if n != nil {
				out = append(out, m.paneJSON(s, t, n))
			}
		}
		return map[string]any{"agents": out}, nil, nil
	case "agent.focus":
		if !m.focusTerminal(p.s("pane_id")) {
			return nil, nil, ctlErr{"no agent"}
		}
		return map[string]any{"ok": true}, nil, nil

	case "notification.show":
		title, body := p.s("title"), p.s("body")
		switch p.s("sound") {
		case "done":
			go playFile(m.cfg.UI.Sound.Done, "done")
		case "request":
			go playFile(m.cfg.UI.Sound.Request, "blocked")
		}
		m.toasts = append(m.toasts, toast{title: title, body: body, state: "done", until: time.Now().Add(6 * time.Second)})
		return map[string]any{"ok": true}, nil, nil

	case "plugin.list":
		var out []any
		for _, pl := range m.plugins.List() {
			out = append(out, map[string]any{"id": pl.ID, "name": pl.Name, "version": pl.Version, "root": pl.Root, "enabled": !pl.Disabled})
		}
		return map[string]any{"plugins": out}, nil, nil
	case "plugin.reload":
		errs := m.plugins.Load()
		m.rebuildKeys()
		var es []string
		for _, e := range errs {
			es = append(es, e.Error())
		}
		return map[string]any{"errors": es}, nil, nil
	case "plugin.action.list":
		var out []any
		for _, a := range m.plugins.Actions() {
			out = append(out, map[string]any{"action": a.Qualified, "title": a.Title, "contexts": a.Contexts})
		}
		return map[string]any{"actions": out}, nil, nil
	case "plugin.action.invoke":
		a := p.s("action")
		if !m.plugins.HasAction(a) {
			return nil, nil, ctlErr{"no plugin action " + a}
		}
		m.invokePluginAction(a, "api")
		return map[string]any{"ok": true}, nil, nil
	case "plugin.pane.open":
		m.openPluginPane(p.s("pane"))
		return map[string]any{"ok": true}, nil, nil
	case "plugin.panel.toggle":
		m.togglePanel(p.s("panel"))
		return map[string]any{"open": m.panels[p.s("panel")] != nil}, nil, nil
	case "plugin.panel.list":
		var out []any
		for _, pl := range m.plugins.Panels() {
			out = append(out, map[string]any{"panel": pl.Qualified, "title": pl.Title, "place": pl.Place, "open": m.panels[pl.Qualified] != nil})
		}
		return map[string]any{"panels": out}, nil, nil
	case "plugin.pane.close", "popup.close":
		m.closePopup()
		return map[string]any{"ok": true}, nil, nil
	case "plugin.log.list":
		var out []any
		for _, l := range m.plugins.Logs() {
			if id := p.s("plugin_id"); id != "" && id != l.Plugin {
				continue
			}
			out = append(out, map[string]any{"plugin": l.Plugin, "kind": l.Kind, "id": l.ID, "code": l.Code, "output": l.Output, "at": l.At})
		}
		return map[string]any{"logs": out}, nil, nil
	case "pane.report_metadata", "workspace.report_metadata":
		id := p.s("pane_id")
		if method == "workspace.report_metadata" {
			id = p.s("workspace_id")
		} else if _, _, n, err := m.resolvePane(id); err == nil {
			id = n.Terminal
		}
		if id == "" {
			return nil, nil, ctlErr{"no target"}
		}
		if m.meta[id] == nil {
			m.meta[id] = map[string]string{}
		}
		if toks, ok := p["tokens"].(map[string]any); ok {
			for k, v := range toks {
				m.meta[id][k] = fmt.Sprint(v)
			}
		}
		if clear, ok := p["clear"].([]any); ok {
			for _, k := range clear {
				delete(m.meta[id], fmt.Sprint(k))
			}
		}
		return map[string]any{"ok": true}, nil, nil
	case "server.reload_config":
		m.reloadConfig()
		return map[string]any{"ok": true}, nil, nil
	}
	return nil, nil, ctlErr{"unknown method " + method}
}

// sendBytes types into a terminal: through the attached stream when shown,
// else straight to the core.
func (m *Model) sendBytes(addr string, b []byte) {
	if p := m.panes[addr]; p != nil {
		p.Write(b)
		return
	}
	cols, rows := 80, 24
	if t := m.terms[addr]; t != nil && t.Cols > 0 {
		cols, rows = t.Cols, t.Rows // keep its size
	}
	go func() {
		c, err := hc.Connect()
		if err != nil {
			return
		}
		defer c.Close()
		s, _, err := c.Attach(addr, cols, rows, 0, nil)
		if err != nil {
			return
		}
		_ = s.Write(b)
		time.Sleep(50 * time.Millisecond)
		_ = s.Close()
	}()
}

func (m *Model) setRatioOf(tabID, nodeID string, ratio float64) {
	_ = m.mutate(func(d *doc.Document) bool {
		for _, s := range d.Spaces {
			if t := s.Tab(tabID); t != nil {
				parent := t.Root.Parent(nodeID)
				if parent == nil {
					return false
				}
				for i, c := range parent.Children {
					if c.ID == nodeID && i+1 < len(parent.Children) {
						return t.Root.SetRatio(parent.ID, i, ratio)
					}
				}
			}
		}
		return false
	})
}

// namedKey encodes herdr's send-keys names (enter, esc, tab, ctrl+c, up …).
func namedKey(k string) []byte {
	switch strings.ToLower(k) {
	case "enter", "return":
		return []byte("\r")
	case "esc", "escape":
		return []byte("\x1b")
	case "tab":
		return []byte("\t")
	case "backspace":
		return []byte("\x7f")
	case "space":
		return []byte(" ")
	case "up":
		return []byte("\x1b[A")
	case "down":
		return []byte("\x1b[B")
	case "right":
		return []byte("\x1b[C")
	case "left":
		return []byte("\x1b[D")
	case "home":
		return []byte("\x1b[H")
	case "end":
		return []byte("\x1b[F")
	case "pageup", "pgup":
		return []byte("\x1b[5~")
	case "pagedown", "pgdown":
		return []byte("\x1b[6~")
	case "delete":
		return []byte("\x1b[3~")
	}
	if strings.HasPrefix(strings.ToLower(k), "ctrl+") && len(k) == 6 {
		c := k[5] | 0x20
		if c >= 'a' && c <= 'z' {
			return []byte{c - 'a' + 1}
		}
	}
	return []byte(k)
}

// dialog opens a plugin-requested dialog; the reply goes out when the
// person answers.
func (m *Model) dialog(method string, p params, reply chan any) bool {
	cancelled := func() { reply <- ctlErr{"cancelled"} }
	switch method {
	case "ui.prompt":
		pr := newPrompt(p.s("title"), p.s("value"), func(v string) { reply <- map[string]any{"value": v} })
		pr.cancel = cancelled
		m.overlay = pr
	case "ui.confirm":
		c := newConfirm(p.s("title"), p.s("detail"), func() { reply <- map[string]any{"confirmed": true} })
		c.no = func() { reply <- map[string]any{"confirmed": false} }
		m.overlay = c
	case "ui.pick":
		raw, _ := p["items"].([]any)
		var items []item
		for i, x := range raw {
			i, label := i, fmt.Sprint(x)
			items = append(items, item{label: label, run: func() tea.Cmd { reply <- map[string]any{"index": i, "value": label}; return nil }})
		}
		l := newList(p.s("title"), items)
		l.cancel = cancelled
		m.overlay = l
	default:
		return false
	}
	return true
}

var docNameRe = strings.NewReplacer(" ", "-", "/", "-", ":", "-")

// store is a small persisted key/value space per plugin, kept in the core
// (so it survives restarts and is shared by every herdr-tuios on that core).
func (m *Model) store(method string, p params) (any, error) {
	id := strings.ToLower(docNameRe.Replace(p.s("plugin")))
	if id == "" {
		id = "shared"
	}
	name := "ht-" + id
	if len(name) > 32 {
		name = name[:32]
	}
	for try := 0; try < 4; try++ {
		var cur struct {
			Value   map[string]any `json:"value"`
			Version uint64         `json:"version"`
		}
		if err := m.core.Call("doc.get", map[string]any{"name": name}, &cur); err != nil {
			return nil, err
		}
		if cur.Value == nil {
			cur.Value = map[string]any{}
		}
		switch method {
		case "store.list":
			return map[string]any{"values": cur.Value}, nil
		case "store.get":
			return map[string]any{"value": cur.Value[p.s("key")]}, nil
		}
		if p["value"] == nil {
			delete(cur.Value, p.s("key"))
		} else {
			cur.Value[p.s("key")] = p["value"]
		}
		err := m.core.Call("doc.set", map[string]any{"name": name, "value": cur.Value, "version": cur.Version}, nil)
		var rpc *hc.RPCError
		if err == nil {
			return map[string]any{"ok": true}, nil
		}
		if !errors.As(err, &rpc) || rpc.Data.Kind != "conflict" {
			return nil, err
		}
	}
	return nil, errors.New("store kept changing")
}
