package ui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/MichaelCereda/herdr-tuios/internal/config"
)

func TestLayouts(t *testing.T) {
	t.Setenv("HERDR_TUIOS_HOME", t.TempDir())
	m := &Model{cfg: config.Defaults(), view: &viewState{}, panels: map[string]*panelState{}}
	if err := m.switchLayout("terminals"); err != nil || !m.view.SidebarHidden || m.view.TabBar != "top" {
		t.Fatal(err, m.view.SidebarHidden, m.view.TabBar)
	}
	if err := m.switchLayout(""); err != nil || m.view.Layout != "focus" || m.view.TabBar != "hidden" {
		t.Fatal("next after terminals is focus:", m.view.Layout)
	}
	if saveLayout("herdr", layoutSpec{}) == nil {
		t.Fatal("shipped layouts are read-only")
	}
	mine := layoutSpec{Sidebar: "collapsed", TabBar: "bottom", SidebarWidth: 30}
	if err := saveLayout("mine", mine); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(config.Dir(), "layouts", "mine.toml")); err != nil {
		t.Fatal(err)
	}
	if names := layoutNames(); names[len(names)-1] != "mine" {
		t.Fatal(names)
	}
	if err := m.switchLayout("mine"); err != nil || !m.view.SidebarCollapsed || m.view.TabBar != "bottom" || m.view.SidebarWidth != 30 {
		t.Fatal(err, m.view)
	}
	if err := m.layoutPart("toggle", "tab_bar"); err != nil || m.view.TabBar != "hidden" {
		t.Fatal(err, m.view.TabBar)
	}
	if err := m.layoutPart("show", "sidebar"); err != nil || m.view.SidebarHidden || m.view.SidebarCollapsed {
		t.Fatal(err)
	}
	if m.layoutPart("toggle", "nope") == nil || m.switchLayout("nope") == nil {
		t.Fatal("unknown names are errors")
	}
}
