package ui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/MichaelCereda/herdr-tuios/internal/doc"
)

// repoOf is the main checkout and this checkout's top folder for a path.
func repoOf(folder string) (main, top string, ok bool) {
	out, err := exec.Command("git", "-C", folder, "rev-parse", "--path-format=absolute", "--git-common-dir", "--show-toplevel").Output()
	if err != nil {
		return "", "", false
	}
	f := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(f) < 2 {
		return "", "", false
	}
	common := f[0]
	main = strings.TrimSuffix(common, "/.git")
	if filepath.Base(common) != ".git" { // bare repo
		main = filepath.Dir(common)
	}
	return main, f[1], true
}

type worktreeInfo struct{ path, branch string }

func listWorktrees(repo string) []worktreeInfo {
	out, err := exec.Command("git", "-C", repo, "-c", "core.quotePath=false", "worktree", "list", "--porcelain").Output()
	if err != nil {
		return nil
	}
	var all []worktreeInfo
	var cur worktreeInfo
	for _, l := range strings.Split(string(out)+"\n", "\n") {
		switch {
		case strings.HasPrefix(l, "worktree "):
			cur = worktreeInfo{path: strings.TrimPrefix(l, "worktree ")}
		case strings.HasPrefix(l, "branch "):
			cur.branch = strings.TrimPrefix(strings.TrimPrefix(l, "branch "), "refs/heads/")
		case l == "":
			if cur.path != "" {
				all = append(all, cur)
			}
			cur = worktreeInfo{}
		}
	}
	return all
}

func (m *Model) worktreeDir() string {
	d := m.cfg.Worktrees.Directory
	if d == "" {
		d = "~/.herdr/worktrees"
	}
	if strings.HasPrefix(d, "~") {
		h, _ := os.UserHomeDir()
		d = h + d[1:]
	}
	return d
}

var slugRe = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// repoFolder is the folder a worktree dialog works on: the given space's,
// else the focused terminal's or the active space's.
func (m *Model) repoFolder(spaceID string) string {
	if s := m.doc.Space(spaceID); s != nil && s.Folder != "" {
		return s.Folder
	}
	if t := m.focusedTerm(); t != nil && t.Folder() != "" {
		return t.Folder()
	}
	if s := m.space(); s != nil {
		return s.Folder
	}
	return ""
}

// branchPathSlug is herdr's branch_to_path_slug.
func branchPathSlug(branch string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(branch) {
		if r < 128 && (r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			b.WriteRune(r)
			dash = false
		} else if !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	if out := strings.Trim(b.String(), "-"); out != "" {
		return out
	}
	return "worktree"
}

// generatedBranch is herdr's generated_branch_slug.
func generatedBranch(seed uint64) string {
	adj := []string{"brave", "calm", "clear", "green", "lucky", "quiet", "rapid", "silver"}
	noun := []string{"river", "cloud", "field", "forest", "harbor", "meadow", "stone", "valley"}
	return fmt.Sprintf("worktree/%s-%s-%04x", adj[seed%8], noun[(seed/8)%8], seed&0xffff)
}

// buttonRow is herdr's row() of buttons, centred; the first is primary.
func (m *Model) buttonRow(buf uv.Screen, in doc.Rect, y int, labels []string, ws []int, primary uv.Style) {
	th := &m.theme
	total := 2 * (len(ws) - 1)
	for _, w := range ws {
		total += w
	}
	x := in.X + max(in.W-total, 0)/2
	for n, l := range labels {
		st := uv.Style{Fg: th.Text, Bg: th.Surface0, Attrs: uv.AttrBold}
		if n == 0 {
			st = primary
		}
		for k := 0; k < ws[n] && x+k < in.X+in.W; k++ {
			buf.SetCell(x+k, y, &uv.Cell{Content: " ", Width: 1, Style: st})
		}
		lw := ansi.StringWidth(l)
		text(buf, x+(ws[n]-lw)/2, y, lw, l, st)
		m.keyHit(doc.Rect{X: x, Y: y, W: ws[n], H: 1}, l)
		x += ws[n] + 2
	}
}

// --- new worktree (herdr's render_worktree_create_overlay) ---

type worktreeCreate struct {
	repo   string
	branch field
	err    string
}

func newWorktreeCreate(m *Model, spaceID string) overlay {
	repo, _, ok := repoOf(m.repoFolder(spaceID))
	if !ok {
		m.flash("not in a git repository")
		return nil
	}
	o := &worktreeCreate{repo: repo}
	o.branch.set(generatedBranch(uint64(time.Now().UnixNano())))
	o.branch.selected = true
	return o
}

func (o *worktreeCreate) path(m *Model) string {
	return filepath.Join(m.worktreeDir(), filepath.Base(o.repo), branchPathSlug(o.branch.String()))
}

func (o *worktreeCreate) key(m *Model, msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		m.overlay = nil
	case "enter":
		branch := strings.TrimSpace(o.branch.String())
		if branch == "" {
			o.err = "branch name is required"
			return nil
		}
		path := o.path(m)
		exists := exec.Command("git", "-C", o.repo, "show-ref", "--verify", "--quiet", "refs/heads/"+branch).Run() == nil
		args := []string{"-C", o.repo, "worktree", "add"}
		if exists {
			args = append(args, path, branch)
		} else {
			args = append(args, "-b", branch, path, "HEAD")
		}
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			o.err = strings.TrimSpace(string(out))
			return nil
		}
		m.overlay = nil
		m.newSpace("", path)
		m.plugins.Event("worktree.created", map[string]any{"path": path, "branch": branch, "repo": o.repo}, m.pluginEnv(nil))
	default:
		o.branch.key(msg)
		o.err = ""
	}
	return nil
}

