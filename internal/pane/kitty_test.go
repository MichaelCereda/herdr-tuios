package pane

import (
	"strings"
	"sync"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi/kitty"

	"github.com/MichaelCereda/herdr-tuios/internal/hc"
)

func TestKittyDirectPlacementBecomesPlaceholders(t *testing.T) {
	t.Setenv("HC_SESSION", "tuitest")
	c, err := hc.Connect()
	if err != nil {
		t.Skipf("no herdr-core: %v", err)
	}
	defer c.Close()
	var mu sync.Mutex
	var out strings.Builder
	SetGraphics(&Graphics{CellW: 10, CellH: 20, Out: func(b []byte) { mu.Lock(); out.Write(b); mu.Unlock() }})
	defer SetGraphics(nil)

	// A 2×2 RGBA image, transmitted and placed over 4 columns × 2 rows, as icat does.
	script := `sleep 1; printf 'x\n\033_Ga=T,f=32,s=2,v=2,i=7,c=4,r=2;AAAAAAAAAAAAAAAAAAAAAA==\033\\'; echo after; sleep 30`
	var run struct {
		Address string `json:"address"`
	}
	if err := c.Call("terminal.run", map[string]any{"argv": []string{"sh", "-c", script}}, &run); err != nil {
		t.Fatal(err)
	}
	defer c.Call("terminal.kill", map[string]any{"terminal": run.Address}, nil)

	p, err := Attach(c, run.Address, 40, 10, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Detach()
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		got := out.String()
		mu.Unlock()
		if strings.Contains(got, "a=p,U=1") || time.Now().After(deadline) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	mu.Lock()
	got := out.String()
	mu.Unlock()
	if !strings.Contains(got, "a=t,") || strings.Contains(got, "i=7,") || !strings.Contains(got, "q=2") {
		t.Fatalf("upload not re-registered quietly under our id: %q", got)
	}
	if !strings.Contains(got, "a=p,U=1,q=2,i=") || !strings.Contains(got, "c=4,r=2") {
		t.Fatalf("no virtual placement: %q", got)
	}
	time.Sleep(200 * time.Millisecond)
	buf := uv.NewScreenBuffer(40, 10)
	p.Draw(buf, uv.Rect(0, 0, 40, 10))
	n := 0
	for y := 0; y < 10; y++ {
		for x := 0; x < 40; x++ {
			if c := buf.CellAt(x, y); c != nil && strings.HasPrefix(c.Content, string(kitty.Placeholder)) {
				n++
			}
		}
	}
	if n != 8 {
		t.Fatalf("want 8 placeholder cells (4×2), got %d\n%s", n, strings.Join(p.Text(), "\n"))
	}
	// Text after the image lands below it, as in a real terminal.
	text := strings.Join(p.Text(), "\n")
	if !strings.Contains(text, "after") {
		t.Fatalf("text after image missing:\n%s", text)
	}
}
