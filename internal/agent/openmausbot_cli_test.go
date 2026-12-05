package agent

import (
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/testenv"
)

// The reporter's OpenMausBot (a user on X, 12-04, on Windows): magpie's
// engine, a Claude endpoint, names the claude.exe the user set on it
// (config.cli); OpenMausBot's own Claude engine names none, and no claude
// is on PATH or in the folders magpie looks in. magpie took that for no
// claude CLI, moved the engine to the OpenAI-compatible driver and dropped
// the path, so the bots lost Claude Code, and nothing moved them back. A
// claude the user named is theirs: the engine stays a Claude endpoint with
// it, there or not, through the background round and a sync alike.
func TestOpenMausBotKeepsTheClaudeTheUserNamed(t *testing.T) {
	for _, tc := range []struct {
		name string
		cli  func(t *testing.T, home string) string
	}{
		{"the reporter's Windows path", func(*testing.T, string) string {
			return `C:\Users\Lenovo\AppData\Roaming\claude-code\claude.exe`
		}},
		{"a claude that is there", func(t *testing.T, home string) string {
			p := filepath.Join(home, "tools", "claude-code", exe("claude"))
			testenv.Program(t, p, "#!/bin/sh\nexit 0\n")
			return p
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := syncHome(t)
			stashHome(t)
			t.Setenv("PATH", t.TempDir())
			proc.Forget()
			t.Cleanup(proc.Forget)
			ombRelay(t)
			dir := filepath.Join(home, ".openmausbot")
			path := filepath.Join(dir, "config.json")
			t.Setenv("OMB_DATA_DIR", dir) // the round reads $HOME, stashHome's now
			cli := tc.cli(t, home)
			key := gateway.TokenFor("openmausbot")
			engine := map[string]any{
				"driver": "claudeAgent", "displayName": "magpie", "access": "custom",
				"config": map[string]any{
					"configDir":      filepath.Join(dir, "providers", magpieID),
					"requireApiKey":  true,
					"endpointModels": []string{"relay/glm-4.6"},
					"cli":            cli,
				},
				"environment": map[string]any{
					"ANTHROPIC_BASE_URL": gateway.URL(), "ANTHROPIC_AUTH_TOKEN": key, "ANTHROPIC_API_KEY": key,
					"ANTHROPIC_MODEL": "relay/glm-4.6",
				},
			}
			writeFile(t, path, `{"instances":{"claude":{"driver":"claudeAgent"},"codex":{"driver":"codex"}}}`)
			if err := edit.SetJSON(path, edit.KV{Path: ombInstance, Value: engine}); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := ombListedOnce(); err != nil {
					t.Fatal(err)
				}
			}
			if err := openMausBot(home).Sync(); err != nil {
				t.Fatal(err)
			}
			e := ombFormat(t, ombRead(t, path)[magpieID])
			if e.Driver != "claudeAgent" || e.Config.CLI != cli {
				t.Errorf("the user's claude %s not kept: %s", cli, ombRead(t, path)[magpieID])
			}
		})
	}
}

// magpie's engine runs the claude the user's own Claude engine names, and
// follows it when it moves; one the user named on magpie's engine instead
// is theirs, and stays through every sync (magpie's default never writes
// over the user's value).
func TestOpenMausBotTheUsersClaudeOverMagpies(t *testing.T) {
	home := syncHome(t)
	stashHome(t)
	t.Setenv("PATH", t.TempDir())
	proc.Forget()
	t.Cleanup(proc.Forget)
	ombRelay(t)
	dir := filepath.Join(home, ".openmausbot")
	path := filepath.Join(dir, "config.json")
	t.Setenv("OMB_DATA_DIR", dir)
	first := filepath.Join(home, "a", exe("claude"))
	moved := filepath.Join(home, "b", exe("claude"))
	testenv.Program(t, first, "#!/bin/sh\nexit 0\n")
	testenv.Program(t, moved, "#!/bin/sh\nexit 0\n")
	writeFile(t, path, `{"instances":{"claude":{"driver":"claudeAgent","config":{"cli":`+jsonString(first)+`}}}}`)
	a := openMausBot(home)
	if err := a.Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	cli := func() string { v, _ := edit.GetJSON(path, ombInstance+".config.cli"); return v }
	if got := cli(); got != first {
		t.Fatalf("magpie's engine runs %q, not the user's Claude engine's", got)
	}
	edit.SetJSON(path, edit.KV{Path: "instances.claude.config.cli", Value: moved})
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if got := cli(); got != moved {
		t.Errorf("didn't follow the user's Claude engine: %q", got)
	}
	mine := `D:\tools\claude\claude.exe`
	edit.SetJSON(path, edit.KV{Path: ombInstance + ".config.cli", Value: mine})
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if err := ombListedOnce(); err != nil {
		t.Fatal(err)
	}
	if got := cli(); got != mine || ombDriver(path) != "claudeAgent" {
		t.Errorf("the user's own claude written over: %q on %s", got, ombDriver(path))
	}
	// the user's Claude engine takes its own off, with OpenMausBot's own
	// copy installed: magpie's copy of the path goes too
	npm := filepath.Join(dir, "tools", "npm")
	if runtime.GOOS != "windows" {
		npm = filepath.Join(npm, "bin")
	}
	testenv.Program(t, filepath.Join(npm, exe("claude")), "#!/bin/sh\nexit 0\n")
	edit.SetJSON(path, edit.KV{Path: ombInstance + ".config.cli", Value: moved})
	edit.DelJSON(path, "instances.claude.config.cli")
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if v, ok := edit.GetJSON(path, ombInstance+".config.cli"); ok || ombDriver(path) != "claudeAgent" {
		t.Errorf("magpie's copy of a claude the user took off stays: %q on %s", v, ombDriver(path))
	}
}
