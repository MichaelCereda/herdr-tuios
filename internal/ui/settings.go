package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/MichaelCereda/herdr-tuios/internal/doc"
)

// settingsOverlay is herdr's settings (client/shell/settings_overlay.rs):
// sections across the top, a choice list, ↵ apply / esc close.
type settingsOverlay struct {
	sec, sel  int
	outdated  bool // an agent integration wants updating: herdr badges the tab
	integ     []map[string]any
	messages  []string
	installed bool
}

var settingsSections = []string{"theme", "indicators", "sound", "toasts", "integrations"}

// sectionChoices are herdr's choice sections: title, description, labels.
var sectionChoices = map[string]struct {
	title, desc string
	labels      []string
}{
	"indicators": {"agent status indicators", "choose color dots or distinct symbols for each state", []string{"color dots  ● ● ● ○ ·", "distinct symbols  × ◐ ✓ ○ ·"}},
	"sound":      {"sound alerts", "play sounds when agents change state in background", []string{"on", "off"}},
	"toasts":     {"notification popups", "choose where background popup notifications should appear", []string{"off", "inside herdr", "via terminal", "via system"}},
}

var toastValues = []string{"off", "herdr", "terminal", "system"}

func newSettings(m *Model) overlay {
	o := &settingsOverlay{}
	o.loadIntegrations(m)
	o.jump(m)
	return o
}

func (o *settingsOverlay) loadIntegrations(m *Model) {
	r, _, _ := m.apiIntegration("integration.list", nil)
	o.integ = nil
	o.outdated = false
	for _, x := range r["integrations"].([]any) {
		it := x.(map[string]any)
		o.integ = append(o.integ, it)
		o.outdated = o.outdated || it["state"] == "outdated"
	}
}

// jump selects the current value when a section opens.
func (o *settingsOverlay) jump(m *Model) {
	o.sel = 0
	switch settingsSections[o.sec] {
	case "theme":
		for i, t := range herdrThemeOrder() {
			if t == m.theme.Name {
				o.sel = i
			}
		}
	case "indicators":
		if m.cfg.UI.StatusIndicators == "symbols" {
			o.sel = 1
		}
	case "sound":
		if !m.soundOn() {
			o.sel = 1
		}
	case "toasts":
		for i, v := range toastValues {
			if v == m.cfg.UI.Toast.Delivery {
				o.sel = i
			}
		}
	}
}

func (o *settingsOverlay) count() int {
	switch s := settingsSections[o.sec]; s {
	case "theme":
		return len(herdrThemeOrder())
	case "integrations":
		return len(o.integ)
	default:
		return len(sectionChoices[s].labels)
	}
}

func (o *settingsOverlay) apply(m *Model) {
	switch settingsSections[o.sec] {
	case "theme":
		m.setTheme(herdrThemeOrder()[o.sel])
	case "indicators":
		v := []string{"dots", "symbols"}[o.sel]
		m.cfg.UI.StatusIndicators, m.view.Indicators = v, v
	case "sound":
		on := o.sel == 0
		m.view.Sound = &on
	case "toasts":
		v := toastValues[o.sel]
		m.cfg.UI.Toast.Delivery, m.view.Toast = v, v
	case "integrations":
		// ↵ install: everything available that isn't current.
		o.messages = nil
		for _, it := range o.integ {
			if it["available"] == true && it["state"] != "current" {
				t := it["target"].(string)
				if _, _, err := m.apiIntegration("integration.install", params{"target": t}); err != nil {
					o.messages = append(o.messages, t+": "+err.Error())
				} else {
					o.messages = append(o.messages, t+": installed")
				}
			}
		}
		o.loadIntegrations(m)
	}
	m.view.save()
}

func (o *settingsOverlay) key(m *Model, msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "q", "ctrl+c":
		m.overlay = nil
	case "tab", "right", "l":
		o.sec = (o.sec + 1) % len(settingsSections)
		o.jump(m)
	case "shift+tab", "left", "h":
		o.sec = (o.sec + len(settingsSections) - 1) % len(settingsSections)
		o.jump(m)
	case "down", "j":
		o.sel = min(o.sel+1, max(o.count()-1, 0))
	case "up", "k":
		o.sel = max(o.sel-1, 0)
	case "enter", " ":
		o.apply(m)
	}
	return nil
}

