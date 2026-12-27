package proc

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// Names that end a '…' string in one shell or another, or the paste.
var shellBreaks = []string{
	"/w/app", "it's", `a\`, `a\\`, `\'`, `a\'; echo RAN #`, `a\\'; echo RAN #`, `a'; echo RAN; '`,
	"$(echo RAN)`echo RAN`$HOME!!", `say "hi"`, "two\nlines\n", "", "a\x03echo RAN\rb", "x\x1b[201~\recho RAN\r", "tab\there\x7f", "文件夹 é",
}

func TestShellQuote(t *testing.T) {
	for in, want := range map[string]string{
		"/w/my app": `'/w/my app'`,
		"it's":      `'it'\''s'`,
		`a\'; ls #`: `'a'\\''\''; ls #'`,
		"":          `''`,
		"a\nb":      "'a\nb'",
		"a\x03b":    `'a'"$(printf '\003')"'b'`,
	} {
		if got := ShellQuote(in); got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
	}
	for _, in := range shellBreaks {
		if strings.ContainsFunc(ShellQuote(in), func(r rune) bool { return r != '\n' && r < ' ' || r == 0x7f }) {
			t.Errorf("%q: a control character is pasted as it is", in)
		}
	}
}

// Each shell there is here reads every name back as it is, and runs none
// of it.
func TestShellQuoteInShells(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("PowerShellQuote is Windows'")
	}
	line := "printf '%s|'"
	for _, in := range shellBreaks {
		line += " " + ShellQuote(in)
	}
	n := 0
	for _, sh := range []string{"sh", "bash", "zsh", "dash", "ksh", "fish"} {
		bin, err := exec.LookPath(sh)
		if err != nil {
			continue
		}
		cmd := exec.Command(bin, "-c", line)
		cmd.Env = []string{"HOME=" + t.TempDir(), "PATH=/usr/bin:/bin"}
		out, err := cmd.Output()
		if want := strings.Join(shellBreaks, "|") + "|"; err != nil || string(out) != want {
			t.Errorf("%s says (%v)\n%q\nwant\n%q", sh, err, out, want)
		}
		t.Log(bin)
		n++
	}
	if n == 0 {
		t.Fatal("no shell to try")
	}
}

// A line the user pastes into a shell of their own, which may be fish, is
// quoted by ShellQuote; the files here write for sh alone.
func TestShellIsQuotedInOnePlace(t *testing.T) {
	forSh := []string{
		"internal/agent/agy.go",                // the function in a POSIX shell's profile; fish has its own
		"internal/agent/plugged_launch.go",     // the same; its launch line is ShellQuote's
		"internal/agent/wslrelay.go",           // a script run by sh
		"internal/agent/claude_statusline.go",  // a command Claude Code runs with sh
		"internal/fasttools/plugin.go",         // a hook
		"internal/library/plugin.go",           // a hook agy runs with sh -c
		"internal/library/plugin_env.go",       // a hook's line, read back as it was written
		"internal/library/plugin_hook_args.go", // a hook's own args, read back the same way
		"internal/library/mcp_wsl.go",          // run by /bin/sh -c
		"internal/library/rtk_wsl.go",          // the same
		"internal/update/launcher.go",          // a #!/bin/sh script
		"internal/desktopiso/desktopiso.go",    // a #!/bin/sh script
		"internal/update/admin.go",             // scripts run by sh
		"internal/sessions/sessions.go",        // what a converted session's agent ran
		"internal/proc/shquote.go",
	}
	root, _ := filepath.Abs(filepath.Join("..", ".."))
	n := 0
	var had []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" || d.Name() == "third_party") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		n++
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		for i, line := range strings.Split(string(b), "\n") {
			if !strings.Contains(line, "`'\\''`") {
				continue
			}
			if had = append(had, rel); !slices.Contains(forSh, rel) {
				t.Errorf("%s:%d quotes for a shell by hand, which fish reads otherwise; use proc.ShellQuote: %s", rel, i+1, strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil || n < 1000 {
		t.Fatalf("%d files read: %v", n, err)
	}
	for _, f := range forSh[:len(forSh)-1] {
		if !slices.Contains(had, f) {
			t.Errorf("%s quotes nothing by hand now: take it off the list", f)
		}
	}
}
