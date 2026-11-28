package ui

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/MichaelCereda/herdr-tuios/internal/config"
)

// viewState is this screen's own choices, kept between runs. The shared
// layout lives in the core document; this does not.
type viewState struct {
	Active           string            `json:"active"`
	Tabs             map[string]string `json:"tabs"`  // space → active tab
	Focus            map[string]string `json:"focus"` // tab → focused pane node
	Zoom             map[string]bool   `json:"zoom"`  // tab → zoomed
	Collapsed        map[string]bool   `json:"collapsed"`
	FoldedMachines   map[string]bool   `json:"folded_machines,omitempty"` // "" is this computer
	Settled          map[string]bool   `json:"settled,omitempty"`         // tabs put away on this screen
	Layout           string            `json:"layout,omitempty"`          // the layout shown (layouts.go)
	LastVersion      string            `json:"last_version,omitempty"`    // for what's new
	SidebarHidden    bool              `json:"sidebar_hidden,omitempty"`
	TabBar           string            `json:"tab_bar,omitempty"`     // top | bottom | hidden ("" = config)
	PanelSizes       map[string]string `json:"panel_sizes,omitempty"` // plugin panel → size
	SidebarCollapsed bool              `json:"sidebar_collapsed"`
	SidebarWidth     int               `json:"sidebar_width,omitempty"`
	AgentSort        string            `json:"agent_sort,omitempty"`
	Recent           []string          `json:"recent,omitempty"` // spaces, most recent first
	// Settings changed in the settings overlay; they win over config.toml.
	Theme      string `json:"theme,omitempty"`
	Indicators string `json:"indicators,omitempty"`
	Toast      string `json:"toast,omitempty"`
	Sound      *bool  `json:"sound,omitempty"`
	// Open plugin panels and their terminals.
	Panels     []string          `json:"panels,omitempty"`
	PanelAddrs map[string]string `json:"panel_addrs,omitempty"`
	path       string
}

func loadView() *viewState {
	v := &viewState{path: filepath.Join(config.Dir(), "view.json")}
	if b, err := os.ReadFile(v.path); err == nil {
		_ = json.Unmarshal(b, v)
	}
	if v.Tabs == nil {
		v.Tabs = map[string]string{}
	}
	if v.Focus == nil {
		v.Focus = map[string]string{}
	}
	if v.Zoom == nil {
		v.Zoom = map[string]bool{}
	}
	if v.PanelAddrs == nil {
		v.PanelAddrs = map[string]string{}
	}
	if v.Collapsed == nil {
		v.Collapsed = map[string]bool{}
	}
	if v.FoldedMachines == nil {
		v.FoldedMachines = map[string]bool{}
	}
	return v
}

func (v *viewState) save() {
	if v.path == "" { // a model without a config folder (tests)
		return
	}
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(v.path), 0o755)
	tmp := v.path + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, v.path)
	}
}

func (v *viewState) touch(space string) {
	out := []string{space}
	for _, s := range v.Recent {
		if s != space && len(out) < 20 {
			out = append(out, s)
		}
	}
	v.Recent = out
}
