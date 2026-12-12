package catalog

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The catalogs as models.dev served them on 12-12, cut to opencode and
// opencode-go (and v2's typesafe, which v1 doesn't list), each entry as
// sent: api.json (v1), which lists none of
// OpenCode's decision models (not even with ?type=all at Go, where Jev
// 1.14 is v2_only), and the experimental v2 catalog's embedding and
// decision models (/experimental/v2.0/api.json?type=embedding,decision).
const (
	openCodeV1_12_12 = "testdata/models.dev-2026-12-12-opencode-v1.json"
	openCodeV2_12_12 = "testdata/models.dev-v2-2026-12-12-opencode-typesafe.json"
)

// v2ByType serves the v2 fixture as models.dev does: only the models of
// the types asked for, a comma list, and every model when none is asked.
func v2ByType(t *testing.T, v2 []byte, types string) []byte {
	t.Helper()
	if types == "" {
		return v2
	}
	var all map[string]map[string]json.RawMessage
	if err := json.Unmarshal(v2, &all); err != nil {
		t.Fatal(err)
	}
	want := strings.Split(types, ",")
	for _, p := range all {
		var models map[string]json.RawMessage
		if err := json.Unmarshal(p["models"], &models); err != nil {
			t.Fatal(err)
		}
		for id, raw := range models {
			var m struct{ Type string }
			json.Unmarshal(raw, &m)
			if !slices.Contains(want, m.Type) {
				delete(models, id)
			}
		}
		p["models"], _ = json.Marshal(models)
	}
	b, _ := json.Marshal(all)
	return b
}

