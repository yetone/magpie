package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/codexcat"
	"github.com/yetone/magpie/internal/settings"
)

// A fixed 272K the user picked in Long conversations holds on every model
// with a longer window, a Remote magpie's among them (Brian and cxzlw on
// Discord, 12-18: remote-magpie/coolti/gpt-6.1-sol kept the remote's
// auto_compact_token_limit of 500000, Codex's own window for GPT-6.1 Sol,
// and a session ran to 415K). Picked, it is stored as 272000, apart from
// the 0 of a user who never chose, whose Codex still gets the 500K that
// Codex holds GPT-6.1 Sol to.
func TestChosen272KHoldsOnARemoteMagpiesModel(t *testing.T) {
	azureHome(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			w.Write([]byte(`{"data":[{"id":"coolti/gpt-6.1-sol","context_window":922000},{"id":"coolti/deepseek-v4.1-flash","context_window":1000000}]}`))
		case "/v1/codex/models":
			// as a remote magpie whose user never chose answers its own Codex
			w.Write([]byte(`{"models":[` +
				`{"slug":"coolti/gpt-6.1-sol","display_name":"GPT-6.1 Sol","description":"GPT-6.1 Sol via magpie","base_instructions":"p","shell_type":"shell_command","supported_reasoning_levels":[],"context_window":922000,"auto_compact_token_limit":500000},` +
				`{"slug":"coolti/deepseek-v4.1-flash","display_name":"DeepSeek V4.1 Flash","description":"DeepSeek V4.1 Flash via magpie","base_instructions":"p","shell_type":"shell_command","supported_reasoning_levels":[],"context_window":1000000,"auto_compact_token_limit":272000}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	if err := Save(Provider{ID: "remote-magpie", Preset: RemoteMagpiePreset, Key: "sk-magpie-x", Chat: srv.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	p, err := Find("remote-magpie")
	if err != nil {
		t.Fatal(err)
	}
	ms, err := p.Fetch(context.Background())
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	var shown []Entry
	for _, m := range ms {
		shown = append(shown, Entry{ID: p.ID + "/" + m.ID, Model: m.ID, Provider: p, Context: m.Context, Codex: m.Codex})
	}
	if len(shown) != 2 || len(shown[0].Codex) == 0 {
		t.Fatalf("the remote's list: %+v", ms)
	}
	limits := func() map[string]any {
		t.Helper()
		var got struct {
			Models []map[string]any `json:"models"`
		}
		json.Unmarshal(codexcat.Catalog(codexListed(shown, func(string) []Member { return nil }, false)), &got)
		out := map[string]any{}
		for _, e := range got.Models {
			out[e["slug"].(string)] = e["auto_compact_token_limit"]
		}
		return out
	}
	sol, flash := "remote-magpie/coolti/gpt-6.1-sol", "remote-magpie/coolti/deepseek-v4.1-flash"
	check := func(what string, want map[string]any) {
		t.Helper()
		got := limits()
		for id, w := range want {
			if got[id] != w {
				t.Errorf("%s: %s compacts at %v, want %v", what, id, got[id], w)
			}
		}
	}
	check("never chose", map[string]any{sol: float64(500000), flash: float64(272000)})

	// typed in Settings' Long conversations
	if err := SetCompactAt(settings.WorkingWindow); err != nil {
		t.Fatal(err)
	}
	check("272K typed", map[string]any{sol: float64(272000), flash: float64(272000)})
	// emptied, magpie's default again
	if err := SetCompactAt(0); err != nil {
		t.Fatal(err)
	}
	check("emptied", map[string]any{sol: float64(500000)})

	// picked in Codex's own Long conversations, on the Agents page
	if err := SetAgentCompact("codex", &settings.AgentCompact{At: settings.WorkingWindow}); err != nil {
		t.Fatal(err)
	}
	check("Codex's own 272K", map[string]any{sol: float64(272000), flash: float64(272000)})
	if err := SetAgentCompact("codex", &settings.AgentCompact{}); err != nil {
		t.Fatal(err)
	}
	check("Codex's own Compact at, no size typed", map[string]any{sol: float64(272000)})

	// a threshold set on the provider still comes first
	if err := SetModelCompacts("remote-magpie", map[string]int{"*": 400000}); err != nil {
		t.Fatal(err)
	}
	check("the provider's 400K", map[string]any{sol: float64(400000), flash: float64(400000)})
}

// A Remote magpie's ChatGPT model (remote/codex/<slug>) is one of Codex's
// own when the Codex here has that slug in its cache, and its entry is
// made from the cache's (codexcat.entriesAt's own branch). hxy920830 on
// X: the remote magpie set gpt-6.2-astra to an 872K window, 272K was
// picked on both magpies and in Codex's own Long conversations, and a
// conversation ran past 400K. That branch dropped every limit, so Codex
// compacted at 90% of 872K. Where Codex compacts such a model is what it
// is for the remote's entry without the cache: the threshold picked here,
// else the remote's own.
func TestRemoteMagpiesChatGPTModelKeepsItsLimitPastCodexCache(t *testing.T) {
	for _, remote := range []struct {
		name  string
		limit string
		want  any // with nothing picked here
	}{
		{"the remote at 272K", `,"auto_compact_token_limit":272000`, float64(272000)},
		{"the remote at its default", ``, nil},
	} {
		t.Run(remote.name, func(t *testing.T) {
			azureHome(t)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/models":
					w.Write([]byte(`{"data":[{"id":"codex/gpt-6.2-astra","context_window":872000}]}`))
				case "/v1/codex/models":
					// as a remote magpie answers for its ChatGPT account's model
					w.Write([]byte(`{"models":[{"slug":"codex/gpt-6.2-astra","display_name":"GPT-6.2 Astra · ChatGPT","description":"GPT-6.2 Astra · ChatGPT via magpie","base_instructions":"p","shell_type":"shell_command","supported_reasoning_levels":[],"context_window":872000,"max_context_window":872000` + remote.limit + `}]}`))
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			if err := Save(Provider{ID: "remote-magpie", Preset: RemoteMagpiePreset, Key: "sk-magpie-x", Chat: srv.URL + "/v1"}); err != nil {
				t.Fatal(err)
			}
			p, err := Find("remote-magpie")
			if err != nil {
				t.Fatal(err)
			}
			ms, err := p.Fetch(context.Background())
			if err != nil {
				t.Fatalf("fetch: %v", err)
			}
			var shown []Entry
			for _, m := range ms {
				shown = append(shown, Entry{ID: p.ID + "/" + m.ID, Model: m.ID, Provider: p, Context: m.Context, Codex: m.Codex})
			}
			// Codex here has the model in its cache, as a Codex signed in
			// to ChatGPT (or once signed in) has
			home, _ := os.UserHomeDir()
			os.MkdirAll(filepath.Join(home, ".codex"), 0o755)
			if err := os.WriteFile(filepath.Join(home, ".codex", "models_cache.json"), []byte(`{"etag":"\"v1\"","models":[{"slug":"gpt-6.2-astra","priority":2,"context_window":272000,"max_context_window":872000,"effective_context_window_percent":95}]}`), 0o600); err != nil {
				t.Fatal(err)
			}
			const id = "remote-magpie/codex/gpt-6.2-astra"
			check := func(what string, want any) {
				t.Helper()
				var got struct {
					Models []map[string]any `json:"models"`
				}
				json.Unmarshal(codexcat.Catalog(codexListed(shown, func(string) []Member { return nil }, false)), &got)
				for _, e := range got.Models {
					if e["slug"] != id {
						continue
					}
					if e["context_window"] != float64(872000) {
						t.Errorf("%s: window %v, want the remote's 872000", what, e["context_window"])
					}
					if e["auto_compact_token_limit"] != want {
						t.Errorf("%s: compacts at %v, want %v", what, e["auto_compact_token_limit"], want)
					}
					return
				}
				t.Fatalf("%s: no %s in Codex's catalog", what, id)
			}
			check("nothing picked here", remote.want)
			if err := SetCompactAt(settings.WorkingWindow); err != nil {
				t.Fatal(err)
			}
			check("272K picked here", float64(272000))
			if err := SetCompactAt(0); err != nil {
				t.Fatal(err)
			}
			if err := SetAgentCompact("codex", &settings.AgentCompact{}); err != nil {
				t.Fatal(err)
			}
			check("Codex's own Compact at", float64(272000))
		})
	}
}
