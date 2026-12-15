package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// grokSwitchRecord is grok-switch.json as Cursor CLI 2026.12.14 writes it
// after `cursor-agent update --channel grok` (its record.ts schema), on a
// Mac that had cursor-agent 1.x in ~/.local/bin.
const grokSwitchRecord = `{
  "schema": 1,
  "provider": "cursor-cli",
  "state": "active",
  "switchedAt": "2026-12-14T09:12:40.118Z",
  "previous": {
    "cursorChannel": "lab",
    "cursorVersion": "2026.12.14-6c0a1f2",
    "agentTarget": "/Users/u/.local/share/cursor-agent/versions/2026.12.14-6c0a1f2/cursor-agent",
    "grokTarget": null,
    "grokCreatedByCursor": true,
    "cursorAgentTarget": "/Users/u/.local/share/cursor-agent/versions/2026.12.14-6c0a1f2/cursor-agent"
  },
  "grokHost": {
    "version": "2.0.21",
    "binaryPath": "/Users/u/.grok/downloads/agent-host-2.0.21-macos-aarch64",
    "grokHomeCreatedByCursor": true,
    "agentHostInstalledByCursor": true,
    "grokLink": "created"
  }
}`

// cursorV1 puts Cursor CLI 1.x where its installer does: its launcher
// (testdata/cursorcli/cursor-agent, the 2026.12.14 package's) in
// versions/<v>/, linked from bin/cursor-agent.
func cursorV1(t *testing.T, home, bin string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "cursorcli", "cursor-agent"))
	if err != nil {
		t.Fatal(err)
	}
	v := filepath.Join(home, ".local", "share", "cursor-agent", "versions", "2026.12.14-6c0a1f2", "cursor-agent")
	writeAt(t, v, string(b))
	os.Chmod(v, 0o755)
	os.Remove(filepath.Join(bin, "cursor-agent"))
	if err := os.Symlink(v, filepath.Join(bin, "cursor-agent")); err != nil {
		t.Fatal(err)
	}
}

// grokSwitched lays out what the switch leaves: the agent host in
// ~/.grok/downloads, ~/.grok/bin/agent-host linked to it, bin's
// cursor-agent, agent and grok linked to that, grok-switch.json, and the
// cli-config.json Cursor CLI had before.
func grokSwitched(t *testing.T, home, bin string) {
	t.Helper()
	host := filepath.Join(home, ".grok", "downloads", "agent-host-2.0.21-macos-aarch64")
	writeAt(t, host, "\xcf\xfa\xed\xfe\x0c\x00\x00\x01")
	os.Chmod(host, 0o755)
	link := filepath.Join(home, ".grok", "bin", "agent-host")
	os.MkdirAll(filepath.Dir(link), 0o755)
	os.Remove(link)
	if err := os.Symlink(filepath.Join("..", "downloads", filepath.Base(host)), link); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"cursor-agent", "agent", "grok"} {
		os.Remove(filepath.Join(bin, n))
		if err := os.Symlink(link, filepath.Join(bin, n)); err != nil {
			t.Fatal(err)
		}
	}
	writeAt(t, filepath.Join(home, ".grok", "agent-host-install.json"), `{"schema":1,"grokHome":"`+filepath.Join(home, ".grok")+`","grokHomeCreatedByCursor":true}`)
	writeAt(t, filepath.Join(home, ".cursor", "grok-switch.json"), grokSwitchRecord)
}

// humorce (Discord) switched Cursor CLI to Grok Build 2.x and saw two rows
// for the one install, Grok Build and Cursor CLI, the second with a model
// the program never reads. Switched, the install is Grok Build's row
// alone; switched back, or never switched, it is Cursor CLI's.
func TestCursorSwitchedToGrokIsOneRow(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks; the Windows launcher is provider.TestCursorAgentHostCmdIsGrok")
	}
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("CURSOR_CONFIG_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("GROK_HOME", "")
	home := t.TempDir()
	cursorV1(t, home, bin)
	writeAt(t, filepath.Join(home, ".cursor", "cli-config.json"), `{"version":1,"model":{"modelId":"auto"},"hasChangedDefaultModel":false}`)
	if !cursor(home).Detected() {
		t.Fatal("Cursor CLI 1.x isn't found")
	}

	grokSwitched(t, home, bin)
	if cursor(home).Detected() {
		t.Error("Cursor CLI switched to Grok Build's agent host is still a Cursor CLI row")
	}
	if !grok(home).Detected() {
		t.Error("the switched install is no Grok Build row")
	}
	if !cursor(home).SharedHere() {
		t.Error("~/.cursor isn't SharedHere: the Library would stop giving Grok Build Desktop its servers")
	}

	// the links gone (cursor-agent uninstalled), the record still says
	// switched: cli-config.json is no sign of Cursor CLI
	os.Remove(filepath.Join(bin, "cursor-agent"))
	if cursor(home).Detected() {
		t.Error("an active grok-switch.json with no cursor-agent left: cli-config.json taken for Cursor CLI")
	}
	// a pending switch may not have moved the links: not yet Grok Build's
	writeAt(t, filepath.Join(home, ".cursor", "grok-switch.json"), `{"schema":1,"provider":"cursor-cli","state":"pending"}`)
	if !cursor(home).Detected() {
		t.Error("a pending switch hides Cursor CLI's cli-config.json")
	}

	// switched back (`cursor-agent update --channel cursor`): cursor-agent
	// is Cursor's own again
	grokSwitched(t, home, bin)
	os.Remove(filepath.Join(home, ".cursor", "grok-switch.json"))
	cursorV1(t, home, bin)
	if !cursor(home).Detected() {
		t.Error("Cursor CLI switched back isn't found")
	}
	// a Cursor CLI of its own further down PATH is still Cursor CLI
	writeAt(t, filepath.Join(home, ".cursor", "grok-switch.json"), grokSwitchRecord)
	if !cursor(home).Detected() {
		t.Error("a cursor-agent of Cursor's own beside an active record isn't found")
	}
}
