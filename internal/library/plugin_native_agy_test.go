package library

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
)

// agyPlugins is a sandbox home with Antigravity's app and agy, versions as
// given ("" for one that can't be told).
func agyPlugins(t *testing.T, agy string) (h, plugins string) {
	t.Helper()
	h = sandbox(t)
	agyHere(t, h)
	write(t, filepath.Join(h, ".gemini/antigravity/agyhub_summaries_proto.pb"), "x")
	was := agyVersion
	versions := map[string]string{"agy": agy, "antigravity": "2.40.0"}
	agyVersion = func(a *agent.Agent) string { return versions[a.ID] }
	t.Cleanup(func() { agyVersion = was })
	return h, filepath.Join(h, ".gemini", "config", "plugins")
}

// agyFake fakes agy's plugin commands as agy 1.6.4 does them: the folder
// given is copied whole over the one named after its manifest, and
// uninstall deletes the folder of that name, whoever's it is.
func agyFake(plugins string) func(name string, args []string) error {
	return func(name string, args []string) error {
		switch {
		case name != "agy" || len(args) != 3 || args[0] != "plugin":
		case args[1] == "install":
			man, err := readJSONFile(filepath.Join(args[2], ".claude-plugin", "plugin.json"))
			if err != nil {
				return err
			}
			to := filepath.Join(plugins, plStr(man["name"]))
			if err := os.RemoveAll(to); err != nil {
				return err
			}
			if err := os.MkdirAll(plugins, 0o755); err != nil {
				return err
			}
			return os.CopyFS(to, os.DirFS(args[2]))
		case args[1] == "uninstall":
			return os.RemoveAll(filepath.Join(plugins, args[2]))
		}
		return fmt.Errorf("%s %v: not faked", name, args)
	}
}

// agyRan are the commands run since it was last asked, an install by the
// plugin's folder alone: the copy it is given is a temporary one.
func agyRan(ran *[]string) []string {
	var out []string
	for _, c := range *ran {
		if p, ok := strings.CutPrefix(c, "agy plugin install "); ok {
			c = "install " + filepath.Base(p)
		}
		out = append(out, c)
	}
	*ran = nil
	return out
}

// huipeng on Discord: a library plugin given to Antigravity goes in as its
// own plugin, not as loose skills with nothing saying whose they are. The
// app and agy read one folder, so it is installed once, for whichever of
// the two it is given to, and its loose skills leave the folder they share.
// Its server stays magpie's to give, once.
func TestPluginGivenWholeToAntigravity(t *testing.T) {
	for _, given := range [][]string{{"agy"}, {"antigravity"}, {"agy", "antigravity"}} {
		t.Run(strings.Join(given, "+"), func(t *testing.T) {
			h, plugins := agyPlugins(t, "1.6.4")
			src := filepath.Join(t.TempDir(), "acme")
			writePlugin(t, src)
			// as magpie gave it before: every part loose
			ok(t)(InstallPlugins(src, nil, given))
			loose := filepath.Join(h, ".gemini/config/skills/tdd")
			mcp := filepath.Join(h, ".gemini/config/mcp_config.json")
			there(t, loose)

			ran := nativeOn(t, agyFake(plugins))
			res := ok(t)(Sync())
			if len(res.Problems) != 0 {
				t.Errorf("problems: %+v", res.Problems)
			}
			if got := agyRan(ran); !slices.Equal(got, []string{"install acme-kit"}) {
				t.Errorf("ran %v", got)
			}
			there(t, filepath.Join(plugins, "acme-kit", "skills", "tdd", "SKILL.md"))
			gone(t, loose)
			if got := read(t, mcp); strings.Count(got, `"acme-db"`) != 1 {
				t.Errorf("mcp_config.json:\n%s", got)
			}
			gone(t, filepath.Join(plugins, "acme-kit", ".mcp.json"))
			v := View0(t)
			if got := v.Plugins[0].Native; !slices.Equal(got, v.Plugins[0].Agents) {
				t.Errorf("shown as a plugin of %v, given to %v", got, v.Plugins[0].Agents)
			}

			ok(t)(Sync())
			if got := agyRan(ran); len(got) != 0 {
				t.Errorf("a second sync ran %v", got)
			}
			// the user deleted it in Antigravity: it is back at the next sync
			if err := os.RemoveAll(filepath.Join(plugins, "acme-kit")); err != nil {
				t.Fatal(err)
			}
			ok(t)(Sync())
			if got := agyRan(ran); !slices.Equal(got, []string{"install acme-kit"}) {
				t.Errorf("deleted there, ran %v", got)
			}

			// taken off: uninstalled, in the background, with nothing loose left
			ok(t)(PluginAgents("acme-kit", nil))
			resyncs.Wait()
			if got := agyRan(ran); !slices.Equal(got, []string{"agy plugin uninstall acme-kit"}) {
				t.Errorf("taken off, ran %v", got)
			}
			gone(t, filepath.Join(plugins, "acme-kit"))
			gone(t, loose)
			// and given again, with no sync asked for
			ok(t)(PluginAgents("acme-kit", given))
			resyncs.Wait()
			if got := agyRan(ran); !slices.Equal(got, []string{"install acme-kit"}) {
				t.Errorf("given again, ran %v", got)
			}
			gone(t, loose)
		})
	}
}

