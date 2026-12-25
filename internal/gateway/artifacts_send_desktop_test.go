package gateway

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/testenv"
)

// czrStderr is what Claude Desktop's claude.exe wrote when Send to Claude
// Code started it instead of Claude Code (czr on Discord): Chromium's log
// as the second app quit on the first one's lock.
const czrStderr = `[1207/011500.123:ERROR:net\disk_cache\disk_cache.cc:293] Unable to create cache
[1207/011500.124:ERROR:gpu\ipc\host\gpu_disk_cache.cc:737] Gpu Cache Creation failed: -2
[11368:9472:1207/011500.125:ERROR:disk_cache.cc(293)] Unable to create cache
[11368:9472:1207/011500.126:ERROR:gpu_disk_cache.cc(737)] Gpu Cache Creation failed: -2
`

// Send to Claude Code finds Claude Code's claude, not Claude Desktop's
// claude.exe in a folder before it on PATH, and as an absolute path, as
// Squirrel lays the app out on Windows. Before, the app's was started,
// and quit in three seconds (czr on Discord).
func TestSendLookPassesOverClaudeDesktop(t *testing.T) {
	exe := "claude"
	if runtime.GOOS == "windows" {
		exe = "claude.exe"
	}
	root := t.TempDir()
	app := filepath.Join(root, "AppData", "Local", "AnthropicClaude", "app-18.35363.2")
	code := filepath.Join(root, ".local", "bin")
	for _, p := range []string{filepath.Join(app, exe), filepath.Join(app, "resources", "app.asar"), filepath.Join(code, exe)} {
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", app+string(os.PathListSeparator)+code)
	proc.Forget()
	t.Cleanup(proc.Forget)
	if got, want := sendLook("claude"), filepath.Join(code, exe); got != want {
		t.Errorf("sendLook(claude) = %q, want Claude Code's %q", got, want)
	}
}

// A Pi that Pi's own install script kept in its folder, on no PATH, is one
// a comment can be sent to, as it is one the Agents page lists (huoxin on X).
func TestSendLookFindsPiInstallers(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("PI_CODING_AGENT_DIR", "")
	proc.Forget()
	t.Cleanup(proc.Forget)
	if got := sendLook("pi"); got != "" {
		t.Fatalf("with no pi: %q", got)
	}
	bin := testenv.LayPi(t, filepath.Join(home, ".pi", "agent"), "1.11.0", "#!/bin/sh\n")
	proc.Forget()
	if got := sendLook("pi"); got != bin {
		t.Errorf("sendLook(pi) = %q, want %q", got, bin)
	}
}

// What is started is the path sendLook found, never a bare name, which
// Windows looks for in the run's folder first: for a page Claude Desktop
// published, that is the app's install folder, with its claude.exe.
func TestSendRunTakesAPathOnly(t *testing.T) {
	dir := t.TempDir()
	_, _, err := sendRun(context.Background(), dir, "", nil, "claude", "-p")
	if err == nil || !strings.Contains(err.Error(), "isn't a path") {
		t.Errorf("sendRun(claude) = %v, want it refused as no path", err)
	}
}

// A run that quits before answering shows a short reason on the card:
// the agent's own last line when it wrote one, else that it quit before
// answering, never Chromium's log (czr on Discord's card was nothing but
// "Unable to create cache" and "Gpu Cache Creation failed").
func TestRunErrorReadable(t *testing.T) {
	quit := &exec.ExitError{}
	for _, c := range []struct {
		name      string
		err       error
		errb, out string
		want      string
	}{
		{"Chromium's log alone", quit, czrStderr, "", artifact.QuitEarly},
		{"Chromium's log, exit 0", nil, czrStderr + czrStderr, "", artifact.QuitEarly},
		{"nothing at all", quit, "", "", artifact.QuitEarly},
		{"the agent's own reason", quit, "Invalid API key · Please run /login\n" + czrStderr, "", "Invalid API key · Please run /login"},
		{"the reason on stdout", quit, czrStderr, "Error: session not found\n", "Error: session not found"},
		{"not started", exec.ErrNotFound, "", "", exec.ErrNotFound.Error()},
	} {
		got := runError(c.err, []byte(c.errb), []byte(c.out))
		if got == nil || got.Error() != c.want {
			t.Errorf("%s: runError = %v, want %q", c.name, got, c.want)
		}
		if got != nil && strings.Contains(got.Error(), "cache") {
			t.Errorf("%s: Chromium's log on the card: %q", c.name, got)
		}
	}
	long := strings.Repeat("x", 5000)
	if got := runError(quit, []byte(long), nil); len(got.Error()) > 210 {
		t.Errorf("a long line is the card's whole reason: %d bytes", len(got.Error()))
	}
	if !errors.Is(runError(exec.ErrNotFound, nil, nil), exec.ErrNotFound) {
		t.Error("an error starting it isn't kept")
	}
}

// A page Claude Desktop published carries the folder its MCP server was
// started in, the app's install folder, which has the app's claude.exe.
// The run isn't started there, where cmd.exe or a child of the run asking
// for a bare claude gets the app's, but in the artifact's own runs
// folder. Any other folder the publisher worked in is kept.
func TestSendNotInClaudeDesktopsFolder(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "AnthropicClaude", "app-18.35363.2")
	for _, p := range []string{filepath.Join(app, "claude.exe"), filepath.Join(app, "resources", "app.asar")} {
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("MZ"), 0o755)
	}
	project := filepath.Join(root, "project")
	os.MkdirAll(project, 0o755)

	look, ses, run := sendLook, sendSessions, sendRun
	t.Cleanup(func() { sendLook, sendSessions, sendRun = look, ses, run })
	sendLook = func(string) string { return filepath.Join(root, "bin", "claude.exe") }
	sendSessions = func() []sessions.Session { return nil }
	var gotDir string
	sendRun = func(_ context.Context, d, _ string, _ []string, _ string, _ ...string) ([]byte, []byte, error) {
		gotDir = d
		return []byte(`{"type":"result","result":"Done.","is_error":false}`), nil, nil
	}
	th := artifact.Thread{ID: "t1", Comments: []artifact.Comment{{Text: "Make it blue"}}}
	for _, c := range []struct {
		cwd, want string
	}{
		{app, filepath.Join(artifact.Dir(), ".runs", "01HZZZZZZZZZZZZZZZZZZZZZZZ")},
		{project, project},
	} {
		a := &artifact.Artifact{ID: "01HZZZZZZZZZZZZZZZZZZZZZZZ", Title: "Plan", Versions: []artifact.Version{{N: 1, Agent: "claude-ai", Cwd: c.cwd}}}
		if said, err := sendAgent(context.Background(), a, th, "claude"); err != nil || said != "Done." {
			t.Fatalf("sendAgent = %q, %v", said, err)
		}
		if gotDir != c.want {
			t.Errorf("published from %s: run in %q, want %q", c.cwd, gotDir, c.want)
		}
	}
}

