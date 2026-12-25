package agent

import (
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// lyj1115 on X: Long conversations set to 272K for Claude Code, its model a
// routing group of 1M Codex models picked in Orca, and the conversation went
// well past 272K and never compacted; only the group's own Context window
// typed at 272K held it. The main magpie wrote for was a Claude model, which
// runs to its own window, so nothing was written for any other, and the one
// thing that would have (pickerApart) left out a model marked [1m]: with
// every model in /model a 1M one, each ran to 1M. Claude Code 2.1.358 with
// those settings and `--model group/codex[1m]` compacts at 967000, and with
// the group's own entry at 239000 (its 272000 less the reply).
func TestClaudeHeldBesideAnyMain(t *testing.T) {
	long := func(n int) func(func(error)) {
		return func(must func(error)) { must(provider.SetAgentCompact("claude", &settings.AgentCompact{At: n})) }
	}
	threshold := func(id string, n int) func(func(error)) {
		return func(must func(error)) { must(provider.SetModelCompacts(id, map[string]int{"*": n})) }
	}
	all := func(fs ...func(func(error))) func(func(error)) {
		return func(must func(error)) {
			for _, f := range fs {
				f(must)
			}
		}
	}
	const opus, haiku = "c/claude-opus-5-5", "c/claude-haiku-4-5"
	big := map[string]string{"group/codex[1m]": "272000", "group/codex": "272000", "group/outer[1m]": "272000", "auto/big[1m]": "272000", "v/big[1m]": "272000"}
	for _, c := range []struct {
		name  string
		more  []string // of small (200K), mid (500K) and blank (no known window)
		only  bool     // more and a 1M Claude model alone: no window to tell Claude Code
		set   func(must func(error))
		file  string
		main  string
		tiers map[string]string
		want  map[string]string // where Claude Code compacts each, "" nowhere of magpie's
	}{
		{name: "Claude main", main: opus, set: long(272000), want: with(big, opus, "")},
		{name: "Claude main, set for every agent", main: opus, set: func(must func(error)) { must(provider.SetCompactAt(272000)) }, want: with(big, opus, "")},
		{name: "Claude main, magpie's default", main: opus, want: with(big, opus, "")},
		{name: "Claude main, 350K", main: opus, set: long(350000), want: map[string]string{"group/codex[1m]": "350000", opus: ""}},
		{name: "200K Claude main", main: haiku, set: long(272000), want: with(big, haiku, "")},
		{name: "a 200K model on a tier", more: []string{"small"}, main: opus, tiers: map[string]string{"haiku": "small/small"}, set: long(272000), want: with(big, opus, "", "small/small", "200000")},
		{name: "a 500K model on a tier", more: []string{"mid"}, main: opus, tiers: map[string]string{"haiku": "mid/mid"}, set: long(272000), want: with(big, opus, "", "mid/mid", "272000")},
		{name: "the group on a tier", main: opus, tiers: map[string]string{"sonnet": "group/codex[1m]"}, set: long(272000), want: with(big, opus, "")},
		{name: "a model of no known window", more: []string{"blank"}, main: opus, set: long(272000), want: with(big, opus, "", "blank/blank", "272000")},
		{name: "only a model of no known window", more: []string{"blank"}, only: true, main: opus, set: long(272000), want: map[string]string{"blank/blank": "272000", opus: ""}},
		{name: "a main with a larger threshold", more: []string{"mid"}, main: "mid/mid", set: all(long(272000), threshold("mid", 400000)), want: with(big, opus, "1000000", "mid/mid", "400000")},
		{name: "a group of Claude models as main", main: "group/team", set: long(272000), want: with(big, opus, "", "group/team", "200000")},
		// what the user set on the model itself comes first
		{name: "a threshold on the provider", main: opus, set: all(long(272000), threshold("v", 400000)), want: map[string]string{"v/big[1m]": "400000", "w/big[1m]": "272000", opus: ""}},
		{name: "a threshold on a Claude model in /model", main: opus, set: all(long(272000), func(must func(error)) {
			must(provider.SetModelCompacts("c", map[string]int{"claude-haiku-4-5": 150000}))
		}), want: with(big, opus, "", haiku, "150000")},
		{name: "a window of the user's for the group", main: opus, set: long(272000), file: `{"modelSettings":{"group/codex":{"autoCompactWindow":600000}}}`, want: map[string]string{"group/codex[1m]": "600000", "v/big[1m]": "272000", opus: ""}},
		{name: "a top-level window of the user's, magpie's default", main: opus, file: `{"autoCompactWindow":600000}`, want: map[string]string{"group/codex[1m]": "600000", opus: "600000"}},
		{name: "a top-level window of the user's, 272K picked", main: opus, set: long(272000), file: `{"autoCompactWindow":600000}`, want: with(big, opus, "600000")},
		{name: "a top-level window of the user's, a group of Claude models as main", main: "group/team", set: long(272000), file: `{"autoCompactWindow":600000}`, want: with(big, opus, "600000", "group/team", "200000")},
		{name: "Full window", main: opus, set: func(must func(error)) { must(provider.SetAgentCompact("claude", &settings.AgentCompact{Full: true})) }, want: map[string]string{"group/codex[1m]": "", opus: ""}},
		{name: "a variable of the user's", main: opus, set: long(272000), file: `{"env":{"CLAUDE_CODE_AUTO_COMPACT_WINDOW":"700000"}}`, want: map[string]string{"group/codex[1m]": "700000", opus: "700000"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("USERPROFILE", home)
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
			t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			add := func(id string, windows map[string]int) {
				t.Helper()
				p := provider.Provider{ID: id, Name: id, Chat: "http://127.0.0.1:1/" + id, Key: "k"}
				var ms []catalog.Model
				for m, w := range windows {
					p.Models = append(p.Models, m)
					ms = append(ms, catalog.Model{ID: m, Context: w})
				}
				must(provider.Save(p))
				must(catalog.SaveLive(id, p.Chat, ms))
			}
			if !c.only {
				add("v", map[string]int{"big": 1050000})
				add("w", map[string]int{"big": 1050000})
				must(provider.SaveGroup(provider.Group{ID: "codex", Name: "Codex", Members: []string{"v/big", "w/big"}}))
				must(provider.SaveGroup(provider.Group{ID: "outer", Name: "Outer", Members: []string{"group/codex"}}))
			}
			claudes := map[string]int{"claude-opus-5-5": 1000000}
			if !c.only {
				claudes["claude-haiku-4-5"] = 200000
				must(provider.SaveGroup(provider.Group{ID: "team", Name: "Team", Members: []string{haiku}}))
			}
			add("c", claudes)
			for _, m := range c.more {
				add(m, map[string]int{m: map[string]int{"small": 200000, "mid": 500000}[m]})
			}
			if c.set != nil {
				c.set(must)
			}
			file := c.file
			if file == "" {
				file = `{"theme":"dark"}`
			}
			path := filepath.Join(home, ".claude", "settings.json")
			writeFile(t, path, file)
			a := claude(home)
			must(a.Field("model").Set(c.main))
			for k, v := range c.tiers {
				must(a.Field(k).Set(v))
			}
			check := func(when string) {
				t.Helper()
				for id, want := range c.want {
					if v := claudeRunsAt(path, id); v != want {
						t.Errorf("%s: %s, picked in /model or by --model, compacts at %q; want %q: %s", when, id, v, want, readFile(path))
					}
				}
			}
			check("wired")
			// a sync writes the same, by what it wrote itself
			before := readFile(path)
			must(a.Sync())
			if after := readFile(path); after != before {
				t.Errorf("a sync wrote it anew:\n%s\nwas\n%s", after, before)
			}
			check("synced")
			// Full window takes magpie's out, the user's own stays
			must(provider.SetAgentCompact("claude", &settings.AgentCompact{Full: true}))
			must(a.Sync())
			if v := claudeRunsAt(path, "w/big[1m]"); v == "272000" {
				t.Errorf("under Full window a 1M model compacts at %q: %s", v, readFile(path))
			}
		})
	}
}

// with is m and the id, window pairs kv.
func with(m map[string]string, kv ...string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		out[k] = v
	}
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i]] = kv[i+1]
	}
	return out
}
