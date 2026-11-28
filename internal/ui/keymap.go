package ui

import (
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/MichaelCereda/herdr-tuios/internal/config"
	"github.com/MichaelCereda/herdr-tuios/internal/plugin"
)

// Default bindings: herdr 0.9.5's.
var defaultKeys = map[string]string{
	"help": "prefix+?", "settings": "prefix+s", "detach": "prefix+q", "reload_config": "prefix+shift+r",
	"open_notification_target": "prefix+o", "workspace_picker": "prefix+w", "goto": "prefix+g",
	"new_workspace": "prefix+shift+n", "new_worktree": "prefix+shift+g", "rename_workspace": "prefix+shift+w",
	"close_workspace": "prefix+shift+d", "new_tab": "prefix+c", "rename_tab": "prefix+shift+t",
	"previous_tab": "prefix+p", "next_tab": "prefix+n", "switch_tab": "prefix+1..9", "close_tab": "prefix+shift+x",
	"rename_pane": "prefix+shift+p", "edit_scrollback": "prefix+e",
	"focus_pane_left": "prefix+h", "focus_pane_down": "prefix+j", "focus_pane_up": "prefix+k", "focus_pane_right": "prefix+l",
	"swap_pane_left": "prefix+shift+h", "swap_pane_down": "prefix+shift+j", "swap_pane_up": "prefix+shift+k", "swap_pane_right": "prefix+shift+l",
	"cycle_pane_next": "prefix+tab", "cycle_pane_previous": "prefix+shift+tab",
	"split_vertical": "prefix+v", "split_horizontal": "prefix+minus", "close_pane": "prefix+x", "zoom": "prefix+z",
	"resize_mode": "prefix+r", "toggle_sidebar": "prefix+b", "copy_mode": "prefix+[",
	"command_palette": "prefix+:", "remote_image_paste": "",
	// Unbound by default, as in herdr.
	"open_worktree": "", "remove_worktree": "", "previous_workspace": "", "next_workspace": "",
	"previous_agent": "", "next_agent": "", "focus_agent": "", "move_tab_previous": "", "move_tab_next": "",
	"switch_workspace": "", "clear_pane": "", "last_pane": "",
	"resize_pane_left": "", "resize_pane_down": "", "resize_pane_up": "", "resize_pane_right": "",
	// Navigate mode keys (no prefix).
	"navigate_workspace_up": "up", "navigate_workspace_down": "down",
	"navigate_pane_left": "h", "navigate_pane_down": "j", "navigate_pane_up": "k", "navigate_pane_right": "l",
}

// Human names for help and the palette.
var actionTitles = map[string]string{
	"help": "Show key bindings", "settings": "Settings", "detach": "Detach (terminals keep running)",
	"reload_config": "Reload config", "open_notification_target": "Go to the agent that needs you",
	"workspace_picker": "Navigate spaces", "goto": "Go to agent or terminal", "new_workspace": "New space",
	"new_worktree": "New worktree", "open_worktree": "Open worktree", "remove_worktree": "Remove worktree",
	"rename_workspace": "Rename space", "close_workspace": "Close space", "previous_workspace": "Previous space",
	"next_workspace": "Next space", "previous_agent": "Previous agent", "next_agent": "Next agent",
	"new_tab": "New tab", "rename_tab": "Rename tab", "previous_tab": "Previous tab", "next_tab": "Next tab",
	"switch_tab": "Switch to tab N", "switch_workspace": "Switch to space N", "focus_agent": "Focus agent N",
	"close_tab": "Close tab", "move_tab_previous": "Move tab left", "move_tab_next": "Move tab right",
	"rename_pane": "Rename pane", "edit_scrollback": "Edit scrollback in $EDITOR", "clear_pane": "Clear pane",
	"focus_pane_left": "Focus pane left", "focus_pane_down": "Focus pane down", "focus_pane_up": "Focus pane up",
	"focus_pane_right": "Focus pane right", "swap_pane_left": "Swap pane left", "swap_pane_down": "Swap pane down",
	"swap_pane_up": "Swap pane up", "swap_pane_right": "Swap pane right", "cycle_pane_next": "Next pane",
	"cycle_pane_previous": "Previous pane", "last_pane": "Last pane", "split_vertical": "Split right",
	"split_horizontal": "Split down", "close_pane": "Close pane", "zoom": "Zoom pane", "resize_mode": "Resize mode",
	"resize_pane_left": "Resize left", "resize_pane_down": "Resize down", "resize_pane_up": "Resize up",
	"resize_pane_right": "Resize right", "toggle_sidebar": "Toggle sidebar", "copy_mode": "Copy mode",
	"command_palette": "Command palette",
}

// binding is one parsed key spec.
type binding struct {
	prefix  bool
	keys    []string // alternatives that match msg.String() or msg.Keystroke()
	indexed bool     // "1..9"
	index   []int    // for indexed: the number each key stands for
	action  string
	command *config.Command
}

// keymap resolves key presses to actions.
type keymap struct {
	prefixKeys []string
	bindings   []binding
	nav        map[string]string // navigate-mode key → action
}

