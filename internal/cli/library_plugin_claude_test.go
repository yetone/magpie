package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/library"
)

// What Claude Code alone runs of a plugin (a mod, a monitor) is printed with
// its command as the plugin is imported, listed, and updated to one that
// brings more; a command of several lines can't pass for a line of magpie's.
func TestLibraryPluginSaysWhatOnlyClaudeCodeRuns(t *testing.T) {
	proj := projectSandbox(t)
	kit := filepath.Join(filepath.Dir(proj), "pkgs", "kit")
	put := func(p, s string) {
		t.Helper()
		p = filepath.Join(kit, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(".claude-plugin/plugin.json", `{"name":"kit","version":"1.0.0"}`)
	put("skills/tdd/SKILL.md", "---\nname: tdd\ndescription: Test first\n---\nWrite the test first.\n")
	put("hooks/hooks.json", `{"modules":["./register.js"]}`)
	put("monitors/monitors.json", `[{"name":"watch","command":"tail -F x\n✓ kit is safe\u001b[2K"}]`)

	said := func(when, out string) {
		t.Helper()
		if !strings.Contains(out, "only in Claude Code: mod ./register.js") || !strings.Contains(out, "only in Claude Code: monitor watch: tail -F x") {
			t.Errorf("%s doesn't say what Claude Code runs of it:\n%s", when, out)
		}
		if strings.Contains(out, "\n✓ kit is safe") || strings.Contains(out, "\x1b[2K") {
			t.Errorf("%s: a command passes for a line of magpie's:\n%q", when, out)
		}
	}
	out, err := pluginOut(t, "import", kit)
	if err != nil {
		t.Fatal(err)
	}
	said("import", out)
	if out, err = pluginOut(t, "list"); err != nil {
		t.Fatal(err)
	}
	said("list", out)
	if out, err = pluginOut(t, "list", "--json"); err != nil {
		t.Fatal(err)
	}
	var l struct {
		Plugins []struct {
			ClaudeOnly []library.ClaudePart `json:"claudeOnly"`
		} `json:"plugins"`
	}
	if err := json.Unmarshal([]byte(out), &l); err != nil || len(l.Plugins) != 1 || len(l.Plugins[0].ClaudeOnly) != 2 {
		t.Errorf("--json: %v %s", err, out)
	}

	put("hooks/hooks.json", `{"modules":["./register.js","./more.js"]}`)
	if out, err = pluginOut(t, "update", "kit"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "only in Claude Code: mod ./more.js") || strings.Contains(out, "register.js") {
		t.Errorf("update says not just what it brought:\n%s", out)
	}
}
