package ui

// A space nobody named is called after where its first terminal is now, as
// herdr and the desktop app do: its repo's name, else its folder, ~ at
// home; it follows the terminal as it moves. Once named, the name stays.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MichaelCereda/herdr-tuios/internal/doc"
)

// autoNames: space id → its automatic name, refreshed each frame.
var autoNames sync.Map

func spaceName(s *doc.Space) string {
	if s.Name != "" {
		return s.Name
	}
	if v, ok := autoNames.Load(s.ID); ok {
		return v.(string)
	}
	if s.Folder != "" {
		return filepath.Base(s.Folder)
	}
	return "space"
}

// refreshSpaceNames works out every unnamed space's name from its first
// terminal's live folder.
func (m *Model) refreshSpaceNames() {
	for _, s := range m.doc.Spaces {
		if s.Name != "" {
			continue
		}
		cwd := s.Folder
		if len(s.Tabs) > 0 && s.Tabs[0].Root != nil {
			if ps := s.Tabs[0].Root.Panes(); len(ps) > 0 {
				if t := m.terms[ps[0].Terminal]; t != nil && t.Folder() != "" {
					cwd = t.Folder()
				}
			}
		}
		if cwd == "" {
			continue
		}
		autoNames.Store(s.ID, m.placeName(m.machineOf(s.ID), cwd))
	}
}

func (m *Model) placeName(mach, cwd string) string {
	cwd = strings.TrimRight(cwd, "/")
	home := ""
	if mach == "" {
		home, _ = os.UserHomeDir()
		if r := repoNameAt(cwd, m.post); r != "" {
			return r
		}
	} else {
		home = m.cachedRemoteHome(mach)
	}
	if cwd == "" || (home != "" && cwd == strings.TrimRight(home, "/")) {
		return "~"
	}
	return filepath.Base(cwd)
}

// repoName is a repo's name from its git folder (the desktop's repoName):
// the folder holding .git, a bare repo's own name, or the folder holding a
// hidden bare repo (<project>/.bare).
func repoName(common string) string {
	common = strings.TrimRight(common, "/")
	if strings.HasSuffix(common, "/.git") {
		return filepath.Base(strings.TrimSuffix(common, "/.git"))
	}
	own := filepath.Base(common)
	if own == ".bare" {
		return filepath.Base(filepath.Dir(common))
	}
	return strings.TrimSuffix(own, ".git")
}

var repoCache = struct {
	sync.Mutex
	m    map[string]string
	when map[string]time.Time
}{m: map[string]string{}, when: map[string]time.Time{}}

// repoNameAt is the name of the repo cwd is in ("" outside one), looked up
// in the background and cached for a few seconds.
func repoNameAt(cwd string, post func(tea.Msg)) string {
	repoCache.Lock()
	v, ok := repoCache.m[cwd]
	stale := time.Since(repoCache.when[cwd]) > 5*time.Second
	if stale {
		repoCache.when[cwd] = time.Now()
	}
	repoCache.Unlock()
	if stale {
		go func() {
			name := ""
			if out, err := exec.Command("git", "-C", cwd, "rev-parse", "--path-format=absolute", "--git-common-dir").Output(); err == nil {
				name = repoName(strings.TrimSpace(string(out)))
			}
			repoCache.Lock()
			changed := repoCache.m[cwd] != name
			repoCache.m[cwd] = name
			repoCache.Unlock()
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

var remoteHomes sync.Map // machine → $HOME there

// cachedRemoteHome is $HOME on a machine, asked once in the background.
func (m *Model) cachedRemoteHome(mach string) string {
	if v, ok := remoteHomes.Load(mach); ok {
		return v.(string)
	}
	remoteHomes.Store(mach, "")
	go func() {
		if h := m.remoteHome(mach); h != "" {
			remoteHomes.Store(mach, h)
			m.post(gitMsg{})
		}
	}()
	return ""
}