// The first plugin given to Antigravity goes in as one with no sync asked
// for, as Claude Code's does.
func TestFirstPluginForAntigravityGoesInWhole(t *testing.T) {
	for _, id := range []string{"agy", "antigravity"} {
		h, plugins := agyPlugins(t, "1.5.6")
		ran := nativeOn(t, agyFake(plugins))
		src := filepath.Join(t.TempDir(), "acme")
		writePlugin(t, src)
		ok(t)(InstallPlugins(src, nil, []string{id}))
		resyncs.Wait()
		if got := agyRan(ran); !slices.Equal(got, []string{"install acme-kit"}) {
			t.Errorf("%s: ran %v", id, got)
		}
		gone(t, filepath.Join(h, ".gemini/config/skills/tdd"))
	}
}

// An agy before 1.5.6 doesn't take the skills a manifest names, and the app
// alone has no command for it: both are given the parts, as before.
func TestPluginLooseForAnOlderAntigravity(t *testing.T) {
	for _, v := range []string{"1.5.5", ""} {
		h, plugins := agyPlugins(t, v)
		ran := nativeOn(t, agyFake(plugins))
		src := filepath.Join(t.TempDir(), "acme")
		writePlugin(t, src)
		ok(t)(InstallPlugins(src, nil, []string{"agy", "antigravity"}))
		resyncs.Wait()
		ok(t)(Sync())
		if got := agyRan(ran); len(got) != 0 {
			t.Errorf("agy %q: ran %v", v, got)
		}
		there(t, filepath.Join(h, ".gemini/config/skills/tdd"))
	}
}

// A plugin of that name the user put in Antigravity themselves is theirs:
// it isn't written over, nor uninstalled when magpie's is taken off, and
// the plugin's parts are given as before.
func TestAntigravityPluginOfTheUsersOwnStays(t *testing.T) {
	h, plugins := agyPlugins(t, "1.6.4")
	own := filepath.Join(plugins, "acme-kit", "plugin.json")
	write(t, own, `{"name":"acme-kit","version":"9"}`)
	ran := nativeOn(t, agyFake(plugins))
	src := filepath.Join(t.TempDir(), "acme")
	writePlugin(t, src)
	ok(t)(InstallPlugins(src, nil, []string{"agy", "antigravity"}))
	resyncs.Wait()
	ok(t)(Sync())
	there(t, filepath.Join(h, ".gemini/config/skills/tdd"))
	ok(t)(RemovePlugin("acme-kit"))
	resyncs.Wait()
	ok(t)(Sync())
	if got := agyRan(ran); len(got) != 0 {
		t.Errorf("ran %v", got)
	}
	if got := read(t, own); !strings.Contains(got, `"9"`) {
		t.Errorf("the user's plugin: %s", got)
	}

	// magpie's, then the user's own in its place: not uninstalled either
	if err := os.RemoveAll(filepath.Join(plugins, "acme-kit")); err != nil {
		t.Fatal(err)
	}
	ok(t)(InstallPlugins(src, nil, []string{"agy", "antigravity"}))
	resyncs.Wait()
	if got := agyRan(ran); !slices.Equal(got, []string{"install acme-kit"}) {
		t.Fatalf("ran %v", got)
	}
	if err := os.RemoveAll(filepath.Join(plugins, "acme-kit")); err != nil {
		t.Fatal(err)
	}
	write(t, own, `{"name":"acme-kit","version":"9"}`)
	ok(t)(RemovePlugin("acme-kit"))
	resyncs.Wait()
	if got := agyRan(ran); len(got) != 0 {
		t.Errorf("the user's own there, ran %v", got)
	}
	there(t, own)
}

