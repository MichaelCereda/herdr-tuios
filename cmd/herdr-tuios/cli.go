package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strings"
	"time"

	"herdr-tuios/internal/config"
	"herdr-tuios/internal/plugin"
	"herdr-tuios/internal/ui"
)

const usage = `herdr-tuios — the Herdr terminal interface on herdr-core

Usage: herdr-tuios [--session NAME] [--remote SSH_TARGET]   launch (terminals live in herdr-core)
       herdr-tuios <noun> <verb> [args] [--flags]          drive a running instance

  workspace list|create|get|focus|rename|close
  tab       list|create|get|focus|rename|close
  pane      list|current|get|split|focus|close|rename|zoom|resize|swap|read|send-text|send-keys|run
  agent     list|read|prompt|wait|focus
  notification show <title> [--body TEXT] [--sound none|done|request]
  action    list | invoke <action>          any key-bindable action (e.g. command_palette)
  plugin    list|install|uninstall|link|unlink|enable|disable|reload
            action list|invoke <plugin.action> · pane open|close <plugin.pane>
            panel list|toggle <plugin.panel> · log list
  store     get|set|rm|list <key> [json]      plugin storage kept in herdr-core ($HERDR_PLUGIN_ID)
  ui        prompt <title> [--value V] | confirm <title> [--detail D] | pick <title> <items...>
  api       call <method> [json-params]
  status                                   is an instance running here?
  --version · --default-config · --themes

Config: ~/.config/herdr-tuios/config.toml (falls back to herdr's config.toml).
Plugins: herdr-plugin.toml folders in ~/.config/herdr-tuios/plugins.`

type flags struct {
	pos   []string
	kv    map[string]string
	on    map[string]bool
	multi map[string][]string // every value of a repeated flag
}

func parse(args []string) flags {
	f := flags{kv: map[string]string{}, on: map[string]bool{}, multi: map[string][]string{}}
	boolFlags := map[string]bool{"focus": true, "no-focus": true, "json": true, "toggle": true, "on": true, "off": true,
		"clear": true, "wait": true, "yes": true, "current": true, "new-tab": true, "group": true, "force": true}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			f.pos = append(f.pos, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "--") {
			k := a[2:]
			if eq := strings.IndexByte(k, '='); eq >= 0 {
				f.kv[k[:eq]] = k[eq+1:]
				continue
			}
			if boolFlags[k] || i+1 >= len(args) {
				f.on[k] = true
				continue
			}
			f.kv[k] = args[i+1]
			f.multi[k] = append(f.multi[k], args[i+1])
			i++
			continue
		}
		f.pos = append(f.pos, a)
	}
	return f
}

func (f flags) arg(i int) string {
	if i < len(f.pos) {
		return f.pos[i]
	}
	return ""
}

func (f flags) focus(p map[string]any) {
	if f.on["no-focus"] {
		p["focus"] = false
	} else if f.on["focus"] {
		p["focus"] = true
	}
}

// call sends one request to the running instance.
func call(method string, params map[string]any) (json.RawMessage, error) {
	path := os.Getenv("HERDR_SOCKET_PATH")
	if path == "" {
		path = ui.ControlSocket()
	}
	c, err := net.DialTimeout("unix", path, 2*time.Second)
	if err != nil {
		return nil, fmt.Errorf("herdr-tuios is not running (no socket at %s)", path)
	}
	defer c.Close()
	b, _ := json.Marshal(map[string]any{"id": 1, "method": method, "params": params})
	if _, err := c.Write(append(b, '\n')); err != nil {
		return nil, err
	}
	sc := bufio.NewScanner(c)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	if !sc.Scan() {
		return nil, fmt.Errorf("no reply")
	}
	var r struct {
		Result json.RawMessage `json:"result"`
		Error  *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
		return nil, err
	}
	if r.Error != nil {
		return nil, fmt.Errorf("%s", r.Error.Message)
	}
	return r.Result, nil
}

func out(res json.RawMessage, err error) int {
	if err != nil {
		fmt.Fprintln(os.Stderr, "herdr-tuios:", err)
		return 1
	}
	var v any
	if json.Unmarshal(res, &v) == nil {
		if m, ok := v.(map[string]any); ok && len(m) == 1 && m["text"] != nil {
			fmt.Print(m["text"])
			return 0
		}
		b, _ := json.MarshalIndent(v, "", "  ")
		fmt.Println(string(b))
	}
	return 0
}

