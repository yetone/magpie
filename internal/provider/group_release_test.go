package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// releaseHome is a sandbox HOME whose catalog is models.dev's own
// entries (12-20) for DeepSeek V4.1 Flash's releases — 09-10's undated
// deepseek-v4.1-flash, 1017 and 1214 — as Volcengine, its Coding Plan,
// OpenCode Go, DeepSeek, prime and kilo list them, with Qwen3's 2507 at
// concentrate and Claude Opus 5.5 for other makers, and ps saved in order.
func releaseHome(t *testing.T, ps ...Provider) {
	t.Helper()
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", "")
	type m = map[string]any
	e := func(id, name, canonical, released string) m {
		return m{"id": id, "name": name, "canonical_model_id": canonical, "release_date": released}
	}
	const (
		v41   = "deepseek/deepseek-v4.1-flash"
		v1017 = "deepseek/deepseek-v4.1-flash-1017"
		v1214 = "deepseek/deepseek-v4.1-flash-1214"
	)
	provider := func(id string, es ...m) m {
		models := m{}
		for _, x := range es {
			models[x["id"].(string)] = x
		}
		return m{"id": id, "models": models}
	}
	cat := m{
		"volcengine": provider("volcengine",
			e("deepseek-v4-1-flash-260910", "DeepSeek V4.1 Flash", v41, "2026-09-10"),
			e("deepseek-v4-1-flash-261017", "DeepSeek V4.1 Flash 1017", v1017, "2026-10-17"),
			e("deepseek-v4-1-flash-261214", "DeepSeek V4.1 Flash 1214", v1214, "2026-12-14"),
			e("deepseek-v4-1-flash-economy-261214", "DeepSeek V4.1 Flash 1214 Economy", v1214, "2026-12-14")),
		"volcengine-coding-plan": provider("volcengine-coding-plan",
			e("deepseek-v4.1-flash", "DeepSeek V4.1 Flash 1214", v1214, "2026-12-14"),
			e("deepseek-v4.1-flash-1214", "DeepSeek V4.1 Flash 1214", v1214, "2026-12-14"),
			e("deepseek-v4-flash", "DeepSeek V4 Flash 0731", "deepseek/deepseek-v4-flash-0731", "2026-07-31")),
		"opencode-go": provider("opencode-go",
			e("deepseek-v4.1-flash", "DeepSeek V4.1 Flash 1214", v1214, "2026-12-14"),
			e("deepseek-v4.1-flash-fast", "DeepSeek V4.1 Flash 1214 Fast", v1214, "2026-12-15")),
		"deepseek": provider("deepseek",
			e("deepseek-flash", "DeepSeek V4.1 Flash 1214", v1214, "2026-12-14"),
			e("deepseek-v4-flash", "DeepSeek V4 Flash", v1214, "2026-12-14")),
		"prime": provider("prime",
			e("deepseek/deepseek-v4-flash", "DeepSeek V4 Flash 0423", "deepseek/deepseek-v4-flash", "2026-04-24"),
			e("deepseek/deepseek-v4-flash-0731", "DeepSeek V4 Flash 0731", "deepseek/deepseek-v4-flash-0731", "2026-07-31")),
		"kilo": provider("kilo",
			e("deepseek/deepseek-v4.1-flash", "DeepSeek V4.1 Flash", v41, "2026-09-10"),
			e("deepseek/deepseek-v4.1-flash-1017", "DeepSeek V4.1 Flash 1017", v1017, "2026-10-17")),
		"concentrate": provider("concentrate",
			e("qwen3-30b-a3b-instruct", "Qwen3 30B-A3B Instruct 2507", "alibaba/qwen3-30b-a3b-instruct-2507", "2025-07-28")),
		"alibaba": provider("alibaba",
			e("qwen3-30b-a3b-instruct-2507", "Qwen3 30B-A3B Instruct 2507", "alibaba/qwen3-30b-a3b-instruct-2507", "2025-07-28")),
		"anthropic": provider("anthropic",
			e("claude-opus-5-5", "Claude Opus 5.5", "anthropic/claude-opus-5-5", "2026-09-22")),
	}
	b, _ := json.Marshal(cat)
	if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.CachePath(), b, 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	for _, p := range ps {
		p.Name, p.Key, p.Chat = p.ID, "k", "http://127.0.0.1:1/v1"
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
}

// cheez_ai on X: routing kept DeepSeek V4.1 Flash 1214 apart by how
// vendors name it, and put some of it in the wrong model's group.
// Volcengine's deepseek-v4-1-flash-261214 and -261017 (Ark's six-digit
// date) were in deepseek-v4.1-flash's group — the 09-10 model, not 1214
// nor 1017 — as were OpenCode Go's and the Coding Plan's
// deepseek-v4.1-flash, which their catalog names "DeepSeek V4.1 Flash
// 1214" and gives that canonical_model_id. Each is in its release's group
// now, with every vendor that lists the release by its number, however
// spelt. What isn't that release stays: the 09-10 model under both its
// ids, Ark's Economy tier and OpenCode Go's Fast, DeepSeek's
// deepseek-flash (the release it points at moves), prime's V4 Flash,
// whose name says 0423 and canonical the undated model, and other
// makers' dated snapshots of no release (claude-opus-5-5-20260922).
// Qwen3's 2507, listed without it by concentrate, joins the same way.
func TestFoundGroupTakesAReleaseByItsDateOrItsCatalog(t *testing.T) {
	releaseHome(t,
		Provider{ID: "ocgo", Catalog: "opencode-go", Models: []string{"deepseek-v4.1-flash", "deepseek-v4.1-flash-fast"}},
		Provider{ID: "ark", Catalog: "volcengine", Models: []string{"deepseek-v4-1-flash-261214", "deepseek-v4-1-flash-261017", "deepseek-v4-1-flash-260910", "deepseek-v4-1-flash-economy-261214"}},
		Provider{ID: "arkplan", Catalog: "volcengine-coding-plan, volcengine", Models: []string{"deepseek-v4.1-flash", "deepseek-v4-flash"}},
		Provider{ID: "relay", Models: []string{"DeepSeek-V4.1-Flash-1214", "deepseek-v4.1-flash-1017", "deepseek-v4.1-flash", "deepseek-v4-flash-0731",
			"deepseek-flash", "claude-opus-5-5", "qwen3-30b-a3b-instruct-2507"}},
		Provider{ID: "ds", Catalog: "deepseek", Models: []string{"deepseek-flash", "deepseek-v4-flash"}},
		Provider{ID: "prime", Catalog: "prime", Models: []string{"deepseek/deepseek-v4-flash"}},
		Provider{ID: "conc", Catalog: "concentrate", Models: []string{"qwen3-30b-a3b-instruct"}},
		Provider{ID: "vertexish", Models: []string{"claude-opus-5-5-20260922"}},
	)
	want := map[string][]string{
		"auto-deepseek-v4-1-flash-1214":    {"ocgo/deepseek-v4.1-flash", "ark/deepseek-v4-1-flash-261214", "arkplan/deepseek-v4.1-flash", "relay/DeepSeek-V4.1-Flash-1214"},
		"auto-deepseek-v4-1-flash-1017":    {"ark/deepseek-v4-1-flash-261017", "relay/deepseek-v4.1-flash-1017"},
		"auto-deepseek-v4-1-flash":         {"ark/deepseek-v4-1-flash-260910", "relay/deepseek-v4.1-flash"},
		"auto-deepseek-v4-flash-0731":      {"arkplan/deepseek-v4-flash", "relay/deepseek-v4-flash-0731"},
		"auto-deepseek-v4-flash":           {"ds/deepseek-v4-flash", "prime/deepseek/deepseek-v4-flash"},
		"auto-deepseek-flash":              {"relay/deepseek-flash", "ds/deepseek-flash"},
		"auto-claude-opus-5-5":             {"relay/claude-opus-5-5", "vertexish/claude-opus-5-5-20260922"},
		"auto-qwen3-30b-a3b-instruct-2507": {"relay/qwen3-30b-a3b-instruct-2507", "conc/qwen3-30b-a3b-instruct"},
	}
	refs := map[string]string{
		"auto-deepseek-v4-1-flash-1214": "auto/deepseek-v4.1-flash-1214",
		"auto-deepseek-v4-1-flash-1017": "auto/deepseek-v4.1-flash-1017",
		"auto-deepseek-v4-1-flash":      "auto/deepseek-v4.1-flash",
		"auto-deepseek-v4-flash-0731":   "auto/deepseek-v4-flash-0731",
	}
	seen := map[string]string{}
	for _, g := range Groups() {
		if !g.Auto {
			continue
		}
		ms, ok := want[g.ID]
		if !ok {
			t.Errorf("a group %s (%s) of %v", g.ID, g.Ref(), g.Members)
			continue
		}
		got := slices.Clone(g.Members)
		slices.Sort(got)
		ms = slices.Clone(ms)
		slices.Sort(ms)
		if !slices.Equal(got, ms) {
			t.Errorf("%s: members %v, want %v", g.ID, got, ms)
		}
		if r := refs[g.ID]; r != "" && g.Ref() != r {
			t.Errorf("%s is listed as %s, want %s", g.ID, g.Ref(), r)
		}
		if was, ok := seen[g.Ref()]; ok {
			t.Errorf("%s and %s are both listed as %s", was, g.ID, g.Ref())
		}
		seen[g.Ref()] = g.ID
		if c := CanonicalRef(g.Ref()); c != GroupPrefix+g.ID {
			t.Errorf("%s is listed as %s, which is %s", g.ID, g.Ref(), c)
		}
		delete(want, g.ID)
	}
	for id := range want {
		t.Errorf("no group %s", id)
	}

	for _, c := range []struct{ pid, model, want string }{
		{"ark", "deepseek-v4-1-flash-261214", "auto-deepseek-v4-1-flash-1214"},
		{"ark", "deepseek-v4-1-flash-261017", "auto-deepseek-v4-1-flash-1017"},
		{"ark", "deepseek-v4-1-flash-260910", "auto-deepseek-v4-1-flash"},
		{"ark", "deepseek-v4-1-flash-economy-261214", "auto-deepseek-v4-1-flash-economy"},
		{"ocgo", "deepseek-v4.1-flash", "auto-deepseek-v4-1-flash-1214"},
		{"ocgo", "deepseek-v4.1-flash-fast", "auto-deepseek-v4-1-flash-fast"},
		{"arkplan", "deepseek-v4.1-flash", "auto-deepseek-v4-1-flash-1214"},
		{"relay", "deepseek-v4.1-flash", "auto-deepseek-v4-1-flash"},
		{"ds", "deepseek-flash", "auto-deepseek-flash"},
	} {
		if got := AutoGroupOf(c.pid, c.model); got != c.want {
			t.Errorf("AutoGroupOf(%s, %s) = %s, want %s", c.pid, c.model, got, c.want)
		}
	}

	// the id the 09-10 model's group was listed by is still that group;
	// the release's group is served by its own
	for id, gid := range map[string]string{
		"auto/deepseek-v4.1-flash":       "auto-deepseek-v4-1-flash",
		"auto/deepseek-v4-1-flash":       "auto-deepseek-v4-1-flash",
		"auto/deepseek-v4.1-flash-1214":  "auto-deepseek-v4-1-flash-1214",
		"auto/DeepSeek V4.1 Flash 1214":  "auto-deepseek-v4-1-flash-1214",
		"group/auto-deepseek-v4-1-flash": "auto-deepseek-v4-1-flash",
	} {
		p, m, ok := Resolve(id)
		if !ok {
			t.Errorf("%s isn't served", id)
			continue
		}
		if g := foundGroup(t, gid); !slices.Contains(g.Members, p.ID+"/"+m) {
			t.Errorf("%s goes to %s/%s, not a member of %s", id, p.ID, m, gid)
		}
	}
}

// Ark alone with its 1214 release, and OpenCode Go: an agent still on
// the group both were in, auto/deepseek-v4-1-flash, is served by the
// release's group, which now has them.
func TestFormerGroupOfAReleaseStandsIn(t *testing.T) {
	releaseHome(t,
		Provider{ID: "ocgo", Catalog: "opencode-go", Models: []string{"deepseek-v4.1-flash"}},
		Provider{ID: "ark", Catalog: "volcengine", Models: []string{"deepseek-v4-1-flash-261214"}},
	)
	g := foundGroup(t, "auto-deepseek-v4-1-flash-1214")
	if g.Ref() != "auto/deepseek-v4.1-flash-1214" {
		t.Errorf("listed as %s", g.Ref())
	}
	for _, id := range []string{"auto/deepseek-v4.1-flash", "group/auto-deepseek-v4-1-flash"} {
		p, m, ok := Resolve(id)
		if !ok || !slices.Contains(g.Members, p.ID+"/"+m) {
			t.Errorf("Resolve(%s) = %s/%s %v, want a member of %v", id, p.ID, m, ok, g.Members)
		}
	}
}

func TestCatalogRelease(t *testing.T) {
	releaseHome(t)
	for _, c := range []struct {
		cs       []string
		id, want string
	}{
		{nil, "deepseek-v4-1-flash-261214", "deepseek-v4.1-flash-1214"},
		{nil, "deepseek-v4-1-flash-261017", "deepseek-v4.1-flash-1017"},
		{nil, "DeepSeek-V4.1-Flash-20261214", "deepseek-v4.1-flash-1214"},
		{nil, "deepseek-v4-1-flash-260910", ""},         // 09-10 is the undated model's
		{nil, "deepseek-v4-1-flash-251214", ""},         // a year it didn't come out in
		{nil, "deepseek-v4-1-flash-economy-261214", ""}, // a tier
		{nil, "claude-opus-5-5-20260922", ""},           // no release by number
		{nil, "deepseek-v4.1-flash", ""},                // no catalog says it
		{[]string{"opencode-go"}, "deepseek-v4.1-flash", "deepseek-v4.1-flash-1214"},
		{[]string{"opencode-go"}, "DeepSeek V4.1 Flash", "deepseek-v4.1-flash-1214"},
		{[]string{"opencode-go"}, "deepseek-v4.1-flash-fast", ""},
		{[]string{"kilo"}, "deepseek/deepseek-v4.1-flash", ""},
		{[]string{"volcengine-coding-plan", "volcengine"}, "deepseek-v4-flash", "deepseek-v4-flash-0731"},
		{[]string{"deepseek"}, "deepseek-flash", ""},
		{[]string{"deepseek"}, "deepseek-v4-flash", ""},
		{[]string{"prime"}, "deepseek/deepseek-v4-flash", ""},
		{[]string{"concentrate"}, "qwen3-30b-a3b-instruct", "qwen3-30b-a3b-instruct-2507"},
	} {
		if got := catalog.Release(c.cs, c.id); got != c.want {
			t.Errorf("Release(%v, %s) = %q, want %q", c.cs, c.id, got, c.want)
		}
	}
}
