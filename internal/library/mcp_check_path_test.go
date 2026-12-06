package library

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/testenv"
)

// #2685: a bare npx the check's PATH lacks is the one a terminal would run
// (proc.FindTool, the folders a user's tools are installed in, fnm's
// Nodes on Windows among them), and its folder goes on the child's PATH,
// where the node it runs by name is. A path, and a name PATH has, are
// started as they are.
func TestStdioProgramFindsWhatPathLacks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PATH", t.TempDir())
	proc.Forget()
	bin := filepath.Join(home, ".local", "bin")
	name := "magpie-fake-npx"
	file := name
	if runtime.GOOS == "windows" {
		file += ".cmd"
	}
	testenv.Program(t, filepath.Join(bin, file), "#!/bin/sh\necho hi\n")
	prog, found := stdioProgram(name)
	if !strings.EqualFold(prog, filepath.Join(bin, file)) || !strings.EqualFold(found, bin) {
		t.Fatalf("stdioProgram(%q) = %q, %q; want %q found in %q", name, prog, found, filepath.Join(bin, file), bin)
	}
	abs := filepath.Join(home, "elsewhere", file)
	if prog, found := stdioProgram(abs); prog != abs || found != "" {
		t.Fatalf("a path: stdioProgram = %q, %q; want it as it is", prog, found)
	}
	if prog, found := stdioProgram("magpie-no-such-tool"); prog != "magpie-no-such-tool" || found != "" {
		t.Fatalf("nowhere: stdioProgram = %q, %q; want the name, for notfound", prog, found)
	}
	t.Setenv("PATH", bin)
	proc.Forget()
	if prog, found := stdioProgram(name); prog != name || found != "" {
		t.Fatalf("on PATH: stdioProgram = %q, %q; want the name as it is", prog, found)
	}
}

func TestWithPath(t *testing.T) {
	sep := string(os.PathListSeparator)
	key := "PATH"
	if runtime.GOOS == "windows" {
		key = "Path" // as os.Environ spells it there
	}
	got := withPath([]string{"A=1", key + "=x" + sep + "y"}, "z")
	if want := []string{"A=1", key + "=x" + sep + "y" + sep + "z"}; !slices.Equal(got, want) {
		t.Fatalf("withPath = %q, want %q", got, want)
	}
	if got := withPath([]string{"A=1"}, "z"); !slices.Equal(got, []string{"A=1", "PATH=z"}) {
		t.Fatalf("no PATH: withPath = %q", got)
	}
}

// An MCP server whose command is claude (claude mcp serve) is started as
// Claude Code, not as Claude Desktop's claude.exe in a folder before it
// on PATH, which is another app of the same name (czr on Discord).
func TestStdioProgramPassesOverClaudeDesktop(t *testing.T) {
	file := "claude"
	if runtime.GOOS == "windows" {
		file = "claude.exe"
	}
	root := t.TempDir()
	app := filepath.Join(root, "AnthropicClaude", "app-18.35363.2")
	code := filepath.Join(root, "code", "bin")
	testenv.Program(t, filepath.Join(app, file), "#!/bin/sh\necho desktop\n")
	if err := os.MkdirAll(filepath.Join(app, "resources"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(app, "resources", "app.asar"), []byte("asar"), 0o644); err != nil {
		t.Fatal(err)
	}
	testenv.Program(t, filepath.Join(code, file), "#!/bin/sh\necho code\n")
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	t.Setenv("PATH", app+string(os.PathListSeparator)+code)
	proc.Forget()
	t.Cleanup(proc.Forget)
	if prog, _ := stdioProgram("claude"); !strings.EqualFold(prog, filepath.Join(code, file)) {
		t.Fatalf("stdioProgram(claude) = %q, want Claude Code's %q", prog, filepath.Join(code, file))
	}
}
