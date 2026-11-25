package ui

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"herdr-tuios/internal/config"
	"herdr-tuios/internal/hc"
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
			systemNotify(title, body)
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

func systemNotify(title, body string) {
	switch runtime.GOOS {
	case "darwin":
		if p, err := exec.LookPath("terminal-notifier"); err == nil {
			_ = exec.Command(p, "-title", title, "-message", body, "-group", "herdr-tuios").Run()
			return
		}
		script := `display notification "` + esc(body) + `" with title "` + esc(title) + `"`
		_ = exec.Command("osascript", "-e", script).Run()
	default:
		_ = exec.Command("notify-send", title, body).Run()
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
	switch runtime.GOOS {
	case "darwin":
		if path == "" {
			path = "/System/Library/Sounds/Glass.aiff"
			if state == "blocked" {
				path = "/System/Library/Sounds/Ping.aiff"
			}
		}
		_ = exec.Command("afplay", path).Run()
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
			return
		}
		for _, player := range []string{"paplay", "pw-play", "aplay"} {
			if p, err := exec.LookPath(player); err == nil {
				_ = exec.Command(p, path).Run()
				return
			}
		}
	}
}
