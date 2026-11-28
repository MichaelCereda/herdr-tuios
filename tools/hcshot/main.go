// hcshot attaches to a core terminal, answers its terminal queries, and
// prints the screen after a pause. Optional keys are typed first.
//
//	HC_SESSION=tuidev go run ./tools/hcshot [-w 120 -h 40 -wait 2s -ansi] <terminal> [keys...]
//
// Keys: literal text, or <name> for named keys (<enter> <esc> <tab> <c-b> <up> ...).
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/MichaelCereda/herdr-tuios/internal/hc"
	"github.com/MichaelCereda/herdr-tuios/internal/pane"
)

var named = map[string]string{
	"enter": "\r", "esc": "\x1b", "tab": "\t", "bs": "\x7f", "space": " ",
	"up": "\x1b[A", "down": "\x1b[B", "right": "\x1b[C", "left": "\x1b[D",
	"s-tab": "\x1b[Z",
}

func encode(k string) string {
	if strings.HasPrefix(k, "<") && strings.HasSuffix(k, ">") {
		n := k[1 : len(k)-1]
		if s, ok := named[n]; ok {
			return s
		}
		if strings.HasPrefix(n, "c-") && len(n) == 3 {
			return string(rune(n[2] - 'a' + 1))
		}
		if strings.HasPrefix(n, "sleep") {
			return k
		}
	}
	return k
}

func main() {
	w := flag.Int("w", 120, "cols")
	h := flag.Int("h", 36, "rows")
	wait := flag.Duration("wait", 1500*time.Millisecond, "pause before the shot")
	ansi := flag.Bool("ansi", false, "keep colors")
	kittyOn := flag.Bool("kitty", false, "act as a kitty-graphics terminal; report images received")
	clipOn := flag.Bool("clip", false, "report what the program put on the clipboard (OSC 52)")
	flag.Parse()
	if flag.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "usage: hcshot <terminal> [keys...]")
		os.Exit(2)
	}
	var uploads int
	if *kittyOn {
		pane.SetGraphics(&pane.Graphics{CellW: 10, CellH: 20, Out: func(b []byte) {
			uploads += strings.Count(string(b), "\x1b_G")
		}})
	}
	c, err := hc.Connect()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer c.Close()
	var clips []string
	var clipMu sync.Mutex
	onClip := func(s string) { clipMu.Lock(); clips = append(clips, s); clipMu.Unlock() }
	p, err := pane.Attach(c, flag.Arg(0), *w, *h, nil, onClip)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer p.Detach()
	time.Sleep(*wait / 2)
	for _, k := range flag.Args()[1:] {
		if strings.HasPrefix(k, "<sleep") {
			d, _ := time.ParseDuration(strings.TrimSuffix(strings.TrimPrefix(k, "<sleep"), ">"))
			time.Sleep(d)
			continue
		}
		p.Write([]byte(encode(k)))
		time.Sleep(150 * time.Millisecond)
	}
	time.Sleep(*wait / 2)
	if *ansi {
		fmt.Println(p.Render())
		return
	}
	for _, l := range p.Text() {
		fmt.Println(strings.TrimRight(l, " "))
	}
	if *clipOn {
		clipMu.Lock()
		for _, s := range clips {
			fmt.Printf("[clip] %q\n", s)
		}
		clipMu.Unlock()
	}
	if *kittyOn {
		fmt.Printf("[kitty] graphics commands received: %d, image cells on screen: %d\n", uploads, strings.Count(strings.Join(p.Text(), ""), "\U0010EEEE"))
	}
}
