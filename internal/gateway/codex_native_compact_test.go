package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/codexcat"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// ssuuuuooo on X: the codex provider (a ChatGPT sign-in) set to a 1M
// window with Compact at 272K, and its native compaction off, still ran a
// conversation to 744,472 cached tokens. The window reached Codex's own
// entries (#674); the threshold never did, so Codex compacted at its
// default share of the 1M. The user's threshold on the codex provider,
// or on one of its models, is where Codex compacts each of the account's
// own models, in the list a ChatGPT sign-in is handed, in Codex's cache
// when the backend is away, and in a catalog magpie writes.
func TestCodexNativeModelsTakeSetCompact(t *testing.T) {
	codexSignedIn(t)
	forgetCodexLists(t)
	// the reporter's settings: window 1m, Compact at 272k, native off
	if err := provider.Save(provider.Provider{ID: "codex", Contexts: map[string]int{"*": 1000000}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetNativeCompaction("codex", false); err != nil {
		t.Fatal(err)
	}
	const backend = `{"models":[
		{"slug":"gpt-6.2-sol","priority":1,"context_window":500000,"max_context_window":872000,"effective_context_window_percent":95},
		{"slug":"gpt-6.2-astra","priority":2,"context_window":272000,"max_context_window":872000,"effective_context_window_percent":95}]}`
	down := false
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down {
			w.WriteHeader(500)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		io.WriteString(w, backend)
	}))
	defer up.Close()
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	defer func() { provider.CodexBase = was }()
	// the account's list, which a threshold for one of its models is
	// checked against
	catalog.SaveLive("codex", provider.CodexBase, []catalog.Model{
		{ID: "gpt-6.2-sol", Context: 500000, MaxContext: 872000},
		{ID: "gpt-6.2-astra", Context: 272000, MaxContext: 872000},
	})
	if err := provider.SetModelCompacts("codex", map[string]int{"*": 272000}); err != nil {
		t.Fatal(err)
	}

	list := func() (map[string]map[string]any, string) {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", CodexPath+"/models", nil)
		req.Header.Set("Authorization", "Bearer chatgpt-token")
		New().Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("model list: HTTP %d: %s", rec.Code, rec.Body.String())
		}
		var got struct {
			Models []map[string]any `json:"models"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("model list: %v", err)
		}
		out := map[string]map[string]any{}
		for _, m := range got.Models {
			s, _ := m["slug"].(string)
			out[s] = m
		}
		return out, rec.Header().Get("ETag")
	}
	at := func(m map[string]any) (window, limit int, has bool) {
		c, _ := m["context_window"].(float64)
		l, has := m["auto_compact_token_limit"].(float64)
		return int(c), int(l), has
	}

	list()
	codexLists.asking.Wait()
	got, tag := list()
	for _, slug := range []string{"gpt-6.2-sol", "gpt-6.2-astra"} {
		if c, l, _ := at(got[slug]); c != 1000000 || l != 272000 {
			t.Errorf("reporter's case, %s: context_window %d, auto_compact_token_limit %d; want 1000000 and the user's 272000", slug, c, l)
		}
	}

	// a model's own threshold comes before its provider's
	if err := provider.SetModelCompacts("codex", map[string]int{"*": 272000, "gpt-6.2-sol": 400000}); err != nil {
		t.Fatal(err)
	}
	got, own := list()
	if own == tag {
		t.Errorf("ETag %q unchanged after a model's threshold was set", own)
	}
	if _, l, _ := at(got["gpt-6.2-sol"]); l != 400000 {
		t.Errorf("gpt-6.2-sol's own 400000: auto_compact_token_limit %d", l)
	}
	if _, l, _ := at(got["gpt-6.2-astra"]); l != 272000 {
		t.Errorf("gpt-6.2-astra under the provider's 272000: auto_compact_token_limit %d", l)
	}

	// no window typed: the threshold holds within the backend's window,
	// and one at or past it leaves the entry as the backend gave it
	p, err := provider.Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DropContext(*p, "*"); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelCompacts("codex", map[string]int{"*": 200000, "gpt-6.2-sol": 600000}); err != nil {
		t.Fatal(err)
	}
	got, _ = list()
	if c, l, _ := at(got["gpt-6.2-astra"]); c != 272000 || l != 200000 {
		t.Errorf("gpt-6.2-astra, no window typed: %d/%d, want 272000/200000", c, l)
	}
	if c, l, has := at(got["gpt-6.2-sol"]); c != 500000 || has {
		t.Errorf("gpt-6.2-sol, threshold past its window: %d with limit %d (%t), want 500000 and none", c, l, has)
	}

	// Codex keeps that list in its cache; the thresholds are taken away,
	// and the backend is away: the cache stands in, without the limit
	// magpie handed it
	if err := provider.SetModelCompacts("codex", map[string]int{"*": 272000}); err != nil {
		t.Fatal(err)
	}
	got, set := list()
	home, _ := os.UserHomeDir()
	b, _ := json.Marshal(map[string]any{"etag": set, "models": []any{got["gpt-6.2-sol"], got["gpt-6.2-astra"]}})
	os.WriteFile(filepath.Join(home, ".codex", "models_cache.json"), b, 0o644)
	if err := provider.SetModelCompacts("codex", nil); err != nil {
		t.Fatal(err)
	}
	got, reset := list()
	if reset == set {
		t.Errorf("ETag %q unchanged after the threshold was taken away", reset)
	}
	if _, l, has := at(got["gpt-6.2-astra"]); has {
		t.Errorf("gpt-6.2-astra with no threshold: auto_compact_token_limit %d, want none", l)
	}
	down = true
	forgetCodexLists(t)
	got, _ = list()
	codexLists.asking.Wait()
	if _, l, has := at(got["gpt-6.2-astra"]); has {
		t.Errorf("cached gpt-6.2-astra with no threshold: auto_compact_token_limit %d, want none", l)
	}
	if err := provider.SetModelCompacts("codex", map[string]int{"*": 272000}); err != nil {
		t.Fatal(err)
	}
	got, _ = list()
	if _, l, _ := at(got["gpt-6.2-sol"]); l != 272000 {
		t.Errorf("cached gpt-6.2-sol: auto_compact_token_limit %d, want 272000", l)
	}

	// a catalog magpie writes (model_catalog_json) takes the account's
	// entry from Codex's cache, and the threshold with it
	entry := func(m catalog.Model) map[string]any {
		es := codexcat.Entries([]catalog.Model{m}, 0)
		b, _ := json.Marshal(es[0])
		var e map[string]any
		json.Unmarshal(b, &e)
		return e
	}
	if c, l, _ := at(entry(catalog.Model{ID: "codex/gpt-6.2-sol", Name: "Sol", Context: 1000000, Compact: 300000})); c != 1000000 || l != 300000 {
		t.Errorf("written catalog, gpt-6.2-sol: %d/%d, want 1000000/300000", c, l)
	}
	if _, l, has := at(entry(catalog.Model{ID: "codex/gpt-6.2-sol", Name: "Sol", Context: 500000})); has {
		t.Errorf("written catalog, no threshold: auto_compact_token_limit %d (from the cache), want none", l)
	}
}

// A Compact at the user picked in Long conversations (272K typed, or
// Codex's own Long conversations) holds on the ChatGPT account's own
// models too, as it holds on every other model since 12-18: in the list
// a ChatGPT sign-in is handed, in a catalog magpie writes from Codex's
// cache, and in the one another magpie reads. hxy920830 on X set the
// codex provider to an 872K window with 272K picked, and Codex compacted
// those models at 90% of the 872K. magpie's default still gives way: with
// nothing picked, the backend's entry stays as it was.
func TestCodexNativeModelsTakePickedCompactAt(t *testing.T) {
	codexSignedIn(t)
	forgetCodexLists(t)
	if err := provider.Save(provider.Provider{ID: "codex", Contexts: map[string]int{"*": 872000}}); err != nil {
		t.Fatal(err)
	}
	const backend = `{"models":[
		{"slug":"gpt-6.2-sol","priority":1,"context_window":500000,"max_context_window":872000,"effective_context_window_percent":95},
		{"slug":"gpt-6.2-astra","priority":2,"context_window":272000,"max_context_window":872000,"effective_context_window_percent":95}]}`
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"v1"`)
		io.WriteString(w, backend)
	}))
	defer up.Close()
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	defer func() { provider.CodexBase = was }()
	catalog.SaveLive("codex", provider.CodexBase, []catalog.Model{
		{ID: "gpt-6.2-sol", Context: 500000, MaxContext: 872000},
		{ID: "gpt-6.2-astra", Context: 272000, MaxContext: 872000},
	})
	backendList := func() map[string]any {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", CodexPath+"/models", nil)
		req.Header.Set("Authorization", "Bearer chatgpt-token")
		New().Handler().ServeHTTP(rec, req)
		codexLists.asking.Wait()
		var got struct {
			Models []map[string]any `json:"models"`
		}
		json.Unmarshal(rec.Body.Bytes(), &got)
		out := map[string]any{}
		for _, m := range got.Models {
			s, _ := m["slug"].(string)
			out[s] = m["auto_compact_token_limit"]
		}
		return out
	}
	check := func(what string, want any) {
		t.Helper()
		backendList()
		got := backendList()
		for _, slug := range []string{"gpt-6.2-sol", "gpt-6.2-astra"} {
			if got[slug] != want {
				t.Errorf("%s, ChatGPT sign-in's list: %s compacts at %v, want %v", what, slug, got[slug], want)
			}
			if l := codexEntry(t, "codex/"+slug)["auto_compact_token_limit"]; l != want {
				t.Errorf("%s, /v1/codex/models: codex/%s compacts at %v, want %v", what, slug, l, want)
			}
		}
	}
	check("magpie's default", nil)
	if err := provider.SetCompactAt(settings.WorkingWindow); err != nil {
		t.Fatal(err)
	}
	check("272K picked", float64(272000))

	// Codex's cache on this computer: the catalog's entry for the
	// account's model is made from it (codexcat.entriesAt's own branch)
	home, _ := os.UserHomeDir()
	os.WriteFile(filepath.Join(home, ".codex", "models_cache.json"), []byte(`{"etag":"\"v1\"",`+backend[1:]), 0o644)
	check("272K picked, from Codex's cache", float64(272000))
	if err := provider.SetCompactAt(0); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAgentCompact("codex", &settings.AgentCompact{}); err != nil {
		t.Fatal(err)
	}
	check("Codex's own Compact at", float64(272000))
	if err := provider.SetAgentCompact("codex", &settings.AgentCompact{Full: true}); err != nil {
		t.Fatal(err)
	}
	check("Codex's own Full window", nil)
}
