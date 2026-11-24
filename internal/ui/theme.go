package ui

import (
	"fmt"
	"image/color"
	"sort"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"herdr-tuios/internal/config"
)

// Theme is the UI palette. Token names follow herdr's [theme.custom].
type Theme struct {
	Name                               string
	PanelBg, SidebarBg, ActiveRowBg    color.Color
	SelectionBg, Text, Muted, Dim      color.Color
	Border, Accent, Red, Green, Yellow color.Color
	Blue                               color.Color
}

func hex(s string) color.Color {
	var r, g, b uint8
	if _, err := fmt.Sscanf(strings.TrimPrefix(s, "#"), "%02x%02x%02x", &r, &g, &b); err != nil {
		return nil
	}
	return color.RGBA{r, g, b, 255}
}

// p: panel, sidebar, active row, selection, text, muted, dim, border, accent, red, green, yellow, blue
func pal(name string, c ...string) Theme {
	h := make([]color.Color, len(c))
	for i, s := range c {
		h[i] = hex(s)
	}
	return Theme{name, h[0], h[1], h[2], h[3], h[4], h[5], h[6], h[7], h[8], h[9], h[10], h[11], h[12]}
}

var themes = map[string]Theme{
	"catppuccin":       pal("catppuccin", "#1e1e2e", "#181825", "#313244", "#45475a", "#cdd6f4", "#6c7086", "#45475a", "#313244", "#89b4fa", "#f38ba8", "#a6e3a1", "#f9e2af", "#89b4fa"),
	"catppuccin-latte": pal("catppuccin-latte", "#eff1f5", "#e6e9ef", "#ccd0da", "#bcc0cc", "#4c4f69", "#8c8fa1", "#bcc0cc", "#ccd0da", "#1e66f5", "#d20f39", "#40a02b", "#df8e1d", "#1e66f5"),
	"tokyo-night":      pal("tokyo-night", "#1a1b26", "#16161e", "#292e42", "#33467c", "#c0caf5", "#565f89", "#3b4261", "#292e42", "#7aa2f7", "#f7768e", "#9ece6a", "#e0af68", "#7aa2f7"),
	"tokyo-night-day":  pal("tokyo-night-day", "#e1e2e7", "#d0d5e3", "#c4c8da", "#b6bfe2", "#3760bf", "#848cb5", "#a8aecb", "#c4c8da", "#2e7de9", "#f52a65", "#587539", "#8c6c3e", "#2e7de9"),
	"dracula":          pal("dracula", "#282a36", "#21222c", "#44475a", "#44475a", "#f8f8f2", "#6272a4", "#44475a", "#44475a", "#bd93f9", "#ff5555", "#50fa7b", "#f1fa8c", "#8be9fd"),
	"nord":             pal("nord", "#2e3440", "#272c36", "#3b4252", "#434c5e", "#eceff4", "#616e88", "#4c566a", "#3b4252", "#88c0d0", "#bf616a", "#a3be8c", "#ebcb8b", "#81a1c1"),
	"gruvbox":          pal("gruvbox", "#282828", "#1d2021", "#3c3836", "#504945", "#ebdbb2", "#928374", "#504945", "#3c3836", "#fabd2f", "#fb4934", "#b8bb26", "#fabd2f", "#83a598"),
	"gruvbox-light":    pal("gruvbox-light", "#fbf1c7", "#f2e5bc", "#ebdbb2", "#d5c4a1", "#3c3836", "#928374", "#d5c4a1", "#ebdbb2", "#b57614", "#9d0006", "#79740e", "#b57614", "#076678"),
	"one-dark":         pal("one-dark", "#282c34", "#21252b", "#2c313a", "#3e4451", "#abb2bf", "#5c6370", "#3e4451", "#2c313a", "#61afef", "#e06c75", "#98c379", "#e5c07b", "#61afef"),
	"one-light":        pal("one-light", "#fafafa", "#f0f0f0", "#e5e5e6", "#d4d4d4", "#383a42", "#a0a1a7", "#d4d4d4", "#e5e5e6", "#4078f2", "#e45649", "#50a14f", "#c18401", "#4078f2"),
	"solarized":        pal("solarized", "#002b36", "#00252f", "#073642", "#0b4b5a", "#93a1a1", "#586e75", "#073642", "#073642", "#268bd2", "#dc322f", "#859900", "#b58900", "#268bd2"),
	"solarized-light":  pal("solarized-light", "#fdf6e3", "#eee8d5", "#eee8d5", "#e4ddc8", "#586e75", "#93a1a1", "#e4ddc8", "#eee8d5", "#268bd2", "#dc322f", "#859900", "#b58900", "#268bd2"),
	"kanagawa":         pal("kanagawa", "#1f1f28", "#16161d", "#2a2a37", "#2d4f67", "#dcd7ba", "#727169", "#363646", "#2a2a37", "#7e9cd8", "#e82424", "#98bb6c", "#e6c384", "#7e9cd8"),
	"kanagawa-lotus":   pal("kanagawa-lotus", "#f2ecbc", "#e5ddb0", "#e4d794", "#c9cbd1", "#545464", "#8a8980", "#d5cea3", "#e4d794", "#4d699b", "#c84053", "#6f894e", "#77713f", "#4d699b"),
	"rose-pine":        pal("rose-pine", "#191724", "#1f1d2e", "#26233a", "#403d52", "#e0def4", "#6e6a86", "#403d52", "#26233a", "#c4a7e7", "#eb6f92", "#31748f", "#f6c177", "#9ccfd8"),
	"rose-pine-dawn":   pal("rose-pine-dawn", "#faf4ed", "#fffaf3", "#f2e9e1", "#dfdad9", "#575279", "#9893a5", "#dfdad9", "#f2e9e1", "#907aa9", "#b4637a", "#286983", "#ea9d34", "#56949f"),
	"vesper":           pal("vesper", "#101010", "#0b0b0b", "#1c1c1c", "#282828", "#ffffff", "#7e7e7e", "#343434", "#232323", "#ffc799", "#ff8080", "#99ffe4", "#ffc799", "#a0a0a0"),
	// Uses the outer terminal's own colours.
	"terminal": {Name: "terminal", Text: ansi.White, Muted: ansi.BrightBlack, Dim: ansi.BrightBlack, Border: ansi.BrightBlack,
		Accent: ansi.Cyan, Red: ansi.Red, Green: ansi.Green, Yellow: ansi.Yellow, Blue: ansi.Blue, ActiveRowBg: ansi.BrightBlack, SelectionBg: ansi.BrightBlack},
}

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
		t = themes["catppuccin"]
	}
	apply := func(m map[string]any) {
		for k, v := range m {
			s, ok := v.(string)
			if !ok {
				continue
			}
			var c color.Color
			if s != "reset" {
				c = parseColor(s)
				if c == nil {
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
		return t.Green
	}
	return t.Muted
}

// stateGlyph is the indicator for a state, as dots or symbols.
func stateGlyph(state, mode string) string {
	if mode == "symbols" {
		switch state {
		case "blocked":
			return "!"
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
