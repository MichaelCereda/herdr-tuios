package ui

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"tuios.dev/harness"

	"github.com/MichaelCereda/herdr-tuios/internal/hc"
)

// Screen-based detection, as herdr does it, for agents that don't report
// their state through OSC 7501: tuios's harness names the agent from its
// process and reads its state off the bottom of its screen. A program's own
// report always wins.

var (
	harnessOnce sync.Once
	harnessReg  *harness.Registry
)

func registry() *harness.Registry {
	harnessOnce.Do(func() {
		// Bundled manifests, plus a folder of your own (herdr's override folder too).
		home := configHome()
		harnessReg, _ = harness.Load(home+"/herdr-tuios/agent-detection", home+"/herdr/agent-detection")
	})
	return harnessReg
}

// detected is a screen-read state for a terminal without OSC 7501.
type detected struct {
	id    string // harness id, e.g. claude-code
	state string // working | blocked | idle | done
	seen  bool   // a person looked since it last finished
}

type detectMsg struct {
	addr, id, state string
}

// harnessID names the agent a terminal runs, or "".
func harnessID(t *hc.Terminal) string {
	reg := registry()
	if reg == nil || t.Foreground == nil {
		return ""
	}
	exe := ""
	if len(t.Foreground.Argv) > 0 {
		exe = t.Foreground.Argv[0]
	}
	id, _ := reg.Identify(t.Foreground.Name, t.Foreground.Argv, exe)
	return id
}

// stateOf is what people see for a terminal: its own report, else what the
// screen says.
func (m *Model) stateOf(t *hc.Terminal) string {
	if t == nil {
		return ""
	}
	if st := t.AgentState(); st != "" || t.Status != nil {
		return st
	}
	if r := m.reported[t.Address]; r != nil && r.state != "" {
		return r.state
	}
	if d := m.detected[t.Address]; d != nil {
		return d.state
	}
	return ""
}

// detectTick reads the screens of agents that don't report, in the
// background, and posts what changed.
func (m *Model) detectTick() tea.Cmd {
	type job struct{ addr, id string }
	var jobs []job
	for addr, t := range m.terms {
		if t.State != "live" || t.Status != nil {
			continue
		}
		if id := harnessID(t); id != "" {
			jobs = append(jobs, job{addr, id})
		} else if m.detected[addr] != nil {
			delete(m.detected, addr) // the agent exited
		}
	}
	if len(jobs) == 0 {
		return detectLater()
	}
	return func() tea.Msg {
		reg := registry()
		for _, j := range jobs {
			var res struct {
				Text string `json:"text"`
			}
			if m.core.Call("terminal.read", map[string]any{"terminal": j.addr}, &res) != nil {
				continue
			}
			n := max(reg.ScreenLines(j.id), 8)
			state, _, ok := reg.Classify(j.id, tail(res.Text, n))
			if !ok {
				continue
			}
			m.post(detectMsg{j.addr, j.id, mapState(state)})
		}
		time.Sleep(1500 * time.Millisecond)
		return detectAgainMsg{}
	}
}

type detectAgainMsg struct{}

func detectLater() tea.Cmd {
	return tea.Tick(1500*time.Millisecond, func(time.Time) tea.Msg { return detectAgainMsg{} })
}

func tail(screen string, n int) []string {
	var lines []string
	for _, l := range strings.Split(screen, "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, strings.TrimRight(l, " "))
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines
}

func mapState(s string) string {
	switch s {
	case "working":
		return "working"
	case "needs_input", "limit_reached":
		return "blocked"
	}
	return "idle"
}

// onDetect applies a screen reading: working then idle is "done" until
// someone looks, like a reported turn.
func (m *Model) onDetect(msg detectMsg) tea.Cmd {
	t := m.terms[msg.addr]
	if t == nil || t.Status != nil {
		return nil
	}
	d := m.detected[msg.addr]
	if d == nil {
		d = &detected{id: msg.id, state: msg.state, seen: true}
		m.detected[msg.addr] = d
		return nil
	}
	before := d.state
	next := msg.state
	if next == "idle" && (before == "working" || (before == "done" && !d.seen)) {
		next = "done"
	}
	if fn := m.focusedNode(); fn != nil && fn.Terminal == msg.addr && next == "done" {
		next = "idle" // they're looking at it
	}
	d.state = next
	if next != before {
		return m.statusChanged(t, before, next)
	}
	return nil
}

func configHome() string {
	if b := os.Getenv("XDG_CONFIG_HOME"); b != "" {
		return b
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".config")
}
