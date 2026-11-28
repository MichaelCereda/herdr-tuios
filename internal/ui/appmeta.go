package ui

// The desktop app's app.* and window.* commands, in a terminal's terms:
// what's new (after an update, and on demand), check for updates and
// update (herdr-tuios is built from its source checkout, so updating is
// pull + build + restart; terminals keep running in herdr-core), feedback
// drafts, and window / font size control through the sequences terminals
// take (XTWINOPS, xterm's OSC 50 font steps, kitty's set-font-size).

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/MichaelCereda/herdr-tuios/internal/config"
)

var (
	// SourceDir is the checkout herdr-tuios was built from (set by
	// tools/install.sh with -ldflags -X); HERDR_TUIOS_SOURCE overrides it.
	SourceDir string
	// Changelog is CHANGELOG.md, "## <version> (<date>)" sections.
	Changelog string
	// Repo is where releases are published: a build without a source
	// checkout checks and updates from there (install.sh).
	Repo = "MichaelCereda/herdr-tuios"
	// releasesAPI and installURL are overridable for tests.
	releasesAPI = "https://api.github.com/repos/" + Repo + "/releases/latest"
	installURL  = "https://raw.githubusercontent.com/" + Repo + "/main/install.sh"
)

// newerVersion: a is a later version than b (dotted numbers, "v" ignored).
func newerVersion(a, b string) bool {
	pa, pb := strings.Split(strings.TrimPrefix(a, "v"), "."), strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := 0; i < max(len(pa), len(pb)); i++ {
		var x, y int
		if i < len(pa) {
			fmt.Sscan(pa[i], &x)
		}
		if i < len(pb) {
			fmt.Sscan(pb[i], &y)
		}
		if x != y {
			return x > y
		}
	}
	return false
}

