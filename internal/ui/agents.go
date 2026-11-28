package ui

import (
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MichaelCereda/herdr-tuios/internal/doc"
	"github.com/MichaelCereda/herdr-tuios/internal/hc"
)

// Programs herdr knows as agents (its bundled detection manifests).
var knownAgents = map[string]string{
	"claude": "claude", "claude-code": "claude", "codex": "codex", "amp": "amp", "antigravity": "antigravity",
	"cline": "cline", "cursor-agent": "cursor", "cursor": "cursor", "devin": "devin", "droid": "droid",
	"gemini": "gemini", "copilot": "copilot", "github-copilot": "copilot", "grok": "grok", "hermes": "hermes",
	"kilo": "kilo", "kimi": "kimi", "kiro": "kiro", "kiro-cli": "kiro", "letta": "letta", "maki": "maki",
	"muse": "muse", "opencode": "opencode", "pi": "pi", "qodercli": "qoder", "qwen": "qwen", "crush": "crush",
	"aider": "aider", "goose": "goose", "omp": "omp", "mastracode": "mastracode",
}

// isAgent: the program reports status (OSC 7501) or is a known agent.
func isAgent(t *hc.Terminal) bool {
	if t.Status != nil || len(t.Records) > 0 {
		return true
	}
	if _, ok := knownAgents[t.Program()]; ok {
		return true
	}
	return harnessID(t) != ""
}

func (m *Model) agentName(t *hc.Terminal) string {
	if r := m.reported[t.Address]; r != nil && r.agent != "" { // what it reported itself as (herdr)
		return r.agent
	}
	p := t.Program()
	if n, ok := knownAgents[p]; ok {
		return n
	}
	return p
}

func (m *Model) agentSort() string {
	if m.view.AgentSort != "" {
		return m.view.AgentSort
	}
	return m.cfg.UI.AgentPanelSort
}

// agentList is every agent shown in a space, in panel order.
func (m *Model) agentList() []*hc.Terminal {
	type entry struct {
		t     *hc.Terminal
		order int
	}
	var out []entry
	i := 0
	for _, s := range m.doc.Spaces {
		for _, tb := range s.Tabs {
			for _, p := range tb.Root.Panes() {
				i++
				// herdr lists a pane as an agent once it reports one (pane.report_agent) too.
				if t := m.terms[p.Terminal]; t != nil && t.State == "live" && (isAgent(t) || m.reported[p.Terminal] != nil) {
					out = append(out, entry{t, i})
				}
			}
		}
	}
	if m.agentSort() == "priority" {
		sort.SliceStable(out, func(a, b int) bool {
			ra, rb := rank(m.stateOf(out[a].t)), rank(m.stateOf(out[b].t))
			if ra != rb {
				return ra > rb
			}
			return out[a].order < out[b].order
		})
	}
	res := make([]*hc.Terminal, len(out))
	for j, e := range out {
		res[j] = e.t
	}
	pinnedFirst(res) // desktop: pinned agents go first (herdr.pinned)
	return res
}

// Git info per space folder, refreshed in the background.
var gitCache = struct {
	sync.Mutex
	m    map[string]string
	when map[string]time.Time
}{m: map[string]string{}, when: map[string]time.Time{}}

type gitMsg struct{}

func (m *Model) gitLine(s *doc.Space) string {
	if s.Folder == "" {
		return ""
	}
	return gitInfo(s.Folder, m.post)
}

func gitInfo(folder string, post func(tea.Msg)) string {
	gitCache.Lock()
	v, ok := gitCache.m[folder]
	stale := time.Since(gitCache.when[folder]) > 5*time.Second
	if stale {
		gitCache.when[folder] = time.Now()
	}
	gitCache.Unlock()
	if stale {
		go func() {
			line := readGit(folder)
			gitCache.Lock()
			changed := gitCache.m[folder] != line
			gitCache.m[folder] = line
			gitCache.Unlock()
			if changed && post != nil {
				post(gitMsg{})
			}
		}()
	}
	if !ok {
		return ""
	}
	return v
}

