package ui

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MichaelCereda/herdr-tuios/internal/config"
)

// newTestModel runs against an isolated core (HC_SESSION=tuitest) and a
// throwaway config folder; never the user's.
func newTestModel(t *testing.T) *Model {
	t.Helper()
	t.Setenv("HC_SESSION", "tuitest")
	t.Setenv("HERDR_TUIOS_HOME", t.TempDir())
	cfg := config.Defaults()
	f := false
	cfg.UI.PromptNewTabName = &f
	cfg.Onboarding = &f
	m, err := New(cfg)
	if err != nil {
		t.Skipf("no herdr-core: %v", err)
	}
	// Start from an empty shared document.
	_ = m.core.Call("doc.set", map[string]any{"name": "herdr-app", "value": map[string]any{"spaces": []any{}}, "version": m.docVerNow()}, nil)
	if err := m.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, s := range m.doc.Spaces {
			m.closeSpace(s.ID)
		}
		time.Sleep(200 * time.Millisecond)
		m.Close()
	})
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return m
}

func (m *Model) docVerNow() uint64 {
	var res struct {
		Version uint64 `json:"version"`
	}
	_ = m.core.Call("doc.get", map[string]any{"name": "herdr-app"}, &res)
	return res.Version
}

func key(code rune, mod tea.KeyMod, text string) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code, Mod: mod, Text: text}
}

func prefix(m *Model, k tea.KeyPressMsg) {
	m.Update(key('b', tea.ModCtrl, ""))
	m.Update(k)
}

func TestSplitTabsClose(t *testing.T) {
	m := newTestModel(t)
	if len(m.doc.Spaces) != 1 || len(m.tab().Root.Panes()) != 1 {
		t.Fatalf("want one space with one pane, got %d spaces", len(m.doc.Spaces))
	}
	prefix(m, key('v', 0, "v"))
	if n := len(m.tab().Root.Panes()); n != 2 {
		t.Fatalf("split right: %d panes", n)
	}
	if m.tab().Root.Type != "row" {
		t.Fatalf("root %s", m.tab().Root.Type)
	}
	prefix(m, key('-', 0, "-"))
	if n := len(m.tab().Root.Panes()); n != 3 {
		t.Fatalf("split down: %d panes", n)
	}
	// Focus moves left then back.
	right := m.focusedNode().ID
	prefix(m, key('h', 0, "h"))
	if m.focusedNode().ID == right {
		t.Fatal("focus left did nothing")
	}
	prefix(m, key('c', 0, "c"))
	if s := m.space(); len(s.Tabs) != 2 {
		t.Fatalf("new tab: %d tabs", len(s.Tabs))
	}
	prefix(m, key('1', 0, "1"))
	if m.tab().ID != m.space().Tabs[0].ID {
		t.Fatal("switch to tab 1")
	}
	prefix(m, key('z', 0, "z"))
	if !m.view.Zoom[m.tab().ID] {
		t.Fatal("zoom")
	}
	prefix(m, key('x', 0, "x"))
	if n := len(m.tab().Root.Panes()); n != 2 {
		t.Fatalf("close pane: %d panes", n)
	}
	// The core saw it: the document on the core matches.
	if err := m.fetchDoc(); err != nil {
		t.Fatal(err)
	}
	if n := len(m.doc.Spaces[0].Tabs[0].Root.Panes()); n != 2 {
		t.Fatalf("core doc: %d panes", n)
	}
	// Panes are attached and drawn.
	v := m.View()
	if v.Content == "" {
		t.Fatal("empty view")
	}
}

func TestCtlSplitAndList(t *testing.T) {
	m := newTestModel(t)
	r, _, err := m.api("pane.split", params{"direction": "down"})
	if err != nil {
		t.Fatal(err)
	}
	if r["type"] != "pane_info" || r["pane"].(map[string]any)["pane_id"] == "" {
		t.Fatalf("split: %v", r)
	}
	out, _, _ := m.api("pane.list", params{})
	if n := len(out["panes"].([]any)); n != 2 {
		t.Fatalf("panes %d", n)
	}
	if _, _, err := m.api("action.invoke", params{"action": "new_tab"}); err != nil {
		t.Fatal(err)
	}
	if len(m.space().Tabs) != 2 {
		t.Fatal("action new_tab")
	}
}
