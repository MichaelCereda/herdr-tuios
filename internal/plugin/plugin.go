// Package plugin loads and runs plugins. A plugin is a folder with a
// herdr-plugin.toml (herdr's format, so herdr plugins work here): actions,
// event hooks, startup commands, panes and link handlers, each an argv run
// without a shell. Plugins drive the app through the `herdr-tuios` CLI
// ($HERDR_BIN_PATH) and its socket ($HERDR_SOCKET_PATH).
package plugin

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/pelletier/go-toml/v2"
)

// Manifest is herdr-plugin.toml.
type Manifest struct {
	ID          string   `toml:"id" json:"id"`
	Name        string   `toml:"name" json:"name"`
	Version     string   `toml:"version" json:"version"`
	MinHerdr    string   `toml:"min_herdr_version" json:"min_herdr_version"`
	Description string   `toml:"description" json:"description"`
	Platforms   []string `toml:"platforms" json:"platforms,omitempty"`
	Build       []Entry  `toml:"build" json:"build,omitempty"`
	Startup     []Entry  `toml:"startup" json:"startup,omitempty"`
	Actions     []Entry  `toml:"actions" json:"actions,omitempty"`
	Events      []Entry  `toml:"events" json:"events,omitempty"`
	Panes       []Entry  `toml:"panes" json:"panes,omitempty"`
	Links       []Entry  `toml:"link_handlers" json:"link_handlers,omitempty"`
	// herdr-tuios additions (desktop-style): palette entries, key bindings
	// for actions, and panels docked beside the panes.
	Palette []Entry `toml:"palette" json:"palette,omitempty"`
	Keys    []Entry `toml:"keys" json:"keys,omitempty"`
	Panels  []Entry `toml:"panels" json:"panels,omitempty"`
}

// Entry is one build/startup/action/event/pane/link item.
type Entry struct {
	ID        string   `toml:"id" json:"id,omitempty"`
	Title     string   `toml:"title" json:"title,omitempty"`
	Command   []string `toml:"command" json:"command,omitempty"`
	Contexts  []string `toml:"contexts" json:"contexts,omitempty"`
	On        string   `toml:"on" json:"on,omitempty"`
	Placement string   `toml:"placement" json:"placement,omitempty"`
	Width     any      `toml:"width" json:"width,omitempty"`
	Height    any      `toml:"height" json:"height,omitempty"`
	Pattern   string   `toml:"pattern" json:"pattern,omitempty"`
	Action    string   `toml:"action" json:"action,omitempty"`
	Key       string   `toml:"key" json:"key,omitempty"`
	Platforms []string `toml:"platforms" json:"platforms,omitempty"`
	Group     string   `toml:"group" json:"group,omitempty"`
	Place     string   `toml:"place" json:"place,omitempty"` // panels: left | right | bottom
	Size      any      `toml:"size" json:"size,omitempty"`   // panels: cells or "30%"
}

// Plugin is a loaded plugin.
type Plugin struct {
	Manifest
	Root     string
	Disabled bool
}

// Action is a runnable plugin action, qualified as plugin.id.action.
type Action struct {
	Qualified, Plugin, Title string
	Contexts                 []string
	Key                      string
	entry                    Entry
	p                        *Plugin
}

// Log is one plugin command's outcome.
type Log struct {
	Plugin, Kind, ID string
	Code             int
	Output           string
	At               time.Time
}

// Manager holds the plugins.
type Manager struct {
	dir      string
	mu       sync.Mutex
	plugins  []*Plugin
	disabled map[string]bool
	logs     []Log
	selected string
	reg      registry
}

type registry struct {
	Links    map[string]string `json:"links"`    // id → local folder
	Disabled map[string]bool   `json:"disabled"` // id → off
}

// NewManager reads plugins from dir/plugins.
func NewManager(configDir string, disabled []string) *Manager {
	m := &Manager{dir: configDir, disabled: map[string]bool{}}
	for _, d := range disabled {
		m.disabled[d] = true
	}
	return m
}

// Dir is where installed plugins live.
func (m *Manager) Dir() string { return filepath.Join(m.dir, "plugins") }

func (m *Manager) regPath() string { return filepath.Join(m.Dir(), "plugins.json") }

func (m *Manager) loadReg() {
	m.reg = registry{Links: map[string]string{}, Disabled: map[string]bool{}}
	if b, err := os.ReadFile(m.regPath()); err == nil {
		_ = json.Unmarshal(b, &m.reg)
	}
	if m.reg.Links == nil {
		m.reg.Links = map[string]string{}
	}
	if m.reg.Disabled == nil {
		m.reg.Disabled = map[string]bool{}
	}
}

