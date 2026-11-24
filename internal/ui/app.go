// Package ui is the Bubble Tea app: spaces, tabs and panes over herdr-core.
package ui

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"

	"herdr-tuios/internal/config"
	"herdr-tuios/internal/doc"
	"herdr-tuios/internal/hc"
	"herdr-tuios/internal/pane"
	"herdr-tuios/internal/plugin"
)

// Messages from background goroutines.
type (
	redrawMsg struct{}
	eventMsg  struct{ ev hc.Event }
	docMsg    struct {
		d   *doc.Document
		ver uint64
	}
	coreLostMsg struct{ err error }
	toastMsg    struct{ t toast }
	tickMsg     time.Time
	execDoneMsg struct {
		label string
		err   error
	}
	statusMsg struct {
		idx  int
		text string
	}
)

type mode int

const (
	modeTerminal mode = iota
	modePrefix
	modeNavigate
	modeResize
	modeCopy
)

func (m mode) String() string {
	return [...]string{"", "PREFIX", "NAVIGATE", "RESIZE", "COPY"}[m]
}

// Model is the whole app.
type Model struct {
	cfg     *config.Config
	theme   Theme
	keys    *keymap
	core    *hc.Client
	send    func(tea.Msg)
	plugins *plugin.Manager

	terms  map[string]*hc.Terminal
	doc    *doc.Document
	docVer uint64
	view   *viewState
	panes  map[string]*pane.Pane // attached, by terminal address

	width, height int
	mode          mode
	overlay       overlay
	toasts        []toast
	errText       string
	errUntil      time.Time
	dark          bool
	startDir      string

	// Last frame's geometry, for the mouse.
	geo geometry

	redrawPending atomic.Bool
	copy          *copyState
	sel           *selection
	lastFocus     map[string]string // tab id → previous focused pane id
	statusText    []string
	quitting      bool
	detachOnly    bool
	notified      map[string]string // terminal → last notified state
	popup         *popupPane
	panels        map[string]*panelState
	panelFocus    string
}

// New connects to the core and loads state.
func New(cfg *config.Config) (*Model, error) {
	core, err := hc.Connect()
	if err != nil {
		return nil, err
	}
	m := &Model{
		cfg: cfg, keys: newKeymap(cfg), core: core,
		terms: map[string]*hc.Terminal{}, panes: map[string]*pane.Pane{},
		view: loadView(), panels: map[string]*panelState{}, lastFocus: map[string]string{}, notified: map[string]string{}, dark: true,
	}
	m.applyViewSettings()
	m.theme = themeFrom(cfg, true)
	m.startDir, _ = os.Getwd()
	if cfg.UI.SidebarStartCollapsed {
		m.view.SidebarCollapsed = true
	}
	m.plugins = plugin.NewManager(config.Dir(), cfg.Plugins.Disabled)
	return m, nil
}

// applyViewSettings lays settings-overlay choices over the config.
func (m *Model) applyViewSettings() {
	if m.view.Theme != "" {
		m.cfg.Theme.Name = m.view.Theme
	}
	if m.view.Indicators != "" {
		m.cfg.UI.StatusIndicators = m.view.Indicators
	}
	if m.view.Toast != "" {
		m.cfg.UI.Toast.Delivery = m.view.Toast
	}
}

// SetSend gives the model a way to post messages from goroutines.
func (m *Model) SetSend(f func(tea.Msg)) { m.send = f }

func (m *Model) post(msg tea.Msg) {
	if m.send != nil {
		m.send(msg)
	}
}

// dirty asks for a redraw soon, coalescing bursts of output.
func (m *Model) dirty() {
	if m.redrawPending.CompareAndSwap(false, true) {
		go func() {
			time.Sleep(12 * time.Millisecond)
			m.redrawPending.Store(false)
			m.post(redrawMsg{})
		}()
	}
}

// Start subscribes to events, reads the document and opens a first space.
func (m *Model) Start() error {
	stream, raw, err := m.core.Subscribe(map[string]any{})
	if err != nil {
		return err
	}
	var snap hc.Snapshot
	_ = json.Unmarshal(raw, &snap)
	for i := range snap.Terminals {
		t := snap.Terminals[i]
		m.terms[t.Address] = &t
	}
	go m.readEvents(stream)
	if err := m.fetchDoc(); err != nil {
		return err
	}
	m.adopt()
	m.pickStartSpace()
	go func() {
		<-m.core.Done()
		m.post(coreLostMsg{m.core.Err()})
	}()
	m.plugins.Load()
	m.rebuildKeys()
	m.restorePanels()
	m.plugins.Startup(m.pluginEnv(nil))
	return nil
}

