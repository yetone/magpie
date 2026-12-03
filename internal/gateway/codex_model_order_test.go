package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Codex's /model lists the models in the order dragged on the Agents page
// (M3chD09, #855): the account's own and magpie's in one order, a model
// it doesn't name right after the last of its provider's it does (Discord,
// 12-03: a ChatGPT model ticked after the order was dragged went after
// every WorkBuddy model), one with none of its provider's named after them
// all, and the ETag changes with the order so Codex asks for the list
// again. Without one, the backend's come first, as before. The catalog
// magpie writes for Codex (CatalogFor) lists them in the same order.
func TestCodexModelListInUsersOrder(t *testing.T) {
	codexSignedIn(t)
	if err := provider.Save(provider.Provider{ID: "codex", Models: []string{"gpt-5.5", "gpt-5-codex"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Anthropic: "http://127.0.0.1:1",
		Models: []string{"claude-opus-5.5", "claude-sonnet-4-5"}}); err != nil {
		t.Fatal(err)
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"v1"`)
		io.WriteString(w, `{"models":[{"slug":"gpt-5.5","priority":1},{"slug":"gpt-5-codex","priority":2}]}`)
	}))
	defer up.Close()
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	defer func() { provider.CodexBase = was }()
	// the slugs as Codex lists them, by priority, and the list's ETag
	list := func() ([]string, string) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", CodexPath+"/models", nil)
		req.Header.Set("Authorization", "Bearer chatgpt-token")
		New().Handler().ServeHTTP(rec, req)
		var got struct {
			Models []map[string]any `json:"models"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		slices.SortStableFunc(got.Models, func(a, b map[string]any) int {
			return int(a["priority"].(float64) - b["priority"].(float64))
		})
		var out []string
		for _, m := range got.Models {
			out = append(out, m["slug"].(string))
		}
		return out, rec.Header().Get("ETag")
	}
	before, tag := list()
	if want := []string{"gpt-5.5", "gpt-5-codex", "relay/claude-opus-5.5", "relay/claude-sonnet-4-5"}; !slices.Equal(before, want) {
		t.Fatalf("default order %v, want %v", before, want)
	}
	var own string
	for _, e := range provider.Catalog() {
		if provider.CodexOwn(e) && e.Model == "gpt-5-codex" {
			own = e.ID
		}
	}
	if own == "" {
		t.Fatal("no catalog entry for the account's gpt-5-codex")
	}
	// the catalog magpie writes for Codex, by the slug Codex lists each
	// by: it agrees with /models
	catalogSlugs := func() (out []string) {
		shown, _ := provider.CatalogFor("codex")
		for _, e := range shown {
			if provider.CodexOwn(e) {
				out = append(out, e.Model)
			} else {
				out = append(out, e.ID)
			}
		}
		return out
	}
	// magpie's sonnet first, then the account's gpt-5-codex; Relay's opus
	// with sonnet, the account's gpt-5.5 with gpt-5-codex
	if err := provider.SetModelOrder("codex", []string{"relay/claude-sonnet-4-5", own}); err != nil {
		t.Fatal(err)
	}
	after, tag2 := list()
	if want := []string{"relay/claude-sonnet-4-5", "relay/claude-opus-5.5", "gpt-5-codex", "gpt-5.5"}; !slices.Equal(after, want) {
		t.Errorf("ordered %v, want %v", after, want)
	}
	if tag2 == tag {
		t.Errorf("the ETag %q didn't change with the order", tag)
	}
	if got := catalogSlugs(); !slices.Equal(got, after) {
		t.Errorf("CatalogFor(codex) %v, /models %v", got, after)
	}
	// none of the account's named: its own after magpie's named, as the
	// backend lists them, in both
	if err := provider.SetModelOrder("codex", []string{"relay/claude-opus-5.5"}); err != nil {
		t.Fatal(err)
	}
	relayOnly, _ := list()
	if want := []string{"relay/claude-opus-5.5", "relay/claude-sonnet-4-5", "gpt-5.5", "gpt-5-codex"}; !slices.Equal(relayOnly, want) {
		t.Errorf("only Relay's named %v, want %v", relayOnly, want)
	}
	if got := catalogSlugs(); !slices.Equal(got, relayOnly) {
		t.Errorf("CatalogFor(codex) %v, /models %v", got, relayOnly)
	}
	// another agent's list keeps magpie's own order
	other, _ := provider.CatalogFor("opencode")
	for i, e := range other {
		if e.ID == "relay/claude-sonnet-4-5" && i == 0 {
			t.Errorf("opencode's list took Codex's order: %v", other)
		}
	}
	// none puts the backend's first again
	if err := provider.SetModelOrder("codex", nil); err != nil {
		t.Fatal(err)
	}
	if back, _ := list(); !slices.Equal(back, before) {
		t.Errorf("after the order was taken away %v, want %v", back, before)
	}
}
