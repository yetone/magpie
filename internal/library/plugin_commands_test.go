package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A Claude Code plugin's slash commands (#6137, bolin12) reach Claude
// Code as Claude Code names them, /<plugin>:<name>: the manifest's
// commands in place of commands/, the plugin's folder put in for
// ${CLAUDE_PLUGIN_ROOT}, the front matter as written, a manifest map's
// fields over the file's. No other agent is given them, a file of the
// user's own at that path is left as it is, an update takes a gone
// command back, and none is written while Claude Code loads the plugin
// itself.
func TestPluginSlashCommands(t *testing.T) {
	h := sandbox(t)
	pluginAgents(t, h)
	write(t, filepath.Join(h, ".config/opencode/opencode.json"), "{}\n")
	src := filepath.Join(t.TempDir(), "deploy")
	write(t, filepath.Join(src, ".claude-plugin/plugin.json"), `{"name":"deploy-tools","version":"1.0.0","commands":{
	  "status":{"source":"./cmds/status.md","argumentHint":"[env]"},
	  "about":{"content":"Explain what deploy-tools provides.","description":"Describe this plugin"},
	  "../x":{"content":"no"}
	},"skills":["./skills"]}`)
	write(t, filepath.Join(src, "cmds/status.md"), "---\ndescription: Show the status\nallowed-tools: Bash(kubectl get:*)\n---\nRun ${CLAUDE_PLUGIN_ROOT}/bin/status $ARGUMENTS[0]\n")
	write(t, filepath.Join(src, "cmds/run.md"), "---\ndescription: Run\n---\nRun ${CLAUDE_PLUGIN_ROOT}/bin/run\n")
	// the manifest names its commands, so commands/ isn't read
	write(t, filepath.Join(src, "commands/old.md"), "Old\n")
	write(t, filepath.Join(src, "skills/check/SKILL.md"), "---\nname: check\ndescription: Checks\n---\nCheck.\n")
	// the user's own file where one of them would go
	write(t, filepath.Join(h, ".claude/commands/deploy-tools/about.md"), "mine\n")

	res, err := InstallPlugins(src, nil, []string{"claude", "opencode"})
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(Dir(), "plugins", "deploy-tools")
	cmds := filepath.Join(h, ".claude/commands/deploy-tools")
	got := read(t, filepath.Join(cmds, "status.md"))
	for _, want := range []string{`argument-hint: "[env]"`, `allowed-tools: "Bash(kubectl get:*)"`, `description: "Show the status"`, "Run " + root + "/bin/status $ARGUMENTS[0]"} {
		if !strings.Contains(got, want) {
			t.Errorf("status.md lacks %q:\n%s", want, got)
		}
	}
	gone(t, filepath.Join(cmds, "old.md"))
	gone(t, filepath.Join(cmds, "run.md"))
	if got := read(t, filepath.Join(cmds, "about.md")); got != "mine\n" {
		t.Errorf("the user's own about.md was written over: %q", got)
	}
	said := ""
	for _, p := range res.Problems {
		said += p.What + ": " + p.Error + "\n"
	}
	if !strings.Contains(said, "command:deploy-tools:about") {
		t.Errorf("the user's own file isn't named:\n%s", said)
	}
	gone(t, filepath.Join(h, ".config/opencode/commands/deploy-tools"))
	gone(t, filepath.Join(h, ".config/opencode/commands/status.md"))
	v := View0(t)
	var names []string
	for _, c := range v.Plugins[0].Commands {
		names = append(names, c.Name)
	}
	if strings.Join(names, ",") != "deploy-tools:about,deploy-tools:status" {
		t.Errorf("the plugin's commands: %v", names)
	}
	left := ""
	for _, l := range v.Plugins[0].Left {
		left += l.What + "\n"
	}
	if !strings.Contains(left, "../x") {
		t.Errorf("a name that leaves the folder isn't in Left:\n%s", left)
	}

	// the only problem left is the user's own about.md
	run := func(r *Result, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range r.Problems {
			if p.What != "command:deploy-tools:about" {
				t.Errorf("problem: %+v", p)
			}
		}
	}

	// the folder's own commands, after an update: status goes, run comes
	write(t, filepath.Join(src, ".claude-plugin/plugin.json"), `{"name":"deploy-tools","version":"1.1.0","commands":"./cmds/run.md"}`)
	run(UpdatePlugin("deploy-tools"))
	gone(t, filepath.Join(cmds, "status.md"))
	if got := read(t, filepath.Join(cmds, "run.md")); !strings.Contains(got, "Run "+root+"/bin/run") || !strings.Contains(got, "description: Run") {
		t.Errorf("run.md after the update:\n%s", got)
	}

	// Claude Code loads it itself: magpie's copy goes
	claudeOn(t, filepath.Join(h, ".claude/settings.json"), "deploy-tools@deploy")
	run(Sync())
	gone(t, filepath.Join(cmds, "run.md"))
	if got := read(t, filepath.Join(cmds, "about.md")); got != "mine\n" {
		t.Errorf("the user's own about.md: %q", got)
	}

	// and removed
	claudeOn(t, filepath.Join(h, ".claude/settings.json"))
	run(Sync())
	there(t, filepath.Join(cmds, "run.md"))
	run(RemovePlugin("deploy-tools"))
	gone(t, filepath.Join(cmds, "run.md"))
	if _, err := os.Stat(filepath.Join(cmds, "about.md")); err != nil {
		t.Errorf("the user's own file went with the plugin: %v", err)
	}
}