func (m *Model) readEvents(s *hc.Stream) {
	var buf []byte
	for f := range s.Frames {
		if f.Kind != hc.KindData {
			continue
		}
		_ = s.Credit(len(f.Payload))
		buf = append(buf, f.Payload...)
		for {
			i := indexByte(buf, '\n')
			if i < 0 {
				break
			}
			line := buf[:i]
			buf = buf[i+1:]
			var ev hc.Event
			if json.Unmarshal(line, &ev) == nil {
				m.post(eventMsg{ev})
			}
		}
	}
}

func indexByte(b []byte, c byte) int {
	for i, x := range b {
		if x == c {
			return i
		}
	}
	return -1
}

func (m *Model) fetchDoc() error {
	var res struct {
		Value   json.RawMessage `json:"value"`
		Version uint64          `json:"version"`
	}
	if err := m.core.Call("doc.get", map[string]any{"name": doc.Name}, &res); err != nil {
		return err
	}
	d, err := doc.Parse(res.Value)
	if err != nil {
		return err
	}
	m.doc, m.docVer = d, res.Version
	return nil
}

func (m *Model) fetchDocAsync() {
	go func() {
		var res struct {
			Value   json.RawMessage `json:"value"`
			Version uint64          `json:"version"`
		}
		if m.core.Call("doc.get", map[string]any{"name": doc.Name}, &res) != nil {
			return
		}
		if d, err := doc.Parse(res.Value); err == nil {
			m.post(docMsg{d, res.Version})
		}
	}()
}

// mutate changes the shared document with compare-and-swap, re-reading and
// re-applying fn on conflict. fn must be safe to run on a fresh copy.
func (m *Model) mutate(fn func(d *doc.Document) bool) error {
	for try := 0; try < 4; try++ {
		d := m.doc.Clone()
		if !fn(d) {
			return nil
		}
		var res struct {
			Version uint64 `json:"version"`
		}
		err := m.core.Call("doc.set", map[string]any{"name": doc.Name, "value": d, "version": m.docVer}, &res)
		if err == nil {
			m.doc, m.docVer = d, res.Version
			return nil
		}
		var rpc *hc.RPCError
		if !errors.As(err, &rpc) || rpc.Data.Kind != "conflict" {
			return err
		}
		if err := m.fetchDoc(); err != nil {
			return err
		}
	}
	return errors.New("the shared layout kept changing; try again")
}

// adopt puts terminals that carry a space/tab label but aren't shown into
// their tab, as the desktop app does.
func (m *Model) adopt() {
	var orphans []*hc.Terminal
	for _, t := range m.terms {
		if t.State != "live" || t.Label("herdr.space") == "" || strings.Contains(t.Address, "/") {
			continue
		}
		if _, _, n := m.doc.FindTerminal(t.Address); n == nil {
			if s := m.doc.Space(t.Label("herdr.space")); s != nil && s.Tab(t.Label("herdr.tab")) != nil {
				orphans = append(orphans, t)
			}
		}
	}
	if len(orphans) == 0 {
		return
	}
	sort.Slice(orphans, func(i, j int) bool { return orphans[i].CreatedMS < orphans[j].CreatedMS })
	_ = m.mutate(func(d *doc.Document) bool {
		changed := false
		for _, t := range orphans {
			if _, _, n := d.FindTerminal(t.Address); n != nil {
				continue
			}
			s := d.Space(t.Label("herdr.space"))
			if s == nil {
				continue
			}
			tab := s.Tab(t.Label("herdr.tab"))
			if tab == nil {
				continue
			}
			tab.Root.Add(doc.NewPane(t.Address), doc.Row)
			changed = true
		}
		return changed
	})
}

func (m *Model) pickStartSpace() {
	if len(m.doc.Spaces) == 0 {
		m.newSpace(filepath.Base(m.startDir), m.startDir)
		return
	}
	for _, s := range m.doc.Spaces {
		if s.Folder == m.startDir {
			if m.view.Active != s.ID {
				m.view.Active = s.ID
			}
			return
		}
	}
	if m.doc.Space(m.view.Active) == nil {
		m.view.Active = m.doc.Spaces[0].ID
	}
}

