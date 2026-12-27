package library

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// unescaped is a settings file's text with each backslash of a path of
// Windows' there once, as the path itself has it.
func unescaped(text string) string { return strings.ReplaceAll(text, `\\`, `\`) }

// loseHookRecords drops what the library has noted of the hooks in each
// agent's file, as a save by another magpie in between does.
func loseHookRecords(t *testing.T, agents ...string) {
	t.Helper()
	mu.Lock()
	defer mu.Unlock()
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range agents {
		if len(l.applied(id).Hooks) == 0 {
			t.Fatalf("%s: no records to lose", id)
		}
		l.applied(id).Hooks = nil
	}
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
		return strings.Count(unescaped(read(t, settings)), "export CLAUDE_PLUGIN_ROOT='"+pluginDir("acme-kit"))
	}
	ok(t)(InstallPlugins(src, nil, []string{"claude"}))
	if n := ours(); n != 3 {
		t.Fatalf("given %d hooks, want 3:\n%s", n, read(t, settings))
	}

	loseHookRecords(t, "claude")
	ok(t)(Sync())
	if n := ours(); n != 3 {
		t.Errorf("after a sync %d hooks, want 3", n)
	}
	mine("synced")
	// turned off with the records lost again
	loseHookRecords(t, "claude")
	ok(t)(PluginOn("acme-kit", false))
	if n := ours(); n != 0 {
		t.Errorf("turned off, %d hooks stay:\n%s", n, read(t, settings))
	}
	mine("off")
	ok(t)(PluginOn("acme-kit", true))

	loseHookRecords(t, "claude")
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
	// PowerShell's strings end at a curly quote too
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, "it's a ’kit‘"))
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
	// a hook written before the curly quotes were doubled is still known
	cmdOS = "windows"
	cmd, _ := pluginHookEnv("echo done", "acme-kit")
	old := strings.NewReplacer("’’", "’", "‘‘", "‘").Replace(cmd)
	if got := pluginHookOf(old); old == cmd || got != "acme-kit" {
		t.Errorf("as written before: %q of %s", got, old)
	}
	for _, cmd := range []string{"", "echo done", "export CLAUDE_PLUGIN_ROOT='/x/acme-kit' CLAUDE_PLUGIN_DATA='/y'; echo"} {
		if got := pluginHookOf(cmd); got != "" {
			t.Errorf("%q is %q's", cmd, got)
		}
	}
}

// Another agent's hook of a plugin says in its command alone whose it is,
// by the plugin's folder in the library: with its record lost it goes with
// its plugin there too, when the plugin is turned off or removed, and is
// recorded again while the plugin is there (#11540: Codex failed every
// turn on the hooks of two plugins that were gone).
func TestLostPluginHooksGoFromEveryAgent(t *testing.T) {
	h := sandbox(t)
	pluginAgents(t, h)
	files := map[string]string{
		"codex":  filepath.Join(h, ".codex/hooks.json"),
		"cursor": filepath.Join(h, ".cursor/hooks.json"),
		"gemini": filepath.Join(h, ".gemini/settings.json"),
		"grok":   filepath.Join(h, ".grok/config.toml"),
		"zcode":  filepath.Join(h, ".zcode/cli/config.json"),
	}
	write(t, files["codex"], `{"hooks":{"PostToolUse":[{"hooks":[{"type":"command","command":"say mine"}]}]}}`)
	write(t, files["cursor"], `{"version":1,"hooks":{"postToolUse":[{"command":"say mine"}]}}`)
	write(t, files["gemini"], `{"hooks":{"AfterTool":[{"hooks":[{"type":"command","command":"say mine"}]}]}}`)
	write(t, files["grok"], "[[hooks.PostToolUse]]\n  [[hooks.PostToolUse.hooks]]\n  type = \"command\"\n  command = \"say mine\"\n")
	zcodeHere(t, h, `{"hooks":{"enabled":true,"events":{"PostToolUse":[{"hooks":[{"type":"command","command":"say mine"}]}]}}}`)
	agents := slices.Sorted(maps.Keys(files))
	src := filepath.Join(t.TempDir(), "acme")
	writePlugin(t, src)
	lint := pluginDir("acme-kit") + "/scripts/lint.sh"
	check := func(when string, want int) {
		t.Helper()
		for _, id := range agents {
			got := read(t, files[id])
			if n := strings.Count(unescaped(got), lint); n != want {
				t.Errorf("%s: %s has the plugin's hook %d times, want %d:\n%s", when, id, n, want, got)
			}
			if strings.Count(got, "say mine") != 1 {
				t.Errorf("%s: %s lost the user's own hook:\n%s", when, id, got)
			}
		}
	}
	ok(t)(InstallPlugins(src, nil, agents))
	check("installed", 1)

	loseHookRecords(t, agents...)
	ok(t)(Sync())
	check("synced", 1)
	for _, id := range agents {
		if len(loadT(t).applied(id).Hooks) == 0 {
			t.Errorf("%s's hook wasn't recorded again", id)
		}
	}
	loseHookRecords(t, agents...)
	ok(t)(PluginOn("acme-kit", false))
	check("off", 0)
	ok(t)(PluginOn("acme-kit", true))
	check("on", 1)
	loseHookRecords(t, agents...)
	ok(t)(RemovePlugin("acme-kit"))
	check("removed", 0)
}

// What #11540 had: hooks of plugins long gone, in no record of a library
// with no other hook for Codex. They go at the next sync. A command that
// names a folder magpie doesn't know but that is there, one with the
// user's own beside it, and one of a folder that only starts like the
// library's are the user's.
func TestOrphanedPluginHooksGoAtASync(t *testing.T) {
	h := sandbox(t)
	pluginAgents(t, h)
	hooks := filepath.Join(h, ".codex/hooks.json")
	in := filepath.ToSlash(pluginsDir())
	write(t, filepath.Join(in, "handmade/run.sh"), "echo mine\n")
	entry := func(cmds ...string) string {
		var hs []string
		for _, c := range cmds {
			q, _ := json.Marshal(c)
			hs = append(hs, `{"type":"command","command":`+string(q)+`}`)
		}
		return `{"hooks":[` + strings.Join(hs, ",") + `]}`
	}
	gone := []string{
		`node "` + in + `/caveman/src/hooks/caveman-activate.js"`,
		`cmd /c "if exist ` + in + `/impeccable/skills/impeccable.cmd ` + in + `/impeccable/skills/impeccable.cmd"`,
	}
	mine := []string{
		`sh "` + in + `/handmade/run.sh"`,
		`node "` + in + `/caveman.bak/activate.js"`,
		`node "` + in + `-old/caveman/activate.js"`,
		`diff ` + in + `/caveman/a ` + in + `/impeccable/a`,
		`echo done`,
	}
	list := []string{entry(gone[0]), entry(mine[0]), entry(gone[1])}
	for _, c := range mine[1:] {
		list = append(list, entry(c))
	}
	beside := entry(`node "`+in+`/caveman/beside.js"`, "say mine")
	list = append(list, beside)
	write(t, hooks, `{"hooks":{"SessionStart":[`+strings.Join(list, ",")+`]}}`)
	ok(t)(Sync())
	var want []string
	for _, c := range mine {
		want = append(want, canonical([]byte(entry(c))))
	}
	want = append(want, canonical([]byte(beside)))
	if got := hooksOf(t, hooks, "SessionStart"); !slices.Equal(got, want) {
		t.Errorf("after a sync:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A plugin's folder that can't be looked at isn't gone: a link to a drive
// that isn't plugged in, at the folder or above it.
func TestPluginFolderGone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need a right there")
	}
	sandbox(t)
	is := func(what string, want bool) {
		t.Helper()
		if got := pluginFolderGone("acme-kit"); got != want {
			t.Errorf("%s: gone is %v", what, got)
		}
	}
	is("no plugins folder", true)
	write(t, filepath.Join(pluginsDir(), "other/a"), "a")
	is("another plugin's alone", true)
	away := filepath.Join(t.TempDir(), "away")
	if err := os.Symlink(away, pluginDir("acme-kit")); err != nil {
		t.Fatal(err)
	}
	is("a link to nothing", false)
	if err := os.RemoveAll(pluginsDir()); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(away, pluginsDir()); err != nil {
		t.Fatal(err)
	}
	is("in a folder that is a link to nothing", false)
	if err := os.MkdirAll(away, 0o755); err != nil {
		t.Fatal(err)
	}
	is("the link's folder back, without it", true)
	write(t, filepath.Join(away, "acme-kit/a"), "a")
	is("there", false)
}

// Claude Code's entry says whose it is, by the name magpie writes before
// it: with the plugin in no library it goes though its folder is there.
func TestOrphanedClaudeHookGoesWithItsFolderThere(t *testing.T) {
	h := sandbox(t)
	pluginAgents(t, h)
	write(t, filepath.Join(pluginsDir(), "caveman/run.sh"), "echo hi\n")
	settings := filepath.Join(h, ".claude/settings.json")
	cmd := func(c string) string {
		q, _ := json.Marshal(c)
		return `{"hooks":[{"type":"command","command":` + string(q) + `}]}`
	}
	theirs := cmd("sh " + pluginsDir() + "/caveman/run.sh")
	write(t, settings, `{"hooks":{"Stop":[`+cmd("export CLAUDE_PLUGIN_ROOT='"+pluginDir("caveman")+"' CLAUDE_PLUGIN_DATA='"+pluginData("caveman")+"'; sh run.sh")+`,`+theirs+`]}}`)
	ok(t)(Sync())
	if got := hooksOf(t, settings, "Stop"); len(got) != 1 || got[0] != canonical([]byte(theirs)) {
		t.Errorf("after a sync: %v", got)
	}
}

// A project's hooks files are brought up the same way: a plugin's hook
// there goes though the library noted neither it nor the plugin for the
// project.
func TestLostPluginHooksGoFromAProject(t *testing.T) {
	_, a, _ := pluginProjects(t)
	agents := []string{"claude", "codex", "cursor"}
	ok(t)(ProjectPlugin(a, "acme-kit", agents))
	has := func(id string) bool {
		raw, _ := os.ReadFile(filepath.Join(a, filepath.FromSlash(projectHookFiles[id])))
		return strings.Contains(string(raw), "scripts/lint.sh")
	}
	for _, id := range agents {
		if !has(id) {
			t.Fatalf("%s's project hooks weren't written", id)
		}
	}
	mu.Lock()
	l, err := load()
	if err == nil {
		p := l.project(a)
		p.HookRecs, p.Plugins = nil, nil
		err = l.save()
	}
	mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	ok(t)(Sync())
	for _, id := range agents {
		if has(id) {
			t.Errorf("%s's project hooks still run the plugin's", id)
		}
	}
}

// A project's hooks file that is a link out of the project is neither read
// nor written, whatever it holds.
func TestLostPluginHooksBehindAProjectsLinkStay(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need a right there")
	}
	h, a, _ := pluginProjects(t)
	raw := `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"sh ` + pluginsDir() + `/gone/run.sh"}]}]}}`
	out := filepath.Join(h, "elsewhere.json")
	write(t, out, raw)
	at := filepath.Join(a, filepath.FromSlash(projectHookFiles["codex"]))
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(out, at); err != nil {
		t.Fatal(err)
	}
	res, err := Sync()
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, out); got != raw {
		t.Errorf("the file the link leads to was changed:\n%s", got)
	}
	if len(res.Problems) != 0 {
		t.Errorf("problems: %+v", res.Problems)
	}
}

// The folder is found in either slash, and a quote in it as each kind of
// quoting writes it.
func TestPluginFolderIn(t *testing.T) {
	h := sandbox(t)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, "o'neil"))
	// each as commands with forward slashes, and as the system writes it
	in, as := filepath.ToSlash(pluginsDir()), func(cmd string) string {
		return strings.ReplaceAll(cmd, "/", string(filepath.Separator))
	}
	for _, c := range []struct{ cmd, want string }{
		{in + "/acme-kit/run.sh", "acme-kit"},
		{in + "/acme-kit", "acme-kit"},
		{`"` + in + `/acme-kit"`, "acme-kit"},
		{`node -e 'require("` + strings.ReplaceAll(in, "'", `'\''`) + `/acme-kit/x.js")'`, "acme-kit"},
		{`node -e "require('` + strings.ReplaceAll(in, "'", `\'`) + `/acme-kit/x.js')"`, "acme-kit"},
		{codexPluginHookEnv("node x.js", "acme-kit"), "acme-kit"},
		{in + "/acme-kit/a && " + in + "/acme-kit/b", "acme-kit"},
		{in + "/acme-kit/a && " + in + "/other/b", ""},
		{in + "/acme-kit.bak/a", ""},
		{in + "/", ""},
		{in, ""},
		{"echo acme-kit", ""},
	} {
		for _, cmd := range []string{c.cmd, as(c.cmd)} {
			if got := pluginFolderIn(cmd); got != c.want {
				t.Errorf("%s: %q, want %q", cmd, got, c.want)
			}
		}
	}
}
