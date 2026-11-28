package ui

import (
	"encoding/json"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MichaelCereda/herdr-tuios/internal/doc"
)

// pluginContext is HERDR_PLUGIN_CONTEXT_JSON (herdr's fields).
func (m *Model) pluginContext(extra map[string]any) map[string]any {
	ctx := map[string]any{}
	if s := m.space(); s != nil {
		ctx["workspace_id"] = s.ID
		ctx["workspace_label"] = spaceName(s)
		ctx["workspace_cwd"] = s.Folder
	}
	if t := m.tab(); t != nil {
		ctx["tab_id"] = t.ID
		ctx["tab_label"] = t.Name
	}
	if n := m.focusedNode(); n != nil {
		ctx["focused_pane_id"] = n.Terminal
		if t := m.terms[n.Terminal]; t != nil {
			ctx["focused_pane_cwd"] = t.Folder()
			ctx["focused_pane_agent"] = m.agentName(t)
			ctx["focused_pane_status"] = m.stateOf(t)
		}
	}
	if s := m.plugins.Selection(); s != "" {
		ctx["selected_text"] = s
	}
	for k, v := range extra {
		ctx[k] = v
	}
	return ctx
}

// pluginEnv is what every plugin command gets.
func (m *Model) pluginEnv(extra map[string]any) []string {
	ctx := m.pluginContext(extra)
	b, _ := json.Marshal(ctx)
	self, _ := os.Executable()
	env := []string{
		"HERDR_ENV=1", "HERDR_BIN_PATH=" + self, "HERDR_SOCKET_PATH=" + ControlSocket(),
		"HERDR_PLUGIN_CONTEXT_JSON=" + string(b),
	}
	if v, ok := ctx["workspace_id"].(string); ok {
		env = append(env, "HERDR_WORKSPACE_ID="+v)
	}
	if v, ok := ctx["tab_id"].(string); ok {
		env = append(env, "HERDR_TAB_ID="+v)
	}
	if v, ok := ctx["focused_pane_id"].(string); ok {
		env = append(env, "HERDR_PANE_ID="+v)
	}
	return env
}

func (m *Model) pluginEnvList(extra map[string]any) []string { return m.pluginEnv(extra) }

func (m *Model) invokePluginAction(q, source string) {
	if err := m.plugins.Run(q, m.pluginEnv(map[string]any{"invocation_source": source, "correlation_id": time.Now().Format("150405.000")})); err != nil {
		m.flash(err.Error())
	}
}

// openPluginPane opens a plugin's pane where its placement says.
func (m *Model) openPluginPane(q string) {
	argv, root, placement, w, h, ok := m.plugins.Pane(q)
	if !ok || len(argv) == 0 {
		m.flash("no plugin pane " + q)
		return
	}
	s, t := m.space(), m.tab()
	if s == nil || t == nil {
		return
	}
	p := m.plugins.PluginOf(q)
	env := append(m.pluginEnv(map[string]any{"invocation_source": "pane"}), m.plugins.Env(p)...)
	env = append(env, "HERDR_PLUGIN_ENTRYPOINT_ID="+strings.TrimPrefix(q, p.ID+"."))
	// The core runs it, so pass the environment through env(1).
	full := append([]string{"env"}, env...)
	full = append(full, argv...)
	switch placement {
	case "split", "tab", "zoomed":
		if placement == "tab" {
			m.newTabWith(p.Name, full, root)
			return
		}
		from := ""
		if n := m.focusedNode(); n != nil {
			from = n.ID
		}
		m.addPane(s.ID, t.ID, from, doc.Row, full, root)
		if placement == "zoomed" {
			m.view.Zoom[t.ID] = true
		}
	default: // overlay, popup
		addr, err := m.runTerminal(s, t, full, root, map[string]string{"herdr.space": "", "herdr.tab": "", "herdr.plugin": p.ID})
		if err != nil {
			m.flash(err.Error())
			return
		}
		if placement == "overlay" && w == "" {
			w, h = "100%", "100%"
		}
		m.openPopup(addr, w, h, p.Name, true)
	}
}

func (m *Model) newTabWith(name string, argv []string, cwd string) {
	s := m.space()
	if s == nil {
		return
	}
	var nt *doc.Tab
	_ = m.mutate(func(d *doc.Document) bool {
		ds := d.Space(s.ID)
		if ds == nil {
			return false
		}
		nt = ds.NewTab(name)
		return true
	})
	if nt == nil {
		return
	}
	tid := nt.ID
	m.view.Tabs[s.ID] = tid
	m.addPane(s.ID, tid, "", doc.Row, argv, cwd)
}

// pluginMenuItems are plugin actions for a context menu.
func (m *Model) pluginMenuItems(context string) []item {
	var out []item
	for _, a := range m.plugins.Actions() {
		a := a
		match := false
		for _, c := range a.Contexts {
			if c == context || c == "global" {
				match = true
			}
		}
		if match {
			out = append(out, item{label: a.Title, right: a.Plugin, run: func() tea.Cmd { m.invokePluginAction(a.Qualified, "menu"); return nil }})
		}
	}
	return out
}

var urlRe = regexp.MustCompile(`(https?|file)://[^\s<>"'\x60]+`)

// openLinkAt opens (or hands to a plugin) the URL under the cursor.
func (m *Model) openLinkAt(rows []string, x, y int) tea.Cmd {
	if y >= len(rows) {
		return nil
	}
	line := rows[y]
	if addr := m.addressAt(line, x); addr != "" { // desktop: a terminal address peeks at it
		m.peek(addr)
		return nil
	}
	for _, loc := range urlRe.FindAllStringIndex(line, -1) {
		a := len([]rune(line[:loc[0]]))
		b := len([]rune(line[:loc[1]]))
		if x < a || x >= b {
			continue
		}
		url := strings.TrimRight(line[loc[0]:loc[1]], ".,);]")
		if h, action, ok := m.plugins.MatchLink(url); ok {
			_ = m.plugins.Run(action, append(m.pluginEnv(map[string]any{"clicked_url": url, "link_handler_id": h, "invocation_source": "link"}), "HERDR_PLUGIN_CLICKED_URL="+url))
			return nil
		}
		return func() tea.Msg {
			opener := "xdg-open"
			if runtime.GOOS == "darwin" {
				opener = "open"
			}
			_ = exec.Command(opener, url).Run()
			return nil
		}
	}
	return nil
}

// statusCmds polls `command` entries in [ui] tab_bar_right.
func (m *Model) statusCmds() tea.Cmd {
	var cmds []tea.Cmd
	for i, e := range m.cfg.UI.TabBarRight {
		if e.Type != "command" || e.Command == "" {
			continue
		}
		i, e := i, e
		every := time.Duration(max(e.Interval, 5)) * time.Second
		var poll func() tea.Msg
		poll = func() tea.Msg {
			out, _ := exec.Command("sh", "-c", e.Command).Output()
			lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
			text := strings.TrimSpace(lines[len(lines)-1])
			go func() { time.Sleep(every); m.post(poll()) }()
			return statusMsg{i, text}
		}
		cmds = append(cmds, poll)
	}
	return tea.Batch(cmds...)
}
