package ui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/MichaelCereda/herdr-tuios/internal/config"
)

func TestKeymapDefaultsAndConfig(t *testing.T) {
	cfg := config.Defaults()
	cfg.Keys["new_tab"] = "prefix+t"
	cfg.Keys["zoom"] = ""
	cfg.Keys["switch_workspace"] = "ctrl+shift+1..9"
	km := newKeymap(cfg)
	if !km.isPrefix(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl}) {
		t.Fatal("ctrl+b is the prefix")
	}
	if b, _ := km.lookup(tea.KeyPressMsg{Code: 't', Text: "t"}, true); b == nil || b.action != "new_tab" {
		t.Fatalf("prefix+t: %+v", b)
	}
	if b, _ := km.lookup(tea.KeyPressMsg{Code: 'z', Text: "z"}, true); b != nil {
		t.Fatalf("zoom unbound, got %+v", b)
	}
	if b, _ := km.lookup(tea.KeyPressMsg{Code: 'N', Text: "N", Mod: tea.ModShift}, true); b == nil || b.action != "new_workspace" {
		t.Fatalf("prefix+shift+n: %+v", b)
	}
	b, i := km.lookup(tea.KeyPressMsg{Code: '3', Text: "3"}, true)
	if b == nil || b.action != "switch_tab" || i != 3 {
		t.Fatalf("prefix+3: %+v %d", b, i)
	}
	b, i = km.lookup(tea.KeyPressMsg{Code: '2', Mod: tea.ModCtrl | tea.ModShift}, false)
	if b == nil || b.action != "switch_workspace" || i != 2 {
		t.Fatalf("ctrl+shift+2: %+v %d", b, i)
	}
	if b, _ := km.lookup(tea.KeyPressMsg{Code: '-', Text: "-"}, true); b == nil || b.action != "split_horizontal" {
		t.Fatalf("prefix+minus: %+v", b)
	}
}