func (o *worktreeCreate) paste(_ *Model, s string) { o.branch.insert(s) }

func (o *worktreeCreate) draw(m *Model, buf uv.Screen) {
	th := &m.theme
	q, ok := m.popupRect(68, 12, 4)
	if !ok {
		return
	}
	i := m.panel(buf, q)
	bg := th.PanelBg
	text(buf, i.X, i.Y, i.W, "new worktree", uv.Style{Fg: th.Text, Bg: bg, Attrs: uv.AttrBold})
	text(buf, i.X, i.Y+2, i.W, " branch", uv.Style{Fg: th.Overlay0, Bg: bg})
	for x := i.X; x < i.X+i.W; x++ {
		buf.SetCell(x, i.Y+3, &uv.Cell{Content: " ", Width: 1, Style: uv.Style{Fg: th.Text, Bg: th.Surface0}})
	}
	text(buf, i.X+1, i.Y+3, i.W-1, o.branch.String(), uv.Style{Fg: th.Text, Bg: th.Surface0})
	m.overlayCursor = tea.NewCursor(i.X+1+ansi.StringWidth(string(o.branch.r[:o.branch.pos])), i.Y+3)
	text(buf, i.X, i.Y+5, i.W, " checkout", uv.Style{Fg: th.Overlay0, Bg: bg})
	text(buf, i.X, i.Y+6, i.W, " "+o.path(m), uv.Style{Fg: th.Subtext0, Bg: bg})
	if o.err != "" {
		text(buf, i.X, i.Y+8, i.W, " "+o.err, uv.Style{Fg: th.Red, Bg: bg})
	}
	m.buttonRow(buf, i, i.Y+min(9, i.H-1), []string{" ↵ create and open ", " esc cancel "}, []int{20, 12},
		uv.Style{Fg: th.AccentForeground(), Bg: th.Accent, Attrs: uv.AttrBold})
}

// --- open worktree (herdr's render_worktree_open_overlay) ---

type worktreeOpen struct {
	repo      string
	entries   []worktreeInfo
	sel       int
	query     field
	searching bool
}

func newWorktreeOpen(m *Model, spaceID string) overlay {
	repo, _, ok := repoOf(m.repoFolder(spaceID))
	if !ok {
		m.flash("not in a git repository")
		return nil
	}
	return &worktreeOpen{repo: repo, entries: listWorktrees(repo)}
}

func (o *worktreeOpen) label(w worktreeInfo) string {
	if w.branch != "" {
		return w.branch
	}
	return filepath.Base(w.path)
}

func (o *worktreeOpen) status(m *Model, w worktreeInfo) string {
	for _, s := range m.doc.Spaces {
		if s.Folder == w.path {
			return "open"
		}
	}
	switch {
	case w.branch != "":
		return ""
	case w.path != o.repo:
		return "detached"
	}
	return "root"
}

func (o *worktreeOpen) filtered() []int {
	q := strings.ToLower(o.query.String())
	var out []int
	for n, w := range o.entries {
		if q == "" || strings.Contains(strings.ToLower(o.label(w)+" "+w.path), q) {
			out = append(out, n)
		}
	}
	return out
}