// Current selections.

func (m *Model) space() *doc.Space {
	if s := m.doc.Space(m.view.Active); s != nil {
		return s
	}
	if len(m.doc.Spaces) > 0 {
		m.view.Active = m.doc.Spaces[0].ID
		return m.doc.Spaces[0]
	}
	return nil
}

func (m *Model) tab() *doc.Tab {
	s := m.space()
	if s == nil || len(s.Tabs) == 0 {
		return nil
	}
	if t := s.Tab(m.view.Tabs[s.ID]); t != nil {
		return t
	}
	m.view.Tabs[s.ID] = s.Tabs[0].ID
	return s.Tabs[0]
}

func (m *Model) focusedNode() *doc.Node {
	t := m.tab()
	if t == nil {
		return nil
	}
	panes := t.Root.Panes()
	if len(panes) == 0 {
		return nil
	}
	if n := t.Root.Find(m.view.Focus[t.ID]); n != nil && n.Type == doc.Block {
		return n
	}
	m.view.Focus[t.ID] = panes[0].ID
	return panes[0]
}

func (m *Model) focusedPane() *pane.Pane {
	n := m.focusedNode()
	if n == nil {
		return nil
	}
	return m.panes[n.Terminal]
}

func (m *Model) focusedTerm() *hc.Terminal {
	n := m.focusedNode()
	if n == nil {
		return nil
	}
	return m.terms[n.Terminal]
}

func (m *Model) setFocus(tabID, nodeID string) {
	if old := m.view.Focus[tabID]; old != nodeID && old != "" {
		m.lastFocus[tabID] = old
		if t := m.tab(); t != nil {
			if n := t.Root.Find(old); n != nil {
				if p := m.panes[n.Terminal]; p != nil {
					p.Focus(false)
				}
			}
		}
	}
	m.view.Focus[tabID] = nodeID
	if t := m.tab(); t != nil {
		if n := t.Root.Find(nodeID); n != nil {
			if p := m.panes[n.Terminal]; p != nil {
				p.Focus(true)
			}
			m.markSeen(n.Terminal)
		}
	}
	m.view.save()
}

// markSeen records that a person looked at a terminal's latest turn
// (shared with the desktop app through the herdr.seen label).
func (m *Model) markSeen(addr string) {
	t := m.terms[addr]
	if t == nil || t.Turn <= seenTurn(t) {
		return
	}
	turn := t.Turn
	go func() {
		_ = m.core.Call("terminal.label", map[string]any{"terminal": addr, "labels": map[string]string{"herdr.seen": itoa(turn)}}, nil)
	}()
}

func seenTurn(t *hc.Terminal) uint64 {
	var n uint64
	for _, c := range t.Label("herdr.seen") {
		if c < '0' || c > '9' {
			break
		}
		n = n*10 + uint64(c-'0')
	}
	return n
}

func itoa(n uint64) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// spaceState rolls up the most urgent agent state in a space.
func (m *Model) spaceState(s *doc.Space) string {
	best := ""
	for _, t := range s.Tabs {
		if st := m.tabState(t); rank(st) > rank(best) {
			best = st
		}
	}
	return best
}

func (m *Model) tabState(t *doc.Tab) string {
	best := ""
	for _, p := range t.Root.Panes() {
		if term := m.terms[p.Terminal]; term != nil {
			if st := term.AgentState(); rank(st) > rank(best) {
				best = st
			}
		}
	}
	return best
}

func rank(s string) int {
	switch s {
	case "blocked":
		return 4
	case "done":
		return 3
	case "working":
		return 2
	case "idle":
		return 1
	}
	return 0
}

func (m *Model) flash(msg string) {
	m.errText = msg
	m.errUntil = time.Now().Add(4 * time.Second)
}

// Init starts the clock.
func (m *Model) Init() tea.Cmd {
	return tea.Batch(tick(), m.statusCmds())
}

func tick() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg(t) })
}

// Close detaches every pane; terminals keep running.
func (m *Model) Close() {
	for _, p := range m.panes {
		p.Detach()
	}
	m.view.save()
	m.core.Close()
}
