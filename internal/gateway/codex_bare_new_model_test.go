package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// codexAppOnMagpie is the Codex app's turn on magpie's /v1, magpie its
// model provider, on model as the app names it.
func codexAppOnMagpie(model string) *http.Request {
	req := httptest.NewRequest("POST", "/v1/responses",
		strings.NewReader(`{"model":"`+model+`","stream":true,"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"ping"}]}]}`))
	req.RemoteAddr = "127.0.0.1:51000"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Codex Desktop/0.177.1 (Mac OS 26.2.0; arm64) unknown (Codex Desktop; 26.1209.22210)")
	req.Header.Set("Originator", "Codex Desktop")
	req.Header.Set("Authorization", "Bearer "+Token)
	req.Header.Set("X-Openai-Actor-Authorization", "magpie")
	return req
}

// codexNewModelBackend stands in for the ChatGPT backend: its /models
// lists gpt-6.3-astra only to a Codex at least 0.177.0, as the backend
// does; the turns it was sent are noted by model.
func codexNewModelBackend(t *testing.T) *[]string {
	t.Helper()
	var mu sync.Mutex
	sent := &[]string{}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			ms := `{"slug":"gpt-6.2-astra","display_name":"GPT-6.2 Astra","priority":2,"visibility":"list","minimal_client_version":"0.166.0"}`
			if !provider.CodexVersionBehind(r.URL.Query().Get("client_version"), "0.177.0") {
				ms = `{"slug":"gpt-6.3-astra","display_name":"GPT-6.3 Astra","priority":1,"visibility":"list","minimal_client_version":"0.177.0"},` + ms
			}
			io.WriteString(w, `{"models":[`+ms+`]}`)
			return
		}
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		*sent = append(*sent, modelOf(b))
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"r1","model":"gpt-6.3-astra"}}`,
			`data: {"type":"response.output_text.delta","delta":"pong"}`,
			`data: {"type":"response.completed","response":{"id":"r1","usage":{"input_tokens":7,"output_tokens":1}}}`))
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	return sent
}

// Woopy on Discord: GPT-6.3 Astra picked in the Codex app went to
// magpie's /v1 by its bare slug, not as codex/gpt-6.3-astra, and was
// answered "magpie knows no model". A thread started while magpie was
// Codex's provider keeps sending to /v1, and the app's picker beside its
// sign-in offers the backend's slugs bare. Astra came out after the codex
// that last wrote models_cache.json (0.176.1 here) and before models.dev
// listed it, so of magpie's lists only the one asked for the app at the
// app's own codex (0.177) had it. The turn goes on Codex's own sign-in.
// The account cases hold what was so before: a ChatGPT account in magpie
// listing it serves it when ticked and refuses it, saying why, when not.
func TestCodexAppBareNewModelServed(t *testing.T) {
	setup := func(t *testing.T) *[]string {
		t.Helper()
		codexSignedIn(t)
		codexDeskReset(t)
		CodexDesktopChanged = func() {}
		was := provider.CodexAppVersions
		t.Cleanup(func() { provider.CodexAppVersions = was })
		provider.CodexAppVersions = func() []string { return []string{"0.177.1"} }
		provider.ForgetCodexClientsForTest()
		t.Cleanup(provider.ForgetCodexClientsForTest)
		sent := codexNewModelBackend(t)
		os.WriteFile(filepath.Join(os.Getenv("HOME"), ".codex", "models_cache.json"),
			[]byte(`{"etag":"e1","client_version":"0.176.1","models":[{"slug":"gpt-6.2-astra","display_name":"GPT-6.2 Astra","priority":1}]}`), 0o600)
		return sent
	}
	turn := func(t *testing.T, sent *[]string) {
		t.Helper()
		rec := httptest.NewRecorder()
		New().Handler().ServeHTTP(rec, codexAppOnMagpie("gpt-6.3-astra"))
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "pong") {
			t.Fatalf("got %d %s", rec.Code, rec.Body.String())
		}
		if len(*sent) != 1 || (*sent)[0] != "gpt-6.3-astra" {
			t.Fatalf("backend sent %v", *sent)
		}
	}
	fetched := func(t *testing.T) *provider.Provider {
		t.Helper()
		p, err := provider.Find("codex")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.Fetch(context.Background()); err != nil {
			t.Fatal(err)
		}
		return p
	}
	t.Run("in the app's list", func(t *testing.T) {
		sent := setup(t)
		CodexDesktopCatalog()
		codexDeskAsked(t)
		turn(t, sent)
	})
	// the user's ticks hold: a model left unticked for ChatGPT is not
	// sent there, and the answer says how to use it
	t.Run("in the account's list, not ticked", func(t *testing.T) {
		sent := setup(t)
		p := fetched(t)
		p.Models = []string{"gpt-6.2-astra"}
		if err := provider.Save(*p); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		New().Handler().ServeHTTP(rec, codexAppOnMagpie("gpt-6.3-astra"))
		if rec.Code != 403 || !strings.Contains(rec.Body.String(), "tick gpt-6.3-astra") {
			t.Fatalf("got %d %s", rec.Code, rec.Body.String())
		}
		if len(*sent) != 0 {
			t.Fatalf("backend sent %v", *sent)
		}
	})
	t.Run("in the account's list", func(t *testing.T) {
		sent := setup(t)
		fetched(t)
		turn(t, sent)
	})
}