// latestRelease asks GitHub for the newest release's version.
func latestRelease() (string, error) {
	c := http.Client{Timeout: 10 * time.Second}
	r, err := c.Get(releasesAPI)
	if err != nil {
		return "", err
	}
	defer r.Body.Close()
	var rel struct {
		Tag string `json:"tag_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&rel); err != nil || rel.Tag == "" {
		return "", fmt.Errorf("no release found (%s)", r.Status)
	}
	return strings.TrimPrefix(rel.Tag, "v"), nil
}

func sourceDir() string {
	if d := os.Getenv("HERDR_TUIOS_SOURCE"); d != "" {
		return d
	}
	return SourceDir
}

// buildRevision is the git commit this binary was built from.
func buildRevision() string {
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			if s.Key == "vcs.revision" {
				return s.Value
			}
		}
	}
	return ""
}

// FullVersion is the version and, when known, the commit.
func FullVersion() string {
	if r := buildRevision(); len(r) >= 7 {
		return Version + "+" + r[:7]
	}
	return Version
}

// --- what's new ---

// changelogSince is the changelog sections newer than version since.
func changelogSince(since string) []string {
	var out []string
	keep := false
	for _, l := range strings.Split(Changelog, "\n") {
		if strings.HasPrefix(l, "## ") {
			v := strings.Fields(strings.TrimPrefix(l, "## "))
			keep = len(v) > 0 && v[0] != since
			if since != "" && len(v) > 0 && v[0] == since {
				break
			}
		}
		if keep {
			out = append(out, l)
		}
	}
	return out
}

type textOverlay struct {
	title  string
	lines  []string
	scroll int
}

func (o *textOverlay) key(m *Model, msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "q", "enter":
		m.overlay = nil
	case "down", "j":
		o.scroll++
	case "up", "k":
		o.scroll = max(o.scroll-1, 0)
	}
	return nil
}

func (o *textOverlay) paste(*Model, string) {}

func (o *textOverlay) draw(m *Model, buf uv.Screen) {
	th := &m.theme
	q, ok := m.popupRect(80, min(len(o.lines)+6, m.height-2), 4)
	if !ok {
		return
	}
	i := m.panel(buf, q)
	bg := th.PanelBg
	text(buf, i.X, i.Y, i.W, o.title, uv.Style{Fg: th.Text, Bg: bg, Attrs: uv.AttrBold})
	var rows [][]styledRune
	for _, l := range o.lines {
		st := uv.Style{Fg: th.Overlay1, Bg: bg}
		if strings.HasPrefix(l, "## ") {
			l, st = strings.TrimPrefix(l, "## "), uv.Style{Fg: th.Accent, Bg: bg, Attrs: uv.AttrBold}
		}
		rows = append(rows, wordWrap(runesOf(" "+l, st), i.W-1)...)
	}
	body := i.H - 3
	m.onWheel(func(d int) { o.scroll = max(o.scroll+d, 0) })
	o.scroll = min(o.scroll, max(len(rows)-body, 0))
	for n := 0; n < body && n+o.scroll < len(rows); n++ {
		for x, c := range rows[n+o.scroll] {
			buf.SetCell(i.X+x, i.Y+2+n, &uv.Cell{Content: c.r, Width: 1, Style: c.st})
		}
	}
	text(buf, i.X, i.Y+i.H-1, i.W, " ↑↓ scroll · esc close", uv.Style{Fg: th.Overlay0, Bg: bg})
}

func (m *Model) whatsNew(since string) {
	lines := changelogSince(since)
	if len(lines) == 0 {
		lines = []string{"nothing new since " + since}
	}
	m.overlay = &textOverlay{title: "what's new in herdr-tuios " + Version, lines: lines}
}

// noteVersion shows what's new once after the version changed.
func (m *Model) noteVersion() {
	last := m.view.LastVersion
	m.view.LastVersion = Version
	m.view.save()
	if last != "" && last != Version && m.overlay == nil {
		m.whatsNew(last)
	}
}

// --- check for updates / update and restart ---

type updateMsg struct {
	ready  bool
	detail string
	quiet  bool
}

// checkUpdates looks at the source checkout: commits upstream, or a HEAD
// newer than this build.
func (m *Model) checkUpdates(quiet bool) tea.Cmd {
	dir := sourceDir()
	if dir == "" { // installed from a release
		return func() tea.Msg {
			v, err := latestRelease()
			switch {
			case err != nil:
				return updateMsg{false, "check for updates: " + err.Error(), quiet}
			case newerVersion(v, Version):
				return updateMsg{true, "herdr-tuios " + v + " is out (this is " + Version + ")", quiet}
			}
			return updateMsg{false, "up to date (" + FullVersion() + ")", quiet}
		}
	}
	built := buildRevision()
	return func() tea.Msg {
		_ = exec.Command("git", "-C", dir, "fetch", "-q").Run() // no remote: nothing to fetch
		behind := 0
		if out, err := exec.Command("git", "-C", dir, "rev-list", "--count", "HEAD..@{u}").Output(); err == nil {
			fmt.Sscan(strings.TrimSpace(string(out)), &behind)
		}
		head, _ := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
		h := strings.TrimSpace(string(head))
		switch {
		case behind > 0:
			return updateMsg{true, fmt.Sprintf("%d new commits upstream", behind), quiet}
		case h != "" && built != "" && h != built:
			return updateMsg{true, "the checkout is at " + h[:7] + ", this build is " + built[:min(7, len(built))], quiet}
		}
		return updateMsg{false, "up to date (" + FullVersion() + ")", quiet}
	}
}

func (m *Model) onUpdate(msg updateMsg) {
	m.updateReady = msg.ready
	if !msg.quiet {
		m.flash(msg.detail)
	}
}

// update pulls and rebuilds in a popup; when the new binary is in place,
// herdr-tuios restarts into it (terminals keep running in herdr-core).
func (m *Model) selfUpdate() {
	dir := sourceDir()
	s, tb := m.space(), m.tab()
	if s == nil || tb == nil {
		return
	}
	self := selfPath()
	next := self + ".new"
	_ = os.Remove(next)
	// From a checkout: pull and build. From a release: the installer, into next.
	script := fmt.Sprintf(`curl -fsSL %s | HERDR_TUIOS_BIN=%s sh && echo "installed; restarting"`, shellJoin([]string{installURL}), shellJoin([]string{next}))
	cwd := filepath.Dir(self)
	if dir != "" {
		script = fmt.Sprintf(`cd %s && { git pull --ff-only -q 2>/dev/null || true; } && go build -ldflags "-X github.com/MichaelCereda/herdr-tuios/internal/ui.SourceDir=%s" -o %s ./cmd/herdr-tuios && echo "built; restarting"`,
			shellJoin([]string{dir}), dir, shellJoin([]string{next}))
		cwd = dir
	}
	addr, err := m.runTerminal(s, tb, []string{"sh", "-c", script + "; sleep 1"}, cwd, map[string]string{"herdr.space": "", "herdr.tab": ""})
	if err != nil {
		m.flash(err.Error())
		return
	}
	m.openPopup(addr, "80%", "60%", "update herdr-tuios", true)
	m.popup.onClose = func() {
		if _, err := os.Stat(next); err != nil {
			m.flash("update failed; see its output")
			return
		}
		if err := os.Rename(next, self); err != nil {
			m.flash("update: " + err.Error())
			return
		}
		m.restartRequested = true
		go m.post(restartMsg{}) // onClose runs in the UI loop: posting there would block it
	}
}

type restartMsg struct{}

// RestartRequested says main should exec the new binary after exiting.
func (m *Model) RestartRequested() bool { return m.restartRequested }

// --- feedback drafts (app.feedback) ---

// feedbackDraft writes a draft for the person to review and send.
func (m *Model) feedbackDraft(message, from string) (string, error) {
	dir := filepath.Join(config.Dir(), "feedback")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if from == "" {
		from = "person"
	}
	path := filepath.Join(dir, time.Now().Format("2006-01-02-150405")+".md")
	body := fmt.Sprintf("# herdr-tuios feedback\n\nfrom: %s\nversion: %s\nterminal: %s %s\n\n%s\n",
		from, FullVersion(), os.Getenv("TERM_PROGRAM"), os.Getenv("TERM"), orDefault(message, "<what happened, what you expected>"))
	return path, os.WriteFile(path, []byte(body), 0o644)
}

func (m *Model) feedback() {
	path, err := m.feedbackDraft("", "person")
	if err != nil {
		m.flash(err.Error())
		return
	}
	s, tb := m.space(), m.tab()
	if s == nil || tb == nil {
		return
	}
	editor := orDefault(os.Getenv("VISUAL"), orDefault(os.Getenv("EDITOR"), "vi"))
	addr, err := m.runTerminal(s, tb, []string{"sh", "-c", editor + ` "$0"`, path}, filepath.Dir(path), map[string]string{"herdr.space": "", "herdr.tab": ""})
	if err != nil {
		m.flash(err.Error())
		return
	}
	m.openPopup(addr, "90%", "80%", "feedback draft", true)
	m.popup.onClose = func() { m.flash("feedback draft kept at " + path + ": send it when you're ready") }
}

// --- window and font size (sequences the host terminal may take) ---

var windowSeqs = map[string]string{
	"window_minimize":   "\x1b[2t",
	"window_restore":    "\x1b[1t",
	"window_maximize":   "\x1b[9;1t",
	"window_unmaximize": "\x1b[9;0t",
	// xterm font steps (OSC 50 "#+1"), and kitty's set-font-size (honoured
	// when kitty allows remote control).
	"zoom_in":    "\x1b]50;#+1\x07" + "\x1bP@kitty-cmd{\"cmd\":\"set-font-size\",\"version\":[0,14,2],\"payload\":{\"size\":1,\"increment_op\":\"+\"}}\x1b\\",
	"zoom_out":   "\x1b]50;#-1\x07" + "\x1bP@kitty-cmd{\"cmd\":\"set-font-size\",\"version\":[0,14,2],\"payload\":{\"size\":1,\"increment_op\":\"-\"}}\x1b\\",
	"zoom_reset": "\x1b]50;#\x07" + "\x1bP@kitty-cmd{\"cmd\":\"set-font-size\",\"version\":[0,14,2],\"payload\":{\"size\":0}}\x1b\\",
}

// otherApps hides or shows the other apps' windows (macOS, as the
// desktop's app.hide_others / app.show_all menu items).
func otherApps(show bool) tea.Cmd {
	if runtime.GOOS != "darwin" {
		return nil
	}
	script := `tell application "System Events" to set visible of every process whose frontmost is false to false`
	if show {
		script = `tell application "System Events" to set visible of every process to true`
	}
	return func() tea.Msg { _ = exec.Command("osascript", "-e", script).Run(); return nil }
}

func (m *Model) windowAction(name string) tea.Cmd {
	switch name {
	case "hide_others":
		return otherApps(false)
	case "show_all":
		return otherApps(true)
	}
	if name == "window_maximize" { // toggle
		m.maximized = !m.maximized
		if !m.maximized {
			name = "window_unmaximize"
		}
	}
	if seq, ok := windowSeqs[name]; ok {
		return tea.Raw(seq)
	}
	return nil
}
