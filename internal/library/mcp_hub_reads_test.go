package library

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"testing"
)

// The gateway asks whether the hub is on, and notes each server's card,
// on every call through the hub. Each read the whole library.json: a
// live magpie allocated 128 MB reading it in 35 minutes, nearly all of
// it for these two. An unchanged file and an unchanged card read nothing
// of the library; a change to either is still seen.
func TestHubAsksReadLibraryOncePerChange(t *testing.T) {
	hubSandbox(t)
	l := Library{MCPHub: true}
	for i := range 300 {
		l.MCP = append(l.MCP, &Server{Name: fmt.Sprintf("server-%03d", i), Transport: "http", URL: fmt.Sprintf("https://example.invalid/mcp/%d", i), Agents: []string{"codex", "claude"}})
	}
	if err := l.save(); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path())
	if err != nil {
		t.Fatal(err)
	}
	s := l.MCP[7]
	says := serverSays{Title: "Seven", Says: "the seventh server"}
	ts := []map[string]json.RawMessage{
		{"name": json.RawMessage(`"search"`), "description": json.RawMessage(`"Search the web"`)},
		{"name": json.RawMessage(`"fetch"`), "description": json.RawMessage(`"Fetch a page"`)},
	}
	if !(theHub{}).On() {
		t.Fatal("hub off")
	}
	noteCard(s, says, ts)

	const n = 20
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for range n {
		if !(theHub{}).On() {
			t.Fatal("hub off")
		}
		noteCard(s, says, ts)
	}
	runtime.ReadMemStats(&after)
	per := (after.TotalAlloc - before.TotalAlloc) / n
	t.Logf("a %d-byte library.json: %d bytes a call", fi.Size(), per)
	if per > uint64(fi.Size())/4 {
		t.Errorf("asking whether the hub is on and noting an unchanged card allocated %d bytes a call, for a %d-byte library.json", per, fi.Size())
	}

	// a card that changed is written, and the library read for it
	ts = append(ts, map[string]json.RawMessage{"name": json.RawMessage(`"crawl"`)})
	noteCard(s, says, ts)
	if c := cardOf(s); c == nil || len(c.Tools) != 3 || c.Tools[2].Name != "crawl" {
		t.Errorf("changed card = %+v", c)
	}
	// and the hub turned off is seen at once
	l.MCPHub = false
	if err := l.save(); err != nil {
		t.Fatal(err)
	}
	if (theHub{}).On() {
		t.Error("hub still on after it was turned off")
	}
	l.MCPHub = true
	if err := l.save(); err != nil {
		t.Fatal(err)
	}
	if !(theHub{}).On() {
		t.Error("hub still off after it was turned on")
	}
}
