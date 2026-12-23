package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/library"
	"github.com/yetone/magpie/internal/testenv"
)

// The plugin commands name the agents that take something of a plugin, and
// say which don't and why: "→ claude, codex, omp, pi" was said of a hook
// Claude Code alone was given (ylorn on Discord).
func TestLibraryPluginSaysWhoTakesIt(t *testing.T) {
	proj := projectSandbox(t)
	h := os.Getenv("HOME")
	testenv.Program(t, filepath.Join(h, "bin", "pi"), "#!/bin/sh\n")
	putFile(t, filepath.Join(h, "bin", "pi.exe"), "")
	putFile(t, filepath.Join(h, ".pi/agent/settings.json"), "{}\n")
	probe := filepath.Join(filepath.Dir(proj), "pkgs", "hookprobe")
	putFile(t, filepath.Join(probe, "hooks/hooks.json"), probeHooks)

	out, err := pluginOut(t, "import", probe, "agents=claude,codex,pi")
	if err != nil {
		t.Fatal(err)
	}
	codex := `codex not given anything: PreToolUse for "ZZNever" means something to Claude Code alone`
	pi := "pi not given anything: magpie gives it no hooks"
	for _, want := range []string{"hookprobe is in the library → claude\n", codex, pi} {
		if !strings.Contains(out, want) {
			t.Errorf("import doesn't say %q:\n%s", want, out)
		}
	}
	if out, err = pluginOut(t, "list"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"hookprobe 1 hook → claude\n", codex, pi} {
		if !strings.Contains(out, want) {
			t.Errorf("list doesn't say %q:\n%s", want, out)
		}
	}
	if out, err = pluginOut(t, "agents", "hookprobe", "pi"); err != nil || !strings.Contains(out, pi) {
		t.Errorf("agents doesn't say %q: %v\n%s", pi, err, out)
	}
	if out, err = pluginOut(t, "list"); err != nil || !strings.Contains(out, "hookprobe 1 hook → no agent") {
		t.Errorf("given to pi alone: %v\n%s", err, out)
	}

	// a skill beside the hook reaches pi and Codex, and the hook still not
	putFile(t, filepath.Join(probe, "skills/look/SKILL.md"), "---\nname: look\ndescription: Look first\n---\nLook.\n")
	if out, err = pluginOut(t, "update", "hookprobe"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err = pluginOut(t, "agents", "hookprobe", "claude,codex,pi"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err = pluginOut(t, "list"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"hookprobe 1 skill, 1 hook → claude, codex, pi\n", "pi not given hooks: magpie gives it no hooks"} {
		if !strings.Contains(out, want) {
			t.Errorf("list doesn't say %q:\n%s", want, out)
		}
	}
	if out, err = pluginOut(t, "list", "--json"); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Plugins []struct {
			Agents []string
			Takes  []library.PluginTake
		}
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || len(got.Plugins) != 1 {
		t.Fatalf("%v:\n%s", err, out)
	}
	p := got.Plugins[0]
	if !slices.Equal(p.Agents, []string{"claude", "codex", "pi"}) || len(p.Takes) != 3 ||
		len(p.Takes[0].Gaps) != 0 || !p.Takes[2].Any || len(p.Takes[2].Gaps) != 1 || p.Takes[2].Gaps[0].Kind != "hook" {
		t.Errorf("--json: %+v", p)
	}
	if out, err = pluginOut(t, "off", "hookprobe"); err != nil || strings.Contains(out, "not given") {
		t.Errorf("off: %v\n%s", err, out)
	}
}
