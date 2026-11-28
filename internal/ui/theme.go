package ui

import (
	"fmt"
	"image/color"
	"sort"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/MichaelCereda/herdr-tuios/internal/config"
)

// Theme is herdr's Palette: the same tokens, so herdr's themes and its
// [theme.custom] overrides mean the same here.
type Theme struct {
	Name                                        string
	Accent, PanelBg, SidebarBg, ActiveRowBg     color.Color
	SelectionBg, Surface0, Surface1, SurfaceDim color.Color
	Overlay0, Overlay1, Text, Subtext0, Mauve   color.Color
	Green, Yellow, Red, Blue, Teal, Peach       color.Color
	AccentFg                                    color.Color // nil: derived (herdr's accent_foreground)
}

// AccentForeground is the text colour on accent fills.
func (t *Theme) AccentForeground() color.Color {
	if t.AccentFg != nil {
		return t.AccentFg
	}
	if t.PanelBg == nil {
		return t.SurfaceDim
	}
	return t.PanelBg
}

func hex(s string) color.Color {
	var r, g, b uint8
	if _, err := fmt.Sscanf(strings.TrimPrefix(s, "#"), "%02x%02x%02x", &r, &g, &b); err != nil {
		return nil
	}
	return color.RGBA{r, g, b, 255}
}

var themes = herdrPalettes

func init() {
	themes["catppuccin-mocha"] = themes["catppuccin"]
	themes["solarized-dark"] = themes["solarized"]
	themes["gruvbox-dark"] = themes["gruvbox"]
}

// ThemeNames lists the built-in themes.
func ThemeNames() []string {
	var out []string
	for k := range themes {
		if k != "catppuccin-mocha" && k != "solarized-dark" && k != "gruvbox-dark" {
			out = append(out, k)
		}
	}
	for _, n := range userThemeNames() {
		if _, builtin := themes[n]; !builtin {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

var named = map[string]color.Color{
	"black": ansi.Black, "red": ansi.Red, "green": ansi.Green, "yellow": ansi.Yellow, "blue": ansi.Blue,
	"magenta": ansi.Magenta, "cyan": ansi.Cyan, "white": ansi.White, "gray": ansi.BrightBlack, "grey": ansi.BrightBlack,
}

func parseColor(s string) color.Color {
	s = strings.TrimSpace(strings.ToLower(s))
	if c, ok := named[s]; ok {
		return c
	}
	if strings.HasPrefix(s, "rgb(") {
		var r, g, b uint8
		if _, err := fmt.Sscanf(s, "rgb(%d,%d,%d)", &r, &g, &b); err == nil {
			return color.RGBA{r, g, b, 255}
		}
		if _, err := fmt.Sscanf(s, "rgb(%d, %d, %d)", &r, &g, &b); err == nil {
			return color.RGBA{r, g, b, 255}
		}
	}
	if len(s) == 4 && s[0] == '#' {
		s = "#" + string([]byte{s[1], s[1], s[2], s[2], s[3], s[3]})
	}
	return hex(s)
}

// themeFrom builds the theme the config names, with overrides.
func themeFrom(cfg *config.Config, dark bool) Theme {
	name := cfg.Theme.Name
	if cfg.Theme.AutoSwitch {
		if dark && cfg.Theme.DarkName != "" {
			name = cfg.Theme.DarkName
		} else if !dark && cfg.Theme.LightName != "" {
			name = cfg.Theme.LightName
		}
	}
	t, ok := themes[name]
	if !ok {
		if t, ok = loadUserTheme(name); !ok {
			t = themes["catppuccin"]
		}
	}
	apply := func(m map[string]any) { applyTokens(&t, m) }
	apply(cfg.Theme.Custom)
	if cfg.Theme.AutoSwitch {
		key := "light"
		if dark {
			key = "dark"
		}
		if m, ok := cfg.Theme.Custom[key].(map[string]any); ok {
			apply(m)
		}
	}
	if cfg.UI.Accent != "" {
		if c := parseColor(cfg.UI.Accent); c != nil {
			t.Accent = c
		}
	}
	return t
}

// stateColor is the colour for an agent state.
func (t *Theme) stateColor(state string) color.Color {
	switch state {
	case "blocked":
		return t.Red
	case "working":
		return t.Yellow
	case "done":
		return t.Teal
	case "idle":
		return t.Green
	}
	return t.Overlay0
}

// stateGlyph is the indicator for a state, as dots or symbols.
func stateGlyph(state, mode string) string {
	if mode == "symbols" {
		switch state {
		case "blocked":
			return "×"
		case "working":
			return "◐"
		case "done":
			return "✓"
		case "idle":
			return "○"
		}
		return "·"
	}
	switch state {
	case "blocked", "working", "done":
		return "●"
	case "idle":
		return "○"
	}
	return "·"
}