// readGit is "branch ↑1 ↓2 +3 ~4 ?5" for a folder, or "" outside git.
func readGit(folder string) string {
	out, err := exec.Command("git", "-C", folder, "status", "--porcelain=v2", "--branch").Output()
	if err != nil {
		return ""
	}
	var branch string
	var ahead, behind, staged, changed, untracked int
	for _, l := range strings.Split(string(out), "\n") {
		switch {
		case strings.HasPrefix(l, "# branch.head "):
			branch = strings.TrimPrefix(l, "# branch.head ")
		case strings.HasPrefix(l, "# branch.ab "):
			f := strings.Fields(strings.TrimPrefix(l, "# branch.ab "))
			if len(f) == 2 {
				ahead, _ = strconv.Atoi(strings.TrimPrefix(f[0], "+"))
				behind, _ = strconv.Atoi(strings.TrimPrefix(f[1], "-"))
			}
		case strings.HasPrefix(l, "1 ") || strings.HasPrefix(l, "2 "):
			if len(l) > 3 {
				if l[2] != '.' {
					staged++
				}
				if l[3] != '.' {
					changed++
				}
			}
		case strings.HasPrefix(l, "? "):
			untracked++
		}
	}
	if branch == "(detached)" {
		branch = "detached"
	}
	parts := []string{branch}
	if ahead > 0 {
		parts = append(parts, "↑"+strconv.Itoa(ahead))
	}
	if behind > 0 {
		parts = append(parts, "↓"+strconv.Itoa(behind))
	}
	_, _, _ = staged, changed, untracked // herdr shows ahead/behind only
	return strings.Join(parts, " ")
}

// Each folder's checkout: its repo's main folder and its own top folder
// (both "" outside git), read in the background.
type checkout struct{ main, top string }

var mainCache = struct {
	sync.Mutex
	m map[string]*checkout
}{m: map[string]*checkout{}}

func (m *Model) checkoutOf(folder string) checkout {
	mainCache.Lock()
	v, ok := mainCache.m[folder]
	if !ok {
		mainCache.m[folder] = &checkout{}
	}
	mainCache.Unlock()
	if !ok {
		go func() {
			main, top, _ := repoOf(folder)
			mainCache.Lock()
			*mainCache.m[folder] = checkout{main, top}
			mainCache.Unlock()
			m.post(gitMsg{})
		}()
		return checkout{}
	}
	mainCache.Lock()
	defer mainCache.Unlock()
	return *v
}

// checkoutNow is checkoutOf without waiting for the background look: API
// replies (not drawn every frame) ask git when the cache has no answer yet.
func (m *Model) checkoutNow(folder string) checkout {
	if c := m.checkoutOf(folder); c.main != "" || folder == "" {
		return c
	}
	main, top, _ := repoOf(folder)
	mainCache.Lock()
	mainCache.m[folder] = &checkout{main, top}
	mainCache.Unlock()
	return checkout{main, top}
}

// worktreeMain is the repo's main folder when folder is a linked worktree.
func (m *Model) worktreeMain(folder string) string {
	c := m.checkoutOf(folder)
	if c.main != "" && c.main != c.top {
		return c.main
	}
	return ""
}

type spaceRow struct {
	s      *doc.Space
	child  bool // a worktree shown under its repo's space
	last   bool // the last child of its repo
	parent bool // has worktree children
}

// sidebarSpaces orders spaces with worktrees nested under their repo.
func (m *Model) sidebarSpaces() []spaceRow {
	byFolder := map[string]*doc.Space{}
	for _, s := range m.doc.Spaces {
		if _, ok := byFolder[s.Folder]; !ok {
			byFolder[s.Folder] = s
		}
	}
	kids := map[string][]*doc.Space{}
	isKid := map[string]bool{}
	for _, s := range m.doc.Spaces {
		if main := m.worktreeMain(s.Folder); main != "" {
			if p := byFolder[main]; p != nil && p.ID != s.ID {
				kids[p.ID] = append(kids[p.ID], s)
				isKid[s.ID] = true
			}
		}
	}
	var out []spaceRow
	// This machine's spaces first, then each other machine's.
	ordered := make([]*doc.Space, 0, len(m.doc.Spaces))
	for _, name := range m.machineNames() {
		for _, s := range m.doc.Spaces {
			if m.machineOf(s.ID) == name {
				ordered = append(ordered, s)
			}
		}
	}
	for _, s := range ordered {
		if isKid[s.ID] {
			continue
		}
		out = append(out, spaceRow{s: s, parent: len(kids[s.ID]) > 0})
		if m.view.Collapsed[s.ID] {
			continue
		}
		for i, k := range kids[s.ID] {
			out = append(out, spaceRow{s: k, child: true, last: i == len(kids[s.ID])-1})
		}
	}
	return out
}