// openCodeServer serves the 12-12 fixtures at models.dev's paths.
func openCodeServer(t *testing.T) string {
	t.Helper()
	v1, err := os.ReadFile(openCodeV1_12_12)
	if err != nil {
		t.Fatal(err)
	}
	v2, err := os.ReadFile(openCodeV2_12_12)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api.json":
			w.Write(v1)
		case "/experimental/v2.0/api.json":
			w.Write(v2ByType(t, v2, r.URL.Query().Get("type")))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// Norethcy on X: OpenCode's Jev 1.14 calls were counted unpriced, and the
// price sheet asked for a price models.dev lists ($0.042 a million input
// tokens at Zen and at Go). models.dev's v1 catalog leaves every decision
// model out; v2 lists them. After a Sync each OpenCode decision model is
// priced as v2 prices it, its cache and its price over 272K included, a
// free one at nothing (known, not unpriced), and none is offered as a
// chat model.
func TestOpenCodeDecisionModelsPricedFromV2(t *testing.T) {
	useCatalogs(t, "", "")
	url := openCodeServer(t)
	was := modelsDevURL
	modelsDevURL = url + "/api.json"
	t.Cleanup(func() { modelsDevURL = was; labsTried.Store(false); v2Tried.Store(false) })

	if err := Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	luna := Price{Input: 0.1, CacheRead: 0.01, CacheWrite: 0.125,
		Tiers: []Tier{{Above: 272000, Input: 0.2, CacheRead: 0.02, CacheWrite: 0.25}}}
	for _, c := range []struct {
		provider, id string
		want         Price
	}{
		{"opencode", "jev-1.14", Price{Input: 0.042}},
		{"opencode-go", "jev-1.14", Price{Input: 0.042}},
		{"opencode", "jev-1.13", Price{Input: 0.042}},
		{"opencode", "jev-1.13-free", Price{}},
		{"opencode", "gemini-decision-1", Price{Input: 0.1}},
		{"opencode-go", "gemini-decision-1", Price{Input: 0.1}},
		{"opencode", "gpt-6-luna-decision", luna},
		{"opencode-go", "gpt-6-luna-decision", luna},
		// TypeSafe, Jev's maker, is in v2 alone
		{"typesafe", "jev-latest", Price{Input: 0.042}},
		{"typesafe", "jev-1.14.0", Price{Input: 0.042}},
		// embedding models, as before
		{"opencode-go", "qwen3-embedding-8b", Price{Input: 0.01}},
		// v1's own, unchanged
		{"opencode-go", "glm-5.3", Price{Input: 1.4, Output: 4.4, CacheRead: 0.26}},
	} {
		got, ok := PricedBy([]string{c.provider}, c.id)
		if !ok || !got.Same(c.want) {
			t.Errorf("%s %s priced %+v (%v), want %+v", c.provider, c.id, got, ok, c.want)
		}
	}
	if p, _ := PriceOf("opencode-go", "gpt-6-luna-decision"); p.At(300000).Input != 0.2 || p.At(1000).Input != 0.1 {
		t.Errorf("luna decision's tier: %+v", p)
	}
	// the maker's price, for a host with none of its own and the price sheet
	for _, id := range []string{"jev-latest", "jev-1.14.0", "typesafe/jev-1.14.0"} {
		if p, ok := MakerPriced(nil, id); !ok || !p.Same(Price{Input: 0.042}) {
			t.Errorf("maker's price of %s: %+v %v", id, p, ok)
		}
	}
	if n := ProviderName("typesafe"); n != "TypeSafe" {
		t.Errorf("TypeSafe's name: %q", n)
	}
	for _, pid := range []string{"opencode", "opencode-go", "typesafe"} {
		for _, m := range Provider(pid) {
			if strings.Contains(m.ID, "jev") || strings.Contains(m.ID, "decision") {
				t.Errorf("%s: decision model %s listed as a chat model", pid, m.ID)
			}
		}
	}
}

// A catalog kept by a magpie that read v2's embedding models alone
// (embeddings.json) keeps them priced until the first Sync, which fetches
// the decision models at once (not a day later), keeps them in v2.json,
// removes the old file and changes the catalog's key, so calls recorded
// before are priced again.
func TestEmbeddingsKeptBeforeDecisionsFetchedAtOnce(t *testing.T) {
	useCatalogs(t, "", "")
	url := openCodeServer(t)
	v1, err := os.ReadFile(openCodeV1_12_12)
	if err != nil {
		t.Fatal(err)
	}
	v2, err := os.ReadFile(openCodeV2_12_12)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Dir(CachePath()), 0o755)
	if err := os.WriteFile(CachePath(), v1, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(embeddingsPath(), v2ByType(t, v2, "embedding"), 0o644); err != nil {
		t.Fatal(err)
	}
	was := modelsDevURL
	modelsDevURL = url + "/api.json"
	t.Cleanup(func() { modelsDevURL = was; labsTried.Store(false); v2Tried.Store(false) })
	labsTried.Store(true)
	v2Tried.Store(false)
	Reset()

	if p, ok := PricedBy([]string{"opencode-go"}, "qwen3-embedding-8b"); !ok || p.Input != 0.01 {
		t.Errorf("the embeddings kept before aren't read: %+v %v", p, ok)
	}
	if _, ok := PricedBy([]string{"opencode-go"}, "jev-1.14"); ok {
		t.Fatal("fixture: jev-1.14 priced before v2's decision models were fetched")
	}
	if !Stale() {
		t.Error("a catalog with v2's embedding models alone isn't stale")
	}
	key := CacheKey()
	if err := Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if p, ok := PricedBy([]string{"opencode-go"}, "jev-1.14"); !ok || p.Input != 0.042 {
		t.Errorf("jev-1.14 after Sync: %+v %v", p, ok)
	}
	if _, err := os.Stat(embeddingsPath()); err == nil {
		t.Error("the old embeddings file is still kept")
	}
	if CacheKey() == key {
		t.Error("the catalog's key is the same: calls recorded before aren't priced again")
	}
	if Stale() {
		t.Error("stale after the Sync")
	}
}

// v2's prices by shape, each cost as models.dev sent it on 12-12 (no
// cost at all for Vercel's parallel-decisions-fast): a
// cache write by its keep (the shortest), one given as a number, an
// override over a context size (gt and gte), and overrides on a region
// or on images, which are left out for the price without them.
func TestV2PriceShapes(t *testing.T) {
	for _, c := range []struct {
		name, cost string
		want       Price
		ok         bool
	}{
		{"concentrate gpt-6-luna-decisions", `{"text":{"input":{"price":0.1,"cache":{"read":0.01,"write":{"30m":0.125}},"overrides":[{"when":{"context":{"gte":272000}},"price":0.2,"cache":{"read":0.02,"write":{"30m":0.25}}}]},"output":{"price":0,"overrides":[{"when":{"context":{"gte":272000}},"price":0}]}}}`,
			Price{Input: 0.1, CacheRead: 0.01, CacheWrite: 0.125, Tiers: []Tier{{Above: 271999, Input: 0.2, CacheRead: 0.02, CacheWrite: 0.25}}}, true},
		{"vercel openai/gpt-6-luna-decisions", `{"text":{"input":{"price":0.1,"cache":{"read":0.01,"write":0.125},"overrides":[{"when":{"context":{"gt":272001}},"price":0.2,"cache":{"read":0.02,"write":0.25}}]},"output":{"price":0,"overrides":[{"when":{"context":{"gt":272001}},"price":0}]}}}`,
			Price{Input: 0.1, CacheRead: 0.01, CacheWrite: 0.125, Tiers: []Tier{{Above: 272001, Input: 0.2, CacheRead: 0.02, CacheWrite: 0.25}}}, true},
		{"azure microsoft-decision-1.1", `{"text":{"input":{"price":0.042,"overrides":[{"when":{"region":{"in":["us","eu"]}},"price":0.046}]},"output":{"price":0}}}`,
			Price{Input: 0.042}, true},
		{"decisionmodels s1-vision", `{"text":{"input":{"price":0.043,"overrides":[{"when":{"input_images":{"gt":0}},"price":0.217}]},"output":{"price":0}}}`,
			Price{Input: 0.043}, true},
		{"opencode jev-1.13-free", `{"text":{"input":{"price":0},"output":{"price":0}}}`, Price{}, true},
		{"google-vertex text-embedding-005", `{"text":{"input":{"unit":"character","price":0.025},"output":{"price":0}},"multipliers":[{"when":{"batch":{"equals":true}},"factor":{"text":0.8}}]}`, Price{}, false},
		{"vercel parallel/parallel-decisions-fast", `null`, Price{}, false},
	} {
		var m v2Model
		if err := json.Unmarshal([]byte(`{"type":"decision","cost":`+c.cost+`}`), &m); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		got, ok := m.price()
		if ok != c.ok || ok && !got.Same(c.want) {
			t.Errorf("%s: %+v %v, want %+v %v", c.name, got, ok, c.want, c.ok)
		}
	}
}
