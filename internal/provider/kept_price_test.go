package provider

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
)

// movedOnCatalog is makerOwnCatalog once DeepSeek has moved on: models.dev
// has said since 2026-12-14 that deepseek-flash is V4.1 Flash 1214, and
// nothing of DeepSeek's names 1017 any more. Here 1214 costs otherwise, so
// that neither is taken for the other.
func movedOnCatalog(t *testing.T) string {
	t.Helper()
	ds, rest, _ := strings.Cut(makerOwnCatalog, `"mistral":{"id"`)
	for was, is := range map[string]string{
		`"canonical_model_id":"deepseek/deepseek-v4.1-flash-1017"`: `"canonical_model_id":"deepseek/deepseek-v4.1-flash-1214"`,
		`"input":0.15,"output":0.6,`:                               `"input":0.25,"output":0.9,`,
	} {
		if strings.Count(ds, was) != 1 {
			t.Fatalf("the fixture's DeepSeek has %s %d times", was, strings.Count(ds, was))
		}
		ds = strings.Replace(ds, was, is, 1)
	}
	// and OpenRouter sells 1017 at a price of its own
	rest = strings.TrimSuffix(strings.TrimSpace(rest), "}") + `,"openrouter":{"id":"openrouter","models":{"deepseek/deepseek-v4.1-flash-1017":{"id":"deepseek/deepseek-v4.1-flash-1017","cost":{"input":0.2,"output":0.7},"canonical_model_id":"deepseek/deepseek-v4.1-flash-1017"}}}}`
	return ds + `"mistral":{"id"` + rest
}

