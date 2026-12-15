package gateway

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/claudecode"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/testenv"
)

// claudeFindShipped is claudeFind as magpie ships it, before TestMain
// stands in for it.
var claudeFindShipped = claudeFind

// The bridge's runs start a Claude Code that loads the helper's tap, which
// a reply's stream and auto mode's review (safeguard_results) come back
// through: 時壹 on Discord ran their own Claude Code, which had updated
// itself to 2.1.347 and loads no tap, so Claude Code as the client found
// no review in the subscription's replies and said "Auto mode server:
// Disabled (no result came back)". Magpie's download, 2.1.337, runs in
// its place.
func TestClaudeRunsStartAClaudeCodeThatLoadsTheTap(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell scripts stand in for Claude Code")
	}
	home := t.TempDir()
	testenv.SetHome(t, home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("DISABLE_AUTOUPDATER", "")

	// the user's own, as Claude Code's installer keeps it, on PATH
	mine := filepath.Join(home, ".local", "share", "claude", "versions", "2.1.347")
	write := func(p, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// 2.1.347 says its version whatever BUN_OPTIONS preloads (#9445)
	write(mine, "#!/bin/sh\necho 2.1.347 '(Claude Code)'\n")
	bin := t.TempDir()
	if err := os.Symlink(mine, filepath.Join(bin, "claude")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin"+string(os.PathListSeparator)+"/bin")
	proc.Forget()
	t.Cleanup(proc.Forget)
	// magpie's download, 2.1.337, runs only the script BUN_OPTIONS
	// preloads, as the real one does with the probe's
	dl := filepath.Join(claudecode.Root(), "2.1.337", "claude")
	write(dl, "#!/bin/sh\n"+
		"case \"$BUN_OPTIONS\" in *--preload*) sed -n 's/^console.log(\"\\(.*\\)\");$/\\1/p' \"${BUN_OPTIONS##*--preload }\"; exit 0;; esac\n"+
		"echo 2.1.337 '(Claude Code)'\n")
	t.Cleanup(func() { _ = claudecode.Remove() })

	was := claudeFind
	claudeFind = claudeFindShipped
	t.Cleanup(func() { claudeFind = was })
	cli, err := claudeBinary()
	if err != nil {
		t.Fatal(err)
	}
	if cli.path != dl {
		t.Errorf("the runs start %q; want magpie's download %q, which loads the tap (the user's own is %q)", cli.path, dl, mine)
	}
}
