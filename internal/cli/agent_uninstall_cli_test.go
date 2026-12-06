package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// `magpie agents uninstall --help` prints its usage, and a flag it doesn't
// know is refused, never taken for the agent (#1457's rule).
func TestAgentUninstallArgs(t *testing.T) {
	for _, args := range [][]string{
		{"agents", "uninstall", "--help"},
		{"agents", "uninstall", "gemini", "-h"},
		{"agent", "uninstall", "--help"},
	} {
		if !helpAsked(args) {
			t.Errorf("%q: no help asked", args)
		}
		if got := helpFor(args); got != agentUninstallUsage {
			t.Errorf("%q: help %q", args, got)
		}
	}
	if !strings.Contains(usage, "magpie agents uninstall <agent>") {
		t.Error("magpie's usage doesn't name it")
	}
	for _, args := range [][]string{{"--force"}, {"gemini", "--purge"}, {"-x", "gemini"}} {
		var out bytes.Buffer
		if err := agentUninstallTo(&out, strings.NewReader("y\n"), args); err == nil || !strings.Contains(err.Error(), "unknown flag") {
			t.Errorf("%q: %v", args, err)
		}
	}
	var out bytes.Buffer
	if err := agentUninstallTo(&out, strings.NewReader(""), nil); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
		t.Errorf("no agent: %v", err)
	}
	if err := agentUninstallTo(&out, strings.NewReader(""), []string{"gemini", "codex"}); err == nil || !strings.Contains(err.Error(), "one agent") {
		t.Errorf("two agents: %v", err)
	}
	if err := agentUninstallTo(&out, strings.NewReader(""), []string{"no-such-agent"}); err == nil {
		t.Error("an unknown agent")
	}
}

// The whole command with a fake npm on PATH in a sandbox HOME: asked
// first, a no leaves everything, and --yes runs npm's uninstall in the
// prefix the CLI is in. Nothing real is uninstalled.
func TestAgentUninstallRunsTheManager(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script as npm")
	}
	tmp, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", filepath.Join(tmp, "home"))
	if err := os.MkdirAll(filepath.Join(tmp, "home"), 0o700); err != nil {
		t.Fatal(err)
	}
	prefix := filepath.Join(tmp, "node")
	ran := filepath.Join(tmp, "ran")
	js := filepath.Join(prefix, "lib/node_modules/@google/gemini-cli/bundle/gemini.js")
	bin := filepath.Join(prefix, "bin/gemini")
	write := func(p, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(js, "#!/bin/sh\necho 0.60.0\n")
	// npm's uninstall: what it was asked, and its link gone
	write(filepath.Join(prefix, "bin/npm"), "#!/bin/sh\necho \"$@\" > '"+ran+"'\nrm -f '"+bin+"'\necho 'removed 1 package'\n")
	if err := os.Symlink("../lib/node_modules/@google/gemini-cli/bundle/gemini.js", bin); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", filepath.Join(prefix, "bin")+string(os.PathListSeparator)+"/bin"+string(os.PathListSeparator)+"/usr/bin")

	var out bytes.Buffer
	err := agentUninstallTo(&out, strings.NewReader("n\n"), []string{"gemini"})
	if err == nil || !strings.Contains(out.String(), "This runs: npm uninstall -g --prefix "+prefix+" @google/gemini-cli") {
		t.Fatalf("asked: %v\n%s", err, out.String())
	}
	if _, err := os.Stat(ran); err == nil {
		t.Fatal("npm ran after a no")
	}
	out.Reset()
	if err := agentUninstallTo(&out, strings.NewReader(""), []string{"gemini", "--yes"}); err != nil {
		t.Fatalf("--yes: %v\n%s", err, out.String())
	}
	b, _ := os.ReadFile(ran)
	if got := strings.TrimSpace(string(b)); got != "uninstall -g --prefix "+prefix+" @google/gemini-cli" {
		t.Errorf("npm was asked %q", got)
	}
	if !strings.Contains(out.String(), "Uninstalled Gemini CLI") {
		t.Errorf("said %q", out.String())
	}
	if _, err := os.Stat(js); err != nil {
		t.Errorf("magpie removed a file itself: %v", err)
	}
}
