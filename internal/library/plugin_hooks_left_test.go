package library

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// loseHookRecords drops what the library has noted of the hooks in Claude
// Code's settings, as a save by another magpie in between does.
func loseHookRecords(t *testing.T) {
	t.Helper()
	mu.Lock()
	defer mu.Unlock()
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if len(l.applied("claude").Hooks) == 0 {
		t.Fatal("no records to lose")
	}
	l.applied("claude").Hooks = nil
	if err := l.save(); err != nil {
		t.Fatal(err)
	}
}

// A plugin's hook in Claude Code's settings whose record was lost is still
// known by the folder magpie set before its command: it goes with its
// plugin, and is recorded again while the plugin is there. The user's own
// hooks stay, one that magpie's was put together with too.
func TestLostPluginHooksGoWithTheirPlugin(t *testing.T) {
	h := sandbox(t)
	pluginAgents(t, h)
	src := filepath.Join(t.TempDir(), "acme")
	writePlugin(t, src)
	settings := filepath.Join(h, ".claude/settings.json")
	own := `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"say mine"}]}],
	  "PreToolUse":[{"hooks":[{"type":"command","command":"export CLAUDE_PLUGIN_ROOT='/elsewhere/acme-kit' CLAUDE_PLUGIN_DATA='/x'; theirs"}]}]}}`
	write(t, settings, own)
	mine := func(when string) {
		t.Helper()
		got := read(t, settings)
		for _, s := range []string{"say mine", "/elsewhere/acme-kit"} {
			if strings.Count(got, s) != 1 {
				t.Errorf("%s: %q isn't there once:\n%s", when, s, got)
			}
		}
	}
	ours := func() int {
		return strings.Count(read(t, settings), "export CLAUDE_PLUGIN_ROOT='"+pluginDir("acme-kit"))
	}
	ok(t)(InstallPlugins(src, nil, []string{"claude"}))
	if n := ours(); n != 3 {
		t.Fatalf("given %d hooks, want 3:\n%s", n, read(t, settings))
	}

	loseHookRecords(t)
	ok(t)(Sync())
	if n := ours(); n != 3 {
		t.Errorf("after a sync %d hooks, want 3", n)
	}
	mine("synced")
	// turned off with the records lost again
	loseHookRecords(t)
	ok(t)(PluginOn("acme-kit", false))
	if n := ours(); n != 0 {
		t.Errorf("turned off, %d hooks stay:\n%s", n, read(t, settings))
	}
	mine("off")
	ok(t)(PluginOn("acme-kit", true))

	loseHookRecords(t)
	ok(t)(RemovePlugin("acme-kit"))
	if n := ours(); n != 0 {
		t.Errorf("removed, %d hooks stay:\n%s", n, read(t, settings))
	}
	mine("removed")

	// one the user put their own beside is theirs to take apart
	joined, _ := json.Marshal("export CLAUDE_PLUGIN_ROOT='" + pluginDir("acme-kit") + "' CLAUDE_PLUGIN_DATA='" + pluginData("acme-kit") + "'; echo done")
	write(t, settings, `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":`+string(joined)+`},{"type":"command","command":"say mine"}]}]}}`)
	ok(t)(Sync())
	if got := read(t, settings); !strings.Contains(got, "say mine") || ours() != 1 {
		t.Errorf("a hook with the user's beside it was changed:\n%s", got)
	}
}

// pluginHookOf reads back the plugin pluginHookEnv wrote a hook of, a quote
// in the folder's name too, and no other command.
func TestPluginHookOf(t *testing.T) {
	h := sandbox(t)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, "it's"))
	was, git := cmdOS, gitBash
	t.Cleanup(func() { cmdOS, gitBash = was, git })
	gitBash = func() string { return "" }
	for _, sys := range []string{"darwin", "linux", "windows"} {
		cmdOS = sys
		cmd, _ := pluginHookEnv("echo done", "acme-kit")
		if got := pluginHookOf(cmd); got != "acme-kit" {
			t.Errorf("%s: %q of %s", sys, got, cmd)
		}
		if got := pluginHookOf("echo; " + cmd); got != "" {
			t.Errorf("%s: a command of the user's is %q's", sys, got)
		}
	}
	for _, cmd := range []string{"", "echo done", "export CLAUDE_PLUGIN_ROOT='/x/acme-kit' CLAUDE_PLUGIN_DATA='/y'; echo"} {
		if got := pluginHookOf(cmd); got != "" {
			t.Errorf("%q is %q's", cmd, got)
		}
	}
}
