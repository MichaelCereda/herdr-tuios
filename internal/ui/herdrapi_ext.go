package ui

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Version is this build's version, set by main.
var Version = "dev"

// offLoop answers the calls that wait (on the core, on time or on an
// agent) without holding up the UI loop. ok false: not one of them.
func (m *Model) offLoop(method string, p params) (any, error, bool) {
	switch method {
	case "store.get", "store.set", "store.list":
		r, err := m.store(method, p)
		return r, err, true
	case "pane.read", "agent.read":
		key := "pane_id"
		if method == "agent.read" {
			key = "target"
		}
		where, err := m.resolveOff(p.s(key), method == "agent.read")
		if err != nil {
			return nil, err, true
		}
		r, err := m.readPane(where, p)
		if err != nil {
			return nil, err, true
		}
		return res("pane_read", "read", r), nil, true
	case "pane.wait_for_output":
		where, err := m.resolveOff(p.s("pane_id"), false)
		if err != nil {
			return nil, err, true
		}
		match := asMap(p["match"])
		deadline := deadlineOf(p, 0)
		for {
			r, err := m.readPane(where, p)
			if err != nil {
				return nil, err, true
			}
			if line, ok := matchLine(r["text"].(string), params(match)); ok {
				return res("output_matched", "pane_id", where["terminal"], "matched_line", line, "read", r, "revision", 0), nil, true
			}
			if !deadline.IsZero() && time.Now().After(deadline) {
				return nil, apiErr{"timeout", "no matching output before the timeout"}, true
			}
			time.Sleep(250 * time.Millisecond)
		}
	case "agent.wait":
		r, err := m.waitAgent(p.s("target"), p["until"], deadlineOf(p, 0))
		if err != nil {
			return nil, err, true
		}
		return res("agent_info", "agent", r), nil, true
	case "agent.prompt":
		where, err := m.resolveOff(p.s("target"), true)
		if err != nil {
			return nil, err, true
		}
		if err := m.core.CallTimeout("terminal.send", map[string]any{"terminal": where["terminal"], "text": p.s("text")}, nil, 0); err != nil {
			return nil, err, true
		}
		if w := asMap(p["wait"]); p["wait"] != nil && (len(w) > 0 || p.b("wait", false)) {
			time.Sleep(500 * time.Millisecond) // let it start working
			r, err := m.waitAgent(p.s("target"), w["until"], deadlineOf(params(w), 0))
			if err != nil {
				return nil, err, true
			}
			return res("agent_prompted", "agent", r), nil, true
		}
		r := m.inLoop(ctlReq{Method: "agent.get", Params: mustJSON(map[string]any{"target": p.s("target")})}, nil)
		if e, ok := r["error"]; ok {
			return nil, apiErr{"not_found", fmt.Sprint(asMap(e)["message"])}, true
		}
		return res("agent_prompted", "agent", asMap(r["result"])["agent"]), nil, true
	case "events.wait":
		me := asMap(p["match_event"])
		kind := params(me).s("event")
		s := &subscriber{types: map[string]params{strings.Replace(kind, "_", ".", 1): params(me)}, ch: make(chan map[string]any, 16)}
		addSub(s)
		defer removeSub(s)
		var timeout <-chan time.Time
		if d := deadlineOf(p, 0); !d.IsZero() {
			timeout = time.After(time.Until(d))
		}
		for {
			select {
			case ev := <-s.ch:
				if matchesEvent(asMap(ev["data"]), params(me)) {
					return res("wait_matched", "event", ev), nil, true
				}
			case <-timeout:
				return nil, apiErr{"timeout", "no matching event before the timeout"}, true
			}
		}
	}
	return nil, nil, false
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func deadlineOf(p params, def time.Duration) time.Time {
	if ms := p.n("timeout_ms", 0); ms > 0 {
		return time.Now().Add(time.Duration(ms) * time.Millisecond)
	}
	if def > 0 {
		return time.Now().Add(def)
	}
	return time.Time{}
}

// resolveOff asks the UI loop where a pane (or agent) is.
func (m *Model) resolveOff(id string, agent bool) (map[string]any, error) {
	r := m.inLoop(ctlReq{Method: "__where", Params: mustJSON(map[string]any{"id": id, "agent": agent})}, nil)
	if e, ok := r["error"]; ok {
		em := asMap(e)
		return nil, apiErr{fmt.Sprint(em["code"]), fmt.Sprint(em["message"])}
	}
	return asMap(r["result"]), nil
}

// readPane reads a pane's screen (and history) from the core.
func (m *Model) readPane(where map[string]any, p params) (map[string]any, error) {
	source := p.s("source")
	if source == "" {
		source = "visible"
	}
	lines := p.n("lines", 0)
	hist := 0
	if source != "visible" {
		hist = max(lines, 1000)
	}
	var r struct {
		Text string `json:"text"`
	}
	if err := m.core.Call("terminal.read", map[string]any{"terminal": where["terminal"], "lines": hist}, &r); err != nil {
		return nil, apiErr{"read_failed", err.Error()}
	}
	text := strings.TrimRight(r.Text, "\n")
	truncated := false
	if lines > 0 {
		all := strings.Split(text, "\n")
		if len(all) > lines {
			all, truncated = all[len(all)-lines:], true
		}
		text = strings.Join(all, "\n")
	}
	format := p.s("format")
	if format == "" {
		format = "text"
	}
	return map[string]any{"pane_id": where["terminal"], "workspace_id": where["workspace_id"], "tab_id": where["tab_id"],
		"text": text, "format": format, "source": source, "revision": 0, "truncated": truncated}, nil
}

func matchLine(text string, mt params) (string, bool) {
	v := mt.s("value")
	var re *regexp.Regexp
	if mt.s("type") == "regex" {
		var err error
		if re, err = regexp.Compile(v); err != nil {
			return "", false
		}
	}
	for _, l := range strings.Split(text, "\n") {
		if (re != nil && re.MatchString(l)) || (re == nil && strings.Contains(l, v)) {
			return l, true
		}
	}
	return "", false
}

func (m *Model) waitAgent(target string, until any, deadline time.Time) (map[string]any, error) {
	want := map[string]bool{}
	if u, ok := until.([]any); ok {
		for _, x := range u {
			want[fmt.Sprint(x)] = true
		}
	}
	if len(want) == 0 { // not working any more
		want = map[string]bool{"idle": true, "done": true, "blocked": true, "unknown": true}
	}
	for {
		r := m.inLoop(ctlReq{Method: "agent.get", Params: mustJSON(map[string]any{"target": target})}, nil)
		if e, ok := r["error"]; ok {
			em := asMap(e)
			return nil, apiErr{fmt.Sprint(em["code"]), fmt.Sprint(em["message"])}
		}
		a := asMap(asMap(r["result"])["agent"])
		if want[fmt.Sprint(a["agent_status"])] {
			return a, nil
		}
		if !deadline.IsZero() && time.Now().After(deadline) {
			return nil, apiErr{"timeout", "agent did not reach the state before the timeout"}
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func matchesEvent(data map[string]any, f params) bool {
	for _, k := range []string{"pane_id", "workspace_id", "tab_id", "agent_status", "label"} {
		if v := f.s(k); v != "" && data[k] != nil && fmt.Sprint(data[k]) != v {
			return false
		}
	}
	return true
}

func addSub(s *subscriber) {
	subs.Lock()
	subs.list = append(subs.list, s)
	subs.Unlock()
}

func removeSub(s *subscriber) {
	subs.Lock()
	defer subs.Unlock()
	for i, x := range subs.list {
		if x == s {
			subs.list = append(subs.list[:i], subs.list[i+1:]...)
			return
		}
	}
}

// subscribe serves an events.subscribe connection until it closes.
func (m *Model) subscribe(req ctlReq, p params, enc *json.Encoder) {
	list, _ := p["subscriptions"].([]any)
	if len(list) == 0 {
		_ = enc.Encode(reply(req.ID, nil, badParams("subscriptions is required")))
		return
	}
	s := &subscriber{types: map[string]params{}, ch: make(chan map[string]any, 1024)}
	var outputs []params
	for _, x := range list {
		f := params(asMap(x))
		if f.s("type") == "pane.output_matched" {
			outputs = append(outputs, f)
			continue
		}
		s.types[f.s("type")] = f
	}
	addSub(s)
	defer removeSub(s)
	if err := enc.Encode(reply(req.ID, res("subscription_started"), nil)); err != nil {
		return
	}
	done := make(chan struct{})
	defer close(done)
	for _, f := range outputs { // output matches are polled
		go m.watchOutput(f, s, done)
	}
	for ev := range s.ch {
		if s.dropped {
			_ = enc.Encode(reply(req.ID, nil, apiErr{"events_lost", "the subscriber fell behind; resubscribe"}))
			return
		}
		if err := enc.Encode(ev); err != nil {
			return
		}
	}
}

func (m *Model) watchOutput(f params, s *subscriber, done chan struct{}) {
	where, err := m.resolveOff(f.s("pane_id"), false)
	if err != nil {
		return
	}
	last := ""
	for {
		select {
		case <-done:
			return
		case <-time.After(300 * time.Millisecond):
		}
		r, err := m.readPane(where, f)
		if err != nil {
			continue
		}
		if line, ok := matchLine(r["text"].(string), params(asMap(f["match"]))); ok && line != last {
			last = line
			ev := map[string]any{"event": "pane_output_matched", "data": map[string]any{"type": "pane_output_matched",
				"pane_id": where["terminal"], "matched_line": line, "read": r, "revision": 0}}
			select {
			case s.ch <- ev:
			default:
			}
		}
	}
}

// extension answers herdr-tuios's own methods (beyond herdr's API).
func (m *Model) extension(method string, p params) (map[string]any, tea.Cmd, error) {
	switch method {
	case "__where":
		var s, t, n = m.paneByID(p.s("id"))
		if n == nil && p.b("agent", false) {
			s, t, n, _ = m.agentTarget(p.s("id"))
		}
		if n == nil {
			return nil, nil, notFound("pane " + p.s("id"))
		}
		return map[string]any{"terminal": n.Terminal, "workspace_id": s.ID, "tab_id": t.ID}, nil, nil
	// The desktop app's commands (herdr-app docs/commands.md), by its names.
	case "terminal.pin", "terminal.peek", "terminal.keep", "terminal.park", "terminal.unread":
		addr := p.s("terminal")
		t := m.terms[addr]
		if t == nil {
			return nil, nil, notFound("terminal " + addr)
		}
		switch method {
		case "terminal.pin":
			m.setPinned(addr, p.b("pinned", true))
		case "terminal.peek":
			m.peek(addr)
		case "terminal.keep":
			m.keepAsTab(addr)
		case "terminal.park":
			m.park(addr)
		case "terminal.unread":
			m.markUnread(addr)
		}
		return res("ok", "terminal", addr), nil, nil
	case "tab.settle", "tab.unsettle":
		s, t := m.space(), m.tab()
		if id := p.s("id"); id != "" {
			s, t = m.tabByID(id)
		}
		if t == nil {
			return nil, nil, notFound("tab " + p.s("id"))
		}
		if method == "tab.settle" {
			m.settle(s, t)
		} else {
			delete(m.view.Settled, t.ID)
			m.view.save()
		}
		return res("ok", "tab_id", t.ID), nil, nil
	case "space.new", "tab.new": // desktop names: optionally start an agent (argv) with a first message (task)
		var argv []string
		if a, ok := p["argv"].([]any); ok {
			for _, x := range a {
				argv = append(argv, fmt.Sprint(x))
			}
		}
		if method == "space.new" {
			folder := expandHome(p.s("folder"))
			m.onMachine = p.s("machine")
			if folder == "" {
				if m.onMachine != "" {
					folder = m.remoteHome(m.onMachine)
				} else {
					folder = m.startDir
				}
			}
			prev := m.view.Active
			m.newSpace(p.s("name"), folder)
			m.onMachine = ""
			s := m.space()
			if s == nil || m.view.Active == prev {
				return nil, nil, apiErr{"internal", "space was not created" + m.lastErr()}
			}
			t := s.Tabs[0]
			if len(argv) > 0 {
				if ps := t.Root.Panes(); len(ps) > 0 { // run the agent in its first terminal
					m.sendBytes(ps[0].Terminal, []byte(shellJoin(argv)+"\r"))
					m.sendTask(ps[0].Terminal, p.s("task"))
				}
			}
			if !p.b("focus", true) {
				m.view.Active = prev
			}
			return res("space_created", "space", m.wsInfo(s), "tab", m.tabInfo(s, t), "root_pane", m.rootPaneInfo(s, t)), nil, nil
		}
		if id := p.s("space"); id != "" {
			if s := m.doc.Space(id); s != nil {
				m.view.Active = s.ID
			}
		}
		node := m.newTabArgv(p.s("name"), argv)
		addr := m.terminalOfNode(node)
		if addr == "" {
			return nil, nil, apiErr{"internal", "tab was not created" + m.lastErr()}
		}
		m.sendTask(addr, p.s("task"))
		s, t, _ := m.doc.FindTerminal(addr)
		return res("tab_created", "tab", m.tabInfo(s, t), "root_pane", m.rootPaneInfo(s, t)), nil, nil
	case "app.feedback": // a draft for the person to review and send
		path, err := m.feedbackDraft(p.s("message"), p.s("from"))
		if err != nil {
			return nil, nil, apiErr{"internal", err.Error()}
		}
		return res("ok", "draft", path), nil, nil
	case "app.welcome":
		m.overlay = &onboardingOverlay{}
		return res("ok"), nil, nil
	case "app.whats_new", "app.check_updates", "app.update", "app.zoom_in", "app.zoom_out", "app.zoom_reset",
		"app.quit", "app.hide", "app.hide_others", "app.show_all", "window.close", "window.minimize", "window.maximize":
		action := map[string]string{"app.whats_new": "whats_new", "app.check_updates": "check_updates", "app.update": "update",
			"app.zoom_in": "zoom_in", "app.zoom_out": "zoom_out", "app.zoom_reset": "zoom_reset", "app.quit": "quit",
			"app.hide": "window_minimize", "app.hide_others": "hide_others", "app.show_all": "show_all", "window.close": "quit", "window.minimize": "window_minimize", "window.maximize": "window_maximize"}[method]
		return res("ok", "action", action), m.action(action, 0), nil
	case "layout.select": // show one child of a stack: panels docked on one side
		place, child := p.s("stack"), p.s("child")
		def, ok := m.panelDef(child)
		if !ok {
			return nil, nil, apiErr{"not_found", "no panel " + child}
		}
		if place == "" {
			place = orDefault(def.Place, "right")
		}
		for _, q := range m.panelOrder() {
			if q != child && orDefault(m.panels[q].def.Place, "right") == place {
				m.closePanel(q)
			}
		}
		if m.panels[child] == nil {
			m.togglePanel(child)
		}
		m.view.save()
		return res("ok", "shown", m.currentLayout()), nil, nil
	case "layout.list":
		return res("layout_list", "layouts", layoutNames(), "current", orDefault(m.view.Layout, "herdr"), "shown", m.currentLayout()), nil, nil
	case "layout.switch":
		if err := m.switchLayout(p.s("name")); err != nil {
			return nil, nil, apiErr{"not_found", err.Error()}
		}
		return res("ok", "layout", m.view.Layout), nil, nil
	case "layout.clone": // copy a layout (or what's shown) to a personal one and show it
		name := p.s("name")
		l := m.currentLayout()
		if name != "" {
			var err error
			if l, err = loadLayout(name); err != nil {
				return nil, nil, apiErr{"not_found", err.Error()}
			}
		} else {
			name = orDefault(m.view.Layout, "herdr")
		}
		as := orDefault(p.s("as"), name+"-copy")
		if err := saveLayout(as, l); err != nil {
			return nil, nil, apiErr{"invalid_params", err.Error()}
		}
		m.applyLayout(as, l)
		return res("ok", "layout", as), nil, nil
	case "layout.set": // replace a personal layout, from JSON
		b, _ := json.Marshal(p["layout"])
		var l layoutSpec
		if err := json.Unmarshal(b, &l); err != nil {
			return nil, nil, apiErr{"invalid_params", err.Error()}
		}
		name := orDefault(p.s("name"), m.view.Layout)
		if err := saveLayout(name, l); err != nil {
			return nil, nil, apiErr{"invalid_params", err.Error()}
		}
		m.applyLayout(name, l)
		return res("ok", "layout", name), nil, nil
	case "layout.toggle", "layout.show", "layout.hide":
		if err := m.layoutPart(strings.TrimPrefix(method, "layout."), p.s("id")); err != nil {
			return nil, nil, apiErr{"not_found", err.Error()}
		}
		return res("ok", "shown", m.currentLayout()), nil, nil
	case "layout.resize":
		w, _ := p["weight"].(float64)
		if err := m.layoutResize(p.s("id"), p.n("px", 0), w); err != nil {
			return nil, nil, apiErr{"invalid_params", err.Error()}
		}
		return res("ok", "shown", m.currentLayout()), nil, nil
	case "layout.reset": // back to the layout as saved, without this screen's changes
		if err := m.switchLayout(orDefault(p.s("name"), orDefault(m.view.Layout, "herdr"))); err != nil {
			return nil, nil, apiErr{"not_found", err.Error()}
		}
		return res("ok", "layout", m.view.Layout), nil, nil
	case "agent.select":
		ag := m.agentList()
		i := p.n("index", 0)
		if i < 1 || i > len(ag) {
			return nil, nil, notFound("agent " + p.s("index"))
		}
		m.focusTerminal(ag[i-1].Address)
		return res("ok", "terminal", ag[i-1].Address), nil, nil
	case "ui.state":
		out := res("ui_state", "mode", m.mode.String(), "version", FullVersion())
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
			return nil, nil, notFound("action " + name)
		}
		return res("ok"), m.action(name, p.n("index", 1)), nil
	case "action.list":
		var out []any
		for _, a := range allActions() {
			out = append(out, map[string]any{"action": a, "title": actionTitles[a], "keys": m.keys.describe(a)})
		}
		return res("action_list", "actions", out), nil, nil
	case "plugin.reload":
		var es []string
		for _, e := range m.plugins.Load() {
			es = append(es, e.Error())
		}
		m.rebuildKeys()
		return res("ok", "errors", es), nil, nil
	case "plugin.panel.toggle":
		m.togglePanel(p.s("panel"))
		return res("ok", "open", m.panels[p.s("panel")] != nil), nil, nil
	case "plugin.panel.list":
		var out []any
		for _, pl := range m.plugins.Panels() {
			out = append(out, map[string]any{"panel": pl.Qualified, "title": pl.Title, "place": pl.Place, "open": m.panels[pl.Qualified] != nil})
		}
		return res("panel_list", "panels", orEmpty(out)), nil, nil
	}
	return nil, nil, apiErr{"unknown_method", "unknown method " + method}
}
