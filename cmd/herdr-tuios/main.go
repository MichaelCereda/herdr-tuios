// herdr-tuios: the Herdr terminal interface on herdr-core and tuios.
package main

import (
	_ "embed"
	"fmt"
	"os"
	"syscall"

	tea "charm.land/bubbletea/v2"

	"github.com/MichaelCereda/herdr-tuios/internal/config"
	"github.com/MichaelCereda/herdr-tuios/internal/ui"
)

var version = "0.2.2"

//go:embed CHANGELOG.md
var changelog string

func main() {
	args := os.Args[1:]
	// Launch flags: --session NAME (an isolated herdr-core), --remote TARGET
	// (a core over ssh).
	for len(args) >= 2 && (args[0] == "--session" || args[0] == "--remote") {
		if args[0] == "--session" {
			os.Setenv("HC_SESSION", args[1])
		} else {
			os.Setenv("HERDR_TUIOS_REMOTE", args[1])
		}
		args = args[2:]
	}
	if len(args) > 0 {
		os.Exit(cli(args))
	}
	os.Exit(run())
}

func run() int {
	if (os.Getenv("HERDR_ENV") == "1" || os.Getenv("HERDR_TUIOS") == "1") && os.Getenv("HERDR_TUIOS_ALLOW_NESTED") == "" {
		fmt.Fprintln(os.Stderr, "herdr-tuios: already inside Herdr (set HERDR_TUIOS_ALLOW_NESTED=1 to nest)")
		return 1
	}
	ui.Version, ui.Changelog = version, changelog
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "config:", err)
	}
	m, err := ui.New(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "herdr-tuios:", err)
		return 1
	}
	// The program exists before Start so goroutines started there can post
	// (Send blocks until Run, rather than dropping).
	p := tea.NewProgram(m)
	m.SetSend(p.Send)
	if err := m.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "herdr-tuios:", err)
		return 1
	}
	stop := m.Serve()
	_, err = p.Run()
	stop()
	m.Close()
	if err != nil {
		fmt.Fprintln(os.Stderr, "herdr-tuios:", err)
		return 1
	}
	if m.RestartRequested() { // updated: carry on in the new binary (terminals kept running)
		self, _ := os.Executable()
		if err := syscall.Exec(self, os.Args, os.Environ()); err != nil {
			fmt.Fprintln(os.Stderr, "herdr-tuios: restart:", err)
			return 1
		}
	}
	if msg := m.ExitMessage(); msg != "" {
		fmt.Fprintln(os.Stderr, msg)
	}
	return 0
}
