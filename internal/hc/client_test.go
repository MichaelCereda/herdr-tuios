package hc

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
	"time"
)

// Runs against an isolated core (HC_SESSION=tuitest), never the user's.
func testClient(t *testing.T) *Client {
	t.Helper()
	t.Setenv("HC_SESSION", "tuitest")
	c, err := Connect()
	if err != nil {
		t.Skipf("no herdr-core: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestRunAttachEvents(t *testing.T) {
	if os.Getenv("HC_SESSION") == "" && testing.Short() {
		t.Skip()
	}
	c := testClient(t)
	if c.Hello.Generation != 1 {
		t.Fatalf("generation %d", c.Hello.Generation)
	}
	ev, snapRaw, err := c.Subscribe(map[string]any{"labels": map[string]string{"test": "hc"}})
	if err != nil {
		t.Fatal(err)
	}
	var snap Snapshot
	_ = json.Unmarshal(snapRaw, &snap)

	var run struct {
		Address string `json:"address"`
	}
	if err := c.Call("terminal.run", map[string]any{
		"argv": []string{"sh", "-c", "echo ready; cat"}, "labels": map[string]string{"test": "hc"},
	}, &run); err != nil {
		t.Fatal(err)
	}
	defer c.Call("terminal.kill", map[string]any{"terminal": run.Address}, nil)

	// created event arrives
	deadline := time.After(5 * time.Second)
	for got := false; !got; {
		select {
		case f := <-ev.Frames:
			for _, line := range bytes.Split(f.Payload, []byte("\n")) {
				var e Event
				if json.Unmarshal(line, &e) == nil && e.Params.Type == "created" && e.Params.Terminal == run.Address {
					got = true
				}
			}
		case <-deadline:
			t.Fatal("no created event")
		}
	}

	s, _, err := c.Attach(run.Address, 80, 24, 100, nil)
	if err != nil {
		t.Fatal(err)
	}
	_ = s.Write([]byte("hello-echo\r"))
	var out bytes.Buffer
	deadline = time.After(5 * time.Second)
	for !bytes.Contains(out.Bytes(), []byte("hello-echo")) || !bytes.Contains(out.Bytes(), []byte("ready")) {
		select {
		case f := <-s.Frames:
			if f.Kind == KindData {
				out.Write(f.Payload)
				_ = s.Credit(len(f.Payload))
			}
		case <-deadline:
			t.Fatalf("stream: %q", out.String())
		}
	}
	_ = s.Close()
}