func cli(args []string) int {
	noun := args[0]
	f := parse(args[1:])
	verb := f.arg(0)
	switch noun {
	case "--version", "-V", "version":
		fmt.Println("herdr-tuios", version)
		return 0
	case "--help", "-h", "help":
		fmt.Println(usage)
		return 0
	case "--themes":
		fmt.Println(strings.Join(ui.ThemeNames(), "\n"))
		return 0
	case "--default-config":
		fmt.Print(defaultConfig)
		return 0
	case "status":
		res, err := call("ui.state", nil)
		if err != nil {
			fmt.Println("not running")
			return 1
		}
		return out(res, nil)
	case "api":
		if verb != "call" || f.arg(1) == "" {
			fmt.Fprintln(os.Stderr, "usage: herdr-tuios api call <method> [json]")
			return 2
		}
		p := map[string]any{}
		if raw := f.arg(2); raw != "" {
			if err := json.Unmarshal([]byte(raw), &p); err != nil {
				fmt.Fprintln(os.Stderr, "params:", err)
				return 2
			}
		}
		return out(call(f.arg(1), p))
	case "action":
		switch verb {
		case "list":
			return out(call("action.list", nil))
		case "invoke", "run":
			return out(call("action.invoke", map[string]any{"action": f.arg(1)}))
		}
	case "workspace":
		p := map[string]any{}
		switch verb {
		case "list":
			return out(call("workspace.list", nil))
		case "create":
			p["cwd"], p["label"], p["machine"] = f.kv["cwd"], f.kv["label"], f.kv["machine"]
			if p["cwd"] == "" {
				p["cwd"], _ = os.Getwd()
			}
			f.focus(p)
			return out(call("workspace.create", p))
		case "get", "focus", "close":
			return out(call("workspace."+verb, map[string]any{"workspace_id": f.arg(1)}))
		case "rename":
			return out(call("workspace.rename", map[string]any{"workspace_id": f.arg(1), "label": f.arg(2)}))
		case "report-metadata":
			toks := map[string]any{}
			for _, t := range f.multi["token"] {
				if k, v, ok := strings.Cut(t, "="); ok {
					toks[k] = v
				}
			}
			return out(call("workspace.report_metadata", map[string]any{"workspace_id": f.arg(1), "tokens": toks, "clear": f.multi["clear-token"]}))
		}
	case "tab":
		switch verb {
		case "list":
			return out(call("tab.list", map[string]any{"workspace_id": f.kv["workspace"]}))
		case "create":
			p := map[string]any{"workspace_id": f.kv["workspace"], "cwd": f.kv["cwd"], "label": f.kv["label"]}
			f.focus(p)
			return out(call("tab.create", p))
		case "get", "focus", "close":
			return out(call("tab."+verb, map[string]any{"tab_id": f.arg(1)}))
		case "rename":
			return out(call("tab.rename", map[string]any{"tab_id": f.arg(1), "label": f.arg(2)}))
		}
	case "pane", "agent":
		id := f.kv["pane"]
		if id == "" {
			id = f.arg(1)
		}
		if id == "" && !f.on["current"] {
			// Inside a pane: the core tells each program its terminal.
			id = os.Getenv("HERDR_PANE_ID")
			if id == "" && os.Getenv("HERDR_TUIOS") == "1" {
				id = os.Getenv("HC_TERMINAL_ID")
			}
		}
		p := map[string]any{"pane_id": id, "pane": id}
		switch verb {
		case "list":
			if noun == "agent" {
				return out(call("agent.list", nil))
			}
			return out(call("pane.list", map[string]any{"workspace_id": f.kv["workspace"]}))
		case "current", "get":
			return out(call("pane."+verb, p))
		case "split":
			p["direction"], p["cwd"], p["command"] = f.kv["direction"], f.kv["cwd"], f.kv["command"]
			if r, ok := f.kv["ratio"]; ok {
				var x float64
				fmt.Sscan(r, &x)
				p["ratio"] = x
			}
			f.focus(p)
			return out(call("pane.split", p))
		case "focus":
			p["direction"] = f.kv["direction"]
			if noun == "agent" {
				return out(call("agent.focus", p))
			}
			return out(call("pane.focus", p))
		case "close":
			return out(call("pane.close", p))
		case "rename":
			p["label"] = f.arg(2)
			if f.on["clear"] {
				p["label"] = ""
			}
			return out(call("pane.rename", p))
		case "zoom":
			p["on"], p["off"] = f.on["on"], f.on["off"]
			return out(call("pane.zoom", p))
		case "resize", "swap":
			p["direction"] = f.kv["direction"]
			if t := f.kv["target-pane"]; t != "" {
				p["pane_id"], p["target_pane_id"] = f.kv["source-pane"], t
			}
			return out(call("pane."+verb, p))
		case "read":
			var lines int
			fmt.Sscan(f.kv["lines"], &lines)
			p["lines"] = lines
			return out(call("pane.read", p))
		case "send-text":
			p["text"] = strings.Join(f.pos[2:], " ")
			return out(call("pane.send_text", p))
		case "send-keys":
			var keys []any
			for _, k := range f.pos[2:] {
				keys = append(keys, k)
			}
			p["keys"] = keys
			return out(call("pane.send_keys", p))
		case "run":
			p["command"] = strings.Join(f.pos[2:], " ")
			return out(call("pane.run", p))
		case "report-metadata":
			toks := map[string]any{}
			for _, t := range f.multi["token"] {
				if k, v, ok := strings.Cut(t, "="); ok {
					toks[k] = v
				}
			}
			p["tokens"], p["clear"], p["source"] = toks, f.multi["clear-token"], f.kv["source"]
			return out(call("pane.report_metadata", p))
		case "prompt":
			p["text"], p["wait"] = strings.Join(f.pos[2:], " "), f.on["wait"]
			return out(call("agent.prompt", p))
		case "wait":
			return out(call("agent.wait", p))
		}
	case "notification":
		if verb == "show" {
			return out(call("notification.show", map[string]any{"title": f.arg(1), "body": f.kv["body"], "sound": f.kv["sound"]}))
		}
	case "server":
		if verb == "reload-config" {
			return out(call("server.reload_config", nil))
		}
	case "plugin":
		return pluginCLI(f)
	case "store":
		pid := f.kv["plugin"]
		if pid == "" {
			pid = os.Getenv("HERDR_PLUGIN_ID")
		}
		p := map[string]any{"plugin": pid, "key": f.arg(1)}
		switch verb {
		case "get":
			res, err := call("store.get", p)
			if err != nil {
				return out(nil, err)
			}
			var v struct{ Value any }
			_ = json.Unmarshal(res, &v)
			b, _ := json.Marshal(v.Value)
			fmt.Println(string(b))
			return 0
		case "set":
			var v any
			if err := json.Unmarshal([]byte(f.arg(2)), &v); err != nil {
				v = f.arg(2) // plain text
			}
			p["value"] = v
			return out(call("store.set", p))
		case "rm":
			return out(call("store.set", p))
		case "list":
			return out(call("store.list", p))
		}
	case "ui":
		switch verb {
		case "prompt":
			res, err := call("ui.prompt", map[string]any{"title": f.arg(1), "value": f.kv["value"]})
			if err != nil {
				return 1
			}
			var v struct{ Value string }
			_ = json.Unmarshal(res, &v)
			fmt.Println(v.Value)
			return 0
		case "confirm":
			res, err := call("ui.confirm", map[string]any{"title": f.arg(1), "detail": f.kv["detail"]})
			var v struct{ Confirmed bool }
			_ = json.Unmarshal(res, &v)
			if err != nil || !v.Confirmed {
				return 1
			}
			return 0
		case "pick":
			var items []any
			for _, x := range f.pos[2:] {
				items = append(items, x)
			}
			res, err := call("ui.pick", map[string]any{"title": f.arg(1), "items": items})
			if err != nil {
				return 1
			}
			var v struct{ Value string }
			_ = json.Unmarshal(res, &v)
			fmt.Println(v.Value)
			return 0
		}
	}
	fmt.Fprintln(os.Stderr, "unknown command; see herdr-tuios --help")
	return 2
}

