package pane

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"image/color"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi/kitty"
	"tuios.dev/vt"
)

// Kitty graphics, the way kitty asks multiplexers to do it: every image a
// program sends is registered again in the outer terminal under an id this
// app owns (programs in different panes pick ids that collide), and the
// picture is drawn by Unicode placeholder cells (U+10EEEE) in the pane's
// grid. The cells are text, so the image scrolls, clips and hides exactly as
// the text around it does.
//
//   - A program that already uses placeholders (U=1) keeps its cells; the
//     emulator rewrites the id in each cell's colour.
//   - A program that places directly (a=T, a=p, like icat) gets a virtual
//     placement in the outer terminal, and its cells are reserved in the
//     grid as markers, drawn as placeholders.

// Graphics configures kitty graphics for every pane: the outer terminal's
// cell size in pixels, and where outer-terminal bytes go (nil: off).
type Graphics struct {
	Out          func([]byte) // ordered; never called with p.mu held
	CellW, CellH int
}

var (
	graphics atomic.Pointer[Graphics]
	nextID   atomic.Uint32
)

func init() { nextID.Store(0x10000) } // a marker cell holds ids up to 88208

// maxLoose is how many pictures sent without a number a pane keeps. The next
// one takes the oldest's id: the ids a marker cell can hold are few.
const maxLoose = 128

// SetGraphics turns kitty graphics on (Out set) for panes attached after.
func SetGraphics(g *Graphics) { graphics.Store(g) }

// kittyState is one pane's image bookkeeping.
type kittyState struct {
	ids    map[uint32]uint32 // guest image id → outer id
	loose  []uint32          // outer ids of pictures sent without a number, oldest first
	upload []byte            // chunks of an upload in progress (sent whole)
	first  *vt.KittyCommand  // that upload's first chunk
	host   uint32            // the outer id it goes under
	drop   bool              // it can't be taken: what still comes of it goes nowhere
	out    [][]byte          // queued for the outer terminal, sent after unlock
}

func (p *Pane) setupKitty() {
	g := graphics.Load()
	e, ok := p.term.(*vt.Emulator)
	if g == nil || g.Out == nil || !ok {
		return
	}
	p.kitty = &kittyState{ids: map[uint32]uint32{}}
	if g.CellW > 0 && g.CellH > 0 {
		e.SetCellSize(g.CellW, g.CellH)
	}
	e.SetKittyUploadAnswers(true)
	e.SetKittyPlaceholderMode(vt.KittyPlaceholdersKeep)
	e.SetKittyImageIDTranslator(func(guest uint32) (uint32, bool) {
		host, ok := p.kitty.ids[guest]
		return host, ok
	})
	e.SetKittyPassthroughFunc(func(cmd *vt.KittyCommand, raw []byte) { p.onKitty(e, cmd, raw) })
}

// onKitty runs inside term.Write, with p.mu held.
func (p *Pane) onKitty(e *vt.Emulator, cmd *vt.KittyCommand, raw []byte) {
	k := p.kitty
	if !plain(raw) {
		if cmd.More || k.first != nil {
			k.drop, k.upload = true, nil
			if k.first = cmd; !cmd.More {
				k.first, k.drop = nil, false
			}
		}
		return
	}
	// A chunked upload is collected and sent in one piece, so two panes'
	// uploads never interleave on the outer terminal.
	if k.first != nil {
		if part := laterPart(raw, cmd.More); len(k.upload)+len(part) > maxUpload {
			k.drop, k.upload = true, nil
		} else if !k.drop {
			k.upload = append(k.upload, part...)
		}
		if !cmd.More {
			k.flushUpload(p, e)
		}
		return
	}
	switch cmd.Action {
	case 'q': // a query: say yes, we can
		e.WriteResponse(vt.BuildKittyResponse(true, cmd.ImageID, ""))
	case 't', 'T', 'f':
		if cmd.ImageID != 0 {
			k.host = k.outer(cmd.ImageID)
		} else if cmd.Action == 'T' {
			k.host = k.another(e)
		} else {
			return // nothing could ever show it
		}
		k.first = cmd
		k.upload = rewrite(raw, k.host, cmd)
		if !cmd.More {
			k.flushUpload(p, e)
		}
	case 'p':
		if host, ok := k.ids[cmd.ImageID]; ok {
			k.place(p, e, cmd, host)
		}
	case 'd':
		k.delete(e, cmd)
	}
}

func (k *kittyState) outer(guest uint32) uint32 {
	if h, ok := k.ids[guest]; ok {
		return h
	}
	h := nextID.Add(1)
	k.ids[guest] = h
	return h
}

