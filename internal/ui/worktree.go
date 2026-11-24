package ui

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	tea "charm.land/bubbletea/v2"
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

func (m *Model) currentRepo() (string, string, bool) {
	folder := ""
	if t := m.focusedTerm(); t != nil {
		folder = t.Folder()
	}
	if folder == "" {
		if s := m.space(); s != nil {
			folder = s.Folder
		}
	}
	if folder == "" {
		return "", "", false
	}
	return repoOf(folder)
}

func newWorktreeCreate(m *Model) overlay {
	repo, _, ok := m.currentRepo()
	if !ok {
		m.flash("not in a git repository")
		return nil
	}
	return newPrompt("New worktree of "+filepath.Base(repo)+": branch", "", func(branch string) {
		if branch == "" {
			return
		}
		path := filepath.Join(m.worktreeDir(), filepath.Base(repo), slugRe.ReplaceAllString(branch, "-"))
		exists := exec.Command("git", "-C", repo, "show-ref", "--verify", "--quiet", "refs/heads/"+branch).Run() == nil
		args := []string{"-C", repo, "worktree", "add"}
		if exists {
			args = append(args, path, branch)
		} else {
			args = append(args, "-b", branch, path, "HEAD")
		}
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			m.flash("git worktree add: " + strings.TrimSpace(string(out)))
			return
		}
		m.newSpace("", path)
		m.plugins.Event("worktree.created", map[string]any{"path": path, "branch": branch, "repo": repo}, m.pluginEnv(nil))
	})
}

func newWorktreeOpen(m *Model) overlay {
	repo, _, ok := m.currentRepo()
	if !ok {
		m.flash("not in a git repository")
		return nil
	}
	var items []item
	for _, w := range listWorktrees(repo) {
		w := w
		right := ""
		for _, s := range m.doc.Spaces {
			if s.Folder == w.path {
				right = "open"
			}
		}
		items = append(items, item{label: w.branch, detail: w.path, right: right, run: func() tea.Cmd {
			for _, s := range m.doc.Spaces {
				if s.Folder == w.path {
					m.switchSpace(s.ID)
					return nil
				}
			}
			m.newSpace("", w.path)
			m.plugins.Event("worktree.opened", map[string]any{"path": w.path, "branch": w.branch}, m.pluginEnv(nil))
			return nil
		}})
	}
	l := newList("Open worktree of "+filepath.Base(repo), items)
	return l
}

func newWorktreeRemove(m *Model) overlay {
	repo, top, ok := m.currentRepo()
	if !ok {
		m.flash("not in a git repository")
		return nil
	}
	var items []item
	for _, w := range listWorktrees(repo) {
		w := w
		if w.path == repo {
			continue
		}
		right := ""
		if w.path == top {
			right = "this one"
		}
		items = append(items, item{label: w.branch, detail: w.path, right: right, run: func() tea.Cmd {
			m.overlay = newConfirm("Remove worktree "+w.branch+"?", "Deletes the checkout at "+w.path+" and closes its space.", func() {
				for _, s := range m.doc.Spaces {
					if s.Folder == w.path {
						m.closeSpace(s.ID)
					}
				}
				out, err := exec.Command("git", "-C", repo, "worktree", "remove", w.path).CombinedOutput()
				if err != nil {
					msg := strings.TrimSpace(string(out))
					m.overlay = newConfirm("Force remove?", msg, func() {
						if out, err := exec.Command("git", "-C", repo, "worktree", "remove", "--force", w.path).CombinedOutput(); err != nil {
							m.flash(strings.TrimSpace(string(out)))
						}
					})
					return
				}
				m.plugins.Event("worktree.removed", map[string]any{"path": w.path, "branch": w.branch}, m.pluginEnv(nil))
			})
			return nil
		}})
	}
	if len(items) == 0 {
		m.flash("no linked worktrees")
		return nil
	}
	return newList("Remove worktree", items)
}
