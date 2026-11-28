package ui

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/MichaelCereda/herdr-tuios/internal/config"
	"github.com/MichaelCereda/herdr-tuios/internal/hc"
)

// deliver shows a notification the way [ui.toast] delivery says.
func (m *Model) deliver(title, body, addr, state string) tea.Cmd {
	delay := time.Duration(m.cfg.UI.Toast.DelaySeconds) * time.Second
	switch m.cfg.UI.Toast.Delivery {
	case "off":
		return nil
	case "terminal":
		// OSC 777 (and 9 for terminals that only know that one).
		seq := "\x1b]777;notify;" + clean(title) + ";" + clean(body) + "\x1b\\" + "\x1b]9;" + clean(title+": "+body) + "\x1b\\"
		return tea.Raw(seq)
	case "system":
		return func() tea.Msg {
			time.Sleep(delay)
			systemNotifier(title, body)
			return nil
		}
	default:
		t := toast{title: title, body: body, addr: addr, state: state, until: time.Now().Add(delay + 6*time.Second)}
		if delay == 0 {
			m.toasts = append(m.toasts, t)
			return nil
		}
		return func() tea.Msg { time.Sleep(delay); return toastMsg{t} }
	}
}

func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == ';' || r == 0x7f {
			return ' '
		}
		return r
	}, s)
}

// systemNotifier shows a desktop notification; tests swap it.
var systemNotifier = func(title, body string) {
	name, args := notifyCommand(title, body)
	_ = exec.Command(name, args...).Run()
}

// notifyCommand is the command that shows a system notification here.
func notifyCommand(title, body string) (string, []string) {
	switch runtime.GOOS {
	case "darwin":
		if p, err := exec.LookPath("terminal-notifier"); err == nil {
			return p, []string{"-title", title, "-message", body, "-group", "herdr-tuios"}
		}
		return "osascript", []string{"-e", `display notification "` + esc(body) + `" with title "` + esc(title) + `"`}
	default:
		return "notify-send", []string{title, body}
	}
}

func esc(s string) string { return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) }

func (m *Model) soundOn() bool {
	if m.view.Sound != nil {
		return *m.view.Sound
	}
	return config.True(m.cfg.UI.Sound.Enabled, true)
}

// playSound plays the done or request sound for an agent, unless muted.
func (m *Model) playSound(t *hc.Terminal, state string) {
	if !m.soundOn() {
		return
	}
	agent := m.agentName(t)
	if v, ok := m.cfg.UI.Sound.Agents[agent]; ok {
		if b, ok := v.(bool); ok && !b {
			return
		}
		if s, ok := v.(string); ok && s == "off" {
			return
		}
	} else if agent == "droid" { // herdr mutes droid by default
		return
	}
	path := m.cfg.UI.Sound.Done
	if state == "blocked" {
		path = m.cfg.UI.Sound.Request
	}
	go soundPlayer(path, state)
}

// soundPlayer plays a sound file; tests swap it.
var soundPlayer = playFile

func playFile(path, state string) {
	if name, args := soundCommand(path, state); name != "" {
		_ = exec.Command(name, args...).Run()
	}
}

// soundCommand is the player and file for a sound ("" when there is none).
func soundCommand(path, state string) (string, []string) {
	switch runtime.GOOS {
	case "darwin":
		if path == "" {
			path = "/System/Library/Sounds/Glass.aiff"
			if state == "blocked" {
				path = "/System/Library/Sounds/Ping.aiff"
			}
		}
		return "afplay", []string{path}
	default:
		if path == "" {
			for _, p := range []string{"/usr/share/sounds/freedesktop/stereo/complete.oga", "/usr/share/sounds/freedesktop/stereo/message.oga"} {
				if _, err := os.Stat(p); err == nil {
					path = p
					break
				}
			}
		}
		if path == "" {
			return "", nil
		}
		for _, player := range []string{"paplay", "pw-play", "aplay"} {
			if p, err := exec.LookPath(player); err == nil {
				return p, []string{path}
			}
		}
	}
	return "", nil
}