func (o *worktreeOpen) move(d int) {
	f := o.filtered()
	if len(f) == 0 {
		return
	}
	pos := 0
	for k, n := range f {
		if n == o.sel {
			pos = k
		}
	}
	o.sel = f[(pos+d+len(f))%len(f)]
}

func (o *worktreeOpen) key(m *Model, msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	if o.searching {
		switch k {
		case "esc", "enter":
			o.searching = false
		case "up", "down":
			o.move(map[string]int{"up": -1, "down": 1}[k])
		default:
			o.query.key(msg)
			if f := o.filtered(); len(f) > 0 {
				o.sel = f[0]
			}
		}
		return nil
	}
	switch k {
	case "esc", "q":
		m.overlay = nil
	case "up", "k", "p":
		o.move(-1)
	case "down", "j", "n":
		o.move(1)
	case "/":
		o.searching = true
	case "enter":
		if len(o.filtered()) == 0 || o.sel >= len(o.entries) {
			return nil
		}
		w := o.entries[o.sel]
		m.overlay = nil
		for _, s := range m.doc.Spaces {
			if s.Folder == w.path {
				m.switchSpace(s.ID)
				return nil
			}
		}
		m.newSpace("", w.path)
		m.plugins.Event("worktree.opened", map[string]any{"path": w.path, "branch": w.branch}, m.pluginEnv(nil))
	}
	return nil
}

func (o *worktreeOpen) paste(_ *Model, s string) { o.searching = true; o.query.insert(s) }

func (o *worktreeOpen) draw(m *Model, buf uv.Screen) {
	th := &m.theme
	q, ok := m.popupRect(96, min(max(len(o.entries)*2+7, 12), 26), 4)
	if !ok {
		return
	}
	i := m.panel(buf, q)
	bg := th.PanelBg
	text(buf, i.X, i.Y, i.W, "open worktree", uv.Style{Fg: th.Text, Bg: bg, Attrs: uv.AttrBold})
	f := o.filtered()
	count := fmt.Sprintf("%d checkouts", len(o.entries))
	if len(f) != len(o.entries) {
		count = fmt.Sprintf("%d/%d checkouts", len(f), len(o.entries))
	}
	switch {
	case o.searching:
		text(buf, i.X, i.Y+1, i.W, " / ", uv.Style{Fg: th.Text, Bg: bg})
		text(buf, i.X+3, i.Y+1, i.W-4-ansi.StringWidth(count), o.query.String(), uv.Style{Fg: th.Text, Bg: bg})
		m.overlayCursor = tea.NewCursor(i.X+3+ansi.StringWidth(string(o.query.r[:o.query.pos])), i.Y+1)
	case o.query.String() != "":
		text(buf, i.X, i.Y+1, i.W, " / "+o.query.String(), uv.Style{Fg: th.Overlay0, Bg: bg})
	default:
		text(buf, i.X, i.Y+1, i.W, " / filter worktrees", uv.Style{Fg: th.Overlay0, Bg: bg})
	}
	textRight(buf, i.X+i.W, i.Y+1, i.W, count, uv.Style{Fg: th.Overlay0, Bg: bg})
	m.hitArea(doc.Rect{X: i.X, Y: i.Y + 1, W: i.W, H: 1}, func() tea.Cmd { o.searching = true; return nil })
	m.onWheel(func(d int) { // herdr: one checkout per notch
		if d > 0 {
			o.move(1)
		} else {
			o.move(-1)
		}
	})
	text(buf, i.X, i.Y+2, i.W, strings.Repeat("─", i.W), uv.Style{Fg: th.Surface1, Bg: bg})
	body := doc.Rect{X: i.X, Y: i.Y + 3, W: i.W, H: i.H - 6}
	visible := max(body.H/2, 1)
	pos := 0
	for k, n := range f {
		if n == o.sel {
			pos = k
		}
	}
	start := min(max(pos-(visible-1), 0), max(len(f)-visible, 0))
	for v := 0; v < visible && start+v < len(f); v++ {
		w := o.entries[f[start+v]]
		y := body.Y + v*2
		idx := f[start+v]
		m.hitArea(doc.Rect{X: body.X, Y: y, W: body.W, H: 2}, func() tea.Cmd {
			o.sel = idx
			return o.key(m, tea.KeyPressMsg{Code: tea.KeyEnter})
		})
		st := uv.Style{Fg: th.Text, Bg: bg}
		if f[start+v] == o.sel {
			st = uv.Style{Fg: th.AccentForeground(), Bg: th.Accent}
		}
		for r := 0; r < 2; r++ {
			for x := body.X; x < body.X+body.W; x++ {
				buf.SetCell(x, y+r, &uv.Cell{Content: " ", Width: 1, Style: st})
			}
		}
		bold := st
		bold.Attrs |= uv.AttrBold
		text(buf, body.X, y, body.W, " "+o.label(w), bold)
		if s := o.status(m, w); s != "" {
			textRight(buf, body.X+body.W, y, body.W, s, st)
		}
		ps := uv.Style{Fg: th.Overlay0, Bg: bg}
		if f[start+v] == o.sel {
			ps = st
		}
		text(buf, body.X, y+1, body.W, " "+w.path, ps)
	}
	if len(f) == 0 {
		text(buf, body.X, body.Y, body.W, " no matching worktrees", uv.Style{Fg: th.Overlay0, Bg: bg})
	}
	m.buttonRow(buf, i, i.Y+i.H-1, []string{" ↵ open ", " esc cancel "}, []int{10, 12},
		uv.Style{Fg: th.AccentForeground(), Bg: th.Accent, Attrs: uv.AttrBold})
}

