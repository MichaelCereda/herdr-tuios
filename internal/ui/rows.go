package ui

import (
	"image/color"
	"regexp"
	"strings"

	uv "github.com/charmbracelet/ultraviolet"
)

// Sidebar rows are lines of tokens, as herdr's [ui.sidebar.agents] and
// [ui.sidebar.spaces] `rows` say. A token is a name or a table
// {token, fg, bold, dim}.

type token struct {
	name      string
	fg        color.Color
	bold, dim bool
	styled    bool
}

var (
	defaultAgentRows = [][]any{{"state_icon", "machine", "workspace", "tab"}, {"agent"}}
	defaultSpaceRows = [][]any{{"state_icon", "workspace"}, {"branch", "git_status"}}
)

func parseRows(rows [][]any, def [][]any) [][]token {
	if len(rows) == 0 {
		rows = def
	}
	out := make([][]token, 0, len(rows))
	for _, line := range rows {
		var l []token
		for _, t := range line {
			switch t := t.(type) {
			case string:
				l = append(l, token{name: t})
			case map[string]any:
				tk := token{styled: true}
				tk.name, _ = t["token"].(string)
				if s, ok := t["fg"].(string); ok {
					tk.fg = parseColor(s)
				}
				tk.bold, _ = t["bold"].(bool)
				tk.dim, _ = t["dim"].(bool)
				l = append(l, tk)
			}
		}
		out = append(out, l)
	}
	return out
}

type cell struct {
	text  string
	style uv.Style
}

// sepFg colours the separators between tokens (set from the theme).
var sepFg color.Color

// drawRows draws token lines from x,y; returns the lines used.
func drawRows(buf uv.Screen, x, y, w int, rows [][]token, vals map[string]cell, bg color.Color) int {
	// Lines under a leading state icon start under the text, not the icon.
	hang := 0
	if len(rows) > 0 && len(rows[0]) > 0 && rows[0][0].name == "state_icon" {
		hang = 2
	}
	for i, line := range rows {
		cx := x
		if i > 0 {
			cx += hang
		}
		prev := ""
		for _, tk := range line {
			v, ok := vals[tk.name]
			if !ok || v.text == "" {
				continue
			}
			st := v.style
			st.Bg = bg
			if tk.fg != nil {
				st.Fg = tk.fg
			}
			if tk.bold {
				st.Attrs |= uv.AttrBold
			}
			if tk.dim {
				st.Attrs |= uv.AttrFaint
			}
			if prev != "" { // herdr: a space after the icon or before git status, else " · "
				sep := " · "
				if prev == "state_icon" || tk.name == "git_status" {
					sep = " "
				}
				cx += text(buf, cx, y+i, x+w-cx, sep, uv.Style{Fg: sepFg, Bg: bg})
			}
			cx += text(buf, cx, y+i, x+w-cx, v.text, st)
			prev = tk.name
		}
	}
	return len(rows)
}

var ansiTitle = regexp.MustCompile(`^[^\pL\pN]+\s*`)

// stripTitle drops a leading spinner or icon from a terminal title.
func stripTitle(s string) string { return strings.TrimSpace(ansiTitle.ReplaceAllString(s, "")) }
