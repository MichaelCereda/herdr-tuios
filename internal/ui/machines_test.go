package ui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MichaelCereda/herdr-tuios/internal/hc"
)

func TestSSHHosts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	ssh := filepath.Join(home, ".ssh")
	os.MkdirAll(filepath.Join(ssh, "conf.d"), 0o755)
	os.WriteFile(filepath.Join(ssh, "config"), []byte("Include conf.d/*\nHost *\n  User nobody\nHost vps vps-alias\n  HostName 10.0.0.7\n  User can\nMatch host x\n  User ignored\nHost=box\n"), 0o644)
	os.WriteFile(filepath.Join(ssh, "conf.d", "work"), []byte("Host mini\n  HostName mini.local\nHost vps\n  HostName dup\n"), 0o644)
	got := sshHosts(filepath.Join(ssh, "config"), nil, 0)
	// as the desktop mod: a Host already listed (from the include) is skipped, its other name kept
	want := []sshHost{{"mini", "", "mini.local"}, {"vps", "", "dup"}, {"vps-alias", "can", "10.0.0.7"}, {"box", "", ""}}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("host %d: got %+v want %+v", i, got[i], want[i])
		}
	}
}

func TestNeedsAnswer(t *testing.T) {
	e := &hc.RPCError{Message: "x"}
	e.Data.Kind = "host_key"
	if !needsAnswer(e) || !needsAnswer(errors.New("Permission denied (publickey,password)")) || needsAnswer(errors.New("no route to host")) {
		t.Fatal("needsAnswer")
	}
}

func TestRepoName(t *testing.T) {
	for in, want := range map[string]string{"/src/herdr/.git": "herdr", "/srv/app.git": "app", "/w/proj/.bare": "proj", "/w/bare": "bare"} {
		if got := repoName(in); got != want {
			t.Errorf("repoName(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestSpaceNameFollowsTerminal(t *testing.T) {
	m := newTestModel(t)
	a, b := t.TempDir(), t.TempDir()
	m.newSpace("", a)
	s := m.doc.Spaces[len(m.doc.Spaces)-1]
	m.refreshSpaceNames()
	if got := spaceName(s); got != filepath.Base(a) {
		t.Fatalf("name %q, want %q", got, filepath.Base(a))
	}
	term := m.terms[s.Tabs[0].Root.Panes()[0].Terminal]
	term.Cwd, term.Foreground = b, nil // the shell moved
	m.refreshSpaceNames()
	if got := spaceName(s); got != filepath.Base(b) {
		t.Fatalf("after cd: name %q, want %q", got, filepath.Base(b))
	}
	home, _ := os.UserHomeDir()
	term.Cwd = home
	m.refreshSpaceNames()
	if got := spaceName(s); got != "~" {
		t.Fatalf("at home: name %q", got)
	}
	s.Name = "mine"
	if spaceName(s) != "mine" {
		t.Fatal("a named space keeps its name")
	}
}

func TestMachineGroups(t *testing.T) {
	m := newTestModel(t)
	m.newSpace("here", t.TempDir())
	if es := m.sidebarEntries(m.sidebarSpaces()); es[0].kind != "space" {
		t.Fatal("one machine: herdr's plain list")
	}
	m.machines = []machineInfo{{Name: "vps", State: "connected"}, {Name: "box", State: "needs_login"}}
	kinds := func() string {
		var out []string
		for _, e := range m.sidebarEntries(m.sidebarSpaces()) {
			out = append(out, e.kind+":"+e.mach)
		}
		return strings.Join(out, " ")
	}
	local := strings.Repeat(" space:", len(m.doc.Spaces))
	if got, want := kinds(), "machine:"+local+" machine:box login:box machine:vps empty:vps"; got != want {
		t.Fatalf("entries %q, want %q", got, want)
	}
	m.machineClick("fold:")
	if got, want := kinds(), "machine: machine:box login:box machine:vps empty:vps"; got != want {
		t.Fatalf("folded: %q", got)
	}
	m.View() // headers draw and register their parts
	ids := map[string]bool{}
	for _, h := range m.geo.machineHits {
		ids[h.id] = true
	}
	for _, id := range []string{"fold:", "new:", "fold:vps", "new:vps", "login:box"} {
		if !ids[id] {
			t.Errorf("no clickable %s (have %v)", id, ids)
		}
	}
	if ids["new:box"] {
		t.Error("a machine that needs a login offers a new space")
	}
	if m.geo.newSpace.id != "" || m.geo.addMachine.id == "" {
		t.Error("with machines: no footer new, and add machine at the foot")
	}
}
