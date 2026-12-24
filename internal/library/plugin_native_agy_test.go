package library

import (
	"fmt"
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
		write(t, filepath.Join(src, p), "---\nname: x\ndescription: y\n---\n"+text)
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

// A plugin that comes with Antigravity's own manifest, or its own hooks or
// servers, is given as its author made it for Antigravity, but for the
// servers magpie gives it already.
func TestPluginMadeForAntigravityKeepsItsOwn(t *testing.T) {
	for _, manifest := range []string{"plugin.json", ".antigravity-plugin/plugin.json"} {
		_, plugins := agyPlugins(t, "1.6.4")
		src := filepath.Join(t.TempDir(), "acme")
		writePlugin(t, src)
		write(t, filepath.Join(src, manifest), `{"name":"other","description":"for Antigravity","hooks":"./agy-hooks.json"}`)
		write(t, filepath.Join(src, "hooks.json"), `{"acme-kit":{"PreToolUse":[]}}`)
		write(t, filepath.Join(src, "mcp_config.json"), `{"mcpServers":{"acme-db":{"command":"db"},"agy-only":{"command":"x"}}}`)
		ok(t)(InstallPlugins(src, nil, []string{"agy", "antigravity"}))
		nativeOn(t, agyFake(plugins))
		ok(t)(Sync())
		at := func(p string) string { return filepath.Join(plugins, "acme-kit", p) }
		if got := read(t, at(manifest)); !strings.Contains(got, `"acme-kit"`) || !strings.Contains(got, "for Antigravity") || !strings.Contains(got, "agy-hooks.json") {
			t.Errorf("%s: %s", manifest, got)
		}
		if got := read(t, at("hooks.json")); !strings.Contains(got, "PreToolUse") {
			t.Errorf("%s: hooks.json: %s", manifest, got)
		}
		if got := read(t, at("mcp_config.json")); strings.Contains(got, "acme-db") || !strings.Contains(got, "agy-only") {
			t.Errorf("%s: mcp_config.json: %s", manifest, got)
		}
	}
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
