package library

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/agent"
)

// nativeOn turns the plugins' delivery on for a test, with each agent's
// command faked by fake and recorded in *ran as "<agent> <args>".
func nativeOn(t *testing.T, fake func(name string, args []string) error) (ran *[]string) {
	t.Helper()
	d, r, b := nativeDelivery, nativeRun, nativeBin
	ran = &[]string{}
	nativeDelivery = true
	nativeBin = func(a *agent.Agent) string { return "/fake/" + a.ID }
	nativeRun = func(bin string, env []string, args ...string) (string, error) {
		name := filepath.Base(bin)
		*ran = append(*ran, name+" "+strings.Join(args, " "))
		if name == "codex" && !slices.Contains(env, "CODEX_HOME="+codexDir()) {
			t.Errorf("codex ran without its CODEX_HOME: %v", env)
		}
		return "", fake(name, args)
	}
	t.Cleanup(func() {
		resyncs.Wait()
		nativeDelivery, nativeRun, nativeBin = d, r, b
	})
	return ran
}

func patch(t *testing.T, p string, f func(map[string]any)) {
	t.Helper()
	if err := patchJSON(p, f); err != nil {
		t.Fatal(err)
	}
}

// nativeAgents fakes Claude Code's and Codex's plugin commands, leaving
// their files as the real ones do (Claude Code 2.1.327, Codex 0.172.0,
// each tried in a sandbox).
func nativeAgents(t *testing.T, h string) func(name string, args []string) error {
	cl := filepath.Join(h, ".claude")
	known := filepath.Join(cl, "plugins", "known_marketplaces.json")
	installed := filepath.Join(cl, "plugins", "installed_plugins.json")
	settings := filepath.Join(cl, "settings.json")
	toml := filepath.Join(h, ".codex", "config.toml")
	return func(name string, args []string) error {
		cmd := strings.Join(args, " ")
		switch {
		case name == "claude" && cmd == "plugin marketplace add "+pluginsDir():
			if !isFile(filepath.Join(pluginsDir(), ".claude-plugin", "marketplace.json")) {
				return fmt.Errorf("no marketplace.json")
			}
			patch(t, known, func(m map[string]any) {
				m[nativeMarket] = map[string]any{"source": map[string]any{"source": "directory", "path": pluginsDir()}, "installLocation": pluginsDir()}
			})
		case name == "claude" && cmd == "plugin marketplace update "+nativeMarket:
		case name == "claude" && cmd == "plugin marketplace remove "+nativeMarket:
			patch(t, known, func(m map[string]any) { delete(m, nativeMarket) })
		case name == "claude" && strings.HasPrefix(cmd, "plugin install "):
			id := strings.TrimPrefix(cmd, "plugin install ")
			patch(t, installed, func(m map[string]any) {
				m["version"] = 2
				p, _ := m["plugins"].(map[string]any)
				if p == nil {
					p = map[string]any{}
				}
				p[id] = []any{map[string]any{"scope": "user", "installPath": filepath.Join(cl, "plugins", "cache", nativeMarket, "x"), "version": "1.2.0"}}
				m["plugins"] = p
			})
			patch(t, settings, func(m map[string]any) {
				on, _ := m["enabledPlugins"].(map[string]any)
				if on == nil {
					on = map[string]any{}
				}
				on[id] = true
				m["enabledPlugins"] = on
			})
		case name == "claude" && strings.HasPrefix(cmd, "plugin uninstall --keep-data "):
			id := strings.TrimPrefix(cmd, "plugin uninstall --keep-data ")
			patch(t, installed, func(m map[string]any) { delete(m["plugins"].(map[string]any), id) })
			patch(t, settings, func(m map[string]any) { delete(m["enabledPlugins"].(map[string]any), id) })
		case name == "codex" && cmd == "plugin marketplace add "+pluginsDir():
			b, _ := os.ReadFile(toml)
			write(t, toml, string(b)+fmt.Sprintf("\n[marketplaces.%s]\nsource_type = \"local\"\nsource = %q\n", nativeMarket, realDir(pluginsDir())))
		case name == "codex" && cmd == "plugin marketplace remove "+nativeMarket:
			b, _ := os.ReadFile(toml)
			before, after, _ := strings.Cut(string(b), "[marketplaces."+nativeMarket+"]")
			if _, rest, ok := strings.Cut(after, "\n["); ok {
				before += "[" + rest
			}
			write(t, toml, before)
		case name == "codex" && strings.HasPrefix(cmd, "plugin add "):
			b, _ := os.ReadFile(toml)
			write(t, toml, string(b)+fmt.Sprintf("\n[plugins.%q]\nenabled = true\n", strings.TrimPrefix(cmd, "plugin add ")))
		case name == "codex" && strings.HasPrefix(cmd, "plugin remove "):
			b, _ := os.ReadFile(toml)
			s := strings.Replace(string(b), fmt.Sprintf("\n[plugins.%q]\nenabled = true\n", strings.TrimPrefix(cmd, "plugin remove ")), "", 1)
			write(t, toml, s)
		default:
			return fmt.Errorf("%s %s: not faked", name, cmd)
		}
		return nil
	}
}

