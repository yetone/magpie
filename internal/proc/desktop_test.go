package proc

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// claudeName is claude's program name on this system: claude.exe, a file
// Windows runs by its extension, or claude with the execute bit.
func claudeName() string {
	if runtime.GOOS == "windows" {
		return "claude.exe"
	}
	return "claude"
}

func writeProgram(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// claudeDesktopAt lays out Claude Desktop's Windows install under root as
// Squirrel makes it (%LOCALAPPDATA%\AnthropicClaude, read from a real
// 18.35363.2 install): the stub and Update.exe, and app-<version> with
// the app's claude.exe and resources\app.asar. It is the app's folder and
// the stub's.
func claudeDesktopAt(t *testing.T, root string) (app, stub string) {
	t.Helper()
	stub = filepath.Join(root, "AnthropicClaude")
	app = filepath.Join(stub, "app-18.35363.2")
	writeProgram(t, filepath.Join(app, claudeName()))
	writeProgram(t, filepath.Join(app, "resources", "app.asar"))
	writeProgram(t, filepath.Join(app, "squirrel.exe"))
	writeProgram(t, filepath.Join(stub, claudeName()))
	writeProgram(t, filepath.Join(stub, "Update.exe"))
	return app, stub
}

// Claude Desktop's claude.exe, a folder of its first on PATH, is never
// what claude is looked up as: every lookup passes over it, to Claude
// Code's in a folder after it. Before, LookPath gave the app's, and Send
// to Claude Code started a second Claude Desktop, which quit on the
// first one's lock in three seconds and left Chromium's log as the
// reason on the card (czr on Discord).
func TestClaudeDesktopPassedOver(t *testing.T) {
	root := t.TempDir()
	app, stub := claudeDesktopAt(t, root)
	code := filepath.Join(root, "Users", "u", ".local", "bin")
	writeProgram(t, filepath.Join(code, claudeName()))
	want := filepath.Join(code, claudeName())
	t.Setenv("PATH", strings.Join([]string{app, stub, code}, string(os.PathListSeparator)))
	Forget()
	t.Cleanup(Forget)
	if got, err := LookPath("claude"); err != nil || got != want {
		t.Errorf("LookPath(claude) = %q, %v, want Claude Code's %q", got, err, want)
	}
	if got := FindTool("claude"); got != want {
		t.Errorf("FindTool(claude) = %q, want %q", got, want)
	}
	if got := FindTools("claude"); !slices.Equal(got, []string{want}) {
		t.Errorf("FindTools(claude) = %q, want only %q", got, want)
	}
	if got := ToolIn("claude", []string{app, stub, code}); got != want {
		t.Errorf("ToolIn(claude) = %q, want %q", got, want)
	}
	// a PATH folder that doesn't answer: the others are looked in one by one
	if got, err := lookIn("claude", []string{app, stub, code}); err != nil || got != want {
		t.Errorf("lookIn(claude) = %q, %v, want %q", got, err, want)
	}

	// with no Claude Code, claude isn't found at all
	t.Setenv("PATH", strings.Join([]string{app, stub}, string(os.PathListSeparator)))
	Forget()
	if got, err := LookPath("claude"); err == nil {
		t.Errorf("LookPath(claude) with Claude Desktop alone = %q", got)
	}
	// another command in the app's folder is found as it was
	writeProgram(t, filepath.Join(app, filepath.Base(strings.Replace(claudeName(), "claude", "squirrel2", 1))))
	Forget()
	if got, err := LookPath("squirrel2"); err != nil || filepath.Dir(got) != app {
		t.Errorf("LookPath(squirrel2) = %q, %v", got, err)
	}
}

// Claude Desktop is told by where its claude.exe is, not by its name:
// Claude Code's own claude.exe, by the native installer, npm or a
// folder named like the app's, is Claude Code.
func TestClaudeDesktop(t *testing.T) {
	root := t.TempDir()
	app, stub := claudeDesktopAt(t, root)
	plain := filepath.Join(root, "bin", "claude.exe")
	writeProgram(t, plain)
	npm := filepath.Join(root, "npm", "node_modules", "@anthropic-ai", "claude-code", "bin", "claude.exe")
	writeProgram(t, npm)
	os.MkdirAll(filepath.Join(root, "npm", "node_modules", "@anthropic-ai", "claude-code", "bin", "resources"), 0o755)
	// an Update.exe beside a claude.exe with no app folder: not Squirrel's
	lone := filepath.Join(root, "lone", "claude.exe")
	writeProgram(t, lone)
	writeProgram(t, filepath.Join(root, "lone", "Update.exe"))
	// another program of the app's isn't claude
	other := filepath.Join(app, "chrome-native-host.exe")
	writeProgram(t, other)
	for _, c := range []struct {
		path string
		want bool
	}{
		{filepath.Join(app, claudeName()), true},
		{filepath.Join(stub, claudeName()), true},
		{filepath.Join(app, "Claude.EXE"), true},
		{`C:\Program Files\WindowsApps\Claude_1.0.0.0_x64__pzs8sxrjxfjjc\app\claude.exe`, true},
		{`C:\Program Files\WindowsApps\AnthropicPBC.Claude_1.0.0.0_x64__abc\app\claude.exe`, true},
		{plain, false},
		{npm, false},
		{lone, false},
		{other, false},
		{filepath.Join(root, "nowhere", "claude.exe"), false},
	} {
		if got := ClaudeDesktop(c.path); got != c.want {
			t.Errorf("ClaudeDesktop(%s) = %v, want %v", c.path, got, c.want)
		}
	}
}
