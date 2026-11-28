package ui

import (
	"os"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/sys/unix"

	"github.com/MichaelCereda/herdr-tuios/internal/config"
	"github.com/MichaelCereda/herdr-tuios/internal/pane"
)

// Kitty graphics go to the outer terminal in the order panes produce them,
// through the program's own output (never around it).

type gfxMsg struct{}

var gfx struct {
	sync.Mutex
	buf []byte
}

// hostHasKittyGraphics guesses from the environment whether the terminal
// we run in draws kitty graphics and Unicode placeholders.
func hostHasKittyGraphics() bool {
	if os.Getenv("KITTY_WINDOW_ID") != "" || os.Getenv("GHOSTTY_RESOURCES_DIR") != "" {
		return true
	}
	if strings.Contains(os.Getenv("TERM"), "kitty") || strings.Contains(os.Getenv("TERM"), "ghostty") {
		return true
	}
	switch os.Getenv("TERM_PROGRAM") {
	case "ghostty", "WezTerm", "kitty", "Konsole":
		return true
	}
	return false
}

// cellPixels is the outer terminal's cell size, from the kernel.
func cellPixels() (int, int) {
	ws, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err != nil || ws.Col == 0 || ws.Row == 0 || ws.Xpixel == 0 {
		return 0, 0
	}
	return int(ws.Xpixel) / int(ws.Col), int(ws.Ypixel) / int(ws.Row)
}

func (m *Model) setupGraphics() {
	on := config.True(m.cfg.Terminal.KittyGraphics, true) && (hostHasKittyGraphics() || os.Getenv("HERDR_TUIOS_KITTY") == "1")
	if !on {
		pane.SetGraphics(nil)
		return
	}
	w, h := cellPixels()
	pane.SetGraphics(&pane.Graphics{CellW: w, CellH: h, Out: func(b []byte) {
		gfx.Lock()
		first := len(gfx.buf) == 0
		gfx.buf = append(gfx.buf, b...)
		gfx.Unlock()
		if first {
			go m.post(gfxMsg{})
		}
	}})
}

func takeGfx() tea.Cmd {
	gfx.Lock()
	b := gfx.buf
	gfx.buf = nil
	gfx.Unlock()
	if len(b) == 0 {
		return nil
	}
	return tea.Raw(string(b))
}
