package gateway

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// PaulT on Discord: gpt-6.2-astra at Ultrafast, on two Pro accounts,
// kept answering 529 server_is_overloaded. Codex 0.17x names the turn's
// model and tier in x-codex-routing-hint (codex-rs core/src/client.rs
// build_routing_hint_header) on every turn to the ChatGPT backend; magpie
// passed Codex's own on as it came, naming Ultrafast on a turn it sent at
// priority, and sent none at all on a turn of a Codex that reaches magpie
// as its own provider. Every turn to the backend now says the model and
// tier its body goes at, and none for the guardian's reviews, as Codex.
func TestCodexRoutingHintSaysWhatGoes(t *testing.T) {
	proOut := false
	tried := tierAccounts(t, &proOut, nil)
	s := New()
	takeTierHints()
	send := func(path, auth, tier string, h http.Header) []string {
		t.Helper()
		body := `{"model":"gpt-6-luna","stream":true,"input":"ping"`
		if path == "/v1/responses" {
			body = `{"model":"codex/gpt-6-luna","stream":true,"input":"ping"`
		}
		if tier != "" {
			body += `,"service_tier":"` + tier + `"`
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", path, strings.NewReader(body+"}"))
		req.Header.Set("Authorization", "Bearer "+auth)
		req.Header.Set("User-Agent", "codex_cli_rs/0.173.0 (Mac OS 26.6.0; arm64) kitty")
		req.Header.Set("originator", "codex_cli_rs")
		if path != "/v1/responses" {
			req.Header.Set("chatgpt-account-id", "acct-plus")
		}
		for k, vs := range h {
			req.Header[k] = vs
		}
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "pong") {
			t.Fatalf("%s %q: status %d: %s", path, tier, rec.Code, rec.Body)
		}
		tried()
		return takeTierHints()
	}
	codexHint := func(tier string) http.Header {
		v := "model=gpt-6-luna"
		if tier != "" {
			v += ";tier=" + tier
		}
		return http.Header{"X-Codex-Routing-Hint": {v}}
	}
	backend := CodexPath + "/responses"

	// Codex signed in, its Ultrafast turn: the Pro account offering it
	// first; when it can't answer, the Plus one at priority, said so
	if got, want := send(backend, "chatgpt-token", "ultrafast", codexHint("ultrafast")), []string{"acct-pro:ultrafast model=gpt-6-luna;tier=ultrafast"}; !slices.Equal(got, want) {
		t.Errorf("ultrafast: %q, want %q", got, want)
	}
	proOut = true
	if got, want := send(backend, "chatgpt-token", "ultrafast", codexHint("ultrafast")), []string{
		"acct-pro:ultrafast model=gpt-6-luna;tier=ultrafast",
		"acct-plus:priority model=gpt-6-luna;tier=priority",
	}; !slices.Equal(got, want) {
		t.Errorf("ultrafast, Pro out: %q, want %q", got, want)
	}
	proOut = false

	// the tier set for Codex in place of the one it asked, on Codex's own
	// sign-in's route and through magpie's provider
	if err := provider.SetCodexServiceTier("priority"); err != nil {
		t.Fatal(err)
	}
	if got, want := send(backend, "chatgpt-token", "ultrafast", codexHint("ultrafast")), []string{"acct-plus:priority model=gpt-6-luna;tier=priority"}; !slices.Equal(got, want) {
		t.Errorf("set priority, asked ultrafast on the backend's route: %q, want %q", got, want)
	}
	if got, want := send("/v1/responses", TokenFor("codex"), "ultrafast", codexHint("ultrafast")), []string{"acct-plus:priority model=gpt-6-luna;tier=priority"}; !slices.Equal(got, want) {
		t.Errorf("set priority, asked ultrafast through /v1/responses: %q, want %q", got, want)
	}
	if err := provider.SetCodexServiceTier(""); err != nil {
		t.Fatal(err)
	}

	// Codex with magpie as its provider says no hint; the turn to the
	// backend carries one as Codex's own client would
	if got, want := send("/v1/responses", TokenFor("codex"), "priority", nil), []string{"acct-plus:priority model=gpt-6-luna;tier=priority"}; !slices.Equal(got, want) {
		t.Errorf("custom provider, priority: %q, want %q", got, want)
	}
	if got, want := send("/v1/responses", TokenFor("codex"), "", nil), []string{"acct-plus: model=gpt-6-luna"}; !slices.Equal(got, want) {
		t.Errorf("custom provider, no tier: %q, want %q", got, want)
	}

	// the guardian's review: none, whatever came
	guardian := codexHint("priority")
	guardian.Set("X-Codex-Guardian", "reviewer")
	if got, want := send(backend, "chatgpt-token", "", guardian), []string{"acct-plus: "}; !slices.Equal(got, want) {
		t.Errorf("guardian review: %q, want %q", got, want)
	}

	// the Pro account off, Codex's own sign-in alone: its turn is
	// relayed as it came, at the tier set for Codex
	if err := provider.SetLoginOn("codex", "pro@example.com", false); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetCodexServiceTier("priority"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { provider.SetCodexServiceTier("") })
	if got, want := send(backend, "chatgpt-token", "ultrafast", codexHint("ultrafast")), []string{"acct-plus:priority model=gpt-6-luna;tier=priority"}; !slices.Equal(got, want) {
		t.Errorf("Codex's own sign-in, set priority, asked ultrafast: %q, want %q", got, want)
	}
}