// A comment sent to Claude Code from a page Claude Desktop's tree reached
// starts a claude that signs in on its own: Claude Desktop's mark that it
// injects the sign-in (CLAUDE_CODE_HOST_AUTH_ENV_VAR, with
// CLAUDE_CODE_PROVIDER_MANAGED_BY_HOST) is gone from what the run
// inherits, and nothing is put in its place. Before, the claude said "Not
// logged in" (czr on Discord). The marks are taken out as magpie starts
// (proc.LeaveHostAuth); here they are set after, so it is run again.
func TestSendRunLeavesHostAuth(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fake claude is a shell script; internal/proc's TestHostAuthMarksLeftBehind runs on Windows")
	}
	dir := t.TempDir()
	claude := filepath.Join(dir, "claude")
	if err := os.WriteFile(claude, []byte("#!/bin/sh\nexec env\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CODE_PROVIDER_MANAGED_BY_HOST", "1")
	t.Setenv("CLAUDE_CODE_HOST_AUTH_ENV_VAR", "ANTHROPIC_AUTH_TOKEN")
	t.Setenv("MAGPIE_SEND_KEPT", "yes")
	proc.LeaveHostAuth()
	out, errb, err := sendRun(context.Background(), dir, "", nil, claude, "-p")
	if err != nil {
		t.Fatalf("sendRun: %v %s", err, errb)
	}
	for _, line := range strings.Split(string(out), "\n") {
		k, _, _ := strings.Cut(line, "=")
		switch k {
		case "CLAUDE_CODE_PROVIDER_MANAGED_BY_HOST", "CLAUDE_CODE_HOST_AUTH_ENV_VAR", "ANTHROPIC_AUTH_TOKEN":
			t.Errorf("the run inherited %s", line)
		}
	}
	if !strings.Contains(string(out), "\nMAGPIE_SEND_KEPT=yes\n") && !strings.HasPrefix(string(out), "MAGPIE_SEND_KEPT=yes\n") {
		t.Error("the run lost a variable the user set")
	}
}
