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

	"github.com/yetone/magpie/internal/catalog"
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
func codexNewModelBackend(t *testing.T) *[]string { return codexPlanBackend(t, false) }

// codexPlanBackend is codexNewModelBackend with, when plusLacks, acct-1 on
// a plan the backend neither lists gpt-6.3-astra to nor serves it on, as
// it answers a Codex on a Plus plan: 400 "not supported". The turns are
// noted as account:model.
func codexPlanBackend(t *testing.T, plusLacks bool) *[]string {
	t.Helper()
	var mu sync.Mutex
	sent := &[]string{}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			ms := `{"slug":"gpt-6.2-astra","display_name":"GPT-6.2 Astra","priority":2,"visibility":"list","minimal_client_version":"0.166.0"}`
			plus := plusLacks && r.Header.Get("chatgpt-account-id") == "acct-1"
			if !plus && !provider.CodexVersionBehind(r.URL.Query().Get("client_version"), "0.177.0") {
				ms = `{"slug":"gpt-6.3-astra","display_name":"GPT-6.3 Astra","priority":1,"visibility":"list","minimal_client_version":"0.177.0"},` + ms
			}
			io.WriteString(w, `{"models":[`+ms+`]}`)
			return
		}
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		if plusLacks {
			*sent = append(*sent, r.Header.Get("chatgpt-account-id")+":"+modelOf(b))
		} else {
			*sent = append(*sent, modelOf(b))
		}
		mu.Unlock()
		if plusLacks && r.Header.Get("chatgpt-account-id") == "acct-1" && modelOf(b) == "gpt-6.3-astra" {
			w.WriteHeader(400)
			io.WriteString(w, `{"detail":"The 'gpt-6.3-astra' model is not supported when using Codex with a ChatGPT account."}`)
			return
		}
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

// Woopy's case with another ChatGPT account in magpie whose plan has
// GPT-6.3 Astra, beside Codex's own sign-in on Plus, which has not: the
// Codex app's bare gpt-6.3-astra is served on magpie's account (ownFirst),
// as the CLI's codex/gpt-6.3-astra is, and never put on the Plus sign-in,
// on magpie's /v1 and beside the sign-in alike. This held before the fix
// below; it is the other half of Woopy's report.
func TestCodexAppBareModelServedByAccountInMagpie(t *testing.T) {
	codexSignedIn(t, "pro@example.com")
	provider.ForgetCodexClientsForTest()
	t.Cleanup(provider.ForgetCodexClientsForTest)
	was := provider.CodexAppVersions
	t.Cleanup(func() { provider.CodexAppVersions = was })
	provider.CodexAppVersions = func() []string { return []string{"0.177.3"} }
	sent := codexPlanBackend(t, true)
	os.WriteFile(filepath.Join(os.Getenv("HOME"), ".codex", "models_cache.json"),
		[]byte(`{"etag":"e1","client_version":"0.177.3","models":[{"slug":"gpt-6.2-astra","display_name":"GPT-6.2 Astra","priority":1}]}`), 0o600)
	for _, p := range provider.All() {
		if p.Account != nil && p.Account.Agent == "codex" {
			if _, err := p.Fetch(context.Background()); err != nil {
				t.Fatal(p.ID, err)
			}
		}
	}
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, codexAppOnMagpie("gpt-6.3-astra"))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "pong") {
		t.Fatalf("got %d %s, sent %v", rec.Code, rec.Body.String(), *sent)
	}
	if n := len(*sent); n == 0 || (*sent)[n-1] != "acct-2:gpt-6.3-astra" {
		t.Fatalf("backend sent %v", *sent)
	}
	// and beside the sign-in, the app's bare turn on /backend-api/codex,
	// signed as the Plus sign-in: served on the account that has it
	*sent = nil
	code, body := codexPost(t, `{"model":"gpt-6.3-astra","stream":true,"input":"ping"}`)
	if code != 200 || !strings.Contains(body, "pong") {
		t.Fatalf("beside the sign-in: got %d %s, sent %v", code, body, *sent)
	}
	if n := len(*sent); n == 0 || (*sent)[n-1] != "acct-2:gpt-6.3-astra" {
		t.Fatalf("beside the sign-in: backend sent %v", *sent)
	}
}

// Woopy's 400 itself: Codex signed in on Plus, and no account in magpie
// with GPT-6.3 Astra. models.dev lists it among OpenAI's, which magpie
// took for one of Codex's own, so the Codex app's bare gpt-6.3-astra went
// on the Plus sign-in and the backend answered 400 "not supported when
// using Codex with a ChatGPT account". A list the backend gave that
// sign-in at the codex in use, here its models cache, says the plan has
// no such model: it is not sent there, and the answer says why.
func TestCodexAppBareModelThePlanLacks(t *testing.T) {
	codexSignedIn(t)
	if err := provider.Delete("codex"); err != nil {
		t.Fatal(err)
	}
	provider.ForgetAccounts()
	provider.ForgetCodexClientsForTest()
	t.Cleanup(provider.ForgetCodexClientsForTest)
	was := provider.CodexAppVersions
	t.Cleanup(func() { provider.CodexAppVersions = was })
	provider.CodexAppVersions = func() []string { return []string{"0.177.3"} }
	sent := codexPlanBackend(t, true)
	os.WriteFile(filepath.Join(os.Getenv("HOME"), ".codex", "models_cache.json"),
		[]byte(`{"etag":"e1","client_version":"0.177.3","models":[{"slug":"gpt-6.2-astra","display_name":"GPT-6.2 Astra","priority":1}]}`), 0o600)
	var rows []string
	for _, m := range []string{"gpt-6.3-astra", "gpt-6.2-astra"} {
		rows = append(rows, `"`+m+`":{"id":"`+m+`","name":"`+m+`","release_date":"2026-12-01","tool_call":true,"reasoning":true,"modalities":{"input":["text"],"output":["text"]},"limit":{"context":400000,"output":128000},"cost":{"input":1,"output":2}}`)
	}
	os.MkdirAll(filepath.Dir(catalog.CachePath()), 0o755)
	if err := os.WriteFile(catalog.CachePath(), []byte(`{"openai":{"id":"openai","name":"OpenAI","models":{`+strings.Join(rows, ",")+`}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	catalog.Reset()
	t.Cleanup(catalog.Reset)
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, codexAppOnMagpie("gpt-6.3-astra"))
	if rec.Code != 404 || !strings.Contains(rec.Body.String(), "not one of the models ChatGPT lists for the account Codex is signed in to") {
		t.Fatalf("got %d %s", rec.Code, rec.Body.String())
	}
	if len(*sent) != 0 {
		t.Fatalf("backend sent %v", *sent)
	}
	// one the plan has still goes on the sign-in
	rec = httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, codexAppOnMagpie("gpt-6.2-astra"))
	if rec.Code != 200 || len(*sent) != 1 || (*sent)[0] != "acct-1:gpt-6.2-astra" {
		t.Fatalf("got %d %s, sent %v", rec.Code, rec.Body.String(), *sent)
	}
}
