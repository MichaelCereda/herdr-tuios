// hcdoc prints a herdr-core shared document (default: herdr-app, the one the
// desktop app and herdr-tuios share) as JSON. Uses $HC_SESSION like hc.
package main

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/MichaelCereda/herdr-tuios/internal/hc"
)

func main() {
	name := "herdr-app"
	if len(os.Args) > 1 {
		name = os.Args[1]
	}
	c, err := hc.Connect()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer c.Close()
	var out json.RawMessage
	if err := c.Call("doc.get", map[string]any{"name": name}, &out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Stdout.Write(append(out, '\n'))
}
