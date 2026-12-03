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

// OpenRouter's balance is the credits purchased less what was used: its
// API (/api/v1/credits, "Total credits purchased") tells no grants, so an
// account with $100 in grants and $5.79 bought read $5.79 as all that was
// left (iamai_omni on X). The card, `magpie quota` and `magpie provider
// show` say the grants aren't in it, and why; the figure itself, its
// history and another vendor's card are as they were.
func TestOpenRouterBalanceSaysGrantsLeftOut(t *testing.T) {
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

	// the documented shape (openrouter.ai/docs, Get remaining credits)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Host == "openrouter.ai" && r.URL.Path == "/api/v1/credits":
			w.Write([]byte(`{"data":{"total_credits":20,"total_usage":3.5}}`))
		case r.Host == "api.deepseek.com" && r.URL.Path == "/user/balance":
			w.Write([]byte(`{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"42.00","granted_balance":"0.00","topped_up_balance":"42.00"}]}`))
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

	or := Provider{ID: "openrouter", Name: "OpenRouter", Chat: "https://openrouter.ai/api/v1", Key: "sk-or-v1-test", KeyName: "main"}
	ds := Provider{ID: "deepseek", Name: "DeepSeek", Chat: "https://api.deepseek.com", Key: "sk-paid", KeyName: "paid"}
	for _, p := range []Provider{or, ds} {
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
	got := map[string]SubscriptionQuota{}
	for _, q := range KeyBalances(context.Background()) {
		got[q.Provider] = q
	}
	q := got["openrouter"]
	if q.Error != "" || q.Balance != "$16.50" || len(q.BalanceParts) != 0 {
		t.Fatalf("openrouter = %+v", q)
	}
	if len(q.BalanceSplit) != 1 {
		t.Fatalf("openrouter's card says nothing of its grants: %+v", q.BalanceSplit)
	}
	if p := q.BalanceSplit[0]; p.Label != "Grants not included" || p.Text != "" || p.Error != "OpenRouter's API doesn't report grants, so this is the credits purchased less what was used" {
		t.Fatalf("openrouter's split = %+v", p)
	}
	if w := "grants not included"; SplitWords(q.BalanceSplit) != w {
		t.Fatalf("openrouter's words = %q, want %q", SplitWords(q.BalanceSplit), w)
	}
	// /v1/magpie/quotas and `magpie quota` carry it too
	var found bool
	for _, x := range quotaReport(nil, nil, []SubscriptionQuota{q}, time.Now()) {
		found = found || SplitWords(x.BalanceSplit) == "grants not included"
	}
	if !found {
		t.Fatal("the quotas API leaves the grants line out")
	}
	// `magpie provider show`
	amount, untold, ok, err := BalanceUntold(context.Background(), or)
	if err != nil || !ok || amount != "$16.50" || SplitWords(untold) != "grants not included" {
		t.Fatalf("provider show: %q %+v %v %v", amount, untold, ok, err)
	}
	// the figure kept over time is the amount read, nothing added
	if pts := readBalanceHist()[quotaHistKey("openrouter", q.User)]; len(pts) != 1 || pts[0].Amount != 16.5 {
		t.Fatalf("openrouter's balance history = %+v", pts)
	}
	// another vendor's card is as it was: no line of its own
	if d := got["deepseek"]; d.Balance != "¥42.00" || d.BalanceSplit != nil {
		t.Fatalf("deepseek = %q %+v, want no split", d.Balance, d.BalanceSplit)
	}
	if _, untold, _, err := BalanceUntold(context.Background(), ds); err != nil || untold != nil {
		t.Fatalf("deepseek's provider show: %+v %v", untold, err)
	}
	// an unreadable reply has no line: it is an error, not a balance
	if s := readOpenRouterSplit([]byte(`{"error":{"code":401}}`)); s != nil {
		t.Fatalf("a 401's body split = %+v", s)
	}
}