// A plugin given to Claude Code and Codex goes into each as its own
// plugin, by its own commands, from the library's folder as a
// marketplace, and none of its parts go in loose beside it: not the
// skills that came out as a list of personal skills (jtbbtnt54249 on X),
// nor its hooks or server. One given before as loose parts is moved over
// at the next sync, with nothing left twice. An agent with no plugins of
// its own keeps getting the parts. A second sync runs nothing.
func TestPluginGivenWholeToAgentsWithPlugins(t *testing.T) {
	h := sandbox(t)
	pluginAgents(t, h)
	src := filepath.Join(t.TempDir(), "acme")
	writePlugin(t, src)
	// as magpie gave it before: every part loose
	ok(t)(InstallPlugins(src, nil, []string{"claude", "codex", "opencode"}))
	settings := filepath.Join(h, ".claude/settings.json")
	there(t, filepath.Join(h, ".claude/skills/tdd"))
	if got := read(t, settings); !strings.Contains(got, "echo done") {
		t.Fatalf("before: claude has no hooks:\n%s", got)
	}
	if c := read(t, filepath.Join(h, ".codex/hooks.json")); !strings.Contains(c, "echo done") {
		t.Fatalf("before: codex has no hooks:\n%s", c)
	}

	ran := nativeOn(t, nativeAgents(t, h))
	res := ok(t)(Sync())
	for _, p := range res.Problems {
		if strings.HasPrefix(p.What, "plugin") {
			t.Errorf("problem: %+v", p)
		}
	}
	want := []string{
		"claude plugin marketplace add " + pluginsDir(),
		"claude plugin install acme-kit@magpie-library",
		"codex plugin marketplace add " + pluginsDir(),
		"codex plugin add acme-kit@magpie-library",
	}
	if !slices.Equal(*ran, want) {
		t.Errorf("ran:\n%s\nwant:\n%s", strings.Join(*ran, "\n"), strings.Join(want, "\n"))
	}
	var market struct {
		Name    string
		Plugins []struct{ Name, Source, Version string }
	}
	if err := json.Unmarshal([]byte(read(t, filepath.Join(pluginsDir(), ".claude-plugin", "marketplace.json"))), &market); err != nil {
		t.Fatal(err)
	}
	if market.Name != nativeMarket || len(market.Plugins) != 1 || market.Plugins[0].Source != "./acme-kit" || market.Plugins[0].Version != "1.2.0" {
		t.Errorf("marketplace.json: %+v", market)
	}

	// Claude Code: nothing loose of it left
	got := read(t, settings)
	for _, no := range []string{"echo done", "lint.sh", "compacting"} {
		if strings.Contains(got, no) {
			t.Errorf("claude settings still have %q:\n%s", no, got)
		}
	}
	gone(t, filepath.Join(h, ".claude/skills/tdd"))
	gone(t, filepath.Join(h, ".claude/agents/reviewer.md"))
	gone(t, filepath.Join(h, ".claude/commands/acme-kit"))
	if cj := read(t, filepath.Join(h, ".claude.json")); strings.Contains(cj, "acme-db") {
		t.Errorf("claude still has the plugin's server:\n%s", cj)
	}
	// Codex: its skills, hooks and server come with the plugin
	gone(t, filepath.Join(h, ".codex/skills/tdd"))
	gone(t, filepath.Join(h, ".agents/skills/tdd"))
	if c, _ := os.ReadFile(filepath.Join(h, ".codex/hooks.json")); strings.Contains(string(c), "echo done") {
		t.Errorf("codex still has the plugin's hooks:\n%s", c)
	}
	if c := read(t, filepath.Join(h, ".codex/config.toml")); strings.Contains(c, "acme-db") {
		t.Errorf("codex still has the plugin's server:\n%s", c)
	}
	// OpenCode has no plugins of the kind: it keeps the parts
	if !slices.ContainsFunc([]string{".config/opencode/skills/tdd", ".agents/skills/tdd", ".claude/skills/tdd"}, func(p string) bool { return exists(filepath.Join(h, p)) }) {
		t.Errorf("opencode lost the plugin's skill")
	}
	if c := read(t, filepath.Join(h, ".config/opencode/opencode.json")); !strings.Contains(c, "acme-db") {
		t.Errorf("opencode lost the plugin's server:\n%s", c)
	}

	v := View0(t)
	if len(v.Plugins) != 1 || !slices.Equal(v.Plugins[0].Native, []string{"claude", "codex"}) || v.Plugins[0].ClaudeNative != "" {
		t.Fatalf("view: native %v claudeNative %q", v.Plugins[0].Native, v.Plugins[0].ClaudeNative)
	}
	if b := v.Plugins[0]; len(b.Agents) != 3 {
		t.Errorf("the plugin's agents changed: %v", b.Agents)
	}
	// nor listed as an agent's own plugin to bring in
	for _, n := range ReadNative() {
		if strings.Contains(n.Name, "acme-kit") {
			t.Errorf("magpie's own install listed as the agent's: %+v", n)
		}
	}

	*ran = nil
	ok(t)(Sync())
	if len(*ran) != 0 {
		t.Errorf("a second sync ran %v", *ran)
	}

	// taken off Claude Code: uninstalled there, in the background
	ok(t)(PluginAgents("acme-kit", []string{"codex", "opencode"}))
	resyncs.Wait()
	if !slices.Contains(*ran, "claude plugin uninstall --keep-data acme-kit@magpie-library") || !slices.Contains(*ran, "claude plugin marketplace remove magpie-library") {
		t.Errorf("taken off claude, ran %v", *ran)
	}
	gone(t, filepath.Join(h, ".claude/skills/tdd"))
	if got := read(t, settings); strings.Contains(got, "echo done") || strings.Contains(got, "acme-kit") {
		t.Errorf("claude settings after:\n%s", got)
	}

	// removed: Codex's goes too
	*ran = nil
	ok(t)(RemovePlugin("acme-kit"))
	resyncs.Wait()
	if !slices.Contains(*ran, "codex plugin remove acme-kit@magpie-library") || !slices.Contains(*ran, "codex plugin marketplace remove magpie-library") {
		t.Errorf("removed, ran %v", *ran)
	}
	if c := read(t, filepath.Join(h, ".codex/config.toml")); strings.Contains(c, nativeMarket) {
		t.Errorf("codex config after:\n%s", c)
	}
	if v := View0(t); len(v.Plugins) != 0 {
		t.Errorf("plugins: %+v", v.Plugins)
	}
}