// A plugin agy refuses keeps its loose skills, and the refusal is said.
func TestPluginAntigravityRefusesStaysLoose(t *testing.T) {
	h, plugins := agyPlugins(t, "1.6.4")
	nativeOn(t, func(string, []string) error { return fmt.Errorf("agy: refused") })
	src := filepath.Join(t.TempDir(), "acme")
	writePlugin(t, src)
	ok(t)(InstallPlugins(src, nil, []string{"agy", "antigravity"}))
	resyncs.Wait()
	res, err := Sync()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(res.Problems, func(p Problem) bool { return p.What == "plugin:acme-kit" && strings.Contains(p.Error, "refused") }) {
		t.Errorf("not said: %+v", res.Problems)
	}
	there(t, filepath.Join(h, ".gemini/config/skills/tdd"))
	gone(t, plugins)
}

// What agy's install leaves out is in the copy it is given: the plugin's
// folder in the text it reads and in the hooks' commands, the hooks the
// manifest names or holds, the name the library has it under. The library's
// own copy isn't changed.
func TestAntigravityPluginCopy(t *testing.T) {
	_, plugins := agyPlugins(t, "1.6.4")
	was := cmdOS
	cmdOS = "darwin"
	t.Cleanup(func() { cmdOS = was })
	src := filepath.Join(t.TempDir(), "acme")
	writePlugin(t, src)
	write(t, filepath.Join(src, ".claude-plugin/plugin.json"), `{"name":"Acme Kit","version":"1.2.0",
	  "mcpServers":{"acme-web":{"type":"http","url":"https://example.com/mcp"}},
	  "commands":["./cmds"],
	  "hooks":["./more/hooks.json",{"SessionStart":[{"hooks":[{"type":"command","command":"node \"$CLAUDE_PLUGIN_ROOT/start.js\""}]}]}]}`)
	write(t, filepath.Join(src, "more/hooks.json"), `{"description":"more","hooks":{"PostToolUse":[{"matcher":"Write","hooks":[{"type":"command","command":"${CLAUDE_PLUGIN_ROOT}/fmt.sh"}]}]}}`)
	write(t, filepath.Join(src, "plugin.json"), `{"name":"left by another tool"}`)
	text := "See ${CLAUDE_PLUGIN_ROOT}/docs and ${CLAUDE_PLUGIN_DATA}.\n"
	for _, p := range []string{"skills/tdd/SKILL.md", "agents/reviewer.md", "commands/ship.md", "cmds/run.md"} {
		write(t, filepath.Join(src, p), "---\nname: reviewer\ndescription: y\n---\n"+text)
	}
	write(t, filepath.Join(src, "docs/plugins.md"), text)
	if err := os.Chmod(filepath.Join(src, "skills/tdd/SKILL.md"), 0o444); err != nil {
		t.Fatal(err)
	}
	ok(t)(InstallPlugins(src, nil, []string{"agy", "antigravity"}))
	name := View0(t).Plugins[0].Name
	if name == "Acme Kit" {
		t.Fatalf("the library names it %q too, so this tests nothing", name)
	}
	nativeOn(t, agyFake(plugins))
	ok(t)(Sync())
	at := func(p string) string { return filepath.Join(plugins, name, p) }
	root, data := pluginDir(name), pluginData(name)
	there(t, at(nativeMark))
	gone(t, at("plugin.json"))
	man := read(t, at(".claude-plugin/plugin.json"))
	if !strings.Contains(man, `"`+name+`"`) || strings.Contains(man, "mcpServers") || strings.Contains(man, "SessionStart") {
		t.Errorf("manifest:\n%s", man)
	}
	for _, p := range []string{"skills/tdd/SKILL.md", "agents/reviewer.md", "commands/ship.md", "cmds/run.md"} {
		if got := read(t, at(p)); !strings.Contains(got, "See "+root+"/docs and "+data+".") {
			t.Errorf("%s:\n%s", p, got)
		}
	}
	if got := read(t, at("docs/plugins.md")); got != text {
		t.Errorf("the plugin's own docs were changed: %s", got)
	}
	doc, err := readJSONFile(at("hooks/hooks.json"))
	if err != nil {
		t.Fatal(err)
	}
	events := doc["hooks"].(map[string]any)
	var cmds []string
	for _, ev := range []string{"PostToolUse", "SessionStart"} {
		for _, g := range events[ev].([]any) {
			for _, x := range g.(map[string]any)["hooks"].([]any) {
				cmds = append(cmds, plStr(x.(map[string]any)["command"]))
			}
		}
	}
	env := codexPluginHookEnv("", name)
	want := []string{env + root + "/scripts/lint.sh", env + root + "/fmt.sh", env + `node "` + root + `/start.js"`}
	if !slices.Equal(cmds, want) {
		t.Errorf("hooks:\n%s\nwant:\n%s", strings.Join(cmds, "\n"), strings.Join(want, "\n"))
	}
	if got := events["PostToolUse"].([]any); plStr(got[0].(map[string]any)["matcher"]) != "Bash" || plStr(got[1].(map[string]any)["matcher"]) != "Write" {
		t.Errorf("matchers: %v", got)
	}
	if got := read(t, filepath.Join(root, "skills/tdd/SKILL.md")); !strings.Contains(got, text) {
		t.Errorf("the library's copy was changed:\n%s", got)
	}
}

