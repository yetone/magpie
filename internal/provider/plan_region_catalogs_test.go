package provider

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
)

// Complete models.dev model entries saved on 2026-11-29 (the two Token Plan
// catalogs' glm-5.4 on 2026-12-06), limited to the models these checks use,
// with each catalog's original provider metadata.
func usePlanRegionCatalogs(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	b, err := os.ReadFile(filepath.Join("testdata", "plan_region_catalogs.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.CachePath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
}

func planRegionProvider(t *testing.T, preset, region, model string) Provider {
	t.Helper()
	pr := Preset(preset)
	if pr == nil {
		t.Fatalf("missing preset %s", preset)
	}
	p := Provider{ID: preset, Name: pr.Name, Preset: preset, Key: "fixture-key", Models: []string{model},
		Chat: pr.Chat, Responses: pr.Responses, Anthropic: pr.Anthropic}
	if region != "" {
		found := false
		for _, r := range pr.Regions {
			if r.ID == region {
				p.Chat, p.Responses, p.Anthropic = r.Chat, r.Responses, r.Anthropic
				found = true
			}
		}
		if !found {
			t.Fatalf("missing region %s/%s", preset, region)
		}
	}
	return p
}

// Exercise the saved-provider consumer: ids from a vendor's model list
// acquire the plan's image input, context and output limits, and calls are
// priced from its paid catalog rather than a membership's zero rate.
func TestPlanRegionCatalogMetadata(t *testing.T) {
	usePlanRegionCatalogs(t)
	for _, c := range []struct {
		preset, region, model, provider string
		output                          int
		inputPrice                      float64
	}{
		{"volcengine", "coding", "glm-5.3-flash", "volcengine-coding-plan", 131072, 0.11952},
		{"volcengine", "agent", "glm-5.3-flash", "volcengine-coding-plan", 131072, 0.11952},
		{"qwen-token-plan", "", "qwen4-max", "alibaba-token-plan-cn", 262144, 1.5},
		{"bailian-token-plan", "", "qwen4-max", "alibaba-token-plan-cn", 262144, 1.5},
		{"alibaba-token-plan", "", "qwen4-max", "alibaba-token-plan", 262144, 1.5},
		{"qwencloud-token-plan", "", "qwen4-max", "alibaba-token-plan", 262144, 1.5},
	} {
		t.Run(c.preset+"/"+c.region, func(t *testing.T) {
			p := planRegionProvider(t, c.preset, c.region, c.model)
			if err := catalog.SaveLive(p.ID, "", []catalog.Model{{ID: c.model, Name: c.model}}); err != nil {
				t.Fatal(err)
			}
			if err := Save(p); err != nil {
				t.Fatal(err)
			}
			saved, err := Find(p.ID)
			if err != nil {
				t.Fatal(err)
			}
			p = *saved
			ms := p.Exposed()
			if len(ms) != 1 {
				t.Fatalf("exposed models = %+v", ms)
			}
			m := ms[0]
			if m.Provider != c.provider || !m.Images || m.Context != 1000000 || m.Output != c.output {
				t.Errorf("plan model metadata = %+v, want %s image input, 1M context and %d output", m, c.provider, c.output)
			}
			if price, ok := p.ListPrice(c.model); !ok || price.Input != c.inputPrice {
				t.Errorf("ListPrice = %+v %v, want input %g", price, ok, c.inputPrice)
			}
			user := 7.0
			s := settings.Settings{ModelPrices: map[string]settings.ModelPrice{p.ID + "/" + c.model: settings.StatedPrice(catalog.Price{Input: user, Output: user})}}
			if price, ok := EffectivePriceIn(&s, p.ID, c.model); !ok || price.Input != user {
				t.Errorf("user price = %+v %v, want input 7", price, ok)
			}
		})
	}
}

func TestPlanRegionCatalogBoundaries(t *testing.T) {
	usePlanRegionCatalogs(t)
	for _, c := range []struct {
		preset, region, catalog string
	}{
		{"volcengine", "api", "volcengine"},
		{"tencent-cloud", "cn", "tencent-tokenhub"},
		{"tencent-cloud", "intl", "tencent-tokenhub"},
		{"minimax", "", "minimax"},
		{"minimax-cn", "", "minimax"},
		{"qwen", "", "alibaba"},
		{"qwen-cn", "", "alibaba"},
		{"qwencloud", "", "alibaba"},
	} {
		p := normalize(planRegionProvider(t, c.preset, c.region, "unused"))
		if got := p.Catalogs(); !slices.Equal(got, []string{c.catalog}) {
			t.Errorf("%s/%s catalogs = %v, want %s", c.preset, c.region, got, c.catalog)
		}
	}
	for _, preset := range []string{"volcengine", "tencent-cloud", "qwen-token-plan", "bailian-token-plan", "alibaba-token-plan", "qwencloud-token-plan"} {
		pr := Preset(preset)
		regions := append([]Region{{}}, pr.Regions...)
		for _, r := range regions {
			p := planRegionProvider(t, preset, r.ID, "unused")
			p.Catalog = "openrouter"
			if got := ptrTo(normalize(p)).Catalogs(); !slices.Equal(got, []string{"openrouter"}) {
				t.Errorf("%s/%s user catalog = %v", preset, r.ID, got)
			}
		}
	}
	// A saved region catalog changes with the endpoints, as it already does
	// for Zhipu and Xiaomi; the API must not keep a plan catalog on a switch.
	for _, preset := range []string{"volcengine", "tencent-cloud"} {
		pr := Preset(preset)
		for _, from := range pr.Regions {
			for _, to := range pr.Regions {
				p := planRegionProvider(t, preset, to.ID, "unused")
				p.Catalog = from.Catalog
				if got := normalize(p).Catalog; got != to.Catalog {
					t.Errorf("%s %s to %s: catalog %q, want %q", preset, from.ID, to.ID, got, to.Catalog)
				}
			}
		}
	}
}

// A catalog also has paid-only models, and ones the plan's docs no longer
// name. It describes a plan's documented fallback; it neither replaces
// that fallback with its own list nor adds to it.
func TestPlanCatalogKeepsDocumentedFallback(t *testing.T) {
	usePlanRegionCatalogs(t)
	for _, c := range []struct{ preset, region string }{
		{"volcengine", "coding"}, {"volcengine", "agent"},
		{"qwen-token-plan", ""}, {"bailian-token-plan", ""},
		{"alibaba-token-plan", ""}, {"qwencloud-token-plan", ""},
	} {
		p := planRegionProvider(t, c.preset, c.region, "unused")
		p.Models = nil
		p = normalize(p)
		ms := p.Available()
		for _, documented := range p.planModels(nil) {
			if !slices.ContainsFunc(ms, func(m catalog.Model) bool { return m.ID == documented.ID }) {
				t.Errorf("%s/%s omitted documented fallback %s", c.preset, c.region, documented.ID)
			}
		}
		if c.preset == "volcengine" && slices.ContainsFunc(ms, func(m catalog.Model) bool { return m.ID == "glm-5-3-flash-260828" }) {
			t.Errorf("%s exposes a paid-only dated model", c.region)
		}
		if len(ms) != len(p.planModels(nil)) || slices.ContainsFunc(ms, func(m catalog.Model) bool { return m.ID == "qwen3.6-plus" }) {
			t.Errorf("%s/%s offers models beyond its documented list: %d of %d", c.preset, c.region, len(ms), len(p.planModels(nil)))
		}
	}
}

// A controlled catalog conflict keeps the plan's limits distinct from the
// majority of other providers, and its modalities distinct from the region's
// explicit input declarations. No vendor list has been fetched.
func useConflictingPlanCatalogs(t *testing.T) {
	t.Helper()
	usePlanRegionCatalogs(t)
	const data = `{
		"volcengine-coding-plan":{"id":"volcengine-coding-plan","name":"Plan","models":{
			"glm-5.3-flash":{"id":"glm-5.3-flash","name":"Plan GLM","limit":{"context":1000000,"output":131072},"modalities":{"input":["text"],"output":["text"]}},
			"minimax-m3":{"id":"minimax-m3","name":"Catalog MiniMax","limit":{"context":1000000,"output":131072},"modalities":{"input":["text","image"],"output":["text"]}},
			"deepseek-v4-pro":{"id":"deepseek-v4-pro","name":"Plan DeepSeek","limit":{"context":1000000,"output":131072},"modalities":{"input":["text","image"],"output":["text"]}}
		}},
		"volcengine":{"id":"volcengine","name":"API","models":{
			"glm-5.3-flash":{"id":"glm-5.3-flash","name":"API GLM","limit":{"context":131072,"output":32768}},
			"deepseek-v4-pro":{"id":"deepseek-v4-pro","name":"API DeepSeek","limit":{"context":131072,"output":32768}}
		}},
		"zhipuai":{"id":"zhipuai","name":"Other","models":{
			"glm-5.3-flash":{"id":"glm-5.3-flash","name":"Other GLM","limit":{"context":131072,"output":32768}},
			"deepseek-v4-pro":{"id":"deepseek-v4-pro","name":"Other DeepSeek","limit":{"context":131072,"output":32768}}
		}}
	}`
	if err := os.WriteFile(catalog.CachePath(), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
}

func TestPlanCatalogFallbackUsesOwnLimits(t *testing.T) {
	useConflictingPlanCatalogs(t)
	for _, c := range []struct {
		model  string
		images bool
	}{
		{"glm-5.3-flash", true},
		{"deepseek-v4-pro", false},
	} {
		p := normalize(planRegionProvider(t, "volcengine", "coding", c.model))
		for _, surface := range []struct {
			name   string
			models []catalog.Model
		}{{"Available", p.Available()}, {"Exposed", p.Exposed()}} {
			i := slices.IndexFunc(surface.models, func(m catalog.Model) bool { return m.ID == c.model })
			if i < 0 {
				t.Fatalf("%s omitted %s", surface.name, c.model)
			}
			m := surface.models[i]
			if m.Context != 1000000 || m.Output != 131072 || m.Images != c.images {
				t.Errorf("%s %s has limits %d/%d and images %v, want plan limits 1000000/131072 and region images %v", surface.name, c.model, m.Context, m.Output, m.Images, c.images)
			}
		}
	}
}

// A model in models.dev's plan catalog that the vendor's plan pages don't
// name is not a documented plan model and is never offered (#8169, second
// item). models.dev listed glm-5.4 on 11-29, before Volcengine's pages did;
// minimax-m3 left those pages on 12-04 and stands for any such model here.
func TestPlanCatalogDoesNotAddVolcengineCatalogOnlyModel(t *testing.T) {
	useConflictingPlanCatalogs(t)
	p := normalize(planRegionProvider(t, "volcengine", "coding", "unused"))
	p.Models = nil
	for _, surface := range []struct {
		name   string
		models []catalog.Model
	}{{"Available", p.Available()}, {"Exposed", p.Exposed()}} {
		if slices.ContainsFunc(surface.models, func(m catalog.Model) bool { return m.ID == "minimax-m3" }) {
			t.Errorf("%s added minimax-m3 from models.dev without Volcengine documentation", surface.name)
		}
	}
}

func TestPlanCatalogLiveLimitsStayAuthoritative(t *testing.T) {
	useConflictingPlanCatalogs(t)
	p := normalize(planRegionProvider(t, "volcengine", "coding", "glm-5.3-flash"))
	p.ModelsURL = "https://plan.invalid/models"
	images := false
	if err := catalog.SaveLive(p.ID, "", []catalog.Model{{ID: "glm-5.3-flash", Context: 196608, Output: 49152, ImageInput: &images}}); err != nil {
		t.Fatal(err)
	}
	for _, surface := range []struct {
		name   string
		models []catalog.Model
	}{{"Available", p.Available()}, {"Exposed", p.Exposed()}} {
		if len(surface.models) != 1 {
			t.Fatalf("%s = %+v", surface.name, surface.models)
		}
		m := surface.models[0]
		if m.Context != 196608 || m.Output != 49152 || m.Images {
			t.Errorf("%s overwrote the live limits or explicit image input: %+v", surface.name, m)
		}
	}
}

func TestPlanCatalogUserOverrideOffersOnlyItsModels(t *testing.T) {
	usePlanRegionCatalogs(t)
	for _, chosen := range []string{"tencent-token-plan", "volcengine-coding-plan"} {
		p := planRegionProvider(t, "volcengine", "coding", "glm-5.3-flash")
		p.Catalog = chosen
		p = normalize(p)
		ms := p.Available()
		if len(ms) != 1 || ms[0].ID != "glm-5.3-flash" || ms[0].Provider != chosen {
			var ids []string
			for _, m := range ms {
				ids = append(ids, m.ID)
			}
			t.Errorf("user catalog %s offered %v, want only its glm-5.3-flash", chosen, ids)
		}
	}
}

func TestPlanCatalogZeroPricesAreNotModelPrices(t *testing.T) {
	usePlanRegionCatalogs(t)
	for _, c := range []struct{ catalog, model string }{
		{"volcengine-coding-plan", "glm-5.3-flash"},
		{"minimax-coding-plan", "MiniMax-M2.7"},
		{"minimax-cn-coding-plan", "MiniMax-M2.7"},
		{"alibaba-coding-plan", "qwen3.6-plus"},
		{"alibaba-coding-plan-cn", "qwen3.6-plus"},
		{"alibaba-token-plan", "qwen4-max"},
		{"alibaba-token-plan-cn", "qwen4-max"},
		{"tencent-coding-plan", "tc-code-latest"},
		{"kuae-cloud-coding-plan", "GLM-4.7"},
		{"scnet-token-plan", "MiniMax-M2.7"},
		{"umans-ai-coding-plan", "umans-glm-5.3"},
	} {
		p := Provider{ID: "plan", Catalog: c.catalog}
		if price, ok := p.ListPrice(c.model); ok && price.Same(catalog.Price{}) {
			t.Errorf("%s/%s membership price read as free", c.catalog, c.model)
		}
	}
	// Tencent's Token Plan is different: the captured catalog has real
	// per-token prices, so it remains a price source.
	p := Provider{ID: "plan", Catalog: "tencent-token-plan, tencent-tokenhub"}
	if price, ok := p.ListPrice("glm-5.3-flash"); !ok || price.Input != 0.12010468 {
		t.Errorf("Tencent Token Plan price = %+v %v", price, ok)
	}
}

func useTencentPlanCatalogAliases(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	const data = `{
		"tencent-token-plan":{"id":"tencent-token-plan","models":{
			"glm-5-3":{"id":"glm-5-3","name":"GLM","limit":{"context":110000,"output":12000},"cost":{"input":1.1}},
			"minimax-m-3-0":{"id":"minimax-m-3-0","name":"MiniMax","limit":{"context":310000,"output":32000},"cost":{"input":2.2}},
			"deepseek/deepseek-flash":{"id":"deepseek/deepseek-flash","name":"DeepSeek Flash","limit":{"context":510000,"output":52000},"cost":{"input":3.3}},
			"catalog-only":{"id":"catalog-only","name":"Catalog Only","limit":{"context":710000,"output":72000},"cost":{"input":4.4}}
		}},
		"tencent-tokenhub":{"id":"tencent-tokenhub","models":{
			"glm-5.3":{"id":"glm-5.3","name":"GLM fallback","limit":{"context":910000,"output":92000},"cost":{"input":9.1}},
			"minimax-m3":{"id":"minimax-m3","name":"MiniMax fallback","limit":{"context":930000,"output":94000},"cost":{"input":9.3}}
		}}
	}`
	if err := os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(catalog.CachePath(), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
}

// models.dev's China Token Plan catalog is the China plan's alone. Its
// aliases describe documented ids without adding its catalog-only models,
// and Global Enterprise keeps the documented list with no China catalog.
func TestTencentPlanReadsCatalogAliases(t *testing.T) {
	useTencentPlanCatalogAliases(t)
	china := planRegionProvider(t, "tencent-cloud", "plan", "unused")
	china.Models = nil
	china = normalize(china)
	if got := china.Catalogs(); !slices.Equal(got, []string{"tencent-token-plan", "tencent-tokenhub"}) {
		t.Fatalf("China catalogs = %v", got)
	}
	models := china.Available()
	if len(models) != len(Preset("tencent-cloud").Regions[0].Models) {
		t.Fatalf("China offers %d models, want %d documented", len(models), len(Preset("tencent-cloud").Regions[0].Models))
	}
	for _, c := range []struct {
		model      string
		context    int
		output     int
		inputPrice float64
	}{
		{"glm-5.3", 110000, 12000, 1.1},
		{"minimax-m3", 310000, 32000, 2.2},
		{"deepseek-v4.1-flash-1017", 510000, 52000, 3.3},
	} {
		i := slices.IndexFunc(models, func(m catalog.Model) bool { return m.ID == c.model })
		if i < 0 {
			t.Errorf("China omitted documented model %s", c.model)
			continue
		}
		if m := models[i]; m.Context != c.context || m.Output != c.output {
			t.Errorf("%s = context %d output %d, want %d/%d", c.model, m.Context, m.Output, c.context, c.output)
		}
		if price, ok := china.ListPrice(c.model); !ok || price.Input != c.inputPrice {
			t.Errorf("%s price = %+v %v, want input %g", c.model, price, ok, c.inputPrice)
		}
	}
	if slices.ContainsFunc(models, func(m catalog.Model) bool { return m.ID == "catalog-only" }) {
		t.Error("China offers a catalog-only model")
	}

	global := planRegionProvider(t, "tencent-cloud", "enterprise-intl", "unused")
	global.Models = nil
	global = normalize(global)
	if got := global.Catalogs(); len(got) != 0 {
		t.Errorf("Global Enterprise catalogs = %v, want none", got)
	}
	if got := global.Available(); len(got) != len(Preset("tencent-cloud").Regions[3].Models) {
		t.Errorf("Global Enterprise offers %d models, want %d documented", len(got), len(Preset("tencent-cloud").Regions[3].Models))
	}
	if price, ok := global.ListPrice("minimax-m3"); ok {
		t.Errorf("Global Enterprise took China plan's price: %+v", price)
	}
}

// GLM-5.4 joined all four Token Plans after the 11-18 read of their
// overviews (plugins#2085). With no list fetched from the plan's host, the
// documented list is the whole offer, so it has to name it, and the plan's
// models.dev catalog gives it its image input and limits (the entry as
// models.dev had it on 12-06).
func TestTokenPlanOffersGLM54(t *testing.T) {
	usePlanRegionCatalogs(t)
	for _, c := range []struct{ preset, provider string }{
		{"qwen-token-plan", "alibaba-token-plan-cn"},
		{"bailian-token-plan", "alibaba-token-plan-cn"},
		{"alibaba-token-plan", "alibaba-token-plan"},
		{"qwencloud-token-plan", "alibaba-token-plan"},
	} {
		t.Run(c.preset, func(t *testing.T) {
			p := planRegionProvider(t, c.preset, "", "glm-5.4")
			if err := Save(p); err != nil {
				t.Fatal(err)
			}
			saved, err := Find(p.ID)
			if err != nil {
				t.Fatal(err)
			}
			p = *saved
			if _, _, ok := p.live(); ok {
				t.Fatal("a fetched list; this is about the documented one")
			}
			if !slices.ContainsFunc(p.Available(), func(m catalog.Model) bool { return m.ID == "glm-5.4" }) {
				t.Fatalf("glm-5.4 not offered: %v", p.Available())
			}
			ms := p.Exposed()
			if len(ms) != 1 {
				t.Fatalf("exposed models = %+v", ms)
			}
			m := ms[0]
			if m.Provider != c.provider || !m.Images || m.Context != 1048576 || m.Output != 131072 {
				t.Errorf("glm-5.4 = %+v, want %s image input, 1048576 context and 131072 output", m, c.provider)
			}
		})
	}
}