// recordKept writes what this computer saw makers charge last.
func recordKept(t *testing.T, models string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(catalog.KeptPath()), 0o755)
	if err := os.WriteFile(catalog.KeptPath(), []byte(`{"through":"2026-12-13","models":{`+models+`}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
}

const flash1017 = `"deepseek-v4.1-flash-1017":{"deepseek":{"cost":{"input":0.15,"output":0.6,"cache_read":0.003}}}`

// A snapshot DeepSeek sold and has moved on from costs what DeepSeek asked
// for it. When models.dev said DeepSeek's V4.1 Flash is 1214, 1017 was left
// at Mistral's $0.30/$1.20 everywhere but at Mistral, a call to DeepSeek's
// own API too.
func TestMakerPriceOfASnapshotTheMakerMovedOnFrom(t *testing.T) {
	useCatalog(t, movedOnCatalog(t))
	recordKept(t, flash1017)

	deepseek := Provider{ID: "deepseek", Chat: "https://api.deepseek.com/v1", Catalog: "deepseek"}
	mistral := Provider{ID: "mistral", Chat: "https://api.mistral.ai/v1", Catalog: "mistral"}
	router := Provider{ID: "openrouter", Chat: "https://openrouter.ai/api/v1", Catalog: "openrouter"}
	relay := Provider{ID: "relay", Chat: "https://relay.example/v1"}
	cc := Provider{ID: "commandcode-plan", Name: "Command Code"}
	by := func(p Provider) func(string) (catalog.Price, bool) { return p.ListPrice }
	for _, c := range []struct {
		who           string
		price         func(string) (catalog.Price, bool)
		id            string
		input, output float64
	}{
		{"DeepSeek", by(deepseek), "deepseek-v4.1-flash-1017", 0.15, 0.6},
		{"DeepSeek", by(deepseek), "deepseek-v4-1-flash-1017", 0.15, 0.6},
		{"Command Code", by(cc), "deepseek/deepseek-v4.1-flash-1017", 0.15, 0.6},
		{"a relay", by(relay), "deepseek-v4.1-flash-1017", 0.15, 0.6},
		{"Open Design", by(openDesign()), "deepseek-v4.1-flash-eco-1017", 0.15, 0.6},
		{"the maker", MakerPrice, "deepseek-v4.1-flash-1017", 0.15, 0.6},
		// the release after it at its own, and one of which nothing is
		// known at what the undated name costs now
		{"DeepSeek", by(deepseek), "deepseek-v4.1-flash-1214", 0.25, 0.9},
		{"the maker", MakerPrice, "deepseek-v4.1-flash-1214", 0.25, 0.9},
		{"a relay", by(relay), "deepseek-v4.1-flash-0910", 0.25, 0.9},
		// who asks its own price for it, and another lab's model resold
		{"Mistral", by(mistral), "deepseek-v4-1-flash-1017", 0.3, 1.2},
		{"OpenRouter", by(router), "deepseek/deepseek-v4.1-flash-1017", 0.2, 0.7},
		{"the maker", MakerPrice, "glm-5-2", 1.19516, 4.18306},
	} {
		if pr, ok := c.price(c.id); !ok || pr.Input != c.input || pr.Output != c.output {
			t.Errorf("%s's %s: %+v, %v; want $%v/$%v", c.who, c.id, pr, ok, c.input, c.output)
		}
	}
	for _, id := range []string{"deepseek-v4.1-flash-1017", "deepseek-v4.1-flash-1214"} {
		if n := PricedName(id); n != id {
			t.Errorf("%s said to be priced as %s", id, n)
		}
	}
	// and no maker's, or no one's, as before
	for _, id := range []string{"deepseek-v9-1017", "kimi-k3", "deepseek-v4.1-flash-turbo"} {
		if pr, ok := relay.ListPrice(id); ok {
			t.Errorf("%s priced %+v", id, pr)
		}
	}
	// a price of the user's own goes before it
	s := settings.Load()
	s.ModelPrices = map[string]settings.ModelPrice{"relay/deepseek-v4.1-flash-1017": settings.StatedPrice(catalog.Price{Input: 9, Output: 9})}
	if pr, ok := tariffOf(&s, relay, true, "deepseek-v4.1-flash-1017"); !ok || pr.Input != 9 {
		t.Errorf("a price the user typed: %+v, %v; want $9", pr, ok)
	}
	// and so does the one the provider's own list gives a model
	recordKept(t, `"glm-5-2":{"zhipuai":{"cost":{"input":7,"output":7}}},`+flash1017)
	if pr, ok := mistral.ListPrice("glm-5-2"); !ok || pr.Input == 7 {
		t.Errorf("Mistral's glm-5-2: %+v, %v; want Mistral's own", pr, ok)
	}
	if pr, ok := MakerPrice("glm-5-2"); !ok || pr.Input != 1.19516 {
		t.Errorf("a model Zhipu lists: %+v, %v; want what it lists now, not what was kept", pr, ok)
	}
}

// Who serves a model its maker has moved on from asks what it lists the
// model at, less than the maker last did or more, and by the name the price
// is under. The maker's last price stands only where the seller has none:
// Tencent's took the place of OpenRouter's own for hy4-preview, and
// Thinking Machines' of Command Code's own for inkling.
func TestSellersOwnPriceBeforeTheMakersLast(t *testing.T) {
	models := func(ps string) string {
		var out []string
		for _, m := range strings.Fields(ps) {
			f := strings.Split(m, "=")
			in, output, _ := strings.Cut(f[1], "/")
			out = append(out, fmt.Sprintf(`"%s":{"id":"%s","cost":{"input":%s,"output":%s}}`, f[0], f[0], in, output))
		}
		return `"models":{` + strings.Join(out, ",") + `}`
	}
	useCatalog(t, `{
	  "tencent-tokenhub":{"id":"tencent-tokenhub","models":{"hy4":{"id":"hy4","canonical_model_id":"tencent/hy4","cost":{"input":0.834,"output":2.501}}}},
	  "deepseek":{"id":"deepseek","models":{"deepseek-flash":{"id":"deepseek-flash","canonical_model_id":"deepseek/deepseek-v4.1-flash-1214","cost":{"input":0.25,"output":0.9}}}},
	  "anthropic":{"id":"anthropic",`+models("claude-fable-5-1=10/50")+`},
	  "openrouter":{"id":"openrouter",`+models("anthropic/claude-fable-5.1=8/40 tencent/hy4=0.417/1.2505 deepseek/deepseek-v4.1-flash-1017=0.2/0.7 thinkingmachines/inkling=3/9")+`},
	  "aihubmix":{"id":"aihubmix",`+models("hy4=1.5/4 deepseek-v4.1-flash-1017=0.1/0.4")+`},
	  "mistral":{"id":"mistral",`+models("deepseek-v4-1-flash-1017=0.3/1.2 inkling-mini=0.2/0.3")+`},
	  "commandcode":{"id":"commandcode",`+models("thinkingmachines/inkling=1/4.05 thinkingmachines/inkling-large=8/30 tencent/hy4=0.5/1.5")+`}}`)
	recordKept(t, flash1017+`,
	  "hy4-preview":{"tencent-tokenhub":{"cost":{"input":0.834,"output":2.502}}},
	  "claude-mythos-5-1":{"anthropic":{"cost":{"input":9,"output":45}}},
	  "inkling":{"thinkingmachines":{"cost":{"input":1.87,"output":4.68}}},
	  "inkling:peft:262144":{"thinkingmachines":{"cost":{"input":1.87,"output":4.68}}},
	  "inkling-mini":{"thinkingmachines":{"cost":{"input":0.1,"output":0.2}}},
	  "inkling-tiny":{"thinkingmachines":{"cost":{"input":0.05,"output":0.1}}},
	  "inkling-large":{"thinkingmachines":{"cost":{"input":6,"output":20}}}`)
	t.Setenv("MAGPIE_BUN", "")
	os.MkdirAll(settings.Dir(), 0o700)
	if err := os.WriteFile(filepath.Join(settings.Dir(), "plugins.json"), []byte(`{"plugins":[{"spec":"bench"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	plugin.UseCached([]plugin.Provider{{ID: "bench", Spec: "bench", Name: "Bench", Models: listedModels(t, `[
	  {"id":"inkling","name":"Inkling","cost":{"input":1.5,"output":4,"cache":{"read":0,"write":0}}},
	  {"id":"inkling-large","name":"Inkling Large","cost":{"input":7,"output":21,"cache":{"read":0,"write":0}}},
	  {"id":"inkling-tiny","name":"Inkling Tiny","free":true,"cost":{"input":0,"output":0,"cache":{"read":0,"write":0}}},
	  {"id":"inkling-mini","name":"Inkling Mini","free":true,"cost":{"input":0,"output":0,"cache":{"read":0,"write":0}}},
	  {"id":"hy4-preview","name":"Hy4 Preview","cost":{"input":0,"output":0,"cache":{"read":0,"write":0}}}]`)}})
	t.Cleanup(func() { plugin.UseCached(nil) })

	router := Provider{ID: "openrouter", Chat: "https://openrouter.ai/api/v1", Catalog: "openrouter"}
	hub := Provider{ID: "aihubmix", Name: "AiHubMix", Catalog: "aihubmix"}
	cc := Provider{ID: CommandCodePlanID, Name: "Command Code"}
	bench := Provider{ID: "bench", Name: "Bench"}
	relay := Provider{ID: "relay", Chat: "https://relay.example/v1"}
	for _, c := range []struct {
		p             Provider
		id            string
		input, output float64
	}{
		// its own list, for the very id: more than the maker's, and less
		{router, "deepseek/deepseek-v4.1-flash-1017", 0.2, 0.7},
		{router, "thinkingmachines/inkling", 3, 9},
		{hub, "deepseek-v4.1-flash-1017", 0.1, 0.4},
		// and by the name the preview is sold under there
		{router, "tencent/hy4-preview", 0.417, 1.2505},
		{router, "hy4-preview", 0.417, 1.2505},
		{hub, "hy4-preview", 1.5, 4},
		// a Mythos at its Fable's there, and at Anthropic's elsewhere
		{router, "anthropic/claude-mythos-5.1", 8, 40},
		{relay, "claude-mythos-5-1", 10, 50},
		// a plan's vendor
		{cc, "thinkingmachines/inkling", 1, 4.05},
		{cc, "thinkingmachines/inkling:peft:262144", 1, 4.05},
		{cc, "thinkingmachines/inkling-large", 8, 30},
		// a plugin, one it serves free too where nobody else lists it
		{bench, "inkling", 1.5, 4},
		{bench, "inkling-large", 7, 21},
		{bench, "inkling-tiny", 0, 0},
		// with none of its own the maker's last, whatever another asks
		{router, "inkling-large", 6, 20},
		{hub, "inkling", 1.87, 4.68},
		{cc, "deepseek/deepseek-v4.1-flash-1017", 0.15, 0.6},
		{relay, "deepseek-v4.1-flash-1017", 0.15, 0.6},
		{relay, "inkling-mini", 0.1, 0.2},
		{relay, "inkling", 1.87, 4.68},
		{relay, "hy4-preview", 0.834, 2.502},
		{bench, "hy4-preview", 0.834, 2.502},
		// one free there that a reseller lists isn't $0, as before
		{bench, "inkling-mini", 0.1, 0.2},
		// the maker sells it now: a plan's call is at the official price
		{cc, "tencent/hy4", 0.834, 2.501},
	} {
		if pr, ok := c.p.ListPrice(c.id); !ok || pr.Input != c.input || pr.Output != c.output {
			t.Errorf("%s's %s: %+v, %v; want $%v/$%v", c.p.ID, c.id, pr, ok, c.input, c.output)
		}
	}
	if pr, ok := MakerPrice("claude-mythos-5-1"); !ok || pr.Input != 10 {
		t.Errorf("a session file's Mythos: %+v, %v; want its Fable's $10", pr, ok)
	}
	// Usage names the model a price is of where that isn't the call's
	for _, p := range []Provider{router, relay} {
		p.Name, p.Key = p.ID, "sk-test"
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ provider, id, want string }{
		{"openrouter", "hy4-preview", "hy4"}, {"relay", "hy4-preview", "hy4-preview"}, {"openrouter", "inkling-large", "inkling-large"},
	} {
		if n := PricedNameFor(c.provider, c.id); n != c.want {
			t.Errorf("%s's %s said to be priced as %s; want %s", c.provider, c.id, n, c.want)
		}
	}
}

// DeepSeek's price is doubled in its peak hours, for a snapshot it has moved
// on from too, but not for one it stopped selling before there were any.
func TestPeakOfASnapshotTheMakerMovedOnFrom(t *testing.T) {
	useCatalog(t, movedOnCatalog(t))
	recordKept(t, flash1017+`,"deepseek-v4-flash-0731":{"deepseek":{"seen":"2026-09-09","cost":{"input":0.14,"output":0.28}}}`)
	for id, want := range map[string]struct {
		input float64
		peak  catalog.Peak
	}{
		"deepseek-v4.1-flash-1017": {0.15, catalog.PeakDeepSeek},
		"deepseek-v4.1-flash-1214": {0.25, catalog.PeakDeepSeek},
		"deepseek-v4-flash-0731":   {0.14, ""},
	} {
		if pr, ok := EffectivePrice(SessionFileProvider, id); !ok || pr.Input != want.input || pr.Peak != want.peak {
			t.Errorf("a session file's %s: %+v, %v; want $%v, peak %q", id, pr, ok, want.input, want.peak)
		}
	}
	// a reseller's price for it isn't DeepSeek's
	if k := MakerPeak("deepseek-v4.1-flash-1017", catalog.Price{Input: 0.3, Output: 1.2}); k != "" {
		t.Errorf("at another price: peak %q", k)
	}
}
