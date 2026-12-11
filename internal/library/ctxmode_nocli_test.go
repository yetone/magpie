package library

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/claudecode"
	"github.com/yetone/magpie/internal/testenv"
)

// ctxNoClaudeCLI makes h's Claude Code one here by its folder and an
// editor's extension alone, with no claude command (as Claude Desktop's
// Code tab leaves it on Windows), and fakes magpie's download of Claude
// Code: *got counts the downloads.
func ctxNoClaudeCLI(t *testing.T, h string) (got *int) {
	t.Helper()
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	for _, n := range []string{"claude", "claude.exe"} {
		if err := os.Remove(filepath.Join(h, "bin", n)); err != nil {
			t.Fatal(err)
		}
	}
	// a PATH not looked through before, so no earlier answer is reused
	t.Setenv("PATH", filepath.Join(h, "bin")+string(os.PathListSeparator))
	if err := os.MkdirAll(filepath.Join(h, ".vscode", "extensions", "anthropic.claude-code-2.1.0"), 0o700); err != nil {
		t.Fatal(err)
	}
	if p := claudecode.Find(); p != "" {
		t.Fatalf("the sandbox has a Claude Code: %s", p)
	}
	got = new(int)
	g := ctxGetClaude
	ctxGetClaude = func() (string, error) {
		*got++
		name := "claude"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		p := filepath.Join(claudecode.Root(), "2.1.99", name)
		testenv.Program(t, p, "#!/bin/sh\n")
		return p, nil
	}
	t.Cleanup(func() { ctxGetClaude = g })
	return got
}

// Claude Code here by its folder alone, with no claude command (Claude
// Desktop's Code tab, an editor's extension), is offered: switching it on
// downloads Claude Code for magpie once and runs its own plugin commands
// with it, which write the folder those all read. The page said none of
// the user's agents could take context-mode (jtbbtnt54249 on X, Windows).
func TestCtxModeClaudeWithNoCLIDownloadsIt(t *testing.T) {
	var h string
	var do func(string, []string) (string, error)
	var bins []string
	h, ran := ctxHome(t, "24.16.0", func(name string, args []string) (string, error) { return do(name, args) })
	do = ctxAgentsDo(t, h)
	got := ctxNoClaudeCLI(t, h)
	r := ctxRun
	ctxRun = func(bin string, env []string, args ...string) (string, error) {
		if strings.TrimSuffix(filepath.Base(bin), ".exe") == "claude" {
			bins = append(bins, bin)
		}
		return r(bin, env, args...)
	}

	a, ok := ctxAgentOf(ReadCtxMode(), "claude")
	if !ok || !a.Get || a.NoCLI || a.WSL != "" || a.On {
		t.Fatalf("Claude Code with no claude command: listed %v, %+v; want offered, to be downloaded", ok, a)
	}
	if *got != 0 {
		t.Fatalf("reading the page downloaded Claude Code")
	}
	v, err := SetCtxMode("claude", true)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"claude plugin marketplace add mksglu/context-mode", "claude plugin install context-mode@context-mode"}; !slices.Equal(*ran, want) {
		t.Errorf("ran %q, want %q", *ran, want)
	}
	if a, _ := ctxAgentOf(v, "claude"); !a.On || a.Get {
		t.Errorf("after on: %+v, want on with the download here", a)
	}
	*ran = nil
	if _, err := SetCtxMode("claude", false); err != nil {
		t.Fatal(err)
	}
	if want := []string{"claude plugin uninstall context-mode@context-mode"}; !slices.Equal(*ran, want) {
		t.Errorf("off ran %q, want %q", *ran, want)
	}
	if *got != 1 {
		t.Errorf("Claude Code downloaded %d times, want once: off runs the copy on and left", *got)
	}
	for _, b := range bins {
		if !strings.HasPrefix(b, claudecode.Root()) {
			t.Errorf("ran %s, not the Claude Code magpie downloaded", b)
		}
	}
}

// An agent in WSL and one whose folder is here with no command to install
// context-mode with are listed, each with why, and not switched: the page
// said none of the user's agents could take it, with no reason.
func TestCtxModeSaysWhyAnAgentCantTakeIt(t *testing.T) {
	var h string
	var do func(string, []string) (string, error)
	h, ran := ctxHome(t, "24.16.0", func(name string, args []string) (string, error) { return do(name, args) })
	do = ctxAgentsDo(t, h)
	for _, n := range []string{"zcode", "zcode.exe"} {
		if err := os.Remove(filepath.Join(h, "bin", n)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", filepath.Join(h, "bin")+string(os.PathListSeparator))
	det := detected
	detected = func() []*agent.Agent {
		return append(det(), &agent.Agent{ID: "claude@wsl:Ubuntu", Name: "Claude Code", WSL: "Ubuntu", Dir: filepath.Join(h, "wsl", ".claude")})
	}
	t.Cleanup(func() { detected = det })

	v := ReadCtxMode()
	if a, ok := ctxAgentOf(v, "claude@wsl:Ubuntu"); !ok || a.WSL != "Ubuntu" || a.On || a.Get {
		t.Errorf("Claude Code in WSL: listed %v, %+v", ok, a)
	}
	if a, ok := ctxAgentOf(v, "zcode"); !ok || !a.NoCLI || a.On {
		t.Errorf("ZCode with no zcode command: listed %v, %+v, want listed as without it", ok, a)
	}
	if a, _ := ctxAgentOf(v, "claude"); a.WSL != "" || a.NoCLI || a.Get {
		t.Errorf("this computer's Claude Code, with its command: %+v", a)
	}
	for id, want := range map[string]string{"claude@wsl:Ubuntu": "WSL Ubuntu", "zcode": "isn't on this computer"} {
		if _, err := SetCtxMode(id, true); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("on for %s: %v, want an error saying %q", id, err, want)
		}
	}
	if len(*ran) != 0 {
		t.Errorf("ran %q", *ran)
	}
}
