package gateway

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/testenv"
)

const (
	claudeSandboxChild = "MAGPIE_GATEWAY_CLAUDE_SANDBOX_CHILD"
	claudeSandboxBin   = "MAGPIE_GATEWAY_CLAUDE_SANDBOX_BIN"
	claudeSandboxRan   = "MAGPIE_GATEWAY_CLAUDE_SANDBOX_RAN"
	claudeMachineRan   = "MAGPIE_GATEWAY_CLAUDE_MACHINE_RAN"
	claudeSibling      = "MAGPIE_GATEWAY_CLAUDE_SIBLING"
)

// A Claude Code installed on the machine's PATH is no part of the gateway
// tests' machine. In particular, finding a second, newer one makes
// claudecode.Own run the first for its version, which turned a test's fake
// runs into extra bridge runs (#8274).
func TestClaudeSandboxIgnoresMachineClaude(t *testing.T) {
	if os.Getenv(claudeSandboxChild) == "1" {
		proc.Forget()
		binary, err := claudeBinary()
		if err != nil {
			t.Fatal(err)
		}
		bin := os.Getenv(claudeSandboxBin)
		if rel, err := filepath.Rel(bin, binary.path); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			t.Fatalf("Claude Code = %s, outside the test's stand-ins in %s", binary.path, bin)
		}
		if b, err := os.ReadFile(os.Getenv(claudeSandboxRan)); err == nil && len(b) > 0 {
			t.Fatalf("the machine's Claude Code made the test stand-in run --version")
		}
		if b, err := os.ReadFile(os.Getenv(claudeMachineRan)); err == nil && len(b) > 0 {
			t.Fatalf("the test ran the machine's Claude Code")
		}
		sibling, err := proc.LookPath("r6-8274-sibling")
		if err != nil {
			t.Fatalf("the machine Claude Code's sibling disappeared from PATH: %v", err)
		}
		if sibling != os.Getenv(claudeSibling) {
			t.Fatalf("sibling = %s, want %s", sibling, os.Getenv(claudeSibling))
		}
		if out, err := proc.Command(sibling).CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "sibling" {
			t.Fatalf("sibling run = %q, %v", out, err)
		}
		return
	}

	standIns := t.TempDir()
	// claude is left to writeClaudeStandIn: on macOS StandIns runs each
	// stand-in once in the background, and that run could start after the
	// recording one was written over it, which read as a version probe.
	if err := testenv.StandIns(standIns, []string{"security", "secret-tool", "codex", "cursor-agent", "devin", "grok", "kiro-cli", "qwen"}); err != nil {
		t.Fatal(err)
	}
	standInRan := filepath.Join(t.TempDir(), "stand-in-ran")
	writeClaudeStandIn(t, standIns, standInRan)

	machine := t.TempDir()
	machineRan := filepath.Join(t.TempDir(), "machine-ran")
	writeMachineClaude(t, machine, machineRan)
	sibling := writeClaudeSibling(t, machine)
	if got := proc.ToolIn("claude", []string{machine}); got == "" {
		t.Fatal("the machine's Claude Code fixture is not on its PATH folder")
	}

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := proc.CommandContext(ctx, exe, "-test.run=^TestClaudeSandboxIgnoresMachineClaude$", "-test.count=1")
	cmd.Env = claudeSandboxEnv(map[string]string{
		"PATH":             strings.Join([]string{standIns, machine, os.Getenv("PATH")}, string(os.PathListSeparator)),
		standInsEnv:        standIns,
		claudeSandboxChild: "1",
		claudeSandboxBin:   standIns,
		claudeSandboxRan:   standInRan,
		claudeMachineRan:   machineRan,
		claudeSibling:      sibling,
	})
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("the sandbox test did not finish: %v", ctx.Err())
	}
	if err != nil {
		t.Fatalf("the sandbox test failed: %v\n%s", err, out)
	}
}

func writeClaudeSibling(t *testing.T, dir string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		path := filepath.Join(dir, "r6-8274-sibling.cmd")
		if err := os.WriteFile(path, []byte("@echo sibling\r\n@exit /b 0\r\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	path := filepath.Join(dir, "r6-8274-sibling")
	testenv.Program(t, path, "#!/bin/sh\necho sibling\n")
	return path
}

func writeClaudeStandIn(t *testing.T, dir, ran string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		body := "@echo version>>\"" + ran + "\"\r\n@exit /b 1\r\n"
		if err := os.WriteFile(filepath.Join(dir, "claude.bat"), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		return
	}
	testenv.Program(t, filepath.Join(dir, "claude"), "#!/bin/sh\nprintf version >> '"+ran+"'\nexit 1\n")
}

// writeMachineClaude is a Claude Code whose version is read where it is
// installed, as an npm, native or Homebrew install's is. It records a run
// too, so a test can prove nothing reached it.
func writeMachineClaude(t *testing.T, dir, ran string) {
	t.Helper()
	pkg := filepath.Join(dir, "node_modules", "@anthropic-ai", "claude-code")
	if err := os.MkdirAll(pkg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkg, "package.json"), []byte(`{"name":"@anthropic-ai/claude-code","version":"2.1.332"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		body := "@echo off\r\nrem \\node_modules\\@anthropic-ai\\claude-code\\bin\\claude\r\necho ran>>\"" + ran + "\"\r\n@exit /b 9\r\n"
		if err := os.WriteFile(filepath.Join(dir, "claude.cmd"), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
		return
	}
	testenv.Program(t, filepath.Join(dir, "claude"), "#!/bin/sh\n# /node_modules/@anthropic-ai/claude-code/bin/claude\nprintf ran >> '"+ran+"'\nexit 9\n")
}

func claudeSandboxEnv(overrides map[string]string) []string {
	env := make([]string, 0, len(os.Environ())+len(overrides))
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if _, replaced := overrides[k]; !replaced {
			env = append(env, kv)
		}
	}
	for k, v := range overrides {
		env = append(env, k+"="+v)
	}
	return env
}
