package provider

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agentenv"
)

// Vercel AI Gateway tells a key its team's credits left at /v1/credits,
// asked with the key as Bearer, its amounts as strings
// (vercel.com/docs/ai-gateway/sdks-and-apis/rest-api, Credits; leon38998
// on Discord). The card shows the balance in dollars, and the Token Pass
// credit beside it when the team has one, which the balance leaves out. A
// reply without a balance is an error, never $0.
func TestVercelAIGatewayBalance(t *testing.T) {
	isolate(t)
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(h, ".cache"))
	t.Setenv("PATH", h)
	for _, v := range agentenv.Vars {
		t.Setenv(v, "")
	}
	keyBalanceCache.data = nil
	t.Cleanup(func() { keyBalanceCache.data = nil })

	// the documented shape, a team with no pass, and a reply that isn't one
	asked := map[string]int{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "ai-gateway.vercel.sh" || r.URL.Path != "/v1/credits" || r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		asked[r.Header.Get("Authorization")]++
		switch r.Header.Get("Authorization") {
		case "Bearer vck_pass":
			w.Write([]byte(`{"balance":"95.50","token_pass":{"remaining":"12.34","resets_at":"2026-12-01T00:00:00.000Z"},"total_used":"4.50"}`))
		case "Bearer vck_nopass":
			w.Write([]byte(`{"balance":"7","token_pass":null,"total_used":"143.00"}`))
		case "Bearer vck_odd":
			w.Write([]byte(`{"balance":null,"token_pass":null,"total_used":"0"}`))
		case "Bearer vck_scoped":
			// a key scoped to Token Pass: the docs say any endpoint but
			// its models' is refused 403, not in what words, so these
			// are a guess and only the status is read
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"error":{"message":"This API key is scoped to Vercel Token Pass and can only be used with Token Pass models.","type":"no_providers_available"}}`))
		default:
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":{"message":"Invalid API key","type":"authentication_error"}}`))
		}
	}))
	t.Cleanup(srv.Close)
	addr := srv.Listener.Addr().String()
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, addr)
		},
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	}
	t.Cleanup(func() { http.DefaultClient.Transport = old })

	// as the preset adds it
	preset, err := FromPreset("vercel")
	if err != nil {
		t.Fatal(err)
	}
	if preset.Chat != "https://ai-gateway.vercel.sh/v1" {
		t.Fatalf("the vercel preset's Chat = %q", preset.Chat)
	}
	mk := func(id, key string) Provider {
		p := preset
		p.ID, p.Preset, p.Key, p.KeyName = id, "vercel", key, id
		return p
	}
	for _, p := range []Provider{mk("vercel", "vck_pass"), mk("vercel-2", "vck_nopass"), mk("vercel-3", "vck_odd"), mk("vercel-4", "vck_scoped"), mk("vercel-5", "vck_bad")} {
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
	got := map[string]SubscriptionQuota{}
	for _, q := range KeyBalances(context.Background()) {
		got[q.Provider] = q
	}
	q := got["vercel"]
	if q.Error != "" || q.Balance != "$95.50" || len(q.BalanceParts) != 0 {
		t.Fatalf("vercel = %+v", q)
	}
	if len(q.BalanceSplit) != 1 || q.BalanceSplit[0].Label != "Token Pass" || q.BalanceSplit[0].Text != "$12.34" {
		t.Fatalf("vercel's split = %+v, want its Token Pass", q.BalanceSplit)
	}
	if w := "token pass $12.34"; SplitWords(q.BalanceSplit) != w {
		t.Fatalf("vercel's words = %q, want %q", SplitWords(q.BalanceSplit), w)
	}
	if asked["Bearer vck_pass"] == 0 {
		t.Fatalf("/v1/credits asked with %v", asked)
	}
	// no pass: the balance alone
	if q := got["vercel-2"]; q.Error != "" || q.Balance != "$7.00" || q.BalanceSplit != nil {
		t.Fatalf("vercel-2 = %+v", q)
	}
	// no balance in the reply: said, not $0
	if q := got["vercel-3"]; q.Error == "" || q.Balance != "" {
		t.Fatalf("vercel-3 = %+v, want an error and no balance", q)
	}
	// a key scoped to Token Pass, refused /v1/credits: no card, not a
	// "403 Forbidden" one
	if q, ok := got["vercel-4"]; ok {
		t.Fatalf("vercel-4 (scoped) = %+v, want no card", q)
	}
	if asked["Bearer vck_scoped"] == 0 {
		t.Fatalf("/v1/credits asked with %v", asked)
	}
	// a key refused for itself: said as it came
	if q := got["vercel-5"]; q.Error == "" || q.Balance != "" {
		t.Fatalf("vercel-5 (refused) = %+v, want an error and no balance", q)
	}
	// `magpie provider show`: the balance; the pass is told, not untold
	amount, untold, ok, err := BalanceUntold(context.Background(), mk("vercel", "vck_pass"))
	if err != nil || !ok || amount != "$95.50" || untold != nil {
		t.Fatalf("provider show: %q %+v %v %v", amount, untold, ok, err)
	}
	// the team's, so every key of it shows the same
	src, ok := balanceSourceOf(mk("vercel", "vck_pass"))
	if !ok || !balanceAccountWide(mk("vercel", "vck_pass"), src, nil) {
		t.Fatal("Vercel's credits aren't taken as the team's")
	}
}

// What /v1/credits tells is read as the docs give it, strings or numbers.
func TestReadVercelCredits(t *testing.T) {
	for _, c := range []struct {
		name, body, balance, split string
		ok                         bool
	}{
		{"documented", `{"balance":"95.50","token_pass":{"remaining":"12.34","resets_at":"2026-12-01T00:00:00.000Z"},"total_used":"4.50"}`, "$95.50", "token pass $12.34", true},
		{"numbers", `{"balance":95.5,"token_pass":{"remaining":0},"total_used":4.5}`, "$95.50", "token pass $0.00", true},
		{"pass used up", `{"balance":"0","token_pass":{"remaining":"0","resets_at":"2026-12-01T00:00:00.000Z"},"total_used":"20"}`, "$0.00", "token pass $0.00", true},
		{"pass unreadable", `{"balance":"3.10","token_pass":{"remaining":null,"resets_at":null},"total_used":"1"}`, "$3.10", "", true},
		{"no pass", `{"balance":"3.10","token_pass":null,"total_used":"1"}`, "$3.10", "", true},
		{"no balance", `{"token_pass":null,"total_used":"1"}`, "", "", false},
		{"balance not a number", `{"balance":"n/a"}`, "", "", false},
		{"balance NaN", `{"balance":"NaN"}`, "", "", false},
		{"an error", `{"error":{"message":"Invalid API key"}}`, "", "", false},
		{"not json", `<html>`, "", "", false},
	} {
		got, err := readVercelCredits([]byte(c.body))
		if (err == nil) != c.ok || got != c.balance {
			t.Errorf("%s: %q, %v; want %q", c.name, got, err, c.balance)
		}
		if s := SplitWords(readVercelSplit([]byte(c.body))); s != c.split {
			t.Errorf("%s: split %q, want %q", c.name, s, c.split)
		}
	}
}