func (m *Manager) saveReg() error {
	_ = os.MkdirAll(m.Dir(), 0o755)
	b, _ := json.MarshalIndent(m.reg, "", " ")
	return os.WriteFile(m.regPath(), b, 0o644)
}

// ReadManifest parses a plugin folder's manifest.
func ReadManifest(root string) (*Manifest, error) {
	b, err := os.ReadFile(filepath.Join(root, "herdr-plugin.toml"))
	if err != nil {
		return nil, err
	}
	var mf Manifest
	if err := toml.Unmarshal(b, &mf); err != nil {
		return nil, fmt.Errorf("%s: %w", root, err)
	}
	if mf.ID == "" || mf.Name == "" {
		return nil, fmt.Errorf("%s: id and name are required", root)
	}
	// As herdr: a size is a number of cells, or a string percentage.
	for _, p := range append(append([]Entry{}, mf.Panes...), mf.Panels...) {
		for _, v := range []any{p.Width, p.Height, p.Size} {
			if s, ok := v.(string); ok && !strings.HasSuffix(strings.TrimSpace(s), "%") {
				return nil, fmt.Errorf("%s: %q: string sizes must be percentages like \"80%%\"; use a number for cells", root, s)
			}
		}
	}
	return &mf, nil
}

// Load (re)reads every plugin.
func (m *Manager) Load() []error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loadReg()
	var errs []error
	var out []*Plugin
	seen := map[string]bool{}
	add := func(root string) {
		mf, err := ReadManifest(root)
		if err != nil {
			errs = append(errs, err)
			return
		}
		if seen[mf.ID] || !onPlatform(mf.Platforms) {
			return
		}
		seen[mf.ID] = true
		out = append(out, &Plugin{Manifest: *mf, Root: root, Disabled: m.disabled[mf.ID] || m.reg.Disabled[mf.ID]})
	}
	for _, root := range m.reg.Links {
		add(root)
	}
	entries, _ := os.ReadDir(m.Dir())
	for _, e := range entries {
		if e.IsDir() {
			if _, err := os.Stat(filepath.Join(m.Dir(), e.Name(), "herdr-plugin.toml")); err == nil {
				add(filepath.Join(m.Dir(), e.Name()))
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	m.plugins = out
	return errs
}

func onPlatform(p []string) bool {
	if len(p) == 0 {
		return true
	}
	os := map[string]string{"darwin": "macos"}[runtime.GOOS]
	if os == "" {
		os = runtime.GOOS
	}
	for _, x := range p {
		if x == os {
			return true
		}
	}
	return false
}

// List returns all plugins.
func (m *Manager) List() []*Plugin {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]*Plugin(nil), m.plugins...)
}

// SetEnabled turns a plugin on or off (kept in plugins.json).
func (m *Manager) SetEnabled(id string, on bool) {
	m.mu.Lock()
	m.loadReg()
	if on {
		delete(m.reg.Disabled, id)
	} else {
		m.reg.Disabled[id] = true
	}
	_ = m.saveReg()
	m.mu.Unlock()
	m.Load()
}

// Link registers a local plugin folder (development, no build).
func (m *Manager) Link(root string) (*Manifest, error) {
	abs, _ := filepath.Abs(root)
	mf, err := ReadManifest(abs)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.loadReg()
	m.reg.Links[mf.ID] = abs
	err = m.saveReg()
	m.mu.Unlock()
	return mf, err
}

// Unlink forgets a linked plugin.
func (m *Manager) Unlink(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.loadReg()
	delete(m.reg.Links, id)
	return m.saveReg()
}