// A plugin the agent loads from another marketplace already isn't
// installed a second time; a command that fails leaves the loose parts
// where they were, says so, and isn't tried again at every change; and
// what magpie installed can't be told from an unreadable record, so
// nothing is run.
func TestPluginWholeLeavesWhatItCantTell(t *testing.T) {
	h := sandbox(t)
	pluginAgents(t, h)
	src := filepath.Join(t.TempDir(), "acme")
	writePlugin(t, src)
	ok(t)(InstallPlugins(src, nil, []string{"claude", "codex"}))
	claudeOn(t, filepath.Join(h, ".claude/settings.json"), "acme-kit@acme")
	do := nativeAgents(t, h)
	ran := nativeOn(t, func(name string, args []string) error {
		if name == "codex" && args[1] == "add" {
			return fmt.Errorf("codex: refused")
		}
		return do(name, args)
	})
	res, err := Sync()
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(*ran, func(c string) bool { return strings.HasPrefix(c, "claude") }) {
		t.Errorf("claude loads it from its own marketplace, ran %v", *ran)
	}
	if !slices.ContainsFunc(res.Problems, func(p Problem) bool { return p.Agent == "codex" && p.What == "plugin:acme-kit" }) {
		t.Errorf("codex's failure not said: %+v", res.Problems)
	}
	if c := read(t, filepath.Join(h, ".codex/hooks.json")); !strings.Contains(c, "echo done") {
		t.Errorf("codex lost the loose hooks with no plugin in their place:\n%s", c)
	}
	// a change elsewhere doesn't try it again
	*ran = nil
	ok(t)(PluginOn("acme-kit", true))
	resyncs.Wait()
	if len(*ran) != 0 {
		t.Errorf("a change ran %v", *ran)
	}

	write(t, nativeStateFile(), "{not json")
	*ran = nil
	if res, err = Sync(); err != nil {
		t.Fatal(err)
	}
	if len(*ran) != 0 {
		t.Errorf("an unreadable record ran %v", *ran)
	}
	if !slices.ContainsFunc(res.Problems, func(p Problem) bool { return p.What == "plugins" }) {
		t.Errorf("an unreadable record isn't said: %+v", res.Problems)
	}
}

