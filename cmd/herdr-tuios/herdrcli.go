package main

// herdr's CLI grammar: each command sends the same request herdr's own CLI
// sends (tools/parity checks it) and prints the reply line the way herdr
// does: the raw JSON, exit 1 on an error.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/MichaelCereda/herdr-tuios/internal/ui"
)

// opts is a parsed command line: positionals, last value of each flag,
// every value of repeated flags, bare switches, and what follows "--".
type opts struct {
	pos   []string
	kv    map[string]string
	multi map[string][]string
	on    map[string]bool
	rest  []string
}

var switches = map[string]bool{"focus": true, "no-focus": true, "json": true, "toggle": true, "on": true, "off": true,
	"clear": true, "wait": true, "yes": true, "current": true, "new-tab": true, "new-workspace": true, "group": true,
	"force": true, "ansi": true, "raw": true, "disabled": true, "clear-title": true, "clear-display-agent": true,
	"clear-state-labels": true, "trust-repository": true, "verbose": true, "outdated-only": true, "takeover": true}

func parseOpts(args []string) opts {
	o := opts{kv: map[string]string{}, multi: map[string][]string{}, on: map[string]bool{}}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			o.rest = args[i+1:]
			break
		}
		if strings.HasPrefix(a, "--") && len(a) > 2 {
			k := a[2:]
			if eq := strings.IndexByte(k, '='); eq >= 0 {
				o.kv[k[:eq]] = k[eq+1:]
				o.multi[k[:eq]] = append(o.multi[k[:eq]], k[eq+1:])
				continue
			}
			if switches[k] || i+1 >= len(args) {
				o.on[k] = true
				continue
			}
			o.kv[k] = args[i+1]
			o.multi[k] = append(o.multi[k], args[i+1])
			i++
			continue
		}
		o.pos = append(o.pos, a)
	}
	return o
}

func (o opts) arg(i int) string {
	if i < len(o.pos) {
		return o.pos[i]
	}
	return ""
}

// set puts a flag's value into params when given.
func (o opts) set(p map[string]any, flag, key string) {
	if v, ok := o.kv[flag]; ok {
		p[key] = v
	}
}

func (o opts) setInt(p map[string]any, flag, key string) {
	if v, ok := o.kv[flag]; ok {
		if n, err := strconv.Atoi(v); err == nil {
			p[key] = n
		}
	}
}

func (o opts) setFloat(p map[string]any, flag, key string) {
	if v, ok := o.kv[flag]; ok {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			p[key] = f
		}
	}
}

func (o opts) env(p map[string]any) {
	if len(o.multi["env"]) == 0 {
		return
	}
	e := map[string]string{}
	for _, kv := range o.multi["env"] {
		if k, v, ok := strings.Cut(kv, "="); ok {
			e[k] = v
		}
	}
	p["env"] = e
}

func (o opts) focus(p map[string]any, def bool) {
	switch {
	case o.on["no-focus"]:
		p["focus"] = false
	case o.on["focus"]:
		p["focus"] = true
	default:
		p["focus"] = def
	}
}

// paneArg is a pane id from a positional, --pane, or (inside a pane) this one.
func (o opts) paneArg(i int) string {
	if v := o.arg(i); v != "" {
		return v
	}
	return o.kv["pane"]
}

func tokens(o opts) map[string]any {
	t := map[string]any{}
	for _, kv := range o.multi["token"] {
		if k, v, ok := strings.Cut(kv, "="); ok {
			t[k] = v
		}
	}
	for _, k := range o.multi["clear-token"] {
		t[k] = nil
	}
	return t
}

func readParams(o opts, p map[string]any) {
	p["source"] = "recent"
	o.set(p, "source", "source")
	if s, ok := p["source"].(string); ok {
		p["source"] = strings.ReplaceAll(s, "-", "_")
	}
	p["format"] = "text"
	o.set(p, "format", "format")
	if o.on["ansi"] {
		p["format"] = "ansi"
	}
	p["strip_ansi"] = !o.on["raw"]
	o.setInt(p, "lines", "lines")
}

