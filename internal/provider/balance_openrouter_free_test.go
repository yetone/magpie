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

// OpenRouter's free models are held to so many requests a UTC day, 50
// before 10 credits are bought and 1000 after, and /api/v1/key tells the
// asking key's account how many it has used (free_model_daily_requests,
// openrouter.ai/docs/api_reference/limits; leon38998 on Discord, #4599).
// The card shows them as a window in requests beside the dollar balance,
// starting again at 00:00 UTC; the balance is as it was. When /key can't
// be read the balance stands with no window: unknown, never zero.
func TestOpenRouterFreeModelsDailyWindow(t *testing.T) {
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

	// the documented shapes; the second key's /key fails
	var keyAuth string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Host == "openrouter.ai" && r.URL.Path == "/api/v1/credits":
			w.Write([]byte(`{"data":{"total_credits":20,"total_usage":20}}`))
		case r.Host == "openrouter.ai" && r.URL.Path == "/api/v1/key" && r.Header.Get("Authorization") == "Bearer sk-or-v1-free":
			keyAuth = r.Header.Get("Authorization")
			w.Write([]byte(`{"data":{"label":"sk-or-v1-fre...","limit":null,"limit_reset":null,"limit_remaining":null,"include_byok_in_limit":false,"usage":20,"usage_daily":0,"usage_weekly":0,"usage_monthly":0,"byok_usage":0,"byok_usage_daily":0,"byok_usage_weekly":0,"byok_usage_monthly":0,"is_free_tier":false,"is_provisioning_key":false,"free_model_daily_requests":{"used":"1004","limit":"1000","remaining":"0"}}}`))
		case r.Host == "openrouter.ai" && r.URL.Path == "/api/v1/key":
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(`{"error":{"code":500,"message":"Internal Server Error"}}`))
		default:
			http.NotFound(w, r)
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

	free := Provider{ID: "openrouter", Name: "OpenRouter", Chat: "https://openrouter.ai/api/v1", Key: "sk-or-v1-free", KeyName: "main"}
	down := Provider{ID: "openrouter-2", Name: "OpenRouter 2", Preset: "openrouter", Chat: "https://openrouter.ai/api/v1", Key: "sk-or-v1-down", KeyName: "other"}
	for _, p := range []Provider{free, down} {
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
	got := map[string]SubscriptionQuota{}
	before := time.Now().UTC()
	for _, q := range KeyBalances(context.Background()) {
		got[q.Provider] = q
	}
	q := got["openrouter"]
	if q.Error != "" || q.Balance != "$0.00" {
		t.Fatalf("openrouter = %+v", q)
	}
	if keyAuth != "Bearer sk-or-v1-free" {
		t.Fatalf("/key was asked with %q", keyAuth)
	}
	if len(q.Windows) != 1 {
		t.Fatalf("openrouter's windows = %+v, want its free models' requests a day", q.Windows)
	}
	w := q.Windows[0]
	// past the limit, as the docs' own example: told as it is, held at 100%
	if w.Name != "Free models" || w.Unit != "requests" || w.Amount != 1004 || w.Limit != 1000 || w.Used != 100 || !w.Aside {
		t.Fatalf("free models' window = %+v", w)
	}
	if w.Length() != 24*time.Hour {
		t.Fatalf("free models' window runs %v, want a day", w.Length())
	}
	// at the next 00:00 UTC
	next := before.Truncate(24 * time.Hour).Add(24 * time.Hour)
	if w.ResetsAt == nil || !(w.ResetsAt.Equal(next) || w.ResetsAt.Equal(next.Add(24*time.Hour))) || w.ResetsAt.UTC().Hour() != 0 || w.ResetsAt.UTC().Minute() != 0 {
		t.Fatalf("free models' window resets at %v, want %v", w.ResetsAt, next)
	}
	// the balance stays: requests left are not dollars
	if BalanceRepeated(q) {
		t.Fatal("the $0.00 balance is taken for the window's 0 requests left")
	}
	// /key failing: the balance as it was, and no window
	d := got["openrouter-2"]
	if d.Error != "" || d.Balance != "$0.00" || len(d.Windows) != 0 {
		t.Fatalf("openrouter-2 with /key failing = %+v", d)
	}
}

// What /key tells is read as the docs give it, numbers or strings; a
// reply without the field, or with a limit that isn't one, is no window.
func TestReadOpenRouterFreeDaily(t *testing.T) {
	now := time.Date(2026, 12, 9, 23, 59, 30, 0, time.FixedZone("CST", 8*3600))
	reset := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name         string
		body         string
		ok           bool
		amount, used float64
	}{
		{"numbers", `{"data":{"free_model_daily_requests":{"used":12,"limit":50,"remaining":38}}}`, true, 12, 24},
		{"strings", `{"data":{"free_model_daily_requests":{"used":"12","limit":"50","remaining":"38"}}}`, true, 12, 24},
		{"remaining only", `{"data":{"free_model_daily_requests":{"limit":1000,"remaining":750}}}`, true, 250, 25},
		{"none used", `{"data":{"free_model_daily_requests":{"used":0,"limit":50,"remaining":50}}}`, true, 0, 0},
		{"past the limit", `{"data":{"free_model_daily_requests":{"used":1004,"limit":1000,"remaining":0}}}`, true, 1004, 100},
		{"no field", `{"data":{"label":"x","usage":0}}`, false, 0, 0},
		{"null", `{"data":{"free_model_daily_requests":null}}`, false, 0, 0},
		{"no limit", `{"data":{"free_model_daily_requests":{"used":3}}}`, false, 0, 0},
		{"zero limit", `{"data":{"free_model_daily_requests":{"used":3,"limit":0,"remaining":0}}}`, false, 0, 0},
		{"limit not a number", `{"data":{"free_model_daily_requests":{"used":3,"limit":"n/a"}}}`, false, 0, 0},
		{"no used or remaining", `{"data":{"free_model_daily_requests":{"limit":50}}}`, false, 0, 0},
		{"an error", `{"error":{"code":401,"message":"No auth credentials found"}}`, false, 0, 0},
		{"not json", `<html>`, false, 0, 0},
	} {
		w, ok := readOpenRouterFreeDaily([]byte(c.body), now)
		if ok != c.ok {
			t.Errorf("%s: ok = %v, want %v (%+v)", c.name, ok, c.ok, w)
			continue
		}
		if !ok {
			continue
		}
		if w.Amount != c.amount || w.Used != c.used || w.Unit != "requests" || w.ResetsAt == nil || !w.ResetsAt.Equal(reset) {
			t.Errorf("%s: %+v (resets %v), want %v used, %v%%, resets %v", c.name, w, w.ResetsAt, c.amount, c.used, reset)
		}
	}
}
