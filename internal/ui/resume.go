package ui

import (
	"strconv"
	"time"

	"github.com/MichaelCereda/herdr-tuios/internal/config"
	"github.com/MichaelCereda/herdr-tuios/internal/hc"
)

// After a reboot (or a lost program) a kept terminal comes back as a fresh
// shell. Like herdr, start the agent that was running there again, with
// its own "continue the last session" command.
var resumeCommands = map[string]string{
	"claude":   "claude --continue",
	"codex":    "codex resume --last",
	"opencode": "opencode --continue",
}

// trackAgent remembers (in labels, shared by every client) which agent runs
// in a terminal and under which shell, and forgets it when the agent exits.
func (m *Model) trackAgent(t *hc.Terminal) {
	name := ""
	if t.Foreground != nil {
		name = knownAgents[t.Program()]
	}
	cur := t.Label("herdr.agent")
	var labels map[string]string
	switch {
	case name != "" && name != cur:
		labels = map[string]string{"herdr.agent": name, "herdr.agent-shell": strconv.Itoa(t.PID)}
	case name == "" && cur != "" && t.Foreground != nil && t.PID != 0 && strconv.Itoa(t.PID) == t.Label("herdr.agent-shell"):
		labels = map[string]string{"herdr.agent": "", "herdr.agent-shell": ""} // it exited to its shell
	}
	if labels == nil {
		return
	}
	addr := t.Address
	go func() { _ = m.core.Call("terminal.label", map[string]any{"terminal": addr, "labels": labels}, nil) }()
}

// maybeResume restarts the agent a recovered terminal was running.
func (m *Model) maybeResume(t *hc.Terminal) {
	if !config.True(m.cfg.Session.ResumeAgentsOnRestore, true) || t.State != "live" {
		return
	}
	agent, shell := t.Label("herdr.agent"), t.Label("herdr.agent-shell")
	cmd, ok := resumeCommands[agent]
	if !ok || shell == "" || t.PID == 0 || strconv.Itoa(t.PID) == shell {
		return // same shell as when the agent ran: nothing was lost
	}
	if t.Foreground != nil && knownAgents[t.Program()] != "" {
		return // already back
	}
	addr := t.Address
	delay := time.Duration(m.cfg.Session.StartupPerAgentDelayMS) * time.Millisecond
	go func() {
		// Claim it first so another client doesn't start it twice.
		if m.core.Call("terminal.label", map[string]any{"terminal": addr, "labels": map[string]string{"herdr.agent-shell": strconv.Itoa(t.PID)}}, nil) != nil {
			return
		}
		time.Sleep(delay)
		_ = m.core.Call("terminal.send", map[string]any{"terminal": addr, "text": cmd}, nil)
	}()
}
