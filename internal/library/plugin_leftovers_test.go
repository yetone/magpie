package library

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
)

// wholeIn is whether Claude Code and Codex still have a plugin of magpie's.
func wholeIn(t *testing.T, h string) (claude, codex bool) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(h, ".claude/settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := os.ReadFile(filepath.Join(h, ".codex/config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	return gjson.GetBytes(b, `enabledPlugins.acme-kit@magpie-library`).Exists(), strings.Contains(string(c), "acme-kit@magpie-library")
}

// A plugin removed from the library is out of Claude Code's and Codex's own
// plugins once Settled returns, and one removed before any sync leaves
// nothing either: `magpie library plugin rm` ended first, and Codex's
// config.toml had it until the next `magpie library sync` (ylorn on
// Discord).
func TestPluginRemovedIsOutOnceSettled(t *testing.T) {
	h := sandbox(t)
	pluginAgents(t, h)
	src := filepath.Join(t.TempDir(), "acme")
	writePlugin(t, src)
	nativeOn(t, nativeAgents(t, h))
	// the first plugin, before any sync: it is given whole by itself
	ok(t)(InstallPlugins(src, nil, []string{"claude", "codex"}))
	if ps := Settled(); len(ps) > 0 {
		t.Errorf("settled: %+v", ps)
	}
	if cl, cx := wholeIn(t, h); !cl || !cx {
		t.Fatalf("installed: claude %v, codex %v, want both", cl, cx)
	}
	ok(t)(RemovePlugin("acme-kit"))
	if ps := Settled(); len(ps) > 0 {
		t.Errorf("settled: %+v", ps)
	}
	if cl, cx := wholeIn(t, h); cl || cx {
		t.Errorf("removed: claude still has it %v, codex %v", cl, cx)
	}
	if got := read(t, filepath.Join(h, ".claude/settings.json")); strings.Contains(got, "CLAUDE_PLUGIN_ROOT") {
		t.Errorf("claude still has its hooks:\n%s", got)
	}
}

// A plugin removed while the agents' commands put it in is taken out by the
// delivery that is on its way: the state was saved only at that one's end,
// so the removal saw nothing to take out and it stayed until a later sync.
func TestPluginRemovedWhileItIsGiven(t *testing.T) {
	h := sandbox(t)
	pluginAgents(t, h)
	src := filepath.Join(t.TempDir(), "acme")
	writePlugin(t, src)
	ok(t)(InstallPlugins(src, nil, []string{"claude", "codex"}))
	fake := nativeAgents(t, h)
	removed := false
	nativeOn(t, func(name string, args []string) error {
		err := fake(name, args)
		if strings.Join(append([]string{name}, args...), " ") == "codex plugin add acme-kit@magpie-library" && !removed {
			removed = true
			if _, err := RemovePlugin("acme-kit"); err != nil {
				t.Errorf("remove: %v", err)
			}
		}
		return err
	})
	ok(t)(Sync())
	if !removed {
		t.Fatal("codex was never given it")
	}
	if ps := Settled(); len(ps) > 0 {
		t.Errorf("settled: %+v", ps)
	}
	if cl, cx := wholeIn(t, h); cl || cx {
		t.Errorf("removed while given: claude still has it %v, codex %v", cl, cx)
	}
}

// What an agent's own command refused behind a change is Settled's to say,
// once.
func TestSettledSaysWhatFailed(t *testing.T) {
	h := sandbox(t)
	pluginAgents(t, h)
	src := filepath.Join(t.TempDir(), "acme")
	writePlugin(t, src)
	fake := nativeAgents(t, h)
	nativeOn(t, func(name string, args []string) error {
		if name == "codex" && len(args) > 1 && args[1] == "remove" {
			return errors.New("config.toml is read-only")
		}
		return fake(name, args)
	})
	ok(t)(InstallPlugins(src, nil, []string{"claude", "codex"}))
	Settled()
	ok(t)(RemovePlugin("acme-kit"))
	ps := Settled()
	if len(ps) != 1 || ps[0].Agent != "codex" || !strings.Contains(ps[0].Error, "read-only") {
		t.Errorf("settled: %+v", ps)
	}
	if ps := Settled(); len(ps) > 0 {
		t.Errorf("said twice: %+v", ps)
	}
}
