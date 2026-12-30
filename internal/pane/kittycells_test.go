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

// drawn counts the pane's picture cells by the id their colour names.
func drawn(p *Pane) map[int]int {
	buf := uv.NewScreenBuffer(p.cols, p.rows)
	p.Draw(buf, uv.Rect(0, 0, p.cols, p.rows))
	n := map[int]int{}
	for y := range p.rows {
		for x := range p.cols {
			if c := buf.CellAt(x, y); c != nil && strings.HasPrefix(c.Content, string(kitty.Placeholder)) {
				r, g, b, _ := c.Style.Fg.RGBA()
				n[int(r>>8)<<16|int(g>>8)<<8|int(b>>8)]++
			}
		}
	}
	return n
}

func sentTo(p *Pane) string {
	var sent string
	for _, b := range p.takeKitty() {
		sent += string(b)
	}
	return sent
}

const twoByTwo = "f=32,s=2,v=2,c=4,r=2;AAAAAAAAAAAAAAAAAAAAAA==\x1b\\"

// A program may send a picture under no number at all; each is one of its own.
func TestPicturesWithoutANumberAreShown(t *testing.T) {
	p := offline(t)
	for range 2 {
		_, _ = p.term.Write([]byte("\x1b_Ga=T," + twoByTwo))
	}
	sent := sentTo(p)
	n := drawn(p)
	if len(n) != 2 {
		t.Fatalf("want two pictures of their own, got %v, sent %q", n, sent)
	}
	for id, cells := range n {
		if cells != 8 || !strings.Contains(sent, fmt.Sprintf("a=p,U=1,q=2,i=%d,c=4,r=2", id)) {
			t.Fatalf("picture %d: %d cells, sent %q", id, cells, sent)
		}
	}
	if !p.HasImages() {
		t.Fatal("the pane says it shows no picture")
	}
	_, _ = p.term.Write([]byte("\x1b_Ga=d\x1b\\"))
	if n := drawn(p); len(n) != 0 {
		t.Fatalf("still drawn after a delete: %v", n)
	}
}

// A program that goes on sending such pictures uses a bounded number of ids.
func TestPicturesWithoutANumberReuseIDs(t *testing.T) {
	p := offline(t)
	ids := map[string]bool{}
	for range 3 * maxLoose {
		_, _ = p.term.Write([]byte("\x1b_Ga=T," + twoByTwo))
		for _, m := range regexp.MustCompile(`a=p,U=1,q=2,i=(\d+)`).FindAllStringSubmatch(sentTo(p), -1) {
			ids[m[1]] = true
		}
	}
	if len(ids) != maxLoose {
		t.Fatalf("want %d ids, got %d", maxLoose, len(ids))
	}
}

// A program that draws the cells itself (U=1) gets no second picture where it sent it.
func TestAProgramsOwnCellsAreTheOnlyOnes(t *testing.T) {
	p := offline(t)
	cells := "\x1b[38;2;0;0;7m"
	for c := range 4 {
		cells += string([]rune{kitty.Placeholder, kitty.Diacritic(0), kitty.Diacritic(c)})
	}
	_, _ = p.term.Write([]byte("\x1b_Ga=T,U=1,i=7," + twoByTwo + cells + "\x1b[39m"))
	sent := sentTo(p)
	n := drawn(p)
	if len(n) != 1 {
		t.Fatalf("want one picture, got %v", n)
	}
	for id, cells := range n {
		if cells != 4 || !strings.Contains(sent, fmt.Sprintf("a=p,U=1,q=2,i=%d,c=4,r=2", id)) {
			t.Fatalf("picture %d: %d cells, want the program's 4, sent %q", id, cells, sent)
		}
	}
}
