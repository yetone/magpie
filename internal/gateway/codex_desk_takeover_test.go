package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// realLemonawa on X, #3843: signed in to ChatGPT in Codex and taken over
// by magpie, the Codex app's composer read "GPT-6.2 Astra" and "Custom"
// by turns. Out of the account's allowance, magpie sets Codex's model to
// codex/gpt-6.2-astra; the app keeps the app-server it started, whose
// list is this file as it was then, and names a model that list lacks
// "Custom". So the file has codex/<slug> for each of the account's own
// models, hidden: named in the composer, never offered twice.
func TestCodexDesktopCatalogHoldsTheTakeoverID(t *testing.T) {
	codexSignedIn(t)
	codexDeskReset(t)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"models":[{"slug":"gpt-6.2-astra","display_name":"GPT-6.2 Astra","priority":1,`+
			`"base_instructions":"You are Codex, based on GPT-6.2 Astra.","visibility":"list"},`+
			`{"slug":"gpt-6-mini","display_name":"GPT-6 Mini","priority":2,"visibility":"hide"}]}`)
	}))
	defer up.Close()
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	defer func() { provider.CodexBase = was }()
	p, err := provider.Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Fetch(context.Background()); err != nil {
		t.Fatal(err)
	}

	CodexDesktopCatalog()
	codexDeskAsked(t)
	b, ok := CodexDesktopCatalog()
	if !ok {
		t.Fatal("not known after the backend answered")
	}
	var got struct {
		Models []map[string]any `json:"models"`
	}
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	slugs := map[string]map[string]any{}
	count := map[string]int{}
	for _, m := range got.Models {
		s, _ := m["slug"].(string)
		slugs[s] = m
		count[s]++
	}
	own, twin := slugs["gpt-6.2-astra"], slugs["codex/gpt-6.2-astra"]
	if own == nil || own["visibility"] != "list" {
		t.Fatalf("the backend's entry: %v\n%s", own, b)
	}
	if twin == nil {
		t.Fatalf("codex/gpt-6.2-astra, the id magpie's takeover sets, is not in the Codex app's list:\n%s", b)
	}
	if twin["visibility"] != "hide" || twin["display_name"] != "GPT-6.2 Astra" ||
		twin["base_instructions"] != "You are Codex, based on GPT-6.2 Astra." {
		t.Errorf("the takeover's entry is not the model's own, hidden: %v", twin)
	}
	if tp, _ := twin["priority"].(float64); int(tp) != len(got.Models) {
		t.Errorf("the hidden entry is not last: priority %v of %d", twin["priority"], len(got.Models))
	}
	if count["codex/gpt-6.2-astra"] != 1 || count["gpt-6.2-astra"] != 1 {
		t.Errorf("listed more than once: %v", count)
	}
	// a model the backend hides itself gets no twin
	if slugs["codex/gpt-6-mini"] != nil {
		t.Errorf("a twin for a model the backend hides: %v", slugs["codex/gpt-6-mini"])
	}
}