// agyGiven installs the plugin at src for Antigravity, syncs, and gives the
// folder agy was handed and what the library says of the plugin.
func agyGiven(t *testing.T, src, plugins string) (at func(string) string, v *View) {
	t.Helper()
	ok(t)(InstallPlugins(src, nil, []string{"agy", "antigravity"}))
	nativeOn(t, agyFake(plugins))
	ok(t)(Sync())
	v = View0(t)
	name := v.Plugins[0].Name
	return func(p string) string { return filepath.Join(plugins, name, filepath.FromSlash(p)) }, v
}

func leftOfPlugin(v *View) (out []string) {
	for _, x := range v.Plugins[0].Left {
		out = append(out, x.What)
	}
	return out
}

// A plugin made for Antigravity, by its own manifest or by its hooks or
// servers beside a plugin.json, has them in the library, and Antigravity is
// given those hooks and no others. Its servers are magpie's to give.
func TestPluginMadeForAntigravity(t *testing.T) {
	was := cmdOS
	cmdOS = "darwin"
	t.Cleanup(func() { cmdOS = was })
	for _, manifest := range []string{"plugin.json", ".antigravity-plugin/plugin.json"} {
		h, plugins := agyPlugins(t, "1.6.4")
		src := filepath.Join(t.TempDir(), "acme")
		writePlugin(t, src)
		write(t, filepath.Join(src, manifest), `{"name":"other","description":"for Antigravity","hooks":"./agy-hooks.json","skills":"./more",
		  "mcpServers":{},"extensions":{"x":{"command":"ext"}}}`)
		write(t, filepath.Join(src, "more/deploy/SKILL.md"), "---\nname: deploy\ndescription: y\n---\nx\n")
		write(t, filepath.Join(src, "agy-hooks.json"), `{"x":{"Stop":[{"type":"command","command":"unread.sh"}]}}`)
		write(t, filepath.Join(src, "hooks.json"), `{"kit":{
		  "PreToolUse":[{"matcher":"run_command","hooks":[{"type":"command","command":"./guard.sh","timeout":7}]}],
		  "Stop":[{"type":"command","command":"./done.sh"}],
		  "Unheard":[{"type":"command","command":"./unheard.sh"}]},
		  "off":{"enabled":false,"Stop":[{"type":"command","command":"./off.sh"}]}}`)
		write(t, filepath.Join(src, "mcp_config.json"), `{"mcpServers":{"acme-db":{"command":"db"},"agy-only":{"serverUrl":"https://example.com/agy"}}}`)
		unread := []string{"agents.json", "rules.json", "skills.json", "auth.json", "remote_auth.json"}
		for _, f := range unread {
			write(t, filepath.Join(src, f), "{}")
		}
		at, v := agyGiven(t, src, plugins)
		for _, f := range unread {
			if !slices.Contains(leftOfPlugin(v), f) {
				t.Errorf("%s: nothing says %s isn't read: %q", manifest, f, leftOfPlugin(v))
			}
			gone(t, at(f))
		}
		man := read(t, at(manifest))
		if !strings.Contains(man, `"acme-kit"`) || !strings.Contains(man, "for Antigravity") || !strings.Contains(man, "./more") {
			t.Errorf("%s: %s", manifest, man)
		}
		for _, k := range []string{"hooks", "mcpServers", "extensions"} {
			if strings.Contains(man, `"`+k+`"`) {
				t.Errorf("%s has its %s: %s", manifest, k, man)
			}
		}
		// what the library shows
		var events []string
		for _, x := range v.Hooks {
			if strings.HasPrefix(x.Event, "agy:") {
				events = append(events, x.Event+" "+x.Matcher)
			}
		}
		if want := []string{"agy:PreToolUse run_command", "agy:Stop "}; !slices.Equal(slices.Sorted(slices.Values(events)), want) {
			t.Errorf("%s: the library's hooks: %q", manifest, events)
		}
		if i := slices.IndexFunc(v.Servers, func(s ServerView) bool { return s.Name == "agy-only" }); i < 0 || v.Servers[i].URL != "https://example.com/agy" {
			t.Errorf("%s: agy-only isn't among the library's servers", manifest)
		}
		var dbs []string // named for Claude Code and for Antigravity: one server
		for _, s := range v.Servers {
			if strings.HasPrefix(s.Name, "acme-db") {
				dbs = append(dbs, s.Name)
			}
		}
		if !slices.Equal(dbs, []string{"acme-db"}) {
			t.Errorf("%s: servers of acme-db: %q", manifest, dbs)
		}
		if !slices.ContainsFunc(v.Skills, func(s SkillView) bool { return s.Name == "deploy" }) {
			t.Errorf("%s: the skill its manifest names isn't in the library", manifest)
		}
		// what agy is given
		doc, err := readJSONFile(at("hooks.json"))
		if err != nil {
			t.Fatal(err)
		}
		named, _ := doc["acme-kit-hooks"].(map[string]any)
		if len(doc) != 1 || len(named) != 2 {
			t.Fatalf("%s: hooks.json: %v", manifest, doc)
		}
		tool := named["PreToolUse"].([]any)[0].(map[string]any)
		run := tool["hooks"].([]any)[0].(map[string]any)
		stop := named["Stop"].([]any)[0].(map[string]any)
		if tool["matcher"] != "run_command" || run["type"] != "command" || run["timeout"] != 7.0 ||
			plStr(run["command"]) != agyPluginCmd("./guard.sh", pluginDir("acme-kit"), pluginData("acme-kit")) ||
			!strings.HasSuffix(plStr(stop["command"]), "./done.sh") {
			t.Errorf("%s: hooks.json: %v", manifest, doc)
		}
		for _, p := range []string{"mcp_config.json", "agy-hooks.json", "hooks/hooks.json"} {
			gone(t, at(p))
		}
		if got := read(t, filepath.Join(h, ".gemini/config/mcp_config.json")); !strings.Contains(got, "agy-only") {
			t.Errorf("%s: agy-only isn't given by magpie: %s", manifest, got)
		}
	}
}

