// Package config reads config.toml. The format is herdr's: a herdr
// config.toml works as is. Unknown keys are ignored.
package config

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// Command is a [[keys.command]] entry.
type Command struct {
	Key         string `toml:"key"`
	Type        string `toml:"type"` // shell | pane | popup | plugin_action
	Command     string `toml:"command"`
	Action      string `toml:"action"`
	Width       string `toml:"width"`
	Height      string `toml:"height"`
	Description string `toml:"description"`
}

// StatusEntry is one [ui] tab_bar_right entry.
type StatusEntry struct {
	Type     string `toml:"type"` // zoom | hostname | datetime | text | command
	Format   string `toml:"format"`
	Text     string `toml:"text"`
	Command  string `toml:"command"`
	Interval int    `toml:"interval_seconds"`
}

// Config is the whole file.
type Config struct {
	Onboarding *bool `toml:"onboarding"`
	Theme      struct {
		Name       string            `toml:"name"`
		AutoSwitch bool              `toml:"auto_switch"`
		DarkName   string            `toml:"dark_name"`
		LightName  string            `toml:"light_name"`
		Custom     map[string]any    `toml:"custom"`
		Extra      map[string]string `toml:"-"`
	} `toml:"theme"`
	Terminal struct {
		DefaultShell  string `toml:"default_shell"`
		ShellMode     string `toml:"shell_mode"`
		NewCwd        string `toml:"new_cwd"`
		KittyGraphics *bool  `toml:"kitty_graphics"`
	} `toml:"terminal"`
	Keys      map[string]any `toml:"keys"`
	Worktrees struct {
		Directory string `toml:"directory"`
	} `toml:"worktrees"`
	UI struct {
		SidebarWidth                  int           `toml:"sidebar_width"`
		SidebarMinWidth               int           `toml:"sidebar_min_width"`
		SidebarMaxWidth               int           `toml:"sidebar_max_width"`
		SidebarStartCollapsed         bool          `toml:"sidebar_start_collapsed"`
		SidebarCollapsedMode          string        `toml:"sidebar_collapsed_mode"`
		MobileWidthThreshold          int           `toml:"mobile_width_threshold"`
		MouseCapture                  *bool         `toml:"mouse_capture"`
		CopyOnSelect                  *bool         `toml:"copy_on_select"`
		PaneScrollbars                *bool         `toml:"pane_scrollbars"`
		RightClickPassthroughModifier string        `toml:"right_click_passthrough_modifier"`
		MouseScrollLines              int           `toml:"mouse_scroll_lines"`
		ConfirmClose                  *bool         `toml:"confirm_close"`
		PromptNewTabName              *bool         `toml:"prompt_new_tab_name"`
		PromptNewWorkspaceName        bool          `toml:"prompt_new_workspace_name"`
		PaneBorders                   any           `toml:"pane_borders"`
		ShowAgentLabelsOnPaneBorders  bool          `toml:"show_agent_labels_on_pane_borders"`
		HideTabBarSingle              bool          `toml:"hide_tab_bar_when_single_tab"`
		TabBarPosition                string        `toml:"tab_bar_position"`
		TabBarRight                   []StatusEntry `toml:"tab_bar_right"`
		TabBarRightSeparator          *string       `toml:"tab_bar_right_separator"`
		WindowTitle                   *string       `toml:"window_title"`
		AgentPanelSort                string        `toml:"agent_panel_sort"`
		StatusIndicators              string        `toml:"status_indicators"`
		Accent                        string        `toml:"accent"`
		Toast                         struct {
			Delivery     string `toml:"delivery"` // off | herdr | terminal | system
			DelaySeconds int    `toml:"delay_seconds"`
			Position     string `toml:"position"`
		} `toml:"toast"`
		Sidebar struct {
			Agents struct {
				RowGap      int                `toml:"row_gap"`
				Rows        [][]any            `toml:"rows"`
				RowsByAgent map[string][][]any `toml:"rows_by_agent"`
			} `toml:"agents"`
			Spaces struct {
				RowGap int     `toml:"row_gap"`
				Rows   [][]any `toml:"rows"`
			} `toml:"spaces"`
			// AddMachine shows "+ add machine" at the sidebar's foot (default on).
			AddMachine *bool `toml:"add_machine"`
		} `toml:"sidebar"`
		Sound struct {
			Enabled *bool          `toml:"enabled"`
			Done    string         `toml:"done"`
			Request string         `toml:"request"`
			Agents  map[string]any `toml:"agents"`
		} `toml:"sound"`
	} `toml:"ui"`
	Session struct {
		ResumeAgentsOnRestore  *bool `toml:"resume_agents_on_restore"`
		StartupPerAgentDelayMS int   `toml:"startup_per_agent_delay_ms"`
	} `toml:"session"`
	Plugins struct {
		Disabled []string `toml:"disabled"`
	} `toml:"plugins"`

	Path string `toml:"-"`
}