// Claude Desktop gets a plugin given to it in its Cowork plugins, as its
// own Upload plugin puts one there, in every account; its skills leave
// Desktop's skills-plugin, where they showed as loose personal skills.
// A plugin of the user's own upload of that name is never touched.
// Taken off Desktop, magpie's copy goes, and the user's stays.
func TestPluginWholeInClaudeDesktop(t *testing.T) {
	h := sandbox(t)
	p, _ := desktopFiles(t, h)
	write(t, p, `{}`)
	org, acct := "4F1C2D3E-0000-4000-8000-000000000001", "9A8B7C6D-0000-4000-8000-000000000002"
	root := desktopAccount(t, filepath.Dir(p), org, acct, `{"lastUpdated": 1759300000000, "skills": []}`)
	// the account's own folder, by its short names as Desktop makes it
	sessions := filepath.Join(filepath.Dir(p), "local-agent-mode-sessions")
	acctDir := filepath.Join(sessions, "4f1c2d3e", "9a8b7c6d")
	os.MkdirAll(acctDir, 0o755)
	if c := coworkDir(root); c != filepath.Join(acctDir, "cowork_plugins") {
		t.Fatalf("cowork dir %q", c)
	}
	src := filepath.Join(t.TempDir(), "acme")
	writePlugin(t, src)
	ok(t)(InstallPlugins(src, nil, []string{"claude-desktop"}))
	if _, ok := desktopEntries(t, root)["tdd"]; !ok {
		t.Fatalf("before: Desktop has no loose tdd")
	}

	ran := nativeOn(t, func(name string, args []string) error { return fmt.Errorf("ran %s", name) })
	res := ok(t)(Sync())
	if len(*ran) != 0 {
		t.Errorf("ran %v", *ran)
	}
	for _, pr := range res.Problems {
		if strings.HasPrefix(pr.What, "plugin") {
			t.Errorf("problem: %+v", pr)
		}
	}
	c := filepath.Join(acctDir, "cowork_plugins")
	mdir := filepath.Join(c, "marketplaces", coworkMarket)
	there(t, filepath.Join(mdir, "acme-kit", ".claude-plugin", "plugin.json"))
	there(t, filepath.Join(mdir, "acme-kit", "skills", "tdd", "SKILL.md"))
	there(t, filepath.Join(mdir, "acme-kit", nativeMark))
	if fi, err := os.Lstat(filepath.Join(mdir, "acme-kit", "skills")); err != nil || fi.Mode()&os.ModeSymlink != 0 {
		t.Errorf("a link in Desktop's copy: %v", err)
	}
	inst := read(t, filepath.Join(c, "installed_plugins.json"))
	if !strings.Contains(inst, `"acme-kit@local-desktop-app-uploads"`) || !strings.Contains(inst, `"installPath": "`+jsonEsc(filepath.Join(mdir, "acme-kit"))+`"`) || !strings.Contains(inst, `"version": "1.2.0"`) {
		t.Errorf("installed_plugins.json:\n%s", inst)
	}
	if k := read(t, filepath.Join(c, "known_marketplaces.json")); !strings.Contains(k, `"directory"`) {
		t.Errorf("known_marketplaces.json:\n%s", k)
	}
	if m := read(t, filepath.Join(mdir, ".claude-plugin", "marketplace.json")); !strings.Contains(m, `"source": "./acme-kit"`) || !strings.Contains(m, `"name": "local-desktop-app-uploads"`) {
		t.Errorf("marketplace.json:\n%s", m)
	}
	if s := read(t, filepath.Join(acctDir, "cowork_settings.json")); !strings.Contains(s, `"acme-kit@local-desktop-app-uploads": true`) {
		t.Errorf("cowork_settings.json:\n%s", s)
	}
	if _, ok := desktopEntries(t, root)["tdd"]; ok {
		t.Errorf("tdd still a loose skill in Desktop")
	}
	gone(t, filepath.Join(root, "skills", "tdd"))
	if v := View0(t); !slices.Equal(v.Plugins[0].Native, []string{"claude-desktop"}) {
		t.Errorf("native %v", v.Plugins[0].Native)
	}

	// a user's own upload beside it is left alone when magpie's goes
	write(t, filepath.Join(mdir, "mine", ".claude-plugin", "plugin.json"), `{"name":"mine"}`)
	patch(t, filepath.Join(c, "installed_plugins.json"), func(m map[string]any) {
		m["plugins"].(map[string]any)["mine@"+coworkMarket] = []any{map[string]any{"scope": "user"}}
	})
	ok(t)(PluginAgents("acme-kit", nil))
	resyncs.Wait()
	ok(t)(Sync())
	gone(t, filepath.Join(mdir, "acme-kit"))
	there(t, filepath.Join(mdir, "mine", ".claude-plugin", "plugin.json"))
	inst = read(t, filepath.Join(c, "installed_plugins.json"))
	if strings.Contains(inst, "acme-kit") || !strings.Contains(inst, "mine@") {
		t.Errorf("installed_plugins.json after:\n%s", inst)
	}

	// one of the user's own of the same name: never written over
	os.RemoveAll(filepath.Join(mdir, "mine"))
	write(t, filepath.Join(mdir, "acme-kit", ".claude-plugin", "plugin.json"), `{"name":"acme-kit","version":"9"}`)
	ok(t)(PluginAgents("acme-kit", []string{"claude-desktop"}))
	resyncs.Wait()
	ok(t)(Sync())
	if got := read(t, filepath.Join(mdir, "acme-kit", ".claude-plugin", "plugin.json")); !strings.Contains(got, `"9"`) {
		t.Errorf("the user's own plugin written over:\n%s", got)
	}
	gone(t, filepath.Join(mdir, "acme-kit", nativeMark))
	// and Desktop keeps the loose skills then
	if _, ok := desktopEntries(t, root)["tdd"]; !ok {
		t.Errorf("Desktop has neither the plugin nor its skills")
	}
}

func jsonEsc(s string) string {
	b, _ := json.Marshal(s)
	return strings.Trim(string(b), `"`)
}
