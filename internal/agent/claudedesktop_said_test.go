package agent

import (
	"encoding/json"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// What follows, to desktopReads, is Claude Desktop 19.39161.7's own way
// from its profile and the gateway's /v1/models to its model menu and the
// ids its Code tab hands Claude Code, step by step as its app.asar has
// them, each under the name it has there (index.chunk-gi3tjcrw.js,
// managedConfigSchemas.js).

// deskModel is a model as Desktop keeps it, from either source.
type deskModel struct {
	id, name, label, desc, tier string
	tierDefault, long, prefer   bool // isFamilyDefault, supports1m, prefer1m
}

// deskLine is a line of Desktop's model menu: what it says, and the id
// Claude Code is started with when it is picked.
type deskLine struct{ name, desc, cli string }

var deskLong = regexp.MustCompile(`(?i)\[1m\]$`)

// deskPlain is aO.
func deskPlain(id string) string { return deskLong.ReplaceAllString(id, "") }

// deskText is bO: one line of at most n characters, the last an ellipsis
// where there were more.
func deskText(s string, n int) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return string(r)
}

// deskListed is iS: the profile's inferenceModels, "[1m]" taken off a name
// and said by supports1m.
func deskListed(t *testing.T, prof string) []deskModel {
	t.Helper()
	raw, ok := edit.GetJSONRaw(prof, "inferenceModels")
	if !ok {
		return nil
	}
	var in []struct {
		Name          string `json:"name"`
		LabelOverride string `json:"labelOverride"`
		Tier          string `json:"anthropicFamilyTier"`
		Default       bool   `json:"isFamilyDefault"`
		Long          bool   `json:"supports1m"`
		Prefer        bool   `json:"prefer1m"`
	}
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	var out []deskModel
	for _, e := range in {
		name := deskPlain(e.Name)
		out = append(out, deskModel{id: name, label: e.LabelOverride, tier: e.Tier, tierDefault: e.Default,
			long: e.Long || name != e.Name, prefer: e.Prefer})
	}
	return out
}

// deskDiscovers is adminListObviatesDiscovery with the profile's
// modelDiscoveryEnabled: whether Desktop asks for /v1/models at all.
func deskDiscovers(prof string, list []deskModel) bool {
	if raw, ok := edit.GetJSONRaw(prof, "modelDiscoveryEnabled"); ok {
		return raw == "true"
	}
	for _, m := range list {
		switch strings.ToLower(m.id) {
		case "opus", "sonnet", "haiku", "fable":
			return true
		}
	}
	return len(list) == 0
}