// herdrRequest maps a herdr command line to the request herdr sends; ok
// false when it isn't one of herdr's socket commands.
func herdrRequest(args []string) (id, method string, params map[string]any, ok bool) {
	if len(args) < 2 {
		return "", "", nil, false
	}
	noun, verb := args[0], args[1]
	o := parseOpts(args[2:])
	p := map[string]any{}
	switch noun + " " + verb {
	case "workspace list":
		return "cli:workspace:list", "workspace.list", p, true
	case "workspace create":
		o.set(p, "cwd", "cwd")
		o.set(p, "label", "label")
		o.env(p)
		o.focus(p, false)
		return "cli:workspace:create", "workspace.create", p, true
	case "workspace get", "workspace focus":
		p["workspace_id"] = o.arg(0)
		return "cli:workspace:" + verb, "workspace." + verb, p, true
	case "workspace rename":
		p["workspace_id"], p["label"] = o.arg(0), o.arg(1)
		return "cli:workspace:rename", "workspace.rename", p, true
	case "workspace close":
		p["workspace_id"] = o.arg(0)
		if o.on["group"] {
			p["close_group"] = true
		}
		return "cli:workspace:close", "workspace.close", p, true
	case "workspace report-metadata":
		p["workspace_id"] = o.arg(0)
		o.set(p, "source", "source")
		p["tokens"] = tokens(o)
		o.setInt(p, "seq", "seq")
		o.setInt(p, "ttl-ms", "ttl_ms")
		return "cli:request", "workspace.report_metadata", p, true
	case "tab list":
		o.set(p, "workspace", "workspace_id")
		return "cli:tab:list", "tab.list", p, true
	case "tab create":
		o.set(p, "workspace", "workspace_id")
		o.set(p, "cwd", "cwd")
		o.set(p, "label", "label")
		o.env(p)
		o.focus(p, false)
		return "cli:tab:create", "tab.create", p, true
	case "tab get", "tab focus", "tab close":
		p["tab_id"] = o.arg(0)
		return "cli:tab:" + verb, "tab." + verb, p, true
	case "tab rename":
		p["tab_id"], p["label"] = o.arg(0), o.arg(1)
		return "cli:tab:rename", "tab.rename", p, true
	case "pane list":
		o.set(p, "workspace", "workspace_id")
		return "cli:pane:list", "pane.list", p, true
	case "pane current":
		o.set(p, "pane", "caller_pane_id")
		return "cli:pane:current", "pane.current", p, true
	case "pane get", "pane close":
		p["pane_id"] = o.arg(0)
		return "cli:pane:" + verb, "pane." + verb, p, true
	case "pane layout", "pane edges":
		o.set(p, "pane", "pane_id")
		return "cli:pane:" + verb, "pane." + verb, p, true
	case "pane process-info":
		o.set(p, "pane", "pane_id")
		return "cli:pane:process_info", "pane.process_info", p, true
	case "pane neighbor":
		o.set(p, "direction", "direction")
		o.set(p, "pane", "pane_id")
		return "cli:pane:neighbor", "pane.neighbor", p, true
	case "pane focus":
		o.set(p, "direction", "direction")
		o.set(p, "pane", "pane_id")
		return "cli:pane:focus", "pane.focus_direction", p, true
	case "pane resize":
		o.set(p, "direction", "direction")
		o.setFloat(p, "amount", "amount")
		o.set(p, "pane", "pane_id")
		return "cli:pane:resize", "pane.resize", p, true
	case "pane zoom":
		if id := o.paneArg(0); id != "" {
			p["pane_id"] = id
		}
		p["mode"] = "toggle"
		if o.on["on"] {
			p["mode"] = "on"
		} else if o.on["off"] {
			p["mode"] = "off"
		}
		return "cli:pane:zoom", "pane.zoom", p, true
	case "pane rename":
		p["pane_id"] = o.arg(0)
		if !o.on["clear"] && o.arg(1) != "" {
			p["label"] = o.arg(1)
		}
		return "cli:pane:rename", "pane.rename", p, true
	case "pane input":
		p["pane_id"] = o.paneArg(0)
		o.set(p, "right-click", "right_click")
		return "cli:pane:input:set", "pane.input.set", p, true
	case "pane split":
		if id := o.paneArg(0); id != "" {
			p["target_pane_id"] = id
		}
		o.set(p, "direction", "direction")
		o.setFloat(p, "ratio", "ratio")
		o.set(p, "cwd", "cwd")
		o.env(p)
		p["right_click"] = "herdr"
		o.set(p, "right-click", "right_click")
		o.focus(p, false)
		return "cli:pane:split", "pane.split", p, true
	case "pane swap":
		if o.kv["source-pane"] != "" {
			p["source_pane_id"], p["target_pane_id"] = o.kv["source-pane"], o.kv["target-pane"]
		} else {
			o.set(p, "direction", "direction")
			o.set(p, "pane", "pane_id")
		}
		return "cli:pane:swap", "pane.swap", p, true
	case "pane move":
		p["pane_id"] = o.arg(0)
		dest := map[string]any{}
		switch {
		case o.on["new-tab"]:
			dest["type"] = "new_tab"
			o.set(dest, "workspace", "workspace_id")
			o.set(dest, "label", "label")
		case o.on["new-workspace"]:
			dest["type"] = "new_workspace"
			o.set(dest, "label", "label")
			o.set(dest, "tab-label", "tab_label")
		default:
			dest["type"] = "tab"
			o.set(dest, "tab", "tab_id")
			o.set(dest, "split", "split")
			o.set(dest, "target-pane", "target_pane_id")
			o.setFloat(dest, "ratio", "ratio")
		}
		p["destination"] = dest
		o.focus(p, true)
		return "cli:pane:move", "pane.move", p, true
	case "pane read":
		p["pane_id"] = o.arg(0)
		readParams(o, p)
		return "cli:pane:read", "pane.read", p, true
	case "pane send-text":
		p["pane_id"], p["text"] = o.arg(0), strings.Join(o.pos[min(1, len(o.pos)):], " ")
		return "cli:request", "pane.send_text", p, true
	case "pane send-keys":
		p["pane_id"], p["keys"] = o.arg(0), append([]string{}, o.pos[min(1, len(o.pos)):]...)
		return "cli:request", "pane.send_keys", p, true
	case "pane run":
		p["pane_id"], p["text"], p["keys"] = o.arg(0), strings.Join(o.pos[min(1, len(o.pos)):], " "), []string{"Enter"}
		return "cli:request", "pane.send_input", p, true
	case "pane wait-output":
		p["pane_id"] = o.arg(0)
		if v, ok := o.kv["regex"]; ok {
			p["match"] = map[string]any{"type": "regex", "value": v}
		} else {
			p["match"] = map[string]any{"type": "substring", "value": o.kv["match"]}
		}
		p["source"] = "recent"
		o.set(p, "source", "source")
		p["source"] = strings.ReplaceAll(p["source"].(string), "-", "_")
		o.setInt(p, "lines", "lines")
		o.setInt(p, "timeout", "timeout_ms")
		p["strip_ansi"] = !o.on["raw"]
		return "cli:pane:wait-output", "pane.wait_for_output", p, true
	case "pane report-agent", "pane report-agent-session":
		p["pane_id"] = o.arg(0)
		o.set(p, "source", "source")
		o.set(p, "agent", "agent")
		o.set(p, "state", "state")
		o.set(p, "message", "message")
		o.setInt(p, "seq", "seq")
		o.set(p, "agent-session-id", "agent_session_id")
		o.set(p, "agent-session-path", "agent_session_path")
		if len(o.rest) > 0 {
			p["resume_argv"] = o.rest
		}
		return "cli:request", "pane." + strings.ReplaceAll(verb, "-", "_"), p, true
	case "pane release-agent":
		p["pane_id"] = o.arg(0)
		o.set(p, "source", "source")
		o.set(p, "agent", "agent")
		o.setInt(p, "seq", "seq")
		return "cli:request", "pane.release_agent", p, true
	case "pane report-metadata":
		p["pane_id"] = o.arg(0)
		o.set(p, "source", "source")
		o.set(p, "agent", "agent")
		o.set(p, "applies-to-source", "applies_to_source")
		o.set(p, "title", "title")
		o.set(p, "display-agent", "display_agent")
		p["clear_title"], p["clear_display_agent"], p["clear_state_labels"] = o.on["clear-title"], o.on["clear-display-agent"], o.on["clear-state-labels"]
		if len(o.multi["state-label"]) > 0 {
			sl := map[string]string{}
			for _, kv := range o.multi["state-label"] {
				if k, v, ok := strings.Cut(kv, "="); ok {
					sl[k] = v
				}
			}
			p["state_labels"] = sl
		}
		if t := tokens(o); len(t) > 0 {
			p["tokens"] = t
		}
		o.setInt(p, "seq", "seq")
		o.setInt(p, "ttl-ms", "ttl_ms")
		return "cli:request", "pane.report_metadata", p, true
	case "agent list":
		return "cli:agent:list", "agent.list", p, true
	case "agent get", "agent focus", "agent explain":
		p["target"] = o.arg(0)
		return "cli:agent:" + verb, "agent." + verb, p, true
	case "agent read":
		p["target"] = o.arg(0)
		readParams(o, p)
		return "cli:agent:read", "agent.read", p, true
	case "agent send-keys":
		p["target"], p["keys"] = o.arg(0), append([]string{}, o.pos[min(1, len(o.pos)):]...)
		return "cli:agent:send-keys", "agent.send_keys", p, true
	case "agent rename":
		p["target"] = o.arg(0)
		if !o.on["clear"] && o.arg(1) != "" {
			p["name"] = o.arg(1)
		}
		return "cli:agent:rename", "agent.rename", p, true
	case "agent prompt":
		p["target"], p["text"] = o.arg(0), o.arg(1)
		if o.on["wait"] {
			w := map[string]any{}
			if u := o.multi["until"]; len(u) > 0 {
				w["until"] = u
			}
			o.setInt(w, "timeout", "timeout_ms")
			p["wait"] = w
		}
		return "cli:agent:prompt", "agent.prompt", p, true
	case "agent wait":
		p["target"] = o.arg(0)
		if u := o.multi["until"]; len(u) > 0 {
			p["until"] = u
		}
		o.setInt(p, "timeout", "timeout_ms")
		return "cli:agent:wait", "agent.wait", p, true
	case "agent start":
		p["name"] = o.arg(0)
		o.set(p, "kind", "kind")
		o.set(p, "pane", "pane_id")
		o.setInt(p, "timeout", "timeout_ms")
		if len(o.rest) > 0 {
			p["args"] = o.rest
		}
		return "cli:agent:start", "agent.start", p, true
	case "notification show":
		p["title"] = o.arg(0)
		o.set(p, "body", "body")
		o.set(p, "position", "position")
		o.set(p, "sound", "sound")
		return "cli:notification:show", "notification.show", p, true
	case "worktree list":
		o.set(p, "workspace", "workspace_id")
		o.set(p, "cwd", "cwd")
		return "cli:worktree:list", "worktree.list", p, true
	case "worktree create", "worktree open":
		o.set(p, "workspace", "workspace_id")
		o.set(p, "cwd", "cwd")
		o.set(p, "branch", "branch")
		o.set(p, "base", "base")
		o.set(p, "path", "path")
		o.set(p, "label", "label")
		if o.on["trust-repository"] {
			p["trust_repository"] = true
		}
		o.focus(p, false)
		return "cli:worktree:" + verb, "worktree." + verb, p, true
	case "worktree remove":
		o.set(p, "workspace", "workspace_id")
		if o.on["force"] {
			p["force"] = true
		}
		return "cli:worktree:remove", "worktree.remove", p, true
	case "server reload-config", "server agent-manifests", "server reload-agent-manifests":
		return "cli:server:" + verb, "server." + strings.ReplaceAll(verb, "-", "_"), p, true
	case "server stop":
		return "cli:session:stop", "server.stop", p, true
	case "terminal title":
		switch o.arg(0) {
		case "set":
			p["title"] = o.arg(1)
			return "cli:terminal:title:set", "client.window_title.set", p, true
		case "clear":
			return "cli:terminal:title:clear", "client.window_title.clear", p, true
		}
	case "plugin list":
		o.set(p, "plugin", "plugin_id")
		return "cli:plugin", "plugin.list", p, true
	case "plugin link":
		p["path"], p["enabled"] = absPath(o.arg(0)), !o.on["disabled"]
		return "cli:plugin", "plugin.link", p, true
	case "plugin unlink", "plugin enable", "plugin disable":
		p["plugin_id"] = o.arg(0)
		return "cli:plugin", "plugin." + verb, p, true
	case "plugin action":
		switch o.arg(0) {
		case "list":
			o.set(p, "plugin", "plugin_id")
			return "cli:plugin", "plugin.action.list", p, true
		case "invoke":
			p["action_id"], p["context"] = o.arg(1), map[string]any{"invocation_source": "cli"}
			o.set(p, "plugin", "plugin_id")
			return "cli:plugin", "plugin.action.invoke", p, true
		}
	case "plugin log":
		o.set(p, "plugin", "plugin_id")
		o.setInt(p, "limit", "limit")
		return "cli:plugin", "plugin.log.list", p, true
	case "plugin pane":
		switch o.arg(0) {
		case "open":
			o.set(p, "plugin", "plugin_id")
			o.set(p, "entrypoint", "entrypoint")
			o.set(p, "placement", "placement")
			for _, k := range []string{"width", "height"} {
				if v, ok := o.kv[k]; ok {
					if n, err := strconv.Atoi(v); err == nil {
						p[k] = n
					} else {
						p[k] = v
					}
				}
			}
			o.set(p, "workspace", "workspace_id")
			o.set(p, "target-pane", "target_pane_id")
			o.set(p, "direction", "direction")
			o.set(p, "cwd", "cwd")
			o.env(p)
			o.focus(p, true)
			return "cli:plugin", "plugin.pane.open", p, true
		case "focus", "close":
			p["pane_id"] = o.arg(1)
			return "cli:plugin", "plugin.pane." + o.arg(0), p, true
		}
	}
	return "", "", nil, false
}

