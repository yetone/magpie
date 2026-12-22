package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// PackyAPI is a preset that takes a key (the owner's ask, 12-22): its
// endpoints are docs.packyapi.ai's Global Endpoint (OpenAI's at /v1,
// Anthropic's at the root), it is a pay-as-you-go new-api relay, and its
// API host answers no balance query, so the balance is looked for at its
// console, www.packyapi.ai.
func TestPackyAPIPresetTakesAKey(t *testing.T) {
	pr := Preset("packyapi")
	if pr == nil {
		t.Fatal("no packyapi preset")
	}
	if pr.Kind != KindRelay || pr.NoKey || pr.Sponsored {
		t.Errorf("kind %s, noKey %v, sponsored %v: want a relay taking a key, listed as any other", pr.Kind, pr.NoKey, pr.Sponsored)
	}
	if pr.Chat != "https://cf.api.fan/v1" || pr.Responses != "https://cf.api.fan/v1" || pr.Anthropic != "https://cf.api.fan" {
		t.Errorf("endpoints %q %q %q", pr.Chat, pr.Responses, pr.Anthropic)
	}
	if pr.KeysURL != "https://www.packyapi.ai/console/token" {
		t.Errorf("keys page %q", pr.KeysURL)
	}
	p := Provider{ID: "packyapi", Preset: "packyapi", Chat: pr.Chat, Responses: pr.Responses, Anthropic: pr.Anthropic, Key: "sk-k"}
	if !probesBalance(p) {
		t.Error("its balance is not looked for")
	}
	if got := strings.Join(probeOrigins(p), ","); got != "https://www.packyapi.ai" {
		t.Errorf("balance looked for at %q, want the console (the API host has no balance query)", got)
	}
	// a provider added by hand on the other line is asked there too
	hand := Provider{ID: "packy", Chat: "https://slb-v1.api.fan/v1", Key: "sk-k"}
	if got := strings.Join(probeOrigins(hand), ","); got != "https://www.packyapi.ai" {
		t.Errorf("a hand-added slb-v1 provider is asked at %q", got)
	}
	if b := p.BillingKind(); b != BillingPAYG {
		t.Errorf("billing %q, want pay as you go", b)
	}
}

// A relay whose panel answers the key query, as www.packyapi.ai does,
// through a redirect to the path with a slash: the key goes with it and
// the balance is read; the API host itself is never asked.
func TestRelayPanelReadsTheBalance(t *testing.T) {
	probeSandbox(t)
	panel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/usage/token":
			http.Redirect(w, r, "/api/usage/token/", http.StatusMovedPermanently)
		case r.URL.Path == "/api/usage/token/" && r.Header.Get("Authorization") == "Bearer sk-p":
			w.Write([]byte(`{"code":true,"data":{"total_available":1000000}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer panel.Close()
	relayPanels["api.panel-test.invalid"] = panel.URL
	t.Cleanup(func() { delete(relayPanels, "api.panel-test.invalid") })
	p := Provider{ID: "pp", Name: "pp", Chat: "https://api.panel-test.invalid/v1", Key: "sk-p"}
	amount, ok, err := Balance(context.Background(), p)
	if err != nil || !ok || amount != "$2.00" {
		t.Fatalf("balance = %q %v %v, want $2.00", amount, ok, err)
	}
}