// another returns the outer id for a picture sent without a number: a new
// one, or the oldest such picture's, whose cells on the screen go blank.
func (k *kittyState) another(e *vt.Emulator) uint32 {
	var h uint32
	if len(k.loose) < maxLoose {
		h = nextID.Add(1)
	} else {
		h, k.loose = k.loose[0], k.loose[1:]
		k.out = append(k.out, fmt.Appendf(nil, "\x1b_Ga=d,d=I,q=2,i=%d\x1b\\", h))
		e.EraseImageMarkers(func(id uint32) bool { return id == h })
	}
	k.loose = append(k.loose, h)
	return h
}

func (k *kittyState) flushUpload(p *Pane, e *vt.Emulator) {
	cmd, data, drop := k.first, k.upload, k.drop
	k.first, k.upload, k.drop = nil, nil, false
	host, room := k.host, maxWaiting
	for _, b := range k.out {
		room -= len(b)
	}
	if drop || len(data) > room {
		return
	}
	if cmd.Medium.IsFile() {
		// The outer terminal may not see this machine's files: send bytes.
		b := readPicture(cmd.Medium, cmd.FilePath, min(maxPicture, room/3*2)) // base64 is larger
		if b == nil {
			return
		}
		data = direct(host, cmd, b)
	}
	k.out = append(k.out, data)
	if cmd.Action == 'T' {
		k.place(p, e, cmd, host)
	}
}

// place shows a direct placement as placeholder cells reserved in the grid.
// A program that asks for placeholders (U=1) writes those cells itself.
func (k *kittyState) place(p *Pane, e *vt.Emulator, cmd *vt.KittyCommand, host uint32) {
	cols, rows := cmd.Columns, cmd.Rows
	g := graphics.Load()
	cw, ch := 10, 20
	if g != nil && g.CellW > 0 {
		cw, ch = g.CellW, g.CellH
	}
	w, h := cmd.SourceWidth, cmd.SourceHeight
	if w == 0 {
		w = cmd.Width
	}
	if h == 0 {
		h = cmd.Height
	}
	if d := cmd.Data; w == 0 && h == 0 && len(d) >= 24 && string(d[1:4]) == "PNG" {
		w, h = int(binary.BigEndian.Uint32(d[16:])), int(binary.BigEndian.Uint32(d[20:]))
	}
	if cols == 0 && w > 0 {
		cols = (w + cw - 1) / cw
	}
	if rows == 0 && h > 0 {
		rows = (h + ch - 1) / ch
	}
	if cols == 0 || rows == 0 {
		return
	}
	if !cmd.Virtual {
		cols, rows = min(cols, p.cols), min(rows, 4*p.rows)
	}
	ctrl := fmt.Sprintf("a=p,U=1,q=2,i=%d,c=%d,r=%d", host, cols, rows)
	if cmd.SourceWidth > 0 {
		ctrl += fmt.Sprintf(",x=%d,y=%d,w=%d,h=%d", cmd.SourceX, cmd.SourceY, cmd.SourceWidth, cmd.SourceHeight)
	}
	k.out = append(k.out, []byte("\x1b_G"+ctrl+"\x1b\\"))
	if !cmd.Virtual {
		e.PlaceImageMarkers(rows, cols, host, cmd.CursorMove != 1)
	}
}

func (k *kittyState) delete(e *vt.Emulator, cmd *vt.KittyCommand) {
	var gone []uint32
	switch cmd.Delete {
	case 'i', 'I':
		if h, ok := k.ids[cmd.ImageID]; ok {
			gone = append(gone, h)
			if cmd.Delete == 'I' {
				delete(k.ids, cmd.ImageID)
			}
		}
	case 'a', 'A', 0:
		for g, h := range k.ids {
			gone = append(gone, h)
			if cmd.Delete == 'A' {
				delete(k.ids, g)
			}
		}
		gone = append(gone, k.loose...)
	default:
		return // other targets (by cell, by z): ponytail: not translated yet
	}
	for _, h := range gone {
		target := "i"
		if cmd.Delete == 'I' || cmd.Delete == 'A' {
			target = "I"
		}
		k.out = append(k.out, fmt.Appendf(nil, "\x1b_Ga=d,d=%s,q=2,i=%d\x1b\\", target, h))
	}
	set := map[uint32]bool{}
	for _, h := range gone {
		set[h] = true
	}
	e.EraseImageMarkers(func(id uint32) bool { return set[id] })
}