func (o *settingsOverlay) paste(*Model, string) {}

// herdrThemeOrder is herdr's THEME_NAMES, then any theme files.
func herdrThemeOrder() []string {
	out := []string{"catppuccin", "catppuccin-latte", "terminal", "tokyo-night", "tokyo-night-day", "dracula", "nord", "gruvbox",
		"gruvbox-light", "one-dark", "one-light", "solarized", "solarized-light", "kanagawa", "kanagawa-lotus", "rose-pine", "rose-pine-dawn", "vesper"}
	seen := map[string]bool{}
	for _, t := range out {
		seen[t] = true
	}
	for _, t := range ThemeNames() {
		if !seen[t] {
			out = append(out, t)
		}
	}
	return out
}

func (m *Model) choice(buf uv.Screen, x, y, w int, label string, selected, current bool) {
	th := &m.theme
	st := uv.Style{Fg: th.Text, Bg: th.PanelBg}
	if selected {
		st = uv.Style{Fg: th.AccentForeground(), Bg: th.Accent, Attrs: uv.AttrBold}
	}
	for i := 0; i < w; i++ {
		buf.SetCell(x+i, y, &uv.Cell{Content: " ", Width: 1, Style: st})
	}
	marker, cur := " ", ""
	if selected {
		marker = "▸"
	}
	if current {
		cur = " ✓"
	}
	text(buf, x, y, w, " "+marker+" "+label+cur, st)
}