func pluginCLI(f flags) int {
	pm := plugin.NewManager(config.Dir(), nil)
	pm.Load()
	reload := func() { _, _ = call("plugin.reload", nil) }
	switch f.arg(0) {
	case "list":
		for _, p := range pm.List() {
			state := "enabled"
			if p.Disabled {
				state = "disabled"
			}
			fmt.Printf("%-24s %-10s %-9s %s\n", p.ID, p.Version, state, p.Root)
		}
		return 0
	case "install":
		mf, err := pm.Install(f.arg(1), f.kv["ref"], func(s string) { fmt.Print(s) })
		if err != nil {
			fmt.Fprintln(os.Stderr, "install:", err)
			return 1
		}
		fmt.Printf("installed %s %s\n", mf.ID, mf.Version)
		reload()
		return 0
	case "uninstall":
		if err := pm.Uninstall(f.arg(1)); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		reload()
		return 0
	case "link":
		mf, err := pm.Link(f.arg(1))
		if err != nil {
			fmt.Fprintln(os.Stderr, "link:", err)
			return 1
		}
		fmt.Printf("linked %s from %s\n", mf.ID, f.arg(1))
		reload()
		return 0
	case "unlink":
		if err := pm.Unlink(f.arg(1)); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		reload()
		return 0
	case "enable", "disable":
		pm.SetEnabled(f.arg(1), f.arg(0) == "enable")
		reload()
		return 0
	case "reload":
		return out(call("plugin.reload", nil))
	case "config-dir":
		fmt.Println(pm.Dir())
		return 0
	case "action":
		switch f.arg(1) {
		case "list":
			return out(call("plugin.action.list", nil))
		case "invoke":
			return out(call("plugin.action.invoke", map[string]any{"action": f.arg(2)}))
		}
	case "pane":
		switch f.arg(1) {
		case "open":
			return out(call("plugin.pane.open", map[string]any{"pane": f.arg(2)}))
		case "close":
			return out(call("plugin.pane.close", nil))
		}
	case "panel":
		switch f.arg(1) {
		case "list":
			return out(call("plugin.panel.list", nil))
		case "toggle", "open", "close":
			return out(call("plugin.panel.toggle", map[string]any{"panel": f.arg(2)}))
		}
	case "log":
		return out(call("plugin.log.list", map[string]any{"plugin_id": f.kv["plugin"]}))
	}
	fmt.Fprintln(os.Stderr, "usage: herdr-tuios plugin list|install|uninstall|link|unlink|enable|disable|reload|action|pane|log")
	return 2
}
