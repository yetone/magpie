package provider

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Two Codex windows each send their own X-Codex-Window-Id. Taken as part
// of Codex's shape, every request of one after the other's read, marshalled
// and synced client-shapes.json again (#3394).
func TestClientShapeWrittenOnceForTwoWindows(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	clientShapes.Lock()
	clientShapes.written = nil
	clientShapes.Unlock()
	window := func(id, ua string) http.Header {
		return http.Header{
			"User-Agent":              {ua},
			"Originator":              {"codex_exec"},
			"X-Codex-Window-Id":       {id},
			"X-Stainless-Retry-Count": {"0"},
		}
	}
	// and the client_metadata of each one's body, which names its own
	// session and window
	meta := func(id string) []byte {
		return []byte(`{"session_id":"` + id + `","x-codex-window-id":"` + id + `:0","x-codex-installation-id":"inst-1"}`)
	}
	const ua = "codex_exec/0.162.1 (Mac OS 26.2.0; arm64) kitty"
	SawClient(ClientCodex, window("a:0", ua), meta("a"))
	if clientShape(ClientCodex).Get("Originator") != "codex_exec" || codexMetadata()["x-codex-installation-id"] == nil {
		t.Fatal("Codex's shape was not kept")
	}
	if err := os.Remove(clientShapesPath()); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		SawClient(ClientCodex, window("b:0", ua), meta("b"))
		SawClient(ClientCodex, window("a:0", ua), meta("a"))
		// a request that went on to Chat Completions, with no body's
		SawClient(ClientCodex, window("c:0", ua), nil)
	}
	if _, err := os.Stat(clientShapesPath()); err == nil {
		t.Fatal("client-shapes.json was written again for another window's request")
	}
	SawClient(ClientCodex, window("b:0", "codex_exec/0.163.0 (Mac OS 26.2.0; arm64) kitty"), nil)
	if got := clientShape(ClientCodex).Get("User-Agent"); got != "codex_exec/0.163.0 (Mac OS 26.2.0; arm64) kitty" {
		t.Fatalf("a new Codex version's User-Agent was not kept: %q", got)
	}
	// a new version's request to Chat Completions keeps the
	// client_metadata of the last Responses body
	SawClient(ClientCodex, window("d:0", "codex_exec/0.164.0 (Mac OS 26.2.0; arm64) kitty"), meta("d"))
	SawClient(ClientCodex, window("d:0", "codex_exec/0.165.0 (Mac OS 26.2.0; arm64) kitty"), nil)
	if string(codexMetadata()["x-codex-installation-id"]) != `"inst-1"` || clientShape(ClientCodex).Get("User-Agent") != "codex_exec/0.165.0 (Mac OS 26.2.0; arm64) kitty" {
		t.Fatalf("client_metadata was lost with a request that had none: %v", codexMetadata())
	}
}

// /api/providers asks the shape of every relay it lists: the file is
// parsed once until it changes, and what a caller does to its copy is
// not what the next one gets.
func TestClientShapeParsedOnceUntilWritten(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	clientShapes.Lock()
	clientShapes.written = nil
	clientShapes.Unlock()
	SawClient(ClientClaudeCode, http.Header{"User-Agent": {"claude-cli/2.1.0 (external, cli)"}}, nil)
	clientShape(ClientClaudeCode)
	parses := shapeParses.Load()
	for range 30 {
		h := clientShape(ClientClaudeCode)
		if h.Get("User-Agent") != "claude-cli/2.1.0 (external, cli)" {
			t.Fatalf("shape read back as %v", h)
		}
		h.Set("User-Agent", "changed")
	}
	if n := shapeParses.Load() - parses; n != 0 {
		t.Fatalf("30 asks parsed the file %d times, want 0", n)
	}
	SawClient(ClientClaudeCode, http.Header{"User-Agent": {"claude-cli/2.2.0 (external, cli)"}}, nil)
	if got := clientShape(ClientClaudeCode).Get("User-Agent"); got != "claude-cli/2.2.0 (external, cli)" {
		t.Fatalf("after a write: %q", got)
	}
}

// Two computers on two Claude Code versions using one gateway (a `magpie
// serve` on 0.0.0.0) differ in their User-Agent, so each request after the
// other's wrote client-shapes.json, fsynced and renamed, again: 627 times
// a minute at 20 requests a second (abcd___1 on Discord, 303 GB written in
// 17 days). What is noted waits clientShapesWindow, this process reads it
// meanwhile, and FlushClientShapes writes it, over the file's other
// clients only.
func TestClientShapesWrittenBehind(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if clientShapesWindow < time.Minute {
		t.Fatalf("client-shapes.json written every %v while two versions alternate", clientShapesWindow)
	}
	clientShapes.Lock()
	clientShapes.written = nil
	clientShapes.Unlock()
	was := clientShapesFlushAfter
	clientShapesFlushAfter = clientShapesWindow // as outside a test binary
	t.Cleanup(func() { FlushClientShapes(); clientShapesFlushAfter = was })
	// another client's, in the file already
	if err := os.MkdirAll(filepath.Dir(clientShapesPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(clientShapesPath(), []byte(`{"codex":{"User-Agent":["codex_exec/0.162.1"]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(clientShapesPath())
	cc := func(v string) http.Header {
		return http.Header{"User-Agent": {"claude-cli/" + v + " (external, cli)"}, "X-App": {"cli"}}
	}
	for i := range 100 {
		v := "2.1.0"
		if i%2 == 1 {
			v = "2.2.0"
		}
		SawClient(ClientClaudeCode, cc(v), nil)
		if got := clientShape(ClientClaudeCode).Get("User-Agent"); got != "claude-cli/"+v+" (external, cli)" {
			t.Fatalf("request %d: this process reads %q, not the shape just noted", i, got)
		}
	}
	if b, _ := os.ReadFile(clientShapesPath()); string(b) != string(before) {
		t.Fatalf("client-shapes.json written within the window:\n%s", b)
	}
	FlushClientShapes()
	b, err := os.ReadFile(clientShapesPath())
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]http.Header
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if m[ClientClaudeCode].Get("User-Agent") != "claude-cli/2.2.0 (external, cli)" || m[ClientCodex].Get("User-Agent") != "codex_exec/0.162.1" {
		t.Fatalf("after the flush the file is %s", b)
	}
	FlushClientShapes() // nothing waits: not written again
	if b2, _ := os.ReadFile(clientShapesPath()); string(b2) != string(b) {
		t.Fatal("written again with nothing waiting")
	}
}