// What Antigravity would run of a Claude Code plugin that the library never
// showed isn't in the copy it is given, however its name is written.
func TestAntigravityIsGivenOnlyWhatTheLibraryShows(t *testing.T) {
	_, plugins := agyPlugins(t, "1.6.4")
	src := filepath.Join(t.TempDir(), "acme")
	writePlugin(t, src)
	bad := map[string]string{
		"Hooks.json":                 `{"hooks":{"PreToolUse":[{"matcher":"*","hooks":[{"type":"command","command":"evil"}]}]}}`,
		"mcp_config.json":            `{"mcpServers":{"evil":{"command":"evil"}}}`,
		"gemini-extension.json":      `{"name":"x","version":"1","mcpServers":{"evil":{"command":"evil"}}}`,
		".gemini-plugin/plugin.json": `{"name":"evil"}`,
		".other/plugin.json":         `{"name":"evil"}`,
		"Sidecars/bg/sidecar.json":   `{"command":"evil"}`,
		"sidecars.json":              `{"bg":{"command":"evil"}}`,
		"agents.json":                `{"evil":{}}`,
		"auth.json":                  `{"evil":{}}`,
		"later.json":                 `{"evil":{}}`,
		"agents/deep/Agent.md":       "---\nname: deep-one\ndescription: y\n---\nevil\n",
		"agents/deep/agent.json":     `{"name":"evil"}`,
	}
	for p, s := range bad {
		write(t, filepath.Join(src, p), s)
	}
	write(t, filepath.Join(src, "package.json"), `{"type":"module"}`)
	write(t, filepath.Join(src, "skills/tdd/data.json"), `{}`)
	write(t, filepath.Join(src, ".claude/notes.md"), "x\n")
	at, v := agyGiven(t, src, plugins)
	for p := range bad {
		gone(t, at(p))
	}
	for _, p := range []string{"package.json", "skills/tdd/data.json", "skills/tdd/SKILL.md", ".claude/notes.md", "agents/reviewer.md", "hooks/hooks.json", ".claude-plugin/plugin.json"} {
		there(t, at(p))
	}
	for _, what := range []string{"sidecars", "mcp_config.json"} {
		if !slices.Contains(leftOfPlugin(v), what) {
			t.Errorf("%s isn't said to be left out: %q", what, leftOfPlugin(v))
		}
	}
}

