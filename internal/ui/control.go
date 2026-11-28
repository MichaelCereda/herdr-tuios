package ui

import (
	"os"
	"path/filepath"
	"strconv"

	"github.com/MichaelCereda/herdr-tuios/internal/config"
)

// ControlSocket is where a running herdr-tuios listens for its CLI and
// plugins. $HERDR_SOCKET_PATH wins (set for plugin commands).
func ControlSocket() string {
	if p := os.Getenv("HERDR_TUIOS_SOCKET"); p != "" {
		return p
	}
	session := os.Getenv("HC_SESSION")
	if session == "" {
		session = "default"
	}
	return filepath.Join(config.Dir(), "tui-"+session+"-"+strconv.Itoa(os.Getuid())+".sock")
}

// Serve starts the control socket; the returned func stops it.
func (m *Model) Serve() func() { return m.serve() }

// ExitMessage is shown after the app ends (why it quit).
func (m *Model) ExitMessage() string {
	if m.quitting && m.errText != "" {
		return m.errText
	}
	if m.detachOnly {
		return "detached: terminals keep running in herdr-core (run herdr-tuios to come back)"
	}
	return ""
}
