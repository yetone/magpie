package agent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A state poll asks for Claude Code's, Codex's and Cline's extensions and
// the Codexes the extensions carry: home and its dot-folders are listed
// once for all of them while the request holds, and an extension
// installed after shows on the next poll.
func TestExtensionsListedOnceAPoll(t *testing.T) {
	home := t.TempDir()
	mk := func(rel string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(home, filepath.FromSlash(rel)), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	mk(".vscode/extensions/openai.chatgpt-26.1.0")
	mk(".cursor/extensions/saoudrizwan.claude-dev-3.0.0")
	mk(".config")
	mk("Documents")

	poll := func() (claude, codex, cline bool, readers int) {
		defer provider.Hold()()
		return extensionHere(home, "anthropic.claude-code"), extensionHere(home, "openai.chatgpt"),
			extensionHere(home, "saoudrizwan.claude-dev"), len(extensionCodexReaders(home))
	}
	before := extensionListings.Load()
	claude, codex, cline, readers := poll()
	if claude || !codex || !cline || readers != 1 {
		t.Fatalf("claude %v codex %v cline %v readers %d, want false true true 1", claude, codex, cline, readers)
	}
	if n := extensionListings.Load() - before; n != 1 {
		t.Fatalf("one poll listed home's extensions %d times, want 1", n)
	}

	// Claude Code's extension installed in a new editor: the next poll
	// sees it
	mk(".windsurf/extensions/anthropic.claude-code-2.0.1")
	provider.Changed()
	if claude, _, _, _ := poll(); !claude {
		t.Fatal("an extension installed after a poll not seen on the next")
	}

	// outside a hold each ask lists again: nothing is kept
	before = extensionListings.Load()
	if !extensionHere(home, "anthropic.claude-code") || len(extensionCodexReaders(home)) != 1 {
		t.Fatal("unheld asks answered wrong")
	}
	if n := extensionListings.Load() - before; n != 2 {
		t.Fatalf("unheld asks listed %d times, want 2", n)
	}
}
