package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Full window hands Codex the most a model's list says it takes (Mahiro on
// Discord: with Full window on, a relay's GPT-6.2 Astra, whose Codex
// entry says context_window 272000 and max_context_window 872000, was
// still 272K). On a relay that lists in Codex's own shape (listedEntry)
// and on a ChatGPT sign-in's own list alike; with Full window off, or a
// window the user set, the entry says what it did.
func TestCodexFullWindowTakesTheEntrysMost(t *testing.T) {
	t.Run("a relay's entry", func(t *testing.T) {
		fresh(t)
		relay, base := newRelay(t)
		astra := strings.NewReplacer(`"slug":"gpt-6.1-terra"`, `"slug":"gpt-6.2-astra"`, `"max_context_window":1000000`, `"max_context_window":872000`).Replace(terraEntry)
		relay.manifest.Store(`{"models":[` + astra + `]}`)
		relay.plain.Store(`{"object":"list","data":[{"id":"gpt-6.2-astra","object":"model","owned_by":"openai","display_name":"GPT-6.2 Astra"}]}`)
		if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Key: "k", Models: []string{"gpt-6.2-astra"}, Responses: base}); err != nil {
			t.Fatal(err)
		}
		fetchRelay(t)
		window := func() (int, int) {
			e := codexEntry(t, "relay/gpt-6.2-astra")
			c, _ := e["context_window"].(float64)
			x, _ := e["max_context_window"].(float64)
			return int(c), int(x)
		}
		if c, x := window(); c != 272000 || x != 872000 {
			t.Fatalf("Full window off: %d/%d, want the relay's 272000/872000", c, x)
		}
		if err := provider.SetFullContext(true); err != nil {
			t.Fatal(err)
		}
		if c, x := window(); c != 872000 || x != 872000 {
			t.Errorf("Full window on: %d/%d, want 872000/872000", c, x)
		}
		p, _ := provider.Find("relay")
		if err := provider.SetContext(*p, "gpt-6.2-astra", 300000); err != nil {
			t.Fatal(err)
		}
		if c, _ := window(); c != 300000 {
			t.Errorf("a window the user set: %d, want 300000", c)
		}
	})

	t.Run("a ChatGPT sign-in's own", func(t *testing.T) {
		codexSignedIn(t)
		forgetCodexLists(t)
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("ETag", `"v1"`)
			io.WriteString(w, `{"models":[
				{"slug":"gpt-6.2-astra","priority":1,"context_window":272000,"max_context_window":872000},
				{"slug":"gpt-5.5","priority":2,"context_window":272000,"max_context_window":272000}]}`)
		}))
		defer up.Close()
		was := provider.CodexBase
		provider.CodexBase = up.URL + "/backend-api/codex"
		defer func() { provider.CodexBase = was }()
		list := func() map[string][2]int {
			t.Helper()
			ask := func() []byte {
				rec := httptest.NewRecorder()
				req := httptest.NewRequest("GET", CodexPath+"/models", nil)
				req.Header.Set("Authorization", "Bearer chatgpt-token")
				New().Handler().ServeHTTP(rec, req)
				if rec.Code != http.StatusOK {
					t.Fatalf("model list: HTTP %d: %s", rec.Code, rec.Body.String())
				}
				return rec.Body.Bytes()
			}
			// the first may be a fallback while the backend is asked
			ask()
			codexLists.asking.Wait()
			var got struct {
				Models []map[string]any `json:"models"`
			}
			if err := json.Unmarshal(ask(), &got); err != nil {
				t.Fatal(err)
			}
			out := map[string][2]int{}
			for _, m := range got.Models {
				s, _ := m["slug"].(string)
				c, _ := m["context_window"].(float64)
				x, _ := m["max_context_window"].(float64)
				out[s] = [2]int{int(c), int(x)}
			}
			return out
		}
		if w := list()["gpt-6.2-astra"]; w != [2]int{272000, 872000} {
			t.Fatalf("Full window off: %v, want the backend's 272000/872000", w)
		}
		if err := provider.SetFullContext(true); err != nil {
			t.Fatal(err)
		}
		forgetCodexLists(t)
		got := list()
		if w := got["gpt-6.2-astra"]; w != [2]int{872000, 872000} {
			t.Errorf("Full window on: %v, want 872000/872000", w)
		}
		if w := got["gpt-5.5"]; w != [2]int{272000, 272000} {
			t.Errorf("a model whose most is its window: %v, want 272000/272000", w)
		}
	})
}
