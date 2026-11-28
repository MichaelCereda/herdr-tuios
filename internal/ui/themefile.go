package ui

import (
	"embed"
	"encoding/json"
	"image/color"
	"os"
	"path/filepath"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"github.com/MichaelCereda/herdr-tuios/internal/config"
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
	if entries, err := desktopThemeFiles.ReadDir("desktopthemes"); err == nil {
		for _, e := range entries {
			n := strings.TrimSuffix(e.Name(), ".json")
			seen[n] = true
			out = append(out, n)
		}
	}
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
			if t, ok := desktopTheme(name, b); ok {
				return t, true
			}
		}
	}
	// The desktop app's shipped themes (Apache-2.0, see NOTICE).
	if b, err := desktopThemeFiles.ReadFile("desktopthemes/" + name + ".json"); err == nil {
		return desktopTheme(name, b)
	}
	return Theme{}, false
}

//go:embed desktopthemes/*.json
var desktopThemeFiles embed.FS

// desktopTheme reads the desktop app's theme format.
func desktopTheme(name string, b []byte) (Theme, bool) {
	{
		{
			var dt struct {
				Background string            `json:"background"`
				Foreground string            `json:"foreground"`
				Selection  string            `json:"selection"`
				Ansi       []string          `json:"ansi"`
				Colors     map[string]string `json:"colors"`
			}
			if json.Unmarshal(b, &dt) != nil {
				return Theme{}, false
			}
			t := themes["catppuccin"]
			t.Name = name
			set := func(dst *color.Color, s string) {
				if c := parseColor(s); c != nil {
					*dst = c
				}
			}
			set(&t.PanelBg, dt.Background)
			set(&t.Text, dt.Foreground)
			set(&t.SelectionBg, dt.Selection)
			set(&t.ActiveRowBg, dt.Selection)
			if len(dt.Ansi) >= 16 {
				set(&t.Red, dt.Ansi[1])
				set(&t.Green, dt.Ansi[2])
				set(&t.Yellow, dt.Ansi[3])
				set(&t.Blue, dt.Ansi[4])
				set(&t.Accent, dt.Ansi[4])
				set(&t.Overlay0, dt.Ansi[8])
				set(&t.Overlay1, dt.Ansi[7])
				set(&t.Mauve, dt.Ansi[5])
				set(&t.Teal, dt.Ansi[6])
			}
			// Desktop theme colour names.
			for k, v := range map[string]*color.Color{
				"surface": &t.PanelBg, "canvas": &t.PanelBg, "chrome": &t.PanelBg, "selected": &t.ActiveRowBg,
				"border": &t.SurfaceDim, "muted": &t.Overlay0, "dim": &t.Surface1, "accent": &t.Accent,
				"blocked": &t.Red, "working": &t.Yellow, "done": &t.Green,
			} {
				if s, ok := dt.Colors[k]; ok {
					set(v, s)
				}
			}
			return t, true
		}
	}
}

// applyTokens lays herdr's [theme.custom] tokens over a theme.
func applyTokens(t *Theme, m map[string]any) {
	slots := map[string]*color.Color{
		"accent": &t.Accent, "panel_bg": &t.PanelBg, "sidebar_bg": &t.SidebarBg, "active_row_bg": &t.ActiveRowBg,
		"selection_bg": &t.SelectionBg, "surface0": &t.Surface0, "surface1": &t.Surface1, "surface_dim": &t.SurfaceDim,
		"overlay0": &t.Overlay0, "overlay1": &t.Overlay1, "text": &t.Text, "subtext0": &t.Subtext0, "mauve": &t.Mauve,
		"green": &t.Green, "yellow": &t.Yellow, "red": &t.Red, "blue": &t.Blue, "teal": &t.Teal, "peach": &t.Peach,
		"accent_fg": &t.AccentFg,
		"muted":     &t.Overlay0, "border": &t.SurfaceDim, // herdr-tuios's earlier names
	}
	for k, v := range m {
		s, ok := v.(string)
		dst := slots[k]
		if !ok || dst == nil {
			continue
		}
		if s == "reset" {
			*dst = nil
			continue
		}
		if c := parseColor(s); c != nil {
			*dst = c
		}
	}
	if m["accent"] != nil || m["panel_bg"] != nil || m["surface_dim"] != nil {
		if _, set := m["accent_fg"]; !set {
			t.AccentFg = nil
		}
	}
}