// Install clones owner/repo[/subdir] from GitHub, runs its build, and
// registers it.
func (m *Manager) Install(spec, ref string, out func(string)) (*Manifest, error) {
	parts := strings.SplitN(spec, "/", 3)
	if len(parts) < 2 {
		return nil, fmt.Errorf("want owner/repo[/subdir]")
	}
	tmp, err := os.MkdirTemp("", "herdr-plugin-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	args := []string{"clone", "--depth", "1"}
	if ref != "" {
		args = append(args, "--branch", ref)
	}
	args = append(args, "https://github.com/"+parts[0]+"/"+parts[1]+".git", tmp+"/src")
	if b, err := exec.Command("git", args...).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("git clone: %s", b)
	}
	src := tmp + "/src"
	if len(parts) == 3 {
		src = filepath.Join(src, parts[2])
	}
	mf, err := ReadManifest(src)
	if err != nil {
		return nil, err
	}
	dest := filepath.Join(m.Dir(), mf.ID)
	_ = os.RemoveAll(dest)
	_ = os.MkdirAll(m.Dir(), 0o755)
	if err := os.Rename(src, dest); err != nil {
		if b, err := exec.Command("cp", "-R", src, dest).CombinedOutput(); err != nil {
			return nil, fmt.Errorf("copy: %s", b)
		}
	}
	for _, b := range mf.Build {
		if !onPlatform(b.Platforms) || len(b.Command) == 0 {
			continue
		}
		cmd := exec.Command(b.Command[0], b.Command[1:]...)
		cmd.Dir = dest
		o, err := cmd.CombinedOutput()
		if out != nil {
			out(string(o))
		}
		if err != nil {
			_ = os.RemoveAll(dest)
			return nil, fmt.Errorf("build failed: %v", err)
		}
	}
	return mf, nil
}

// Uninstall removes an installed plugin (or unlinks a linked one).
func (m *Manager) Uninstall(id string) error {
	m.mu.Lock()
	m.loadReg()
	_, linked := m.reg.Links[id]
	m.mu.Unlock()
	if linked {
		return m.Unlink(id)
	}
	dir := filepath.Join(m.Dir(), id)
	if _, err := os.Stat(filepath.Join(dir, "herdr-plugin.toml")); err != nil {
		return fmt.Errorf("no plugin %s", id)
	}
	return os.RemoveAll(dir)
}

func (m *Manager) active() []*Plugin {
	var out []*Plugin
	for _, p := range m.List() {
		if !p.Disabled {
			out = append(out, p)
		}
	}
	return out
}

// Actions lists every action of enabled plugins.
func (m *Manager) Actions() []Action {
	var out []Action
	for _, p := range m.active() {
		for _, a := range append(append([]Entry{}, p.Actions...), p.Palette...) {
			if !onPlatform(a.Platforms) || a.ID == "" {
				continue
			}
			title := a.Title
			if title == "" {
				title = a.ID
			}
			out = append(out, Action{Qualified: p.ID + "." + a.ID, Plugin: p.Name, Title: title, Contexts: a.Contexts, Key: a.Key, entry: a, p: p})
		}
	}
	return out
}

// KeyBindings is every plugin key: actions with `key`, and [[keys]]
// entries (key = "...", action = "id", or another plugin's qualified id).
func (m *Manager) KeyBindings() []Action {
	var out []Action
	for _, a := range m.Actions() {
		if a.Key != "" {
			out = append(out, a)
		}
	}
	for _, p := range m.active() {
		for _, k := range p.Keys {
			if k.Key == "" || k.Action == "" {
				continue
			}
			q := k.Action
			if !strings.Contains(q, ".") {
				q = p.ID + "." + q
			}
			out = append(out, Action{Qualified: q, Plugin: p.Name, Title: k.Title, Key: k.Key})
		}
	}
	return out
}

// HasAction reports whether a qualified action exists.
func (m *Manager) HasAction(q string) bool {
	for _, a := range m.Actions() {
		if a.Qualified == q {
			return true
		}
	}
	return false
}

// Panes lists plugin panes.
func (m *Manager) Panes() []Action {
	var out []Action
	for _, p := range m.active() {
		for _, e := range p.Panes {
			if !onPlatform(e.Platforms) {
				continue
			}
			title := e.Title
			if title == "" {
				title = e.ID
			}
			out = append(out, Action{Qualified: p.ID + "." + e.ID, Plugin: p.Name, Title: title, entry: e, p: p})
		}
	}
	return out
}

// Pane finds a plugin pane: its argv, root, placement and size.
func (m *Manager) Pane(q string) (argv []string, root, placement, w, h string, ok bool) {
	for _, a := range m.Panes() {
		if a.Qualified == q {
			e := a.entry
			placement = e.Placement
			if placement == "" {
				placement = "overlay"
			}
			return e.Command, a.p.Root, placement, str(e.Width), str(e.Height), true
		}
	}
	return nil, "", "", "", "", false
}

func str(v any) string {
	switch v := v.(type) {
	case string:
		return v
	case int64:
		return fmt.Sprint(v)
	case float64:
		return fmt.Sprint(int(v))
	}
	return ""
}

// LinkHandler is a [[link_handlers]] entry.
type LinkHandler struct {
	Qualified string
	re        *regexp.Regexp
	action    string
}

