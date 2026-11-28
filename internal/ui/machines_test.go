package ui

import (
	"errors"
	"os"
	"path/filepath"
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
