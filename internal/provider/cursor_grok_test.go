package provider

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// cursorAgentHostCmd is the cursor-agent.cmd Cursor CLI 2026.12.14's switch
// to Grok Build 2.x writes on Windows (its windows launcher template),
// naming the agent host.
const cursorAgentHostCmd = "@echo off\r\nrem cursor-agent-host-switch\r\nif not exist \"%USERPROFILE%\\.grok\\bin\\agent-host.exe\" (echo Grok CLI is no longer installed. Run cursor-agent once to switch agent back to the Cursor CLI. 1>&2 & exit /b 1)\r\ngoto #_undefined_# 2>NUL || title %COMSPEC% & \"%USERPROFILE%\\.grok\\bin\\agent-host.exe\" %*\r\n"

// cursorV1Launcher is Cursor CLI 1.x's own cursor-agent, the 2026.12.14
// package's launcher.
func cursorV1Launcher(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "agent", "testdata", "cursorcli", "cursor-agent"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func writeExe(t *testing.T, p, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// On Windows the switch writes cursor-agent.cmd naming agent-host.exe;
// 1.x's own launcher names node and index.js.
func TestCursorAgentHostCmdIsGrok(t *testing.T) {
	dir := t.TempDir()
	cmd := filepath.Join(dir, "cursor-agent.cmd")
	writeExe(t, cmd, cursorAgentHostCmd)
	if !CursorRunsGrok(cmd) {
		t.Error("the switch's cursor-agent.cmd isn't taken for the agent host")
	}
	v1 := filepath.Join(dir, "v1", "cursor-agent")
	writeExe(t, v1, cursorV1Launcher(t))
	if CursorRunsGrok(v1) {
		t.Error("Cursor CLI 1.x's own launcher taken for the agent host")
	}
}

// Switched to Grok Build 2.x, cursor-agent is xAI's agent host: magpie
// must not run it as Cursor CLI (`cursor-agent about` for who is signed
// in to Cursor, the move's and the plugin's own sign-in), #8460.
func TestCursorExecutableSkipsGrokAgentHost(t *testing.T) {
	bin, home := t.TempDir(), t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	local := filepath.Join(home, ".local", "bin")
	ours := func(p string) bool {
		return p != "" && (strings.HasPrefix(p, bin) || strings.HasPrefix(p, home))
	}

	if runtime.GOOS == "windows" {
		writeExe(t, filepath.Join(bin, "cursor-agent.cmd"), cursorAgentHostCmd)
	} else {
		host := filepath.Join(home, ".grok", "downloads", "agent-host-2.0.21-macos-aarch64")
		writeExe(t, host, "\xcf\xfa\xed\xfe\x0c\x00\x00\x01")
		link := filepath.Join(home, ".grok", "bin", "agent-host")
		os.MkdirAll(filepath.Dir(link), 0o755)
		if err := os.Symlink(filepath.Join("..", "downloads", filepath.Base(host)), link); err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(local, 0o755)
		for _, p := range []string{filepath.Join(bin, "cursor-agent"), filepath.Join(bin, "agent"), filepath.Join(local, "cursor-agent")} {
			if err := os.Symlink(link, p); err != nil {
				t.Fatal(err)
			}
		}
	}
	if p := CursorExecutable(); ours(p) {
		t.Errorf("Grok Build's agent host taken for Cursor CLI: %s", p)
	}

	// switched back: cursor-agent is Cursor's own again
	name := "cursor-agent"
	if runtime.GOOS == "windows" {
		name = "cursor-agent.cmd"
	}
	os.Remove(filepath.Join(bin, name))
	v1 := filepath.Join(bin, name)
	writeExe(t, v1, cursorV1Launcher(t))
	if p := CursorExecutable(); !strings.EqualFold(p, v1) {
		t.Errorf("Cursor CLI 1.x: got %q, want %q", p, v1)
	}
}
