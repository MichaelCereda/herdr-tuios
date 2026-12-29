package pane

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"regexp"
	"strconv"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi/kitty"
	"tuios.dev/vt"
)

// offline is a pane with graphics on and no core behind it.
func offline(t *testing.T) *Pane {
	t.Helper()
	SetGraphics(&Graphics{CellW: 10, CellH: 20, Out: func([]byte) {}})
	t.Cleanup(func() { SetGraphics(nil) })
	p := &Pane{cols: 40, rows: 10}
	p.term = vt.NewWithScrollback(40, 10, 100)
	t.Cleanup(func() { p.term.Close() })
	p.setupKitty()
	return p
}

// The cells a picture is drawn in name it by their colour, which has to be the
// id the outer terminal got the picture under.
func TestPictureCellsCarryTheOuterID(t *testing.T) {
	p := offline(t)
	_, _ = p.term.Write([]byte("\x1b_Ga=T,f=32,s=2,v=2,i=7,c=4,r=2;AAAAAAAAAAAAAAAAAAAAAA==\x1b\\"))
	var sent string
	for _, b := range p.kitty.out {
		sent += string(b)
	}
	m := regexp.MustCompile(`a=p,U=1,q=2,i=(\d+)`).FindStringSubmatch(sent)
	if m == nil {
		t.Fatalf("no placement: %q", sent)
	}
	id, _ := strconv.Atoi(m[1])
	buf := uv.NewScreenBuffer(40, 10)
	p.Draw(buf, uv.Rect(0, 0, 40, 10))
	n := 0
	for y := range 10 {
		for x := range 40 {
			c := buf.CellAt(x, y)
			if c == nil || !strings.HasPrefix(c.Content, string(kitty.Placeholder)) {
				continue
			}
			n++
			r, g, b, _ := c.Style.Fg.RGBA()
			if got := int(r>>8)<<16 | int(g>>8)<<8 | int(b>>8); got != id {
				t.Fatalf("cell %d,%d names picture %d, sent was %d", x, y, got, id)
			}
		}
	}
	if n != 8 {
		t.Fatalf("want 8 cells, got %d", n)
	}
}

// A PNG says its own size, so a program may leave it out.
func TestPNGWithoutASizeIsPlaced(t *testing.T) {
	p := offline(t)
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 45, 50))); err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(p.term, "\x1b_Ga=T,f=100,i=7;%s\x1b\\", base64.StdEncoding.EncodeToString(b.Bytes()))
	var sent string
	for _, b := range p.kitty.out {
		sent += string(b)
	}
	if !strings.Contains(sent, ",c=5,r=3") {
		t.Fatalf("not placed over 5×3 cells: %.200q", sent)
	}
}
