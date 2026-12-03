package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

const agyTUINPM = "@ai-sdk/openai-compatible"

// agyTUIOld is agy-tui's provider as it listed Antigravity's models before
// it took each one's efforts as variants: one model for each level.
func agyTUIOld() []plugin.Provider {
	p := plugin.Provider{ID: "agy-tui", Spec: "@magpie-community/opencode-agy-tui-auth", Name: "agy TUI", NPM: agyTUINPM}
	for _, id := range []string{"claude-opus-5-5-low", "claude-opus-5-5-high", "gemini-3.8-flash-low", "gemini-3.8-flash-high", "gpt-oss-120b-medium"} {
		p.Models = append(p.Models, plugin.Model{ID: id, Name: id, NPM: agyTUINPM})
	}
	return []plugin.Provider{p}
}

// agyTUIFolded is it listing each model once, with the ids it was listed
// by before (baranwang on X).
func agyTUIFolded() []plugin.Provider {
	p := plugin.Provider{ID: "agy-tui", Spec: "@magpie-community/opencode-agy-tui-auth", Name: "agy TUI", NPM: agyTUINPM,
		Models: []plugin.Model{
			{ID: "claude-opus-5-5", Name: "Claude Opus 5.5", NPM: agyTUINPM, Variants: []string{"low", "high"}, Reasoning: true,
				Former: []string{"claude-opus-5-5-low", "claude-opus-5-5-high"}},
			{ID: "gemini-3.8-flash", Name: "Gemini 3.8 Flash", NPM: agyTUINPM, Variants: []string{"low", "high"}, Reasoning: true,
				Former: []string{"gemini-3.8-flash-low", "gemini-3.8-flash-high"}},
			{ID: "gpt-oss-120b-medium", Name: "GPT-OSS 120B (Medium)", NPM: agyTUINPM},
		}}
	return []plugin.Provider{p}
}

