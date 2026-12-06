package library

import (
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/testenv"
)

// A bili of another tool's is no bili of billion-context's: bilibili-cli
// installs one named bili, and its `plugin list` answered "No such command
// 'plugin'" where the card read which agents have billion-context (0.1.3960).
// The documented global install's bili, in ~/.local/bin, is the one taken.
func TestBiliPathSkipsAnotherToolsBili(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake bilis are shell scripts")
	}
	h := sandbox(t)
	testenv.Program(t, filepath.Join(h, "bin", "bili"), "#!/bin/sh\necho 'bili, version 0.6.2'\n")
	global := filepath.Join(h, ".local", "bin", "bili")
	testenv.Program(t, global, "#!/bin/sh\necho '0.1.215 (4d2382bd5)'\n")
	proc.Forget()
	if got := biliPath(); got != global {
		t.Fatalf("biliPath = %q, want the global install's %q", got, global)
	}
}

// With no bili of billion-context's, the page has no bili at all: another
// tool's bili is never run for the plugin list.
func TestBiliPathRejectsAnotherToolsBili(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake bili is a shell script")
	}
	h := sandbox(t)
	testenv.Program(t, filepath.Join(h, "bin", "bili"), "#!/bin/sh\necho 'bili, version 0.6.2'\n")
	proc.Forget()
	if got := biliPath(); got != "" {
		t.Fatalf("biliPath = %q, want none", got)
	}
}

// ReadBili reads the plugin list of the bili that is billion-context's,
// not of the one first on PATH.
func TestReadBiliUsesTheBiliOfBillionContext(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake bilis are shell scripts")
	}
	h := sandbox(t)
	testenv.Program(t, filepath.Join(h, "bin", "bili"), `#!/bin/sh
case "$1 $2" in
  "plugin list") echo "Usage: bili [OPTIONS] COMMAND [ARGS]..."; exit 2 ;;
  *) echo "bili, version 0.6.2" ;;
esac
`)
	global := filepath.Join(h, ".local", "bin", "bili")
	testenv.Program(t, global, `#!/bin/sh
case "$1 $2" in
  "--version ") echo "0.1.215 (4d2382bd5)" ;;
  "plugin list") printf 'agent     status              version   updates via\npi        installed (0.1.215) 0.1.215   npm\n' ;;
  *) echo "unknown: $*" >&2; exit 2 ;;
esac
`)
	proc.Forget()
	v := ReadBili()
	if v.Path != global || v.ListErr != "" {
		t.Fatalf("path %q, listErr %q, want the global install's and none", v.Path, v.ListErr)
	}
	if !slices.ContainsFunc(v.Agents, func(a BiliAgent) bool { return a.ID == "pi" && a.On }) {
		t.Fatalf("agents %+v, want pi on", v.Agents)
	}
}

// A bili whose --version fails is unknown: with no other bili of
// billion-context's it is kept, so the card says what went wrong rather
// than offering bili's install over it. A bili that answers as bili's
// still comes first, and another tool's is still passed over.
func TestBiliPathKeepsABiliThatFailedToAnswer(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake bilis are shell scripts")
	}
	h := sandbox(t)
	foreign := filepath.Join(h, "bin", "bili")
	testenv.Program(t, foreign, "#!/bin/sh\necho 'bili, version 0.6.2'\n")
	broken := filepath.Join(h, ".local", "bin", "bili")
	testenv.Program(t, broken, "#!/bin/sh\necho 'node: not found' >&2\nexit 127\n")
	proc.Forget()
	if got := biliPath(); got != broken {
		t.Fatalf("biliPath = %q, want the bili that failed to answer, %q", got, broken)
	}
}