// rewrite gives an APC the outer id, keeps it quiet (replies would arrive
// as input to this app), and turns a=T into a=t: placing is done apart.
func rewrite(raw []byte, host uint32, cmd *vt.KittyCommand) []byte {
	body := raw[3 : len(raw)-2]
	ctrl, payload, hasPayload := bytes.Cut(body, []byte{';'})
	var keys []string
	for _, kv := range strings.Split(string(ctrl), ",") {
		k, _, _ := strings.Cut(kv, "=")
		switch k {
		case "i", "I", "q", "p":
			continue
		case "a":
			if cmd.Action == 'T' {
				kv = "a=t"
			}
		case "c", "r", "C", "z", "X", "Y", "U":
			if cmd.Action == 'T' {
				continue // placement keys: the placement is sent separately
			}
		}
		if kv != "" {
			keys = append(keys, kv)
		}
	}
	keys = append(keys, "i="+strconv.FormatUint(uint64(host), 10), "q=2")
	out := []byte("\x1b_G" + strings.Join(keys, ","))
	if hasPayload {
		out = append(append(out, ';'), payload...)
	}
	return append(out, "\x1b\\"...)
}

// plain reports whether a command holds only what one is written in. Anything
// else could mean something of its own to the outer terminal.
func plain(raw []byte) bool {
	for _, c := range raw[3 : len(raw)-2] {
		if (c < 0x20 || c > 0x7e) && c != '\r' && c != '\n' {
			return false
		}
	}
	return true
}

// laterPart is a part of an upload after its first: data, and whether more follows.
func laterPart(raw []byte, more bool) []byte {
	_, payload, _ := bytes.Cut(raw[3:len(raw)-2], []byte{';'})
	m := "\x1b_Gm=0;"
	if more {
		m = "\x1b_Gm=1;"
	}
	return append(append([]byte(m), payload...), "\x1b\\"...)
}

// direct re-sends file bytes inline, in 4 KiB chunks.
func direct(host uint32, cmd *vt.KittyCommand, b []byte) []byte {
	enc := base64.StdEncoding.EncodeToString(b)
	var out []byte
	first := fmt.Sprintf("a=t,q=2,i=%d,f=%d,s=%d,v=%d", host, cmd.Format, cmd.Width, cmd.Height)
	if cmd.Compression != 0 {
		first += fmt.Sprintf(",o=%c", cmd.Compression)
	}
	for len(enc) > 0 {
		n := min(len(enc), 4096)
		more := 0
		if n < len(enc) {
			more = 1
		}
		hdr := fmt.Sprintf("m=%d", more)
		if first != "" {
			hdr, first = first+","+hdr, ""
		}
		out = append(out, "\x1b_G"+hdr+";"+enc[:n]+"\x1b\\"...)
		enc = enc[n:]
	}
	return out
}

// takeKitty returns what's queued for the outer terminal (p.mu held).
func (p *Pane) takeKitty() [][]byte {
	if p.kitty == nil || len(p.kitty.out) == 0 {
		return nil
	}
	out := p.kitty.out
	p.kitty.out = nil
	return out
}

// releaseKitty frees this pane's images in the outer terminal.
func (p *Pane) releaseKitty() {
	g := graphics.Load()
	if p.kitty == nil || g == nil || g.Out == nil {
		return
	}
	var b []byte
	for _, h := range append(slices.Collect(maps.Values(p.kitty.ids)), p.kitty.loose...) {
		b = fmt.Appendf(b, "\x1b_Ga=d,d=I,q=2,i=%d\x1b\\", h)
	}
	if len(b) > 0 {
		g.Out(b)
	}
}

// placeholderCell draws a reserved image cell as a kitty placeholder.
func placeholderCell(c *uv.Cell) (*uv.Cell, bool) {
	id, row, col, ok := vt.ParseSixelMarker(c.Content)
	if !ok {
		return nil, false
	}
	out := *c
	out.Content = string([]rune{kitty.Placeholder, kitty.Diacritic(row), kitty.Diacritic(col)})
	out.Width = 1
	out.Style.Fg = color.RGBA{uint8(id >> 16), uint8(id >> 8), uint8(id), 255}
	return &out, true
}

// HasImages reports whether the pane shows kitty images: the core's repaint
// can't bring them back, so such a pane stays attached while hidden.
func (p *Pane) HasImages() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.kitty != nil && len(p.kitty.ids)+len(p.kitty.loose) > 0
}

// CurrentGraphics is the graphics setup in effect (nil: off).
func CurrentGraphics() *Graphics { return graphics.Load() }
