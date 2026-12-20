package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// Strata (github.com/Niko1221/Strata, read at e11d378) is one local server
// for Chat (/v1/chat/completions), Responses (/v1/responses) and Anthropic
// Messages (/v1/messages), all native (terminal/serve/server.py's header,
// "dialects" and routes; serve/responses.py keeps Codex's custom and
// namespace tools), so the preset names all three, Anthropic at the root.
// `strata launch` listens on 127.0.0.1:8080 (strata_cli/launch/settings.py
// DEFAULT_PORT), and no key is asked unless one is set (--api-key,
// STRATA_API_KEY), which only access beyond this computer requires.
func TestStrataPreset(t *testing.T) {
	pr := Preset(StrataPreset)
	if pr == nil {
		t.Fatal("no strata preset")
	}
	if pr.Kind != KindLocal || !pr.NoKey || pr.KeysURL != "" || pr.Icon != "strata" {
		t.Fatalf("kind/noKey/keysURL/icon: %q %v %q %q", pr.Kind, pr.NoKey, pr.KeysURL, pr.Icon)
	}
	if pr.Chat != "http://localhost:8080/v1" || pr.Responses != "http://localhost:8080/v1" || pr.Anthropic != "http://localhost:8080" || pr.Decide != "" {
		t.Fatalf("endpoints: chat %q responses %q anthropic %q decide %q", pr.Chat, pr.Responses, pr.Anthropic, pr.Decide)
	}
	if pr.Note != "local server, port 8080 by default" {
		t.Fatalf("note: %q", pr.Note)
	}
	// the bare `python -m serve.server` listens on 8095, and another
	// computer's Strata is given by its address: every URL moves, keeping
	// its path
	at, err := AtAddress(*pr, "192.168.1.7:8095")
	if err != nil || at.Chat != "http://192.168.1.7:8095/v1" || at.Responses != "http://192.168.1.7:8095/v1" || at.Anthropic != "http://192.168.1.7:8095" {
		t.Fatalf("at address: %q %q %q %v", at.Chat, at.Responses, at.Anthropic, err)
	}
	p, err := FromPreset(StrataPreset)
	if err != nil {
		t.Fatal(err)
	}
	if p.ID != "strata" || p.Preset != "strata" || p.Icon != "strata" || p.Name != "Strata" {
		t.Fatalf("from preset: %+v", p)
	}
	// a server on this computer: no plan or pay-as-you-go line, and kept
	// on this device rather than synced to the user's other computers
	if b := p.BillingKind(); b != "" {
		t.Fatalf("billing: %q, want none for a server on this computer", b)
	}
	if !p.OnThisDevice() {
		t.Fatal("a Strata at its default address isn't kept on this computer")
	}
}

// Strata's /v1/models, as its own server (serve.server --engine mock at
// e11d378, no model weights) answered it: one row per loaded model, with
// owned_by "strata" and the window as context_length (server.py, the
// /v1/models branch of do_GET). magpie lists the model with that window,
// asked with no key at all.
func TestStrataModels(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	body, err := os.ReadFile("testdata/strata-e11d378-models.json")
	if err != nil {
		t.Fatal(err)
	}
	// the rows server.py adds beside the model when they are set up: each
	// alias as a copy of the model's row under its own id (alias_of), and
	// the image model, served at POST /v1/images/generations, whose
	// default is images.py's qwen-image-2.1-turbo
	extra := `{"id": "fast", "object": "model", "created": 1797805377, "owned_by": "strata", "status": {"value": "loaded"}, ` +
		`"max_model_len": 32768, "context_length": 32768, "max_context_length": 32768, "limit": {"context": 32768, "output": 32760}, ` +
		`"meta": {"n_ctx": 32768, "llamaswap": {"max_output_tokens": 32760}}, "architecture": {"input_modalities": ["text"], "output_modalities": ["text"]}, ` +
		`"alias_of": "qwen3.8-flash-next"}, ` +
		`{"id": "qwen-image-2.1-turbo", "object": "model", "created": 1797805377, "owned_by": "strata", "status": {"value": "loaded"}, ` +
		`"architecture": {"input_modalities": ["text"], "output_modalities": ["image"]}}`
	full := strings.Replace(string(body), `}]}`, `}, `+extra+`]}`, 1)
	if full == string(body) {
		t.Fatal("the fixture's list doesn't end as Strata's does")
	}
	for _, c := range []struct {
		name, reply string
		ids         []string
		drawers     []string
	}{
		{"as served", string(body), []string{"qwen3.8-flash-next"}, nil},
		{"with an alias and the image model", full, []string{"qwen3.8-flash-next", "fast"}, []string{"qwen-image-2.1-turbo"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var auth []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				auth = append(auth, r.Header.Get("Authorization"), r.Header.Get("X-Api-Key"))
				if r.URL.Path != "/v1/models" {
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.Write([]byte(c.reply))
			}))
			defer srv.Close()
			p, err := FromPreset(StrataPreset)
			if err != nil {
				t.Fatal(err)
			}
			if err := p.AtAddress(srv.URL); err != nil {
				t.Fatal(err)
			}
			models, err := p.Fetch(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, m := range models {
				ids = append(ids, m.ID)
				if m.Context != 32768 || m.Draws {
					t.Errorf("%s: context %d draws %v, want 32768 and a chat model", m.ID, m.Context, m.Draws)
				}
			}
			if !slices.Equal(ids, c.ids) {
				t.Fatalf("chat models %v, want %v", ids, c.ids)
			}
			// the image model is among the provider's image models, not
			// its chat models
			var drawers []string
			for _, m := range catalog.LiveDrawers(p.ID) {
				drawers = append(drawers, m.ID)
			}
			if !slices.Equal(drawers, c.drawers) {
				t.Fatalf("image models %v, want %v", drawers, c.drawers)
			}
			if len(auth) == 0 {
				t.Fatal("the server was never asked")
			}
			for _, h := range auth {
				if h != "" {
					t.Fatalf("asked with a key: %q", auth)
				}
			}
		})
	}
}