// MatchLink returns the action for a clicked URL.
func (m *Manager) MatchLink(url string) (handler, action string, ok bool) {
	for _, p := range m.active() {
		for _, l := range p.Links {
			re, err := regexp.Compile(l.Pattern)
			if err != nil || !re.MatchString(url) {
				continue
			}
			a := l.Action
			if !strings.Contains(a, ".") {
				a = p.ID + "." + a
			}
			return p.ID + "." + l.ID, a, true
		}
	}
	return "", "", false
}

// SetSelection remembers the last selected text for the selection context.
func (m *Manager) SetSelection(s string) {
	m.mu.Lock()
	m.selected = s
	m.mu.Unlock()
}

// Selection is the last selected text.
func (m *Manager) Selection() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.selected
}

// Run invokes a qualified action with env (in the background).
func (m *Manager) Run(q string, env []string) error {
	for _, a := range m.Actions() {
		if a.Qualified == q {
			e := append(env, "HERDR_PLUGIN_ACTION_ID="+a.entry.ID)
			m.exec(a.p, "action", a.entry.ID, a.entry.Command, e)
			return nil
		}
	}
	return fmt.Errorf("no plugin action %s", q)
}

// Event runs every hook listening to name.
func (m *Manager) Event(name string, data any, env []string) {
	b, _ := json.Marshal(map[string]any{"event": name, "data": data})
	for _, p := range m.active() {
		for _, e := range p.Events {
			if e.On == name || e.On == "*" {
				ev := append(env, "HERDR_PLUGIN_EVENT="+name, "HERDR_PLUGIN_EVENT_JSON="+string(b))
				m.exec(p, "event", name, e.Command, ev)
			}
		}
	}
}

// Startup runs startup commands once.
func (m *Manager) Startup(env []string) {
	for _, p := range m.active() {
		for _, e := range p.Startup {
			m.exec(p, "startup", e.ID, e.Command, append(env, "HERDR_PLUGIN_EVENT=startup"))
		}
	}
}

// Env is the environment every plugin command gets.
func (m *Manager) Env(p *Plugin) []string {
	state := filepath.Join(m.dir, "plugin-state", p.ID)
	conf := filepath.Join(m.dir, "plugin-config", p.ID)
	_ = os.MkdirAll(state, 0o755)
	_ = os.MkdirAll(conf, 0o755)
	return []string{
		"HERDR_PLUGIN_ID=" + p.ID, "HERDR_PLUGIN_ROOT=" + p.Root,
		"HERDR_PLUGIN_CONFIG_DIR=" + conf, "HERDR_PLUGIN_STATE_DIR=" + state,
	}
}

// PluginOf finds the plugin that owns a qualified name.
func (m *Manager) PluginOf(q string) *Plugin {
	for _, p := range m.List() {
		if strings.HasPrefix(q, p.ID+".") {
			return p
		}
	}
	return nil
}

func (m *Manager) exec(p *Plugin, kind, id string, argv []string, env []string) {
	if len(argv) == 0 {
		return
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = p.Root
	cmd.Env = append(append(os.Environ(), env...), m.Env(p)...)
	go func() {
		out, err := cmd.CombinedOutput()
		code := 0
		if err != nil {
			code = -1
			if ee, ok := err.(*exec.ExitError); ok {
				code = ee.ExitCode()
			}
		}
		m.mu.Lock()
		m.logs = append(m.logs, Log{Plugin: p.ID, Kind: kind, ID: id, Code: code, Output: string(out), At: time.Now()})
		if len(m.logs) > 200 {
			m.logs = m.logs[len(m.logs)-200:]
		}
		m.mu.Unlock()
	}()
}

// Logs returns recent command outcomes.
func (m *Manager) Logs() []Log {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Log(nil), m.logs...)
}

// Panel is a [[panels]] entry: a program docked beside the panes.
type Panel struct {
	Qualified, Title, Place, Size, Key, Root string
	Command                                  []string
}

// Panels lists the panels of enabled plugins.
func (m *Manager) Panels() []Panel {
	var out []Panel
	for _, p := range m.active() {
		for _, e := range p.Panels {
			if !onPlatform(e.Platforms) || len(e.Command) == 0 {
				continue
			}
			pl := Panel{Qualified: p.ID + "." + e.ID, Title: e.Title, Place: e.Place, Size: str(e.Size), Key: e.Key, Root: p.Root, Command: e.Command}
			if pl.Title == "" {
				pl.Title = p.Name
			}
			if pl.Place == "" {
				pl.Place = "right"
			}
			out = append(out, pl)
		}
	}
	return out
}
