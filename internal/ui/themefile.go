package ui

import (
	"encoding/json"
	"image/color"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"herdr-tuios/internal/config"
)

// themeDirs are searched for user themes: ours, then the desktop app's (so
// a theme made for the desktop app works here too).
func themeDirs() []string {
	home, _ := os.UserHomeDir()
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		base = filepath.Join(home, ".config")
	}
	return []string{filepath.Join(config.Dir(), "themes"), filepath.Join(base, "herdr-app", "themes")}
}

// userThemeNames lists theme files found on disk.
func userThemeNames() []string {
	var out []string
	seen := map[string]bool{}
	for _, d := range themeDirs() {
		entries, _ := os.ReadDir(d)
		for _, e := range entries {
			ext := filepath.Ext(e.Name())
			if ext != ".json" && ext != ".toml" {
				continue
			}
			n := strings.TrimSuffix(e.Name(), ext)
			if !seen[n] {
				seen[n] = true
				out = append(out, n)
			}
		}
	}
	return out
}

// loadUserTheme reads <name>.toml (herdr-tuios tokens, optional `base`) or
// <name>.json (the desktop app's format: background, foreground,
// selection, ansi[16], colors{...}).
func loadUserTheme(name string) (Theme, bool) {
	for _, d := range themeDirs() {
		if b, err := os.ReadFile(filepath.Join(d, name+".toml")); err == nil {
			var m map[string]any
			if toml.Unmarshal(b, &m) != nil {
				continue
			}
			base := themes["catppuccin"]
			if s, ok := m["base"].(string); ok {
				if t, ok := themes[s]; ok {
					base = t
				}
			}
			base.Name = name
			applyTokens(&base, m)
			return base, true
		}
		if b, err := os.ReadFile(filepath.Join(d, name+".json")); err == nil {
			var dt struct {
				Background string            `json:"background"`
				Foreground string            `json:"foreground"`
				Selection  string            `json:"selection"`
				Ansi       []string          `json:"ansi"`
				Colors     map[string]string `json:"colors"`
			}
			if json.Unmarshal(b, &dt) != nil {
				continue
			}
			t := themes["catppuccin"]
			t.Name = name
			set := func(dst *color.Color, s string) {
				if c := parseColor(s); c != nil {
					*dst = c
				}
			}
			set(&t.PanelBg, dt.Background)
			set(&t.SidebarBg, dt.Background)
			set(&t.Text, dt.Foreground)
			set(&t.SelectionBg, dt.Selection)
			set(&t.ActiveRowBg, dt.Selection)
			if len(dt.Ansi) >= 16 {
				set(&t.Red, dt.Ansi[1])
				set(&t.Green, dt.Ansi[2])
				set(&t.Yellow, dt.Ansi[3])
				set(&t.Blue, dt.Ansi[4])
				set(&t.Accent, dt.Ansi[4])
				set(&t.Muted, dt.Ansi[8])
				set(&t.Border, dt.Ansi[8])
				set(&t.Dim, dt.Ansi[8])
			}
			// Desktop theme colour names.
			for k, v := range map[string]*color.Color{
				"surface": &t.PanelBg, "canvas": &t.PanelBg, "chrome": &t.SidebarBg, "selected": &t.ActiveRowBg,
				"border": &t.Border, "muted": &t.Muted, "dim": &t.Dim, "accent": &t.Accent,
				"blocked": &t.Red, "working": &t.Yellow, "done": &t.Green,
			} {
				if s, ok := dt.Colors[k]; ok {
					set(v, s)
				}
			}
			return t, true
		}
	}
	return Theme{}, false
}

func applyTokens(t *Theme, m map[string]any) {
	for k, v := range m {
		s, ok := v.(string)
		if !ok {
			continue
		}
		var c color.Color
		if s != "reset" {
			if c = parseColor(s); c == nil {
				continue
			}
		}
		switch k {
		case "panel_bg":
			t.PanelBg = c
		case "sidebar_bg":
			t.SidebarBg = c
		case "active_row_bg":
			t.ActiveRowBg = c
		case "selection_bg":
			t.SelectionBg = c
		case "text":
			t.Text = c
		case "muted", "overlay":
			t.Muted = c
		case "border":
			t.Border = c
		case "accent":
			t.Accent = c
		case "red":
			t.Red = c
		case "green":
			t.Green = c
		case "yellow":
			t.Yellow = c
		case "blue":
			t.Blue = c
		}
	}
}