func normKey(s string) []string {
	s = strings.ToLower(strings.TrimSpace(s))
	names := map[string]string{"minus": "-", "comma": ",", "plus": "+", "backtick": "`", "ampersand": "&",
		"period": ".", "slash": "/", "backslash": "\\", "semicolon": ";", "equal": "=", "escape": "esc",
		"return": "enter", "question": "?", "cmd": "super"}
	parts := strings.Split(s, "+")
	if strings.HasSuffix(s, "++") { // "ctrl++"
		parts = append(strings.Split(strings.TrimSuffix(s, "++"), "+"), "+")
	}
	for i, p := range parts {
		if n, ok := names[p]; ok {
			parts[i] = n
		}
	}
	out := []string{strings.Join(parts, "+")}
	last := parts[len(parts)-1]
	if len(parts) == 2 && parts[0] == "shift" && len([]rune(last)) == 1 && strings.ToUpper(last) != last {
		out = append(out, strings.ToUpper(last))
	}
	return out
}

func parseSpec(spec, prefixToken string) (binding, bool) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return binding{}, false
	}
	b := binding{}
	if strings.HasPrefix(strings.ToLower(spec), prefixToken+"+") {
		b.prefix = true
		spec = spec[len(prefixToken)+1:]
	}
	if strings.HasSuffix(spec, "1..9") {
		b.indexed = true
		mod := strings.TrimSuffix(spec, "1..9")
		for i := 1; i <= 9; i++ {
			for _, k := range normKey(mod + string(rune('0'+i))) {
				b.keys = append(b.keys, k)
				b.index = append(b.index, i)
			}
		}
		return b, true
	}
	b.keys = normKey(spec)
	return b, true
}

func newKeymap(cfg *config.Config) *keymap {
	km := &keymap{nav: map[string]string{}}
	km.prefixKeys = []string{"ctrl+b"}
	if ks, ok := cfg.Bindings("prefix"); ok && len(ks) > 0 {
		km.prefixKeys = nil
		for _, k := range ks {
			km.prefixKeys = append(km.prefixKeys, normKey(k)...)
		}
	}
	names := make([]string, 0, len(defaultKeys))
	for a := range defaultKeys {
		names = append(names, a)
	}
	sort.Strings(names) // a stable winner when two actions share a key
	for _, action := range names {
		def := defaultKeys[action]
		specs := []string{def}
		if ks, ok := cfg.Bindings(action); ok {
			specs = ks
		}
		for _, s := range specs {
			if strings.HasPrefix(action, "navigate_") {
				for _, k := range normKey(s) {
					km.nav[k] = action
				}
				continue
			}
			if b, ok := parseSpec(s, "prefix"); ok {
				b.action = action
				km.bindings = append(km.bindings, b)
			}
		}
	}
	// Legacy alias.
	if ks, ok := cfg.Bindings("fullscreen"); ok {
		for _, s := range ks {
			if b, ok := parseSpec(s, "prefix"); ok {
				b.action = "zoom"
				km.bindings = append(km.bindings, b)
			}
		}
	}
	for _, c := range cfg.Commands() {
		c := c
		if b, ok := parseSpec(c.Key, "prefix"); ok {
			b.action = "command"
			b.command = &c
			km.bindings = append(km.bindings, b)
		}
	}
	return km
}

// addPlugin binds plugin actions that carry a key.
func (km *keymap) addPlugin(acts []plugin.Action) {
	for _, a := range acts {
		if a.Key == "" {
			continue
		}
		if b, ok := parseSpec(a.Key, "prefix"); ok {
			b.action = a.Qualified
			km.bindings = append(km.bindings, b)
		}
	}
}

// keyNames are the spellings a key matches: its text ("N", "?") and its
// keystroke ("ctrl+b", "shift+n"). Only a shifted keystroke is folded to
// lower case, so a bare "N" never matches "n".
func keyNames(msg tea.KeyPressMsg) []string {
	k := msg.Keystroke()
	out := []string{msg.String(), k}
	if strings.Contains(k, "shift+") {
		out = append(out, strings.ToLower(k))
	}
	return out
}

func matches(alts []string, msg tea.KeyPressMsg) int {
	names := keyNames(msg)
	for i, a := range alts {
		for _, n := range names {
			if a == n {
				return i
			}
		}
	}
	return -1
}

func (km *keymap) isPrefix(msg tea.KeyPressMsg) bool { return matches(km.prefixKeys, msg) >= 0 }

// lookup finds the binding for a key, in prefix mode or not. index is 1..9
// for indexed bindings.
func (km *keymap) lookup(msg tea.KeyPressMsg, prefixed bool) (b *binding, index int) {
	// Custom commands first so they can override.
	for pass := 0; pass < 2; pass++ {
		for i := range km.bindings {
			b := &km.bindings[i]
			if b.prefix != prefixed || (pass == 0) != (b.command != nil) {
				continue
			}
			if j := matches(b.keys, msg); j >= 0 {
				if b.indexed {
					return b, b.index[j]
				}
				return b, 0
			}
		}
	}
	return nil, 0
}

// describe lists the keys bound to an action, for help.
func (km *keymap) describe(action string) string {
	var out []string
	for _, b := range km.bindings {
		if b.action != action || len(b.keys) == 0 {
			continue
		}
		k := b.keys[0]
		if b.indexed {
			k = strings.TrimSuffix(k, "1") + "1..9"
		}
		if b.prefix {
			k = km.prefixKeys[0] + " " + k
		}
		out = append(out, k)
	}
	return strings.Join(out, ", ")
}

func (m *Model) rebuildKeys() {
	m.keys = newKeymap(m.cfg)
	m.keys.addPlugin(m.plugins.KeyBindings())
	for _, p := range m.plugins.Panels() {
		if p.Key == "" {
			continue
		}
		if b, ok := parseSpec(p.Key, "prefix"); ok {
			b.action = "panel:" + p.Qualified
			m.keys.bindings = append(m.keys.bindings, b)
		}
	}
}
