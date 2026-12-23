//go:build !windows

package gateway

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A named pipe in the project folder is no file to a page: files.read and a
// tool's $file answer at once, and neither opens it, which would wait for a
// writer and hold the request for good.
func TestArtifactFilesNeverOpenAPipe(t *testing.T) {
	h := artifacts(t)
	proj := t.TempDir()
	pipe := filepath.Join(proj, "pipe.txt")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Skip(err)
	}
	// a writer lets an open that did wait go, so nothing outlives the test
	t.Cleanup(func() {
		if w, err := os.OpenFile(pipe, os.O_RDWR|syscall.O_NONBLOCK, 0); err == nil {
			w.Close()
		}
	})
	f := &fakeHub{
		on:      true,
		servers: map[string][]HubServer{"": {{Name: "github"}}},
		tools:   map[string][]HubTool{"": {{Server: "github", Tool: "upload", Spec: hubSpec("upload")}}},
	}
	withHub(t, f)
	id := publishFor(t, h, map[string]any{
		"files": map[string]any{"project": proj},
		"mcp":   map[string]any{"servers": []any{map[string]any{"server": "github", "tools": []string{"upload"}}}},
	})
	tok := shellTokenOf(t, h, id)
	within := func(what string, want int, call func() int) {
		t.Helper()
		got := make(chan int, 1)
		go func() { got <- call() }()
		select {
		case code := <-got:
			if code != want {
				t.Errorf("%s: %d, want %d", what, code, want)
			}
		case <-time.After(20 * time.Second):
			t.Errorf("%s waits for the pipe's writer", what)
		}
	}
	within("files.read", 404, func() int {
		return pageFilesCall(h, id, map[string]any{"t": tok, "op": "read", "path": "pipe.txt"}).Code
	})
	within("a tool's $file", 400, func() int {
		code, _, _ := pageMCPCall(h, id, map[string]any{"t": tok, "op": "call", "server": "github", "tool": "upload", "files": true,
			"input": map[string]any{"a": map[string]any{"$file": map[string]any{"path": "pipe.txt"}}}})
		return code
	})
}

// Nor is one a page to publish: naming it answers at once.
func TestArtifactPublishNeverOpensAPipe(t *testing.T) {
	h := artifacts(t)
	pipe := filepath.Join(t.TempDir(), "pipe.html")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() {
		if w, err := os.OpenFile(pipe, os.O_RDWR|syscall.O_NONBLOCK, 0); err == nil {
			w.Close()
		}
	})
	for _, args := range []map[string]any{
		{"file_path": pipe},
		{"html": "<title>Hi</title><p>x", "files": map[string]any{"a.txt": pipe}},
	} {
		got := make(chan bool, 1)
		go func() {
			_, isErr := artifactsCall(t, h, artifactPublishTool, args)
			got <- isErr
		}()
		select {
		case isErr := <-got:
			if !isErr {
				t.Errorf("%v: a pipe was published", args)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("%v waits for the pipe's writer", args)
		}
	}
}