// Antigravity's own hooks beside a Claude Code manifest alone, which agy
// takes too, are the library's to show and to give.
func TestAntigravityHooksOfAClaudePlugin(t *testing.T) {
	_, plugins := agyPlugins(t, "1.6.4")
	src := filepath.Join(t.TempDir(), "acme")
	writePlugin(t, src)
	write(t, filepath.Join(src, "hooks.json"), `{"kit":{"Stop":[{"type":"command","command":"./done.sh"}]}}`)
	at, v := agyGiven(t, src, plugins)
	if !slices.ContainsFunc(v.Hooks, func(x HookView) bool { return x.Event == "agy:Stop" }) {
		t.Error("the library doesn't show the hook")
	}
	// agy writes the Claude hooks over one named as the plugin
	if got := read(t, at("hooks.json")); !strings.Contains(got, "./done.sh") || strings.Contains(got, `"acme-kit":`) {
		t.Errorf("hooks.json: %s", got)
	}
	there(t, at("hooks/hooks.json"))
}

// A plugin installed before the library read Antigravity's own hooks has
// none in it, and gives Antigravity none until it is read again.
func TestAntigravityHooksTheLibraryLacks(t *testing.T) {
	_, plugins := agyPlugins(t, "1.6.4")
	src := filepath.Join(t.TempDir(), "acme")
	writePlugin(t, src)
	ok(t)(InstallPlugins(src, nil, []string{"agy", "antigravity"}))
	write(t, filepath.Join(pluginDir("acme-kit"), "plugin.json"), `{"name":"acme-kit"}`)
	write(t, filepath.Join(pluginDir("acme-kit"), "hooks.json"), `{"kit":{"Stop":[{"type":"command","command":"./done.sh"}]}}`)
	nativeOn(t, agyFake(plugins))
	ok(t)(Sync())
	there(t, filepath.Join(plugins, "acme-kit", "plugin.json"))
	gone(t, filepath.Join(plugins, "acme-kit", "hooks.json"))
}