func (o *settingsOverlay) draw(m *Model, buf uv.Screen) {
	th := &m.theme
	h := 22
	if settingsSections[o.sec] == "integrations" {
		h = max(14+max(len(o.integ), 1)+min(len(o.messages), 6), 22)
	}
	q, ok := m.popupRect(76, h, 4)
	if !ok {
		return
	}
	i := m.panel(buf, q)
	bg := th.PanelBg
	text(buf, i.X, i.Y, i.W, " settings", uv.Style{Fg: th.Text, Bg: bg, Attrs: uv.AttrBold})
	x := i.X
	for n, s := range settingsSections {
		badge := s == "integrations" && o.outdated
		label := " " + s + " "
		if badge {
			label = " ● " + s + " "
		}
		st := uv.Style{Fg: th.Overlay1, Bg: bg}
		if n == o.sec {
			st = uv.Style{Fg: th.AccentForeground(), Bg: th.Accent, Attrs: uv.AttrBold}
		}
		w := text(buf, x, i.Y+1, i.X+i.W-x, label, st)
		m.hitArea(doc.Rect{X: x, Y: i.Y + 1, W: w, H: 1}, func() tea.Cmd { o.sec = n; o.jump(m); return nil })
		if badge && n != o.sec {
			text(buf, x+1, i.Y+1, 2, "● ", uv.Style{Fg: th.Accent, Bg: bg, Attrs: uv.AttrBold})
		}
		x += w + 1
		if x >= i.X+i.W {
			break
		}
	}
	text(buf, i.X, i.Y+2, i.W, strings.Repeat("─", i.W), uv.Style{Fg: th.Surface0, Bg: bg})
	cx, cy, cw, ch := i.X, i.Y+4, i.W, i.H-7
	switch sec := settingsSections[o.sec]; sec {
	case "theme":
		names := herdrThemeOrder()
		top := max(0, o.sel-(ch-1))
		for n := top; n < len(names) && n-top < ch; n++ {
			m.choice(buf, cx, cy+n-top, cw, names[n], n == o.sel, names[n] == m.theme.Name)
			m.hitArea(doc.Rect{X: cx, Y: cy + n - top, W: cw, H: 1}, func() tea.Cmd { o.sel = n; return nil })
		}
		m.onWheel(func(d int) { o.sel = clampSel(o.sel, d/3, len(names)) })
	case "integrations":
		text(buf, cx, cy, cw, "agent integrations", uv.Style{Fg: th.Text, Bg: bg, Attrs: uv.AttrBold})
		text(buf, cx, cy+1, cw, "enable session restore and, where supported, direct status updates", uv.Style{Fg: th.Overlay1, Bg: bg})
		if len(o.integ) == 0 {
			text(buf, cx, cy+3, cw, " no integration targets available", uv.Style{Fg: th.Overlay1, Bg: bg})
		}
		for n, it := range o.integ {
			y := cy + 3 + n
			if y >= cy+ch {
				break
			}
			marker, col, status := "–", th.Overlay0, "not found"
			switch {
			case it["state"] == "current":
				marker, col, status = "✓", th.Green, "installed"
			case it["state"] == "outdated":
				marker, col, status = "↻", th.Yellow, "update available"
			case it["available"] == true:
				marker, col, status = "+", th.Accent, "available"
			}
			text(buf, cx, y, 3, " "+marker, uv.Style{Fg: col, Bg: bg, Attrs: uv.AttrBold})
			text(buf, cx+3, y, min(11, cw-3), fmt.Sprintf("%-9s", strings.ReplaceAll(fmt.Sprint(it["target"]), "_", "-")), uv.Style{Fg: th.Subtext0, Bg: bg})
			text(buf, cx+14, y, cw-14, status, uv.Style{Fg: th.Overlay1, Bg: bg})
		}
		for n, msg := range o.messages {
			if n >= 6 {
				break
			}
			text(buf, cx, cy+4+len(o.integ)+n, cw, " "+msg, uv.Style{Fg: th.Overlay1, Bg: bg})
		}
	default:
		c := sectionChoices[sec]
		text(buf, cx, cy, cw, c.title, uv.Style{Fg: th.Text, Bg: bg, Attrs: uv.AttrBold})
		text(buf, cx, cy+1, cw, c.desc, uv.Style{Fg: th.Overlay1, Bg: bg})
		gap := 0
		if len(c.labels) > 2 {
			gap = 1
		}
		for n, l := range c.labels {
			y := cy + 3 + n*(1+gap)
			if y >= cy+ch {
				break
			}
			m.choice(buf, cx, y, cw, l, n == o.sel, false)
			// herdr applies these choices on click (theme waits for apply)
			m.hitArea(doc.Rect{X: cx, Y: y, W: cw, H: 1}, func() tea.Cmd { o.sel = n; o.apply(m); return nil })
		}
	}
	text(buf, i.X, i.Y+i.H-2, i.W, " ↑↓ select  tab section", uv.Style{Fg: th.Overlay1, Bg: bg})
	installable := false
	for _, it := range o.integ {
		installable = installable || (it["available"] == true && it["state"] != "current")
	}
	labels, ws := []string{" ↵ apply ", " esc close "}, []int{10, 12}
	if settingsSections[o.sec] == "integrations" {
		if installable {
			labels[0] = " ↵ install "
		} else {
			labels, ws = labels[1:], ws[1:]
		}
	}
	total := 0
	for _, w := range ws {
		total += w
	}
	total += 2 * (len(ws) - 1)
	bx := i.X + (i.W-total)/2
	for n, l := range labels {
		st := uv.Style{Fg: th.Text, Bg: th.Surface0, Attrs: uv.AttrBold}
		if len(labels) == 2 && n == 0 {
			st = uv.Style{Fg: th.AccentForeground(), Bg: th.Accent, Attrs: uv.AttrBold}
		}
		for k := 0; k < ws[n]; k++ {
			buf.SetCell(bx+k, i.Y+i.H-1, &uv.Cell{Content: " ", Width: 1, Style: st})
		}
		lw := ansi.StringWidth(l)
		text(buf, bx+max(ws[n]-lw, 0)/2, i.Y+i.H-1, min(lw, ws[n]), l, st) // clipped to the button, as herdr
		m.keyHit(doc.Rect{X: bx, Y: i.Y + i.H - 1, W: ws[n], H: 1}, l)
		bx += ws[n] + 2
	}
}
