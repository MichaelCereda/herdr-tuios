// Package ui is the Bubble Tea app: spaces, tabs and panes over herdr-core.
package ui

import (
	"encoding/json"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MichaelCereda/herdr-tuios/internal/config"
	"github.com/MichaelCereda/herdr-tuios/internal/doc"
	"github.com/MichaelCereda/herdr-tuios/internal/hc"
	"github.com/MichaelCereda/herdr-tuios/internal/pane"
	"github.com/MichaelCereda/herdr-tuios/internal/plugin"
)

// Messages from background goroutines.
type (
	redrawMsg struct{}
	eventMsg  struct{ ev hc.Event }
	docMsg    struct {
		machine string
		d       *doc.Document
		ver     uint64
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

	terms     map[string]*hc.Terminal
	doc       *doc.Document          // every machine's spaces, terminals qualified (rohan/t7)
	docs      map[string]*machineDoc // per machine ("" is this one), machine-local ids
	origin    map[string]string      // space id → machine
	machines  []machineInfo
	onMachine string // where new spaces go
	view      *viewState
	panes     map[string]*pane.Pane // attached, by terminal address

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

	redrawPending  atomic.Bool
	copy           *copyState
	sel            *selection
	lastFocus      map[string]string // tab id → previous focused pane id
	statusText     []string
	quitting       bool
	detachOnly     bool
	notified       map[string]string // terminal → last notified state
	popup          *popupPane
	panels         map[string]*panelState
	panelFocus     string
	closing        map[string]bool              // terminals being closed: never adopt them back
	seq            uint64                       // last applied event sequence number
	meta           map[string]map[string]string // pane or space id → reported tokens
	detected       map[string]*detected         // screen-read agent states
	reported       map[string]*reportedAgent    // states reported over the API (herdr integrations)
	agentView      *agentView                   // agent.view.set
	titleOverride  string                       // client.window_title.set
	pendingEnv     map[string]string            // environment for the next terminal started
	attention      bool                         // the menu has something new (integration updates)
	attnChecked    time.Time
	hostFg, hostBg string // the outer terminal's colours, passed to programs (OSC 10/11 answers)
	overlayCursor  *tea.Cursor
	omouse         overlayMouse // what the overlay on screen made clickable
	// The sidebar lists scroll as herdr's: entries skipped at the top,
	// whether more are below (from the last draw), the space last revealed.
	spaceScroll, agentScroll int
	spacesMore, agentsMore   bool
	spaceRevealed            string
	seenSent                 map[string]uint64 // terminal → the turn this screen last wrote herdr.seen for
	updateReady              bool              // a newer build is in the source checkout
	restartRequested         bool              // exec the updated binary after exiting
	maximized                bool
	mobileScroll             int
	mobileCmd                tea.Cmd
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
		docs: map[string]*machineDoc{}, origin: map[string]string{}, doc: &doc.Document{},
		view: loadView(), panels: map[string]*panelState{}, closing: map[string]bool{}, seenSent: map[string]uint64{}, meta: map[string]map[string]string{}, detected: map[string]*detected{}, reported: map[string]*reportedAgent{}, lastFocus: map[string]string{}, notified: map[string]string{}, dark: true,
	}
	m.applyViewSettings()
	m.theme = themeFrom(cfg, true)
	m.setupGraphics()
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

// onClip is called from a pane's pump goroutine: hand off without blocking it.
func (m *Model) onClip(s string) { go m.post(clipMsg(s)) }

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
	m.seq = snap.Seq
	for i := range snap.Terminals {
		t := snap.Terminals[i]
		m.terms[t.Address] = &t
	}
	go m.readEvents(stream)
	m.loadMachines()
	if err := m.fetchDoc(); err != nil {
		return err
	}
	m.adopt()
	m.pickStartSpace()
	if m.showOnboarding() {
		m.overlay = &onboardingOverlay{}
	}
	m.noteVersion()
	for _, t := range m.terms {
		m.maybeResume(t)
	}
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

// adopt puts terminals that carry a space/tab label but aren't shown into
// their tab, as the desktop app does.
func (m *Model) adopt() {
	// A remote terminal's labels name its own machine's ids.
	placeOf := func(t *hc.Terminal) (string, string) {
		sp, tb := t.Label("herdr.space"), t.Label("herdr.tab")
		if i := strings.LastIndexByte(t.Address, '/'); i >= 0 {
			pre := t.Address[:i+1]
			sp, tb = pre+sp, pre+tb
		}
		return sp, tb
	}
	var orphans []*hc.Terminal
	for _, t := range m.terms {
		if t.State != "live" || t.Label("herdr.space") == "" || m.closing[t.Address] {
			continue
		}
		if _, _, n := m.doc.FindTerminal(t.Address); n == nil {
			sp, tb := placeOf(t)
			if s := m.doc.Space(sp); s != nil && s.Tab(tb) != nil {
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
			sp, tb := placeOf(t)
			s := d.Space(sp)
			if s == nil {
				continue
			}
			tab := s.Tab(tb)
			if tab == nil {
				continue
			}
			p := doc.NewPane(t.Address)
			if i := strings.LastIndexByte(t.Address, '/'); i >= 0 {
				p.ID = t.Address[:i+1] + p.ID
			}
			tab.Root.Add(p, doc.Row)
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
			m.emit("pane.focused", map[string]any{"pane_id": n.Terminal, "tab_id": tabID})
		}
	}
	m.view.save()
}

// markSeen records that a person looked at a terminal's latest turn
// (shared with the desktop app through the herdr.seen label).
func (m *Model) markSeen(addr string) {
	if d := m.detected[addr]; d != nil && d.state == "done" {
		d.state = "idle"
	}
	if r := m.reported[addr]; r != nil && r.state == "done" {
		r.state = "idle"
	}
	t := m.terms[addr]
	if t == nil || t.Turn <= seenTurn(t) || m.seenSent[addr] == t.Turn {
		return // once per turn (docs/labels.md): a "mark unread" elsewhere isn't overruled
	}
	m.seenSent[addr] = t.Turn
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
			if st := m.stateOf(term); rank(st) > rank(best) {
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
	return tea.Batch(tick(), m.statusCmds(), m.detectTick(), tea.RequestBackgroundColor, tea.RequestForegroundColor, m.checkUpdates(true))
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

// display is what this viewer's terminal looks like, for the core to
// answer programs' colour and cell-size queries (as the desktop app does).
func (m *Model) display() *hc.Display {
	d := &hc.Display{Fg: m.hostFg, Bg: m.hostBg}
	if g := pane.CurrentGraphics(); g != nil && g.CellW > 0 {
		d.Cell = []int{g.CellW, g.CellH}
	} else if w, h := cellPixels(); w > 0 {
		d.Cell = []int{w, h}
	}
	if d.Fg == "" && d.Bg == "" && d.Cell == nil {
		return nil
	}
	return d
}

// sendFacts tells every attached terminal the new display facts.
func (m *Model) sendFacts() {
	d := m.display()
	if d == nil {
		return
	}
	pane.SetDisplay(d)
	for _, p := range m.panes {
		p.Facts(d)
	}
}

func colorHex(c color.Color) string {
	if c == nil {
		return ""
	}
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}
