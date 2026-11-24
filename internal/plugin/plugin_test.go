package plugin

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestExamplePlugin(t *testing.T) {
	m := NewManager(t.TempDir(), nil)
	if _, err := m.Link("../../examples/plugins/hello"); err != nil {
		t.Fatal(err)
	}
	if errs := m.Load(); len(errs) > 0 {
		t.Fatal(errs)
	}
	if !m.HasAction("hello.greet") || !m.HasAction("hello.pick") {
		t.Fatal("actions missing")
	}
	keys := m.KeyBindings()
	if len(keys) != 1 || keys[0].Qualified != "hello.greet" || keys[0].Key != "prefix+alt+h" {
		t.Fatalf("keys %+v", keys)
	}
	if p := m.Panels(); len(p) != 1 || p[0].Place != "right" || p[0].Size != "32" {
		t.Fatalf("panels %+v", p)
	}
	if _, _, place, w, _, ok := m.Pane("hello.clock"); !ok || place != "popup" || w != "40" {
		t.Fatalf("pane %v %v %v", ok, place, w)
	}
	if _, a, ok := m.MatchLink("https://github.com/a/b/issues/12"); !ok || a != "hello.greet" {
		t.Fatalf("link %v %v", ok, a)
	}
	m.SetEnabled("hello", false)
	if m.HasAction("hello.greet") {
		t.Fatal("disabled plugin still has actions")
	}
}

func TestEventHookRuns(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "plugins", "probe")
	_ = os.MkdirAll(root, 0o755)
	out := filepath.Join(dir, "out.txt")
	manifest := `id = "probe"
name = "Probe"
version = "1"
min_herdr_version = "0.9.0"
[[events]]
on = "tab.created"
command = ["sh", "-c", "printf '%s' \"$HERDR_PLUGIN_EVENT\" > ` + out + `"]
`
	_ = os.WriteFile(filepath.Join(root, "herdr-plugin.toml"), []byte(manifest), 0o644)
	m := NewManager(dir, nil)
	m.Load()
	m.Event("tab.created", map[string]any{"tab_id": "x"}, nil)
	for i := 0; i < 50; i++ {
		if b, _ := os.ReadFile(out); string(b) == "tab.created" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("hook did not run")
}
