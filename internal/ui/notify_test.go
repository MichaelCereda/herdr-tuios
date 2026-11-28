package ui

import (
	"fmt"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/MichaelCereda/herdr-tuios/internal/config"
	"github.com/MichaelCereda/herdr-tuios/internal/hc"
)

// herdr's sound rules: done and request sounds, configurable files, muted
// per agent, droid muted by default, all off with enabled = false.
func TestSoundChoice(t *testing.T) {
	played := make(chan [2]string, 8)
	old := soundPlayer
	soundPlayer = func(path, state string) { played <- [2]string{path, state} }
	defer func() { soundPlayer = old }()
	next := func() string {
		select {
		case p := <-played:
			return p[0] + "|" + p[1]
		case <-time.After(200 * time.Millisecond):
			return "none"
		}
	}
	term := func(app string) *hc.Terminal { return &hc.Terminal{Argv: []string{app}} }
	m := &Model{cfg: config.Defaults(), view: &viewState{}}
	m.cfg.UI.Sound.Done, m.cfg.UI.Sound.Request = "/done.wav", "/req.wav"

	m.playSound(term("claude"), "done")
	if got := next(); got != "/done.wav|done" {
		t.Fatal(got)
	}
	m.playSound(term("claude"), "blocked")
	if got := next(); got != "/req.wav|blocked" {
		t.Fatal(got)
	}
	m.playSound(term("droid"), "done")
	if got := next(); got != "none" {
		t.Fatal("droid should be muted by default:", got)
	}
	m.cfg.UI.Sound.Agents = map[string]any{"codex": false}
	m.playSound(term("codex"), "done")
	if got := next(); got != "none" {
		t.Fatal("codex muted in config:", got)
	}
	off := false
	m.cfg.UI.Sound.Enabled = &off
	m.playSound(term("claude"), "done")
	if got := next(); got != "none" {
		t.Fatal("sound disabled:", got)
	}
}

// [ui.toast] delivery = "terminal": the outer terminal gets OSC 777 and 9;
// "off" sends nothing; "herdr" shows a toast inside.
func TestNotificationDelivery(t *testing.T) {
	m := &Model{cfg: config.Defaults(), view: &viewState{}}
	m.cfg.UI.Toast.Delivery = "terminal"
	cmd := m.deliver("Build done", "all green", "", "done")
	if cmd == nil {
		t.Fatal("no command")
	}
	got := fmt.Sprint(cmd())
	if !strings.Contains(got, "\x1b]777;notify;Build done;all green\x1b\\") || !strings.Contains(got, "\x1b]9;Build done: all green\x1b\\") {
		t.Fatalf("%q", got)
	}
	m.cfg.UI.Toast.Delivery = "off"
	if m.deliver("x", "y", "", "done") != nil {
		t.Fatal("off should send nothing")
	}
	m.cfg.UI.Toast.Delivery = "herdr"
	m.deliver("Inside", "toast", "", "done")
	if len(m.toasts) != 1 || m.toasts[0].title != "Inside" {
		t.Fatalf("%+v", m.toasts)
	}
}

// "system" delivery hands title and body to the desktop notifier, through
// terminal-notifier or osascript on macOS, notify-send elsewhere.
func TestSystemNotification(t *testing.T) {
	got := make(chan [2]string, 1)
	old := systemNotifier
	systemNotifier = func(title, body string) { got <- [2]string{title, body} }
	defer func() { systemNotifier = old }()
	m := &Model{cfg: config.Defaults(), view: &viewState{}}
	m.cfg.UI.Toast.Delivery = "system"
	m.deliver("Agent blocked", "claude needs you", "", "blocked")()
	select {
	case g := <-got:
		if g != [2]string{"Agent blocked", "claude needs you"} {
			t.Fatal(g)
		}
	case <-time.After(time.Second):
		t.Fatal("not delivered")
	}
	name, args := notifyCommand(`a "q"`, "b")
	if runtime.GOOS == "darwin" {
		if !strings.HasSuffix(name, "terminal-notifier") && !(name == "osascript" && strings.Contains(args[1], `with title "a \"q\""`)) {
			t.Fatal(name, args)
		}
	} else if name != "notify-send" {
		t.Fatal(name)
	}
}

// The real player runs: on macOS afplay plays the default sounds (at
// volume 0, so the test is silent).
func TestSoundPlays(t *testing.T) {
	for _, st := range []string{"done", "blocked"} {
		name, args := soundCommand("", st)
		if name == "" {
			t.Skip("no sound player here")
		}
		if runtime.GOOS == "darwin" {
			args = append([]string{"-v", "0"}, args...)
		}
		if out, err := exec.Command(name, args...).CombinedOutput(); err != nil {
			if strings.Contains(string(out), "AudioQueueStart failed") {
				t.Skipf("no audio output available right now: %s", out)
			}
			t.Fatalf("%s %v: %v %s", name, args, err, out)
		}
	}
}