func absPath(p string) string {
	if p == "" || strings.HasPrefix(p, "/") {
		return p
	}
	wd, _ := os.Getwd()
	return wd + "/" + strings.TrimPrefix(p, "./")
}

// socketPath is where the CLI talks: $HERDR_SOCKET_PATH (as herdr), else
// this machine's running herdr-tuios.
func socketPath() string {
	if p := os.Getenv("HERDR_SOCKET_PATH"); p != "" {
		return p
	}
	return ui.ControlSocket()
}

// send sends one request and returns the raw reply line.
func send(id, method string, params map[string]any, timeout time.Duration) ([]byte, error) {
	c, err := net.DialTimeout("unix", socketPath(), 2*time.Second)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	if timeout > 0 {
		_ = c.SetDeadline(time.Now().Add(timeout))
	}
	b, _ := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	if _, err := c.Write(append(b, '\n')); err != nil {
		return nil, err
	}
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	if !sc.Scan() {
		return nil, fmt.Errorf("no reply")
	}
	return append([]byte{}, sc.Bytes()...), nil
}

// runHerdr runs a herdr socket command, printing as herdr does.
func runHerdr(id, method string, params map[string]any) int {
	line, err := send(id, method, params, 0)
	if err != nil {
		out, _ := json.Marshal(map[string]any{"id": id, "error": map[string]any{"code": "server_not_running",
			"message": fmt.Sprintf("no herdr-tuios is running at %s; run `herdr-tuios` to start it", socketPath())}})
		fmt.Fprintln(os.Stderr, string(out))
		return 1
	}
	var r struct {
		Error json.RawMessage `json:"error"`
	}
	_ = json.Unmarshal(line, &r)
	// herdr prints text for reads; JSON otherwise.
	if method == "pane.read" || method == "agent.read" {
		var rr struct {
			Result struct {
				Read struct {
					Text string `json:"text"`
				} `json:"read"`
			} `json:"result"`
		}
		if len(r.Error) == 0 && json.Unmarshal(line, &rr) == nil {
			fmt.Println(rr.Result.Read.Text)
			return 0
		}
	}
	if len(r.Error) > 0 {
		fmt.Fprintln(os.Stderr, string(line)) // as herdr: errors on stderr
		return 1
	}
	if id != "cli:request" { // herdr says nothing when a plain request works
		fmt.Println(string(line))
	}
	return 0
}

// runQuiet sends a request and prints only an error.
func runQuiet(id, method string, params map[string]any) int {
	line, err := send(id, method, params, 0)
	if err != nil {
		return runHerdr(id, method, params)
	}
	var r struct {
		Error json.RawMessage `json:"error"`
	}
	if json.Unmarshal(line, &r) == nil && len(r.Error) > 0 {
		fmt.Fprintln(os.Stderr, string(line))
		return 1
	}
	return 0
}
