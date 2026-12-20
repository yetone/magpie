package provider

import (
	"context"
	"crypto/tls"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agentenv"
)

// Vercel AI Gateway tells a key its team's credits left at /v1/credits,
// asked with the key as Bearer, its amounts as strings
// (vercel.com/docs/ai-gateway/sdks-and-apis/rest-api, Credits; leon38998
// on Discord). The card shows the balance in dollars, and the team's Token
// Pass as its windows, the 5 hours and the month with when each starts
// again (tmr11235 on X), which the balance leaves out. A reply without a
// balance is an error, never $0.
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

	// the documented shape (its dates moved to this hour, so its windows
	// are running), a team with no pass, and a reply that isn't one
	now := time.Now().UTC()
	iso := func(d time.Duration) string { return now.Add(d).Format("2006-01-02T15:04:05.000Z") }
	passBody := `{"balance":"95.50","token_pass":{"remaining":"12.34","resets_at":"` + iso(240*time.Hour) + `","window":{"limit":"4.00","used":"1.25","started_at":"` + iso(-time.Hour) + `","resets_at":"` + iso(4*time.Hour) + `"}},"total_used":"4.50"}`
	asked := map[string]int{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "ai-gateway.vercel.sh" || r.URL.Path != "/v1/credits" || r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		asked[r.Header.Get("Authorization")]++
		switch r.Header.Get("Authorization") {
		case "Bearer vck_pass":
			w.Write([]byte(passBody))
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
	if q.BalanceSplit != nil {
		t.Fatalf("vercel's split = %+v, want its Token Pass in windows", q.BalanceSplit)
	}
	if len(q.Windows) != 2 {
		t.Fatalf("vercel's windows = %+v, want the pass's 5 hours and month", q.Windows)
	}
	five, month := q.Windows[0], q.Windows[1]
	if five.Name != "Token Pass · 5 hours" || five.Amount != 1.25 || five.Limit != 4 || five.Unit != "USD" || five.Used != 31.25 ||
		!five.Aside || !five.Apart || five.ResetsAt == nil || five.ResetsAt.Sub(now.Add(4*time.Hour)).Abs() > time.Second {
		t.Fatalf("vercel's 5 hours = %+v", five)
	}
	// the month spent of its grant, five 5-hour limits: $7.66 of $20
	if month.Name != "Token Pass · Month" || month.Balance != nil || month.Amount != 7.66 || month.Limit != 20 || month.Unit != "USD" ||
		math.Abs(month.Used-38.3) > 1e-9 ||
		!month.Aside || !month.Apart || month.ResetsAt == nil || month.ResetsAt.Sub(now.Add(240*time.Hour)).Abs() > time.Second {
		t.Fatalf("vercel's month = %+v", month)
	}
	if BalanceRepeated(q) {
		t.Fatal("the AI Gateway balance taken for the pass's")
	}
	if asked["Bearer vck_pass"] == 0 {
		t.Fatalf("/v1/credits asked with %v", asked)
	}
	// no pass: the balance alone
	if q := got["vercel-2"]; q.Error != "" || q.Balance != "$7.00" || q.BalanceSplit != nil || len(q.Windows) != 0 {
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
		name, body, balance string
		ok                  bool
	}{
		{"documented", vercelDocumented, "$95.50", true},
		{"numbers", `{"balance":95.5,"token_pass":{"remaining":0},"total_used":4.5}`, "$95.50", true},
		{"pass used up", `{"balance":"0","token_pass":{"remaining":"0","resets_at":"2026-12-01T00:00:00.000Z"},"total_used":"20"}`, "$0.00", true},
		{"pass unreadable", `{"balance":"3.10","token_pass":{"remaining":null,"resets_at":null},"total_used":"1"}`, "$3.10", true},
		{"no pass", `{"balance":"3.10","token_pass":null,"total_used":"1"}`, "$3.10", true},
		{"no balance", `{"token_pass":null,"total_used":"1"}`, "", false},
		{"balance not a number", `{"balance":"n/a"}`, "", false},
		{"balance NaN", `{"balance":"NaN"}`, "", false},
		{"an error", `{"error":{"message":"Invalid API key"}}`, "", false},
		{"not json", `<html>`, "", false},
	} {
		got, err := readVercelCredits([]byte(c.body))
		if (err == nil) != c.ok || got != c.balance {
			t.Errorf("%s: %q, %v; want %q", c.name, got, err, c.balance)
		}
	}
}

// vercelDocumented is /v1/credits' reply as Vercel's docs give it, byte
// for byte (vercel.com/docs/ai-gateway/sdks-and-apis/rest-api, "Check
// credit balance", last updated 2026-12-17).
const vercelDocumented = `{
  "balance": "95.50",
  "token_pass": {
    "remaining": "12.34",
    "resets_at": "2026-12-01T00:00:00.000Z",
    "window": {
      "limit": "4.00",
      "used": "1.25",
      "started_at": "2026-11-15T12:00:00.000Z",
      "resets_at": "2026-11-15T17:00:00.000Z"
    }
  },
  "total_used": "4.50"
}`

// Token Pass's windows are read as the docs give them (tmr11235 on X:
// "vercel新的token pass的限额情况希望能在用量上展示，比如5小时什么的"): the
// 5-hour window's dollars of its limit with when it ends, and the month's
// spent of its grant, five windows' limits as the docs have it, with when
// it starts again (justacati on X: "月配额只有剩余金额显示，没有5h那样的进度
// 条"). A month whose grant isn't known, or whose parts don't add up, is
// what it has left, as before. What Vercel says it can't tell is left
// out, never told as a zero.
func TestReadVercelPass(t *testing.T) {
	// an hour into the documented window
	now := time.Date(2026, 11, 15, 13, 0, 0, 0, time.UTC)
	at := func(s string) time.Time { v, _ := time.Parse(time.RFC3339, s); return v }
	ws := readVercelPass([]byte(vercelDocumented), now)
	if len(ws) != 2 {
		t.Fatalf("documented: %+v, want the 5 hours and the month", ws)
	}
	five, month := ws[0], ws[1]
	if five.Name != "Token Pass · 5 hours" || five.Span != 5*time.Hour || five.Amount != 1.25 || five.Limit != 4 || five.Unit != "USD" ||
		five.Used != 31.25 || !five.Aside || !five.Apart || five.Balance != nil {
		t.Fatalf("documented 5 hours = %+v", five)
	}
	if five.ResetsAt == nil || !five.ResetsAt.Equal(at("2026-11-15T17:00:00Z")) || five.StartsAt == nil || !five.StartsAt.Equal(at("2026-11-15T12:00:00Z")) {
		t.Fatalf("documented 5 hours runs %v to %v", five.StartsAt, five.ResetsAt)
	}
	// the window's limit is "20% of the monthly grant" (the same docs),
	// so the month is $20, of which $7.66 spent
	if month.Name != "Token Pass · Month" || month.Balance != nil || month.Amount != 7.66 || month.Limit != 20 || math.Abs(month.Used-38.3) > 1e-9 ||
		month.Unit != "USD" || !month.Aside || !month.Apart ||
		month.ResetsAt == nil || !month.ResetsAt.Equal(at("2026-12-01T00:00:00Z")) || month.Span != 0 {
		t.Fatalf("documented month = %+v", month)
	}

	for _, c := range []struct {
		name, body string
		want       []string // "name amount/limit used% resets", or a wallet's "name left resets"
	}{
		// Token Pass Plus, or no window limit: the month alone
		{"no window", `{"balance":"95.50","token_pass":{"remaining":"12.34","resets_at":"2026-12-01T00:00:00.000Z","window":null},"total_used":"4.50"}`,
			[]string{"Token Pass · Month 12.34 2026-12-01"}},
		// no window running: 0 spent, ending nowhere yet
		{"window not running", `{"balance":"95.50","token_pass":{"remaining":"12.34","resets_at":"2026-12-01T00:00:00.000Z","window":{"limit":"4.00","used":"0","started_at":null,"resets_at":null}},"total_used":"4.50"}`,
			[]string{"Token Pass · 5 hours 0/4 0% -", "Token Pass · Month 7.66/20 38.3% 2026-12-01"}},
		// the window used up: 100%, as much spent as it allows
		{"window used up", `{"balance":"95.50","token_pass":{"remaining":"8.00","resets_at":"2026-12-01T00:00:00.000Z","window":{"limit":"4.00","used":"4.00","started_at":"2026-11-15T12:00:00.000Z","resets_at":"2026-11-15T17:00:00.000Z"}},"total_used":"4.50"}`,
			[]string{"Token Pass · 5 hours 4/4 100% 2026-11-15", "Token Pass · Month 12/20 60% 2026-12-01"}},
		// the window read after it ended: a new one starts at the next request
		{"window ended", `{"balance":"95.50","token_pass":{"remaining":"8.00","resets_at":"2026-12-01T00:00:00.000Z","window":{"limit":"4.00","used":"2.00","started_at":"2026-11-15T06:00:00.000Z","resets_at":"2026-11-15T11:00:00.000Z"}},"total_used":"4.50"}`,
			[]string{"Token Pass · 5 hours 0/4 0% -", "Token Pass · Month 12/20 60% 2026-12-01"}},
		// the month used up: "0" left
		{"month used up", `{"balance":"0","token_pass":{"remaining":"0","resets_at":"2026-12-01T00:00:00.000Z","window":null},"total_used":"20"}`,
			[]string{"Token Pass · Month 0 2026-12-01"}},
		// Vercel can't read the month's: no month, never $0 left
		{"month unreadable", `{"balance":"3.10","token_pass":{"remaining":null,"resets_at":null,"window":{"limit":"4.00","used":"1.00","started_at":"2026-11-15T12:00:00.000Z","resets_at":"2026-11-15T17:00:00.000Z"}},"total_used":"1"}`,
			[]string{"Token Pass · 5 hours 1/4 25% 2026-11-15"}},
		// a window with no limit to take a share of: left out
		{"window without a limit", `{"balance":"3.10","token_pass":{"remaining":"1","resets_at":null,"window":{"limit":null,"used":"1.00"}},"total_used":"1"}`,
			[]string{"Token Pass · Month 1 -"}},
		{"numbers", `{"balance":95.5,"token_pass":{"remaining":0,"window":{"limit":4,"used":1}},"total_used":4.5}`,
			[]string{"Token Pass · 5 hours 1/4 25% -", "Token Pass · Month 20/20 100% -"}},
		// nothing of the month spent: 0 of the grant, to the cent
		{"month untouched", `{"balance":"1","token_pass":{"remaining":"20.004","resets_at":"2026-12-01T00:00:00.000Z","window":{"limit":"4.00","used":"0","started_at":null,"resets_at":null}},"total_used":"0"}`,
			[]string{"Token Pass · 5 hours 0/4 0% -", "Token Pass · Month 0/20 0% 2026-12-01"}},
		// parts that don't add up are no grant: what is left, as before.
		// More left than five windows' limits
		{"more left than the grant", `{"balance":"1","token_pass":{"remaining":"25.00","resets_at":"2026-12-01T00:00:00.000Z","window":{"limit":"4.00","used":"0","started_at":null,"resets_at":null}},"total_used":"0"}`,
			[]string{"Token Pass · 5 hours 0/4 0% -", "Token Pass · Month 25 2026-12-01"}},
		// the running window spent more than the month has
		{"window past the month", `{"balance":"1","token_pass":{"remaining":"19.00","resets_at":"2026-12-01T00:00:00.000Z","window":{"limit":"4.00","used":"3.00","started_at":"2026-11-15T12:00:00.000Z","resets_at":"2026-11-15T17:00:00.000Z"}},"total_used":"0"}`,
			[]string{"Token Pass · 5 hours 3/4 75% 2026-11-15", "Token Pass · Month 19 2026-12-01"}},
		// a running window whose spending can't be read
		{"window used unreadable", `{"balance":"1","token_pass":{"remaining":"12.34","resets_at":"2026-12-01T00:00:00.000Z","window":{"limit":"4.00","used":null,"started_at":"2026-11-15T12:00:00.000Z","resets_at":"2026-11-15T17:00:00.000Z"}},"total_used":"0"}`,
			[]string{"Token Pass · Month 12.34 2026-12-01"}},
		// a limit that is no positive number
		{"limit zero", `{"balance":"1","token_pass":{"remaining":"12.34","resets_at":"2026-12-01T00:00:00.000Z","window":{"limit":"0","used":"0"}},"total_used":"0"}`,
			[]string{"Token Pass · Month 12.34 2026-12-01"}},
		{"limit not a number", `{"balance":"1","token_pass":{"remaining":"12.34","resets_at":"2026-12-01T00:00:00.000Z","window":{"limit":"n/a","used":"0"}},"total_used":"0"}`,
			[]string{"Token Pass · Month 12.34 2026-12-01"}},
		{"limit negative", `{"balance":"1","token_pass":{"remaining":"12.34","resets_at":"2026-12-01T00:00:00.000Z","window":{"limit":"-4","used":"0"}},"total_used":"0"}`,
			[]string{"Token Pass · Month 12.34 2026-12-01"}},
		{"no pass", `{"balance":"3.10","token_pass":null,"total_used":"1"}`, nil},
		{"no balance", `{"token_pass":{"remaining":"12.34"}}`, nil},
		{"not json", `<html>`, nil},
	} {
		var got []string
		for _, w := range readVercelPass([]byte(c.body), now) {
			ends := "-"
			if w.ResetsAt != nil {
				ends = w.ResetsAt.Format("2006-01-02")
			}
			if w.Balance != nil {
				got = append(got, fmt.Sprintf("%s %g %s", w.Name, *w.Balance, ends))
			} else {
				got = append(got, fmt.Sprintf("%s %g/%g %.4g%% %s", w.Name, w.Amount, w.Limit, w.Used, ends))
			}
			if !w.Aside || !w.Apart || w.Unit != "USD" {
				t.Errorf("%s: %+v is not set aside and apart, in USD", c.name, w)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// The pass's dollars are not the AI Gateway credits': a balance that
// happens to be what one of its windows has left still shows, as the
// card's own money (both $0.00 once everything is spent; $4.00 beside a
// 5-hour window not started).
func TestVercelBalanceNotTheTokenPass(t *testing.T) {
	now := time.Date(2026, 11, 15, 13, 0, 0, 0, time.UTC)
	for _, body := range []string{
		`{"balance":"0","token_pass":{"remaining":"0","resets_at":"2026-12-01T00:00:00.000Z","window":null},"total_used":"20"}`,
		`{"balance":"4.00","token_pass":{"remaining":"12.34","resets_at":"2026-12-01T00:00:00.000Z","window":{"limit":"4.00","used":"0","started_at":null,"resets_at":null}},"total_used":"4.50"}`,
		// $8.00 of credits beside a month with $8.00 of its $20 grant left
		`{"balance":"8.00","token_pass":{"remaining":"8.00","resets_at":"2026-12-01T00:00:00.000Z","window":{"limit":"4.00","used":"0","started_at":null,"resets_at":null}},"total_used":"4.50"}`,
	} {
		bal, err := readVercelCredits([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		q := SubscriptionQuota{Provider: "vercel", Balance: bal, Windows: readVercelPass([]byte(body), now)}
		if len(q.Windows) == 0 || BalanceRepeated(q) {
			t.Errorf("%s: the balance %s taken for the pass's %+v", body, bal, q.Windows)
		}
	}
}
