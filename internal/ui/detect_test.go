package ui

import (
	"testing"

	"github.com/MichaelCereda/herdr-tuios/internal/config"
	"github.com/MichaelCereda/herdr-tuios/internal/doc"
	"github.com/MichaelCereda/herdr-tuios/internal/hc"
	"github.com/MichaelCereda/herdr-tuios/internal/plugin"
)

func TestHarnessIdentifiesAndClassifies(t *testing.T) {
	term := &hc.Terminal{Address: "t1", State: "live", Foreground: &hc.Foreground{Name: "claude", Argv: []string{"claude"}}}
	id := harnessID(term)
	if id == "" {
		t.Fatal("claude not identified")
	}
	screen := "Bash(go test ./...)\nDo you want to proceed?\n❯ 1. Yes\n  2. Yes, and don't ask again for similar commands\n  3. No, and tell Claude what to do differently (esc)\n"
	st, _, ok := registry().Classify(id, tail(screen, 8))
	if !ok || mapState(st) != "blocked" {
		t.Fatalf("got %q %v", st, ok)
	}
}

func TestDetectedTurnBecomesDone(t *testing.T) {
	off := false
	m := &Model{cfg: config.Defaults(), doc: &doc.Document{}, view: &viewState{Sound: &off, Tabs: map[string]string{}, Focus: map[string]string{}},
		terms: map[string]*hc.Terminal{"t1": {Address: "t1", State: "live"}}, detected: map[string]*detected{},
		notified: map[string]string{}, plugins: plugin.NewManager(t.TempDir(), nil)}
	m.onDetect(detectMsg{"t1", "claude-code", "working"})
	m.onDetect(detectMsg{"t1", "claude-code", "working"})
	m.onDetect(detectMsg{"t1", "claude-code", "idle"})
	if got := m.stateOf(m.terms["t1"]); got != "done" {
		t.Fatalf("want done, got %q", got)
	}
	if len(m.toasts) != 1 {
		t.Fatalf("want a toast, got %d", len(m.toasts))
	}
	m.markSeen("t1")
	if got := m.stateOf(m.terms["t1"]); got != "idle" {
		t.Fatalf("after seen: %q", got)
	}
}