// deskFound is _Dr, Nwr and Pwr's first line: the rows of /v1/models, a
// "[1m]" one folded into the plain one of its id where neither has a tier,
// and an id kept once.
func deskFound(t *testing.T) []deskModel {
	t.Helper()
	req := httptest.NewRequest("GET", "/v1/models?limit=1000", nil)
	req.Header.Set("Authorization", "Bearer "+gateway.TokenFor("claude-desktop"))
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Claude/19.39161.7 Chrome/140.0.0.0 Electron/38.2.0 Safari/537.36")
	rec := httptest.NewRecorder()
	gateway.New().Handler().ServeHTTP(rec, req)
	var in struct {
		Data []struct {
			ID      string `json:"id"`
			Name    string `json:"display_name"`
			Desc    string `json:"description"`
			Tier    string `json:"anthropic_family_tier"`
			Default bool   `json:"is_family_default"`
			Long    *bool  `json:"supports_1m"`
			Max     int    `json:"max_input_tokens"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &in); err != nil || rec.Code != 200 {
		t.Fatalf("/v1/models: %d %v %s", rec.Code, err, rec.Body)
	}
	var rows []deskModel
	plain := map[string]int{}
	for _, e := range in.Data {
		m := deskModel{id: e.ID, name: deskText(e.Name, 255), desc: deskText(e.Desc, 100), tier: strings.ToLower(e.Tier)}
		m.tierDefault = m.tier != "" && e.Default
		if deskPlain(e.ID) == e.ID {
			m.long = e.Max >= 1_000_000
			if e.Long != nil {
				m.long = *e.Long
			}
			if _, ok := plain[e.ID]; !ok {
				plain[e.ID] = len(rows)
			}
		}
		rows = append(rows, m)
	}
	var out []deskModel
	seen, folded := map[string]bool{}, map[string]bool{}
	for _, m := range rows {
		if i, ok := plain[deskPlain(m.id)]; ok && deskPlain(m.id) != m.id && m.tier == "" && rows[i].tier == "" {
			folded[rows[i].id] = true
		}
	}
	for _, m := range rows {
		id := deskPlain(m.id)
		if folded[id] && (m.id == id || m.tier == "") {
			m = rows[plain[id]]
			m.long = true
		}
		if !seen[m.id] {
			seen[m.id] = true
			out = append(out, m)
		}
	}
	return out
}

// desktopReads is Desktop started on p's profile: Wcs (a list's entry
// named and described by the /v1/models row whose id is its name), M9o
// (the menu, a line of its own for the 1M of a model not on it alone),
// modelIdForCli, and the model each tier is pinned to
// (shortnameIdentityOverrides, the list's pins over it).
func desktopReads(t *testing.T, p desktopPaths) (menu []deskLine, tiers map[string]string) {
	t.Helper()
	list := deskListed(t, p.prof)
	var found []deskModel
	if deskDiscovers(p.prof, list) {
		found = deskFound(t)
	}
	byID := map[string]deskModel{}
	tiers = map[string]string{}
	for _, m := range found {
		byID[m.id] = m
		if m.tier != "" && (tiers[m.tier] == "" || m.tierDefault) {
			tiers[m.tier] = m.id
		}
	}
	models := found
	if len(list) > 0 {
		models = nil
		for _, e := range list {
			m := byID[e.id]
			e.name, e.desc = m.name, m.desc
			if e.name == "" {
				e.name = e.id
			}
			models = append(models, e)
		}
	}
	for _, m := range models {
		name := m.name
		if m.label != "" {
			name = m.label
		}
		cli := m.id
		if m.long && m.prefer {
			cli += "[1m]"
		}
		menu = append(menu, deskLine{name, m.desc, cli})
		if m.long && !m.prefer {
			menu = append(menu, deskLine{name, "1M context window", m.id + "[1m]"})
		}
		if len(list) > 0 && m.tier != "" {
			tiers[m.tier] = cli
		}
	}
	return menu, tiers
}

// lixiaoshuang15 on X, Desktop 19.39161.7: a model's own note showed under
// some models of Desktop's menu and not under those listed by a "[1m]" id.
// Desktop's menu is the profile's inferenceModels while there is one, and
// an entry has no description: Desktop finds it by the entry's name, which
// has no "[1m]", among the ids of /v1/models, which had it only with
// "[1m]"; and with no modelDiscoveryEnabled it read /v1/models not at all,
// so no model had its note once one tier was picked. The window and the
// provider are on the same line and went with it. Every model reads now as
// it does with no list, whatever is picked: one line, the same name, its
// description, the id that gives its session its window, and each tier on
// its pick.
func TestClaudeDesktopMenuDescribesEveryModel(t *testing.T) {
	const (
		sol, luna, small, mini = "sub/sol", "sub/luna", "sub/small", "cur/mini"
		opus, opus2            = "one/claude-opus-5-5", "two/claude-opus-5-5"
		coding, perks          = "group/coding", "group/perks"
		both                   = "group/auto-claude-opus-5-5"
	)
	setup := func(t *testing.T, longest bool) (*Agent, desktopPaths) {
		t.Helper()
		home, p := desktopSandbox(t)
		was := gateway.DesktopListApplied
		gateway.DesktopListApplied = DesktopListApplied
		t.Cleanup(func() { gateway.DesktopListApplied = was })
		s := settings.Load()
		s.DesktopLongest = longest
		if err := settings.Save(s); err != nil {
			t.Fatal(err)
		}
		const at = "http://127.0.0.1:1"
		levels := []string{"low", "medium", "high", "max"}
		for _, pr := range []struct {
			p      provider.Provider
			base   string
			models []catalog.Model
		}{
			{provider.Provider{ID: "sub", Name: "Sub", Chat: at + "/v1", Models: []string{"sol", "luna", "small"}}, at + "/v1",
				[]catalog.Model{{ID: "sol", Context: 1_050_000}, {ID: "luna", Context: 872_000}, {ID: "small", Context: 128_000}}},
			{provider.Provider{ID: "cur", Name: "Cur", Chat: at + "/v1", Models: []string{"mini"}}, at + "/v1",
				[]catalog.Model{{ID: "mini", Context: 300_000}}},
			{provider.Provider{ID: "one", Name: "One", Anthropic: at, Models: []string{"claude-opus-5-5"}}, at,
				[]catalog.Model{{ID: "claude-opus-5-5", Context: 1_000_000, Efforts: levels}}},
		} {
			pr.p.Key = "k"
			if err := provider.Save(pr.p); err != nil {
				t.Fatal(err)
			}
			if err := catalog.SaveLive(pr.p.ID, pr.base, pr.models); err != nil {
				t.Fatal(err)
			}
		}
		for _, g := range []provider.Group{
			{ID: "coding", Name: "LLM Coding GPT", Note: "写代码先用这个", Members: []string{sol}},
			{ID: "perks", Name: "福利", Note: "free until March", Members: []string{luna}},
		} {
			if err := provider.SaveGroup(g); err != nil {
				t.Fatal(err)
			}
		}
		if err := provider.SetSuffixMode(provider.SuffixOn); err != nil {
			t.Fatal(err)
		}
		for ref, note := range map[string]string{sol: "长任务用它", luna: "quick fixes", small: "titles only", mini: "Cursor's", opus: "hard reviews"} {
			if err := provider.SetModelNote(ref, note); err != nil {
				t.Fatal(err)
			}
		}
		d := claudeDesktop(home)
		if err := d.Field("provider").Set("magpie"); err != nil {
			t.Fatal(err)
		}
		return d, p
	}
	// the second provider with the same Claude model: two rows Desktop
	// would name alike, so magpie lists the models with nothing picked,
	// its own group of the two (both) among them
	clash := func(t *testing.T, d *Agent) {
		t.Helper()
		if err := provider.Save(provider.Provider{ID: "two", Name: "Two", Key: "k", Anthropic: "http://127.0.0.1:1", Models: []string{"claude-opus-5-5"}}); err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive("two", "http://127.0.0.1:1", []catalog.Model{{ID: "claude-opus-5-5", Context: 1_000_000, Efforts: []string{"low", "medium", "high", "max"}}}); err != nil {
			t.Fatal(err)
		}
		if err := provider.SetModelNote(opus2, "the spare one"); err != nil {
			t.Fatal(err)
		}
		if err := d.Sync(); err != nil {
			t.Fatal(err)
		}
	}
	id := func(t *testing.T, ref string) string {
		t.Helper()
		for _, e := range provider.ShownFor("claude-desktop") {
			if provider.SameRef(e.ID, ref) {
				return gateway.DesktopID(e)
			}
		}
		t.Fatalf("%s not shown to Claude Desktop", ref)
		return ""
	}
	said := map[string]string{
		sol:    "长任务用它 · 1M context window",
		luna:   "quick fixes · 872K context window",
		small:  "titles only",
		mini:   "Cursor's · 300K context window",
		opus:   "hard reviews · 1M context window · One",
		opus2:  "the spare one · 1M context window · Two",
		coding: "写代码先用这个 · 1M context window",
		perks:  "free until March · 872K context window",
		both:   "1M context window",
	}
	check := func(t *testing.T, p desktopPaths, refs []string, picks map[string]string) {
		t.Helper()
		menu, tiers := desktopReads(t, p)
		if len(menu) != len(refs) {
			t.Errorf("%d lines in Desktop's menu for %d models: %+v", len(menu), len(refs), menu)
		}
		for _, ref := range refs {
			plain := id(t, ref)
			cli := plain
			if ref != small {
				cli += "[1m]"
			}
			var line *deskLine
			for i := range menu {
				if menu[i].cli == cli {
					line = &menu[i]
				}
			}
			if line == nil {
				t.Errorf("%s: no line that starts its session as %s: %+v", ref, cli, menu)
				continue
			}
			if line.desc != said[ref] {
				t.Errorf("%s described %q, want %q", ref, line.desc, said[ref])
			}
			if line.name == "" || line.name == plain {
				t.Errorf("%s named %q", ref, line.name)
			}
			for _, asked := range []string{plain, cli} {
				if got := gateway.DesktopCatalogID(asked); !provider.SameRef(got, ref) {
					t.Errorf("%s asked for as %s is served as %q", ref, asked, got)
				}
			}
		}
		if len(tiers) != len(picks) {
			t.Errorf("tiers pinned: %v, want %v", tiers, picks)
		}
		for tier, ref := range picks {
			if got := gateway.DesktopCatalogID(deskPlain(tiers[tier])); got != ref {
				t.Errorf("%s pinned to %q (%s), want %s", tier, tiers[tier], got, ref)
			}
		}
	}
	all := []string{sol, luna, small, mini, opus, coding, perks}

	for _, c := range []struct {
		name  string
		clash bool
		list  bool
		picks map[string]string
	}{
		{name: "nothing picked, no list"},
		{name: "two rows of one name, nothing picked", clash: true, list: true},
		{name: "a 1M model for one tier", list: true, picks: map[string]string{"sonnet": sol}},
		{name: "a Claude model for one tier", list: true, picks: map[string]string{"opus": opus}},
		{name: "a group and a 300K model", clash: true, list: true, picks: map[string]string{"opus": perks, "haiku": mini}},
		{name: "one model for two tiers", clash: true, list: true, picks: map[string]string{"sonnet": luna, "haiku": luna, "opus": coding}},
	} {
		t.Run(c.name, func(t *testing.T) {
			d, p := setup(t, true)
			refs := all
			if c.clash {
				clash(t, d)
				refs = append(append([]string{}, all...), opus2, both)
			}
			for tier, ref := range c.picks {
				if err := d.Field(tier).Set(ref); err != nil {
					t.Fatal(err)
				}
			}
			if list := deskListed(t, p.prof); (len(list) > 0) != c.list {
				t.Fatalf("the profile's list: %+v", list)
			}
			check(t, p, refs, c.picks)

			// the picks taken back: no list, the menu as with none
			if c.clash || len(c.picks) == 0 {
				return
			}
			for tier := range c.picks {
				if err := d.Field(tier).Set(""); err != nil {
					t.Fatal(err)
				}
			}
			if list := deskListed(t, p.prof); len(list) > 0 {
				t.Fatalf("the list outlived its picks: %+v", list)
			}
			if raw, ok := edit.GetJSONRaw(p.prof, "modelDiscoveryEnabled"); ok {
				t.Fatalf("magpie's modelDiscoveryEnabled outlived its list: %s", raw)
			}
			check(t, p, refs, nil)
		})
	}

	// 1M models by their plain ids: Desktop adds the 1M line itself, and
	// describes that one itself, with a list and without
	t.Run("1M models by their plain ids", func(t *testing.T) {
		d, p := setup(t, false)
		without, _ := desktopReads(t, p)
		if err := d.Field("sonnet").Set(small); err != nil {
			t.Fatal(err)
		}
		with, tiers := desktopReads(t, p)
		if len(tiers) != 1 || gateway.DesktopCatalogID(tiers["sonnet"]) != small {
			t.Fatalf("tiers: %v", tiers)
		}
		// the 1M models are sol, opus and coding
		if len(without) != len(all)+3 || len(with) != len(without) {
			t.Fatalf("%d lines with a list, %d without:\n%+v\n%+v", len(with), len(without), with, without)
		}
		for i := range with {
			if with[i].desc != without[i].desc || with[i].cli != without[i].cli {
				t.Errorf("with a list %+v, without %+v", with[i], without[i])
			}
		}
	})

	// a list of the user's own: described as magpie's is where the user
	// has Desktop read /v1/models beside it, and written by neither
	t.Run("the user's own list", func(t *testing.T) {
		d, p := setup(t, true)
		own := []any{map[string]any{"name": id(t, sol) + "[1m]", "labelOverride": "Mine", "prefer1m": true}, map[string]any{"name": id(t, small)}}
		if err := edit.SetJSON(p.prof, edit.KV{Path: "inferenceModels", Value: own}); err != nil {
			t.Fatal(err)
		}
		before := readFile(p.prof)
		if err := d.Field("sonnet").Set(luna); err != nil {
			t.Fatal(err)
		}
		if err := d.Sync(); err != nil {
			t.Fatal(err)
		}
		if now := readFile(p.prof); now != before {
			t.Fatalf("the user's profile was written:\n%s\nwas\n%s", now, before)
		}
		if menu, _ := desktopReads(t, p); len(menu) != 2 || menu[0].desc != "" {
			t.Fatalf("the user's list, /v1/models not read: %+v", menu)
		}
		if err := edit.SetJSON(p.prof, edit.KV{Path: "modelDiscoveryEnabled", Value: true}); err != nil {
			t.Fatal(err)
		}
		menu, _ := desktopReads(t, p)
		if len(menu) != 2 || menu[0] != (deskLine{"Mine", said[sol], id(t, sol) + "[1m]"}) || menu[1].desc != said[small] {
			t.Fatalf("the user's list, /v1/models read beside it: %+v", menu)
		}
	})
}

// DesktopListApplied is about the profile Desktop applies, whoever made
// it: not magpie's own while another is applied, and no for an empty list
// or a file that can't be read.
func TestDesktopListApplied(t *testing.T) {
	_, p := desktopSandbox(t)
	is := func(when string, want bool) {
		t.Helper()
		if got := DesktopListApplied(); got != want {
			t.Errorf("%s: %v, want %v", when, got, want)
		}
	}
	is("no Desktop", false)
	writeFile(t, p.prof, `{"inferenceModels":[{"name":"a"}]}`)
	is("no profile applied", false)
	writeFile(t, p.meta, `{"appliedId":"`+desktopProfileID+`","entries":[]}`)
	is("magpie's, with a list", true)
	writeFile(t, p.prof, `{"inferenceModels":[]}`)
	is("an empty list", false)
	writeFile(t, p.prof, `{"inferenceModels":[{"name"`)
	is("half a file", false)
	writeFile(t, p.prof, `{}`)
	writeFile(t, p.library+"/mine.json", `{"inferenceModels":["a"]}`)
	is("magpie's, with none", false)
	writeFile(t, p.meta, `{"appliedId":"mine","entries":[]}`)
	is("the user's, with a list", true)
	writeFile(t, p.meta, `{"appliedId":"../configLibrary/mine","entries":[]}`)
	is("not an id", false)
}