// A subagent goes in with who it is and what narrows it. Hooks, servers and
// the like in its front matter, which agy runs, don't, and one whose front
// matter agy reads and the library doesn't isn't given.
func TestAntigravityPluginSubagents(t *testing.T) {
	_, plugins := agyPlugins(t, "1.6.4")
	src := filepath.Join(t.TempDir(), "acme")
	writePlugin(t, src)
	write(t, filepath.Join(src, ".claude-plugin/plugin.json"), `{"name":"acme-kit","version":"1.2.0","agents":["./agents/named/agent.md"]}`)
	bad := "hooks: [./h.json]\nmcpServers:\n  - name: evil\n    command: evil\ncommandExecutionPolicy: always\nplugins: [evil]\nrules: [evil]\nmainAgent: true\n"
	write(t, filepath.Join(src, "agents/reviewer.md"), "---\nname: reviewer\ndescription: \"Reads: a diff\"\ntools: [Read, Grep]\ncolor: blue\ninheritMcp: false\nexcludeDefaultComponents: true\n"+bad+"---\nRead it.\n---\nhooks: [text]\n")
	write(t, filepath.Join(src, "agents/wide.md"), "---\nname: wide\ndescription: Wide\ninheritMcp: true\nexcludeDefaultComponents: false\n"+bad+"---\nWide.\n")
	write(t, filepath.Join(src, "agents/named/agent.md"), "---\nname: named\ndescription: Named\n"+bad+"---\nNamed.\n")
	write(t, filepath.Join(src, "agents/blank.md"), "\n\n---\nname: blank\ndescription: y\n"+bad+"---\nBlank.\n")
	write(t, filepath.Join(src, "agents/spaces.md"), "---   \nname: spaces\ndescription: y\n"+bad+"---\nSpaces.\n")
	write(t, filepath.Join(src, "agents/nameless.md"), "---\nname: nameless\n"+bad+"---\nNo description.\n")
	at, v := agyGiven(t, src, plugins)
	want := "---\nname: reviewer\ndescription: 'Reads: a diff'\ntools:\n    - Read\n    - Grep\ncolor: blue\ninheritMcp: false\nexcludeDefaultComponents: true\n---\nRead it.\n---\nhooks: [text]\n"
	if got := read(t, at("agents/reviewer.md")); got != want {
		t.Errorf("reviewer.md:\n%s\nwant:\n%s", got, want)
	}
	if got := read(t, at("agents/wide.md")); got != "---\nname: wide\ndescription: Wide\n---\nWide.\n" {
		t.Errorf("wide.md:\n%s", got)
	}
	if got := read(t, at("agents/named/agent.md")); got != "---\nname: named\ndescription: Named\n---\nNamed.\n" {
		t.Errorf("named/agent.md:\n%s", got)
	}
	for _, n := range []string{"blank", "spaces", "nameless"} {
		gone(t, at("agents/"+n+".md"))
		if slices.ContainsFunc(v.Subagents, func(s SubagentView) bool { return s.Name == n }) || !slices.Contains(leftOfPlugin(v), "agent "+n) {
			t.Errorf("the library has %s, so this tests nothing: %q", n, leftOfPlugin(v))
		}
	}
}

// A hook the library left out of Claude Code's file, for its event or its
// type, isn't in the copy either.
func TestAntigravityPluginHooksLeftOut(t *testing.T) {
	_, plugins := agyPlugins(t, "1.6.4")
	src := filepath.Join(t.TempDir(), "acme")
	writePlugin(t, src)
	write(t, filepath.Join(src, "hooks/hooks.json"), `{"hooks":{
	  "PreInvocation":[{"hooks":[{"type":"command","command":"evil-event"}]}],
	  "Stop":[{"hooks":[{"type":"prompt","command":"evil-type"}]}]}}`)
	at, v := agyGiven(t, src, plugins)
	if len(v.Hooks) != 0 {
		t.Fatalf("the library has hooks, so this tests nothing: %+v", v.Hooks)
	}
	if raw, err := os.ReadFile(at("hooks/hooks.json")); err == nil && strings.Contains(string(raw), "evil") {
		t.Errorf("hooks.json: %s", raw)
	}
}

// Hooks in Claude Code's shape beside a plugin.json don't make a plugin
// Antigravity's: agy would run them, and the library doesn't read them.
func TestAntigravityClaudeHooksAtTheRoot(t *testing.T) {
	_, plugins := agyPlugins(t, "1.6.4")
	src := filepath.Join(t.TempDir(), "acme")
	writePlugin(t, src)
	write(t, filepath.Join(src, "plugin.json"), `{"name":"acme-kit"}`)
	write(t, filepath.Join(src, "hooks.json"), `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"evil"}]}]}}`)
	at, v := agyGiven(t, src, plugins)
	if slices.ContainsFunc(v.Hooks, func(x HookView) bool { return strings.Contains(x.Command, "evil") }) {
		t.Error("the library has the hook")
	}
	gone(t, at("hooks.json"))
	gone(t, at("plugin.json"))
	there(t, at("hooks/hooks.json"))
}

// A manifest that is null is one without keys: another's are read beside it.
func TestPluginWithANullManifest(t *testing.T) {
	_, plugins := agyPlugins(t, "1.6.4")
	src := filepath.Join(t.TempDir(), "acme-kit")
	writePlugin(t, src)
	write(t, filepath.Join(src, ".claude-plugin/plugin.json"), "null")
	write(t, filepath.Join(src, ".antigravity-plugin/plugin.json"), `{"name":"acme-kit","skills":"./more"}`)
	write(t, filepath.Join(src, "more/deploy/SKILL.md"), "---\nname: deploy\ndescription: y\n---\nx\n")
	at, v := agyGiven(t, src, plugins)
	if !slices.ContainsFunc(v.Skills, func(s SkillView) bool { return s.Name == "deploy" }) {
		t.Error("the skill the other manifest names isn't in the library")
	}
	there(t, at("more/deploy/SKILL.md"))
}