// Dir is herdr-tuios's config folder.
func Dir() string {
	if d := os.Getenv("HERDR_TUIOS_HOME"); d != "" {
		return d
	}
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "herdr-tuios")
}

// HerdrPath is herdr-tui's own config, read when ours doesn't exist.
func HerdrPath() string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "herdr", "config.toml")
}

// Load reads our config.toml, else herdr's, else defaults.
func Load() (*Config, error) {
	c := &Config{}
	for _, p := range []string{filepath.Join(Dir(), "config.toml"), HerdrPath()} {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		c.Path = p
		if err := toml.Unmarshal(b, c); err != nil {
			return Defaults(), err
		}
		break
	}
	c.fill()
	return c, nil
}

// Defaults is the config with nothing set.
func Defaults() *Config {
	c := &Config{}
	c.fill()
	return c
}

func (c *Config) fill() {
	u := &c.UI
	if u.SidebarWidth == 0 {
		u.SidebarWidth = 26
	}
	if u.SidebarMinWidth == 0 {
		u.SidebarMinWidth = 18
	}
	if u.SidebarMaxWidth == 0 {
		u.SidebarMaxWidth = 36
	}
	if u.SidebarCollapsedMode == "" {
		u.SidebarCollapsedMode = "compact"
	}
	if u.MobileWidthThreshold == 0 {
		u.MobileWidthThreshold = 64
	}
	if u.MouseScrollLines == 0 {
		u.MouseScrollLines = 3
	}
	if u.TabBarPosition == "" {
		u.TabBarPosition = "top"
	}
	if u.AgentPanelSort == "workspaces" || u.AgentPanelSort == "" {
		u.AgentPanelSort = "spaces"
	}
	if u.StatusIndicators == "" {
		u.StatusIndicators = "dots"
	}
	if u.Toast.Delivery == "" {
		u.Toast.Delivery = "herdr"
	}
	if c.Theme.Name == "" {
		c.Theme.Name = "catppuccin"
	}
	if c.Keys == nil {
		c.Keys = map[string]any{}
	}
}

// True reads an optional bool with a default.
func True(b *bool, def bool) bool {
	if b == nil {
		return def
	}
	return *b
}

// PaneBorders is "auto", "always" or "off".
func (c *Config) PaneBorders() string {
	switch v := c.UI.PaneBorders.(type) {
	case bool:
		if v {
			return "auto"
		}
		return "off"
	case string:
		return v
	}
	return "auto"
}

// Commands lists [[keys.command]].
func (c *Config) Commands() []Command {
	raw, ok := c.Keys["command"].([]any)
	if !ok {
		return nil
	}
	var out []Command
	for _, r := range raw {
		m, ok := r.(map[string]any)
		if !ok {
			continue
		}
		get := func(k string) string { s, _ := m[k].(string); return s }
		out = append(out, Command{Key: get("key"), Type: get("type"), Command: get("command"), Action: get("action"),
			Width: get("width"), Height: get("height"), Description: get("description")})
	}
	return out
}

// Bindings returns the configured keys for an action (nil: use default;
// empty: unbound).
func (c *Config) Bindings(action string) ([]string, bool) {
	v, ok := c.Keys[action]
	if !ok {
		return nil, false
	}
	switch v := v.(type) {
	case string:
		if strings.TrimSpace(v) == "" {
			return []string{}, true
		}
		return []string{v}, true
	case []any:
		var out []string
		for _, x := range v {
			if s, ok := x.(string); ok && s != "" {
				out = append(out, s)
			}
		}
		return out, true
	}
	return nil, false
}
