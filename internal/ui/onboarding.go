package ui

// herdr's first-run onboarding (ui/onboarding.rs, client/shell/overlays.rs
// render_onboarding_overlay): shown at start until `onboarding = false`;
// ↵ / → / l continues to settings → integrations and saves that.

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/MichaelCereda/herdr-tuios/internal/config"
	"github.com/MichaelCereda/herdr-tuios/internal/doc"
)

const (
	onboardingTitle    = "  herdr"
	onboardingSubtitle = "  terminal workspace manager for coding agents"
	onboardingNext     = "  next: install optional agent integrations for more reliable state"
)

var onboardingDescription = []string{
	"  this is a mouse-first terminal.",
	"  click the sidebar to switch workspaces, drag pane",
	"  borders to resize, right-click for context menus.",
}

type onboardingOverlay struct{ button doc.Rect }

func (o *onboardingOverlay) key(m *Model, msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "enter", "right", "l":
		m.completeOnboarding()
	}
	return nil
}

func (o *onboardingOverlay) paste(*Model, string) {}

func (o *onboardingOverlay) click(m *Model, x, y int) tea.Cmd {
	if inRect(o.button, x, y) {
		m.completeOnboarding()
	}
	return nil
}

func (o *onboardingOverlay) draw(m *Model, buf uv.Screen) {
	th := &m.theme
	prefix := m.keys.prefixKeys[0]
	const prefixSuffix, helpLabel, helpSuffix = " enters prefix mode · ", "?", " shows keybinds and settings"
	hint := 2 + ansi.StringWidth(prefix) + ansi.StringWidth(prefixSuffix) + 1 + ansi.StringWidth(helpSuffix)
	q, ok := m.popupRect(max(hint+5, 64), 16, 3)
	if !ok {
		return
	}
	i := m.panel(buf, q)
	if i.H < 11 {
		return
	}
	bg := th.PanelBg
	title := uv.Style{Fg: th.Text, Bg: bg, Attrs: uv.AttrBold}
	muted := uv.Style{Fg: th.Overlay0, Bg: bg}
	txt := uv.Style{Fg: th.Overlay1, Bg: bg}
	accent := uv.Style{Fg: th.Accent, Bg: bg, Attrs: uv.AttrBold}
	text(buf, i.X, i.Y, i.W, onboardingTitle, title)
	text(buf, i.X, i.Y+1, i.W, onboardingSubtitle, muted)
	cy := i.Y + 3 // header 2, gap 1 (herdr's modal_stack_areas)
	for n, l := range onboardingDescription {
		text(buf, i.X, cy+n, i.W, l, txt)
	}
	x := i.X
	for _, s := range []struct {
		t  string
		st uv.Style
	}{{"  ", uv.Style{Bg: bg}}, {prefix, accent}, {prefixSuffix, txt}, {helpLabel, accent}, {helpSuffix, txt}} {
		x += text(buf, x, cy+4, i.X+i.W-x, s.t, s.st)
	}
	text(buf, i.X, cy+5, i.W, onboardingNext, txt)
	label := " ↵ continue "
	o.button = doc.Rect{X: i.X, Y: i.Y + i.H - 1, W: ansi.StringWidth(label), H: 1}
	m.button(buf, o.button.X, o.button.Y, o.button.W, label)
}

// completeOnboarding saves `onboarding = false` and opens settings on the
// integrations section, as herdr does.
func (m *Model) completeOnboarding() {
	path := m.cfg.Path
	if path == "" {
		path = filepath.Join(config.Dir(), "config.toml")
	}
	if err := setTopLevelBool(path, "onboarding", false); err != nil {
		m.flash("config: " + err.Error())
	}
	f := false
	m.cfg.Onboarding = &f
	o := newSettings(m).(*settingsOverlay)
	for n, s := range settingsSections {
		if s == "integrations" {
			o.sec = n
			o.jump(m)
		}
	}
	m.overlay = o
}

// setTopLevelBool writes `key = value` among a TOML file's top-level keys
// (before the first table), replacing an existing line; herdr's
// upsert_top_level_bool.
func setTopLevelBool(path, key string, v bool) error {
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	val := "false"
	if v {
		val = "true"
	}
	line := key + " = " + val
	lines := strings.Split(string(b), "\n")
	re := regexp.MustCompile(`^\s*` + regexp.QuoteMeta(key) + `\s*=`)
	for n, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "[") {
			break
		}
		if re.MatchString(l) {
			lines[n] = line
			return os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o644)
		}
	}
	out := line + "\n" + string(b)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(out), 0o644)
}

// showOnboarding is herdr's should_show_onboarding: unless set to false.
func (m *Model) showOnboarding() bool {
	return config.True(m.cfg.Onboarding, true)
}