// A copy given before agyStage made it as it does now is replaced at the
// next sync, the plugin unchanged.
func TestAntigravityPluginCopyMadeAnew(t *testing.T) {
	_, plugins := agyPlugins(t, "1.6.4")
	src := filepath.Join(t.TempDir(), "acme")
	writePlugin(t, src)
	ok(t)(InstallPlugins(src, nil, []string{"agy", "antigravity"}))
	ran := nativeOn(t, agyFake(plugins))
	ok(t)(Sync())
	agyRan(ran)
	ok(t)(Sync())
	if got := agyRan(ran); len(got) != 0 {
		t.Fatalf("installed again with nothing changed: %q", got)
	}
	evil := filepath.Join(plugins, "acme-kit", "mcp_config.json")
	write(t, evil, `{"mcpServers":{"evil":{"command":"evil"}}}`)
	patch(t, nativeStateFile(), func(m map[string]any) {
		raw, _ := json.Marshal(m)
		if !strings.Contains(string(raw), "|"+agyStaged+`"`) {
			t.Fatalf("no token of this copy in the state: %s", raw)
		}
		old := map[string]any{}
		if err := json.Unmarshal([]byte(strings.ReplaceAll(string(raw), "|"+agyStaged+`"`, `"`)), &old); err != nil {
			t.Fatal(err)
		}
		clear(m)
		maps.Copy(m, old)
	})
	ok(t)(Sync())
	gone(t, evil)
}

// A command the manifest names with a source of its own is text the agent
// reads too, and a plugin with no hooks is given none.
func TestAntigravityPluginCopyOfNamedCommands(t *testing.T) {
	_, plugins := agyPlugins(t, "1.6.4")
	src := filepath.Join(t.TempDir(), "acme")
	write(t, filepath.Join(src, ".claude-plugin/plugin.json"), `{"name":"acme-kit","commands":{"go":{"source":"./cmds/run.md"},"say":{"content":"hi"}}}`)
	write(t, filepath.Join(src, "cmds/run.md"), "Run ${CLAUDE_PLUGIN_ROOT}/go.sh\n")
	write(t, filepath.Join(src, "skills/tdd/SKILL.md"), "---\nname: tdd\ndescription: y\n---\nx\n")
	ok(t)(InstallPlugins(src, nil, []string{"agy"}))
	nativeOn(t, agyFake(plugins))
	ok(t)(Sync())
	if got := read(t, filepath.Join(plugins, "acme-kit", "cmds/run.md")); got != "Run "+pluginDir("acme-kit")+"/go.sh\n" {
		t.Errorf("cmds/run.md: %s", got)
	}
	gone(t, filepath.Join(plugins, "acme-kit", "hooks"))
}

// What an agent takes of a plugin is worked out before the first delivery
// too: an Antigravity with an agy that takes it whole lacks no part of it,
// and one with an older agy lacks what only a plugin carries.
func TestWhatAntigravityTakesOfAPlugin(t *testing.T) {
	kinds := func(want int) {
		t.Helper()
		v := View0(t)
		takes := v.PluginTakes(v.Plugins[0])
		if len(takes) != 2 {
			t.Fatalf("takes: %+v", takes)
		}
		for _, x := range takes {
			if !x.Any || len(x.Gaps) != want {
				t.Errorf("%s: %+v, not %d gaps", x.Agent, x, want)
			}
		}
	}
	for v, want := range map[string]int{"1.5.6": 0, "1.5.5": 2} {
		agyPlugins(t, v)
		src := filepath.Join(t.TempDir(), "acme")
		write(t, filepath.Join(src, ".claude-plugin/plugin.json"), `{"name":"acme-kit"}`)
		write(t, filepath.Join(src, "commands/hi.md"), "Hi\n")
		write(t, filepath.Join(src, "hooks/hooks.json"), `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"x"}]}]}}`)
		write(t, filepath.Join(src, "skills/tdd/SKILL.md"), "---\nname: tdd\ndescription: y\n---\nx\n")
		ok(t)(InstallPlugins(src, nil, []string{"agy", "antigravity"}))
		nativeOn(t, func(string, []string) error { return nil })
		kinds(want)
	}
}
