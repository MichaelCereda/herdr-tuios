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

// shownRows drops the lines with nothing to show (herdr: a space outside
// git has no branch line).
func shownRows(rows [][]token, vals map[string]cell) [][]token {
	var out [][]token
	for _, line := range rows {
		for _, tk := range line {
			if v, ok := vals[tk.name]; ok && v.text != "" {
				out = append(out, line)
				break
			}
		}
	}
	return out
}

// drawRows draws the shown token lines from x,y; returns how many. lead,
// when set, prefixes each line (herdr's worktree tree: "   ├─ " …).
func drawRows(buf uv.Screen, x, y, w int, rows [][]token, vals map[string]cell, bg color.Color, lead func(i, n int) string) int {
	// Lines under a leading state icon start under the text, not the icon.
	hang := 0
	if len(rows) > 0 && len(rows[0]) > 0 && rows[0][0].name == "state_icon" {
		hang = 2
	}
	rows = shownRows(rows, vals)
	for i, line := range rows {
		cx := x
		if lead != nil {
			cx += text(buf, cx, y+i, x+w-cx, lead(i, len(rows)), uv.Style{Fg: sepFg, Bg: bg})
		} else if i > 0 {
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
