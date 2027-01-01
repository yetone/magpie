package agent

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// An update of the Codex app leaves the folder of the codex.exe before it:
// the newest is the one that runs (#11950).
func TestCodexAppCopyIsTheNewest(t *testing.T) {
	local := t.TempDir()
	if got := codexAppCopy(local); got != "" {
		t.Fatalf("with no app: %q", got)
	}
	if got := codexAppCopy(""); got != "" {
		t.Fatalf("with no LOCALAPPDATA: %q", got)
	}
	bin := filepath.Join(local, "OpenAI", "Codex", "bin")
	put := func(hash string, age time.Duration) string {
		p := filepath.Join(bin, hash, "codex.exe")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
		return p
	}
	put("aaaa", 48*time.Hour)
	want := put("bbbb", time.Hour)
	put("cccc", 24*time.Hour)
	// a folder being filled has no codex.exe yet
	if err := os.MkdirAll(filepath.Join(bin, "dddd"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := codexAppCopy(local); got != want {
		t.Fatalf("got %q, want the newest %q", got, want)
	}
}

func TestCodexInBundle(t *testing.T) {
	bundle := filepath.Join(t.TempDir(), "ChatGPT.app")
	if got := codexInBundle(bundle); got != "" {
		t.Fatalf("a bundle without codex: %q", got)
	}
	want := filepath.Join(bundle, "Contents", "Resources", "codex-cli", "bin", "codex")
	if err := os.MkdirAll(filepath.Dir(want), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(want, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := codexInBundle(bundle); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