func agyTUIHome(t *testing.T, ps []plugin.Provider, picks []string) {
	t.Helper()
	claudeHome(t)
	t.Setenv("MAGPIE_BUN", "")
	write := func(name string, v any) {
		t.Helper()
		b, _ := json.Marshal(v)
		if err := os.MkdirAll(settings.Dir(), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(settings.Dir(), name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("plugins.json", map[string]any{"plugins": []map[string]any{{"spec": "@magpie-community/opencode-agy-tui-auth"}}})
	write("plugin-auth.json", map[string]any{"agy-tui": map[string]any{"type": "api", "key": "agy-tui:/home/someone/agy"}})
	plugin.UseCached(ps)
	t.Cleanup(func() { plugin.UseCached(nil) })
	if err := Save(Provider{ID: "agy-tui", Models: picks}); err != nil {
		t.Fatal(err)
	}
}

func formerListed(t *testing.T, id string) []string {
	t.Helper()
	p, err := Find(id)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range p.Available() {
		ids = append(ids, m.ID)
	}
	return ids
}

// A user who picked agy-tui's per-effort ids keeps those models when the
// plugin lists each once: the picks are of the model now, the old ids are
// listed nowhere, the relist doesn't set them aside as gone, and an agent,
// routing group or fallback naming one is still served, by that id.
func TestPluginFormerIDsStayTheModels(t *testing.T) {
	old := []string{"claude-opus-5-5-low", "claude-opus-5-5-high", "gpt-oss-120b-medium"}
	agyTUIHome(t, agyTUIFolded(), old)

	p, err := Find("agy-tui")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"claude-opus-5-5", "gpt-oss-120b-medium"}; !slices.Equal(p.Models, want) {
		t.Fatalf("picks = %v, want %v", p.Models, want)
	}
	var served []string
	for _, m := range p.ExposedOf(p.Available()) {
		served = append(served, m.ID)
	}
	if want := []string{"claude-opus-5-5", "gpt-oss-120b-medium"}; !slices.Equal(served, want) {
		t.Fatalf("served = %v, want %v", served, want)
	}
	if got := formerListed(t, "agy-tui"); slices.ContainsFunc(got, func(id string) bool { return slices.Contains(old[:2], id) }) {
		t.Fatalf("an old id is listed: %v", got)
	}

	// what is saved is left as the user saved it
	f, err := read()
	if err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(f.Providers, func(q Provider) bool { return q.ID == "agy-tui" }); i < 0 || !slices.Equal(f.Providers[i].Models, old) {
		t.Fatalf("saved picks changed: %+v", f.Providers)
	}

	// the list read again, from per-effort to folded: nothing is gone
	if dropped := dropGonePluginPicks(agyTUIOld(), agyTUIFolded()); len(dropped) > 0 {
		t.Fatalf("relist set aside %v", dropped)
	}
	if p, _ := Find("agy-tui"); !slices.Equal(p.Models, []string{"claude-opus-5-5", "gpt-oss-120b-medium"}) {
		t.Fatalf("picks after the relist = %v", p.Models)
	}

	// a route naming an old id: served, by that id
	for _, id := range []string{"agy-tui/claude-opus-5-5-low", "agy-tui/claude-opus-5-5-high"} {
		rp, m, ok := ResolveRoute(id)
		if !ok || rp.ID != "agy-tui" || "agy-tui/"+m != id {
			t.Fatalf("ResolveRoute(%s) = %s %s %v", id, rp.ID, m, ok)
		}
		if pid, un := Unpicked(id); un {
			t.Fatalf("Unpicked(%s) = %s", id, pid)
		}
	}
	// an agent's bare value of one
	if rp, m, ok := Resolve("claude-opus-5-5-high"); !ok || rp.ID != "agy-tui" || m != "claude-opus-5-5-high" {
		t.Fatalf("Resolve(bare old id) = %s %s %v", rp.ID, m, ok)
	}
	// an old id of a model the user didn't pick stays unpicked, as the
	// model does
	if _, un := Unpicked("agy-tui/gemini-3.8-flash-low"); !un {
		t.Fatal("an old id of an unpicked model counts as picked")
	}
	if _, un := Unpicked("agy-tui/gemini-3.8-flash"); !un {
		t.Fatal("an unpicked model counts as picked")
	}
}

// A request for an old id goes on the folded model's API, asked under the
// old id, which the plugin takes for the variant it was; each account's
// list and the user's list for an account take it as the model.
func TestPluginFormerIDServedAsTheModel(t *testing.T) {
	pp := agyTUIFolded()[0]
	pp.Models[0].APIID, pp.Models[0].Context = "claude-opus-5-5", 200_000
	m, ok := pluginModel(pp, "claude-opus-5-5-low")
	if !ok || m.ID != "claude-opus-5-5-low" || modelAPIID(m) != "claude-opus-5-5-low" || m.NPM != agyTUINPM || m.Context != 200_000 {
		t.Fatalf("pluginModel(old id) = %+v %v", m, ok)
	}
	if _, ok := pluginModel(pp, "claude-opus-5-5-max"); ok {
		t.Fatal("an id no model was listed by is found")
	}
	if m, _ := pluginModel(pp, "claude-opus-5-5"); m.ID != "claude-opus-5-5" || modelAPIID(m) != "claude-opus-5-5" {
		t.Fatalf("pluginModel(model) = %+v", m)
	}

	// an id one model lists itself is that one's, not another's former
	pp.Models = append(pp.Models, plugin.Model{ID: "claude-opus-5-5-high", NPM: agyTUINPM})
	if now, ok := pluginNowID(pp, "claude-opus-5-5-high"); ok {
		t.Fatalf("a listed id taken for %s's", now)
	}
	if _, ok := pluginFormer(pp)["claude-opus-5-5-high"]; ok {
		t.Fatal("a listed id is in pluginFormer")
	}

	// the plugin's list for each of two accounts (a provider no plugin
	// lists here, so the account's own is read)
	two := agyTUIFolded()[0]
	two.ID = "agy-tui-former-unit"
	two.Accounts = []plugin.Account{{Key: "one", Models: []string{"claude-opus-5-5"}}, {Key: "two", Models: []string{"gemini-3.8-flash"}}}
	one := &Account{plugin: &two, pluginKey: "one"}
	if !one.Lists("claude-opus-5-5-high") || !one.Lists("claude-opus-5-5") {
		t.Fatal("an account's list doesn't take an old id as its model")
	}
	if one.Lists("gemini-3.8-flash-low") || one.Lists("gemini-3.8-flash") {
		t.Fatal("an account's list takes an old id of a model it hasn't")
	}

	agyTUIHome(t, agyTUIFolded(), nil)

	p, err := Find("agy-tui")
	if err != nil {
		t.Fatal(err)
	}
	p.AccountModels = map[string][]string{accountKey("one"): {"claude-opus-5-5"}}
	if !p.listServes("one", "claude-opus-5-5-low") || p.listServes("one", "gemini-3.8-flash-low") {
		t.Fatal("the user's list for an account doesn't take an old id as its model")
	}
}

// Picks of an old id map to the model in each account's list too, once
// each, and a plugin no model of which says former ids is left alone.
func TestWithFormerPicks(t *testing.T) {
	agyTUIHome(t, agyTUIFolded(), nil)
	a := PluginForTest("agy-tui", "agy-tui")
	a.Models, a.PickedFrom, a.AccountModels, a.AccountModelsSeen = []string{"gemini-3.8-flash-high", "claude-opus-5-5-low", "gemini-3.8-flash-low"},
		[]string{"claude-opus-5-5-low", "claude-opus-5-5-high"},
		map[string][]string{"one": {"claude-opus-5-5-high", "mine"}},
		map[string][]string{"one": {"claude-opus-5-5-low"}}
	keep := slices.Clone(a.AccountModels["one"])
	got := withFormerPicks(a)
	if want := []string{"gemini-3.8-flash", "claude-opus-5-5"}; !slices.Equal(got.Models, want) {
		t.Fatalf("Models = %v, want %v", got.Models, want)
	}
	if want := []string{"claude-opus-5-5"}; !slices.Equal(got.PickedFrom, want) {
		t.Fatalf("PickedFrom = %v", got.PickedFrom)
	}
	if want := []string{"claude-opus-5-5", "mine"}; !slices.Equal(got.AccountModels["one"], want) {
		t.Fatalf("AccountModels = %v", got.AccountModels)
	}
	if !slices.Equal(a.AccountModels["one"], keep) {
		t.Fatal("the user's settings were written over")
	}
	if want := []string{"claude-opus-5-5"}; !slices.Equal(got.AccountModelsSeen["one"], want) {
		t.Fatalf("AccountModelsSeen = %v", got.AccountModelsSeen)
	}

	// another plugin's provider, none of whose models says one
	plugin.UseCached(append(agyTUIFolded(), zenFree(false, "claude-opus-5-5-low")...))
	z := PluginForTest("opencode-zen-free", "opencode-zen-free")
	z.Models = []string{"claude-opus-5-5-low"}
	if got := withFormerPicks(z); !slices.Equal(got.Models, z.Models) {
		t.Fatalf("a plugin without former ids changed: %v", got.Models)
	}
}