// --- delete worktree checkout (herdr's render_worktree_remove_overlay) ---

type worktreeRemove struct {
	repo, path string
	force      bool
	err        string
}

func newWorktreeRemove(m *Model, spaceID string) overlay {
	folder := m.repoFolder(spaceID)
	repo, top, ok := repoOf(folder)
	if !ok || top == repo {
		m.flash("not a linked worktree")
		return nil
	}
	return &worktreeRemove{repo: repo, path: top}
}

func (o *worktreeRemove) key(m *Model, msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		m.overlay = nil
	case "enter":
		args := []string{"-C", o.repo, "worktree", "remove"}
		if o.force {
			args = append(args, "--force")
		}
		out, err := exec.Command("git", append(args, o.path)...).CombinedOutput()
		if err != nil {
			if !o.force {
				o.force = true // herdr asks again before deleting dirty files
				return nil
			}
			o.err = strings.TrimSpace(string(out))
			return nil
		}
		m.overlay = nil
		for _, s := range m.doc.Spaces {
			if s.Folder == o.path {
				m.closeSpace(s.ID)
			}
		}
		m.plugins.Event("worktree.removed", map[string]any{"path": o.path}, m.pluginEnv(nil))
	}
	return nil
}

func (o *worktreeRemove) paste(*Model, string) {}

func (o *worktreeRemove) draw(m *Model, buf uv.Screen) {
	th := &m.theme
	q, ok := m.popupRect(72, 10, 4)
	if !ok {
		return
	}
	i := m.panel(buf, q)
	box(buf, q, uv.Style{Fg: th.Red, Bg: th.PanelBg})
	bg := th.PanelBg
	text(buf, i.X, i.Y, i.W, " delete worktree checkout?", uv.Style{Fg: th.Red, Bg: bg, Attrs: uv.AttrBold})
	text(buf, i.X, i.Y+1, i.W, " This removes the checkout folder:", uv.Style{Fg: th.Text, Bg: bg})
	text(buf, i.X, i.Y+2, i.W, " "+o.path, uv.Style{Fg: th.Subtext0, Bg: bg})
	text(buf, i.X, i.Y+3, i.W, " The branch is not deleted. The Herdr workspace will close.", uv.Style{Fg: th.Text, Bg: bg})
	if o.force {
		text(buf, i.X, i.Y+4, i.W, " Dirty or untracked files will be permanently deleted.", uv.Style{Fg: th.Red, Bg: bg})
	}
	if o.err != "" {
		text(buf, i.X, i.Y+5, i.W, " "+o.err, uv.Style{Fg: th.Red, Bg: bg})
	}
	label := " ↵ remove "
	if o.force {
		label = " ↵ delete anyway "
	}
	m.buttonRow(buf, i, i.Y+min(7, i.H-1), []string{label, " esc cancel "}, []int{18, 12},
		uv.Style{Fg: th.AccentForeground(), Bg: th.Red, Attrs: uv.AttrBold})
}
