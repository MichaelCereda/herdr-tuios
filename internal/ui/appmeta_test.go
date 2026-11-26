package ui

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"herdr-tuios/internal/config"
)

func TestWindowSequences(t *testing.T) {
	m := &Model{cfg: config.Defaults(), view: &viewState{}}
	seq := func(a string) string { return fmt.Sprint(m.windowAction(a)()) }
	for a, want := range map[string]string{"window_minimize": "\x1b[2t", "zoom_in": "\x1b]50;#+1\x07", "zoom_out": "\x1b]50;#-1\x07", "zoom_reset": "\x1b]50;#\x07"} {
		if got := seq(a); !strings.Contains(got, want) {
			t.Fatalf("%s: %q", a, got)
		}
	}
	if !strings.Contains(seq("zoom_in"), `"cmd":"set-font-size"`) {
		t.Fatal("kitty font size missing")
	}
	if !strings.Contains(seq("window_maximize"), "\x1b[9;1t") || !strings.Contains(seq("window_maximize"), "\x1b[9;0t") {
		t.Fatal("maximize should toggle")
	}
}

func TestChangelogSince(t *testing.T) {
	Changelog = "## 0.3.0 (x)\n\n- c\n\n## 0.2.0 (y)\n\n- b\n\n## 0.1.0 (z)\n\n- a\n"
	defer func() { Changelog = "" }()
	got := strings.Join(changelogSince("0.1.0"), "\n")
	if !strings.Contains(got, "- c") || !strings.Contains(got, "- b") || strings.Contains(got, "- a") {
		t.Fatalf("%q", got)
	}
	if all := strings.Join(changelogSince(""), "\n"); !strings.Contains(all, "- a") {
		t.Fatalf("%q", all)
	}
}

func TestFeedbackDraft(t *testing.T) {
	t.Setenv("HERDR_TUIOS_HOME", t.TempDir())
	m := &Model{cfg: config.Defaults(), view: &viewState{}}
	path, err := m.feedbackDraft("tabs flicker", "agent")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), "tabs flicker") || !strings.Contains(string(b), "from: agent") || !strings.Contains(string(b), "version: ") {
		t.Fatalf("%s", b)
	}
}
