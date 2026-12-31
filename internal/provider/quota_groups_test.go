package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// quotaGroupServer is a relay that tells a key's month and its overseas
// models' share apart (FrankYa25198244 on X): the month at /balance, with
// what is left of the wallet, and the overseas share at /overseas.
func quotaGroupServer(t *testing.T, month, overseas func() string) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization"))
		mu.Unlock()
		switch r.URL.Path {
		case "/balance":
			w.Write([]byte(month()))
		case "/overseas":
			w.Write([]byte(overseas()))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), asked...)
	}
}

func quotaGroupRelay(srv *httptest.Server) Provider {
	return Provider{
		ID: "frank", Name: "Frank's relay", Chat: srv.URL + "/v1", Key: "sk-frank",
		BalanceURL: srv.URL + "/balance", BalancePath: "$data.left",
		QuotaGroups: []QuotaGroup{
			{Name: "Month", Used: "$data.month.used", Limit: "data.month.limit", Period: "month", StatsOnly: true},
			{Name: "Overseas", URL: srv.URL + "/overseas", Used: "$used", Limit: "50", Reset: "resets_at", Models: []string{"claude-sonnet-4.5", "GPT-5.1"}, Alert: 80},
		},
	}
}

const quotaGroupMonth = `{"data":{"left":87.5,"month":{"used":12.5,"limit":100}}}`

// quotaGroupResets is when the overseas group starts again: a midnight to
// come whenever the tests run, as a group past its reset holds nothing.
var quotaGroupResets = time.Now().UTC().Truncate(24 * time.Hour).Add(72 * time.Hour)

func quotaGroupOverseas(used string) string {
	return `{"used":` + used + `,"resets_at":"` + quotaGroupResets.Format(time.RFC3339) + `"}`
}

// Each group is a window on the provider's card, read from the Balance
// URL's reply or its own, each URL asked once: its used, limit, share and
// unit, and when it starts again.
func TestQuotaGroupsOnTheCard(t *testing.T) {
	keyLimitsHome(t)
	srv, asked := quotaGroupServer(t, func() string { return quotaGroupMonth }, func() string { return quotaGroupOverseas("45") })
	p := quotaGroupRelay(srv)
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	var q SubscriptionQuota
	for _, c := range KeyBalances(context.Background()) {
		if c.Provider == p.ID {
			q = c
		}
	}
	if q.Provider == "" || q.Error != "" {
		t.Fatalf("card = %+v", q)
	}
	if q.Balance != "$87.50" {
		t.Errorf("balance = %q: the groups are beside it, not in place of it", q.Balance)
	}
	if len(q.Windows) != 2 {
		t.Fatalf("windows = %+v", q.Windows)
	}
	month, over := q.Windows[0], q.Windows[1]
	if month.Name != "Month" || !month.Group || !month.Aside || month.Amount != 12.5 || month.Limit != 100 || month.Used != 12.5 || month.Unit != "USD" || month.ResetsAt == nil || month.ResetsAt.Day() != 1 {
		t.Errorf("month = %+v", month)
	}
	if over.Name != "Overseas" || !over.Group || over.Aside || over.Amount != 45 || over.Limit != 50 || over.Used != 90 || over.AlertAt != 80 || over.ResetsAt == nil || !over.ResetsAt.Equal(quotaGroupResets) {
		t.Errorf("overseas = %+v", over)
	}
	got := asked()
	if len(got) != 2 || !strings.HasPrefix(got[0], "GET /balance ") && !strings.HasPrefix(got[1], "GET /balance ") {
		t.Errorf("asked %q: /balance once, read for the balance and the month, and /overseas once", got)
	}
	for _, a := range got {
		if !strings.HasSuffix(a, "Bearer sk-frank") {
			t.Errorf("%q: asked without the key", a)
		}
	}
	// the editor's check tells each group as read
	_, ok, groups, err := BalanceWithGroups(context.Background(), p)
	if err != nil || !ok || len(groups) != 2 || groups[1].Used != 90 {
		t.Errorf("check = %v %v %+v", ok, err, groups)
	}
	// and the balance alone is the balance, not the groups' least left
	if amount, _, err := Balance(context.Background(), p); err != nil || amount != "$87.50" {
		t.Errorf("Balance = %q %v", amount, err)
	}
}

// Routing goes by the groups that aren't statistics only, each for the
// models it counts: the overseas models full, the others still served,
// and a month at 99% held nothing when it is statistics only.
func TestQuotaGroupsHoldOnlyTheirModels(t *testing.T) {
	now := time.Now()
	month := `{"data":{"left":1,"month":{"used":99,"limit":100}}}`
	srv, _ := quotaGroupServer(t, func() string { return month }, func() string { return quotaGroupOverseas("50") })
	p := quotaGroupRelay(srv)
	if !readsKeyWindows(p) {
		t.Fatal("a key with a group that holds it: routing reads its windows")
	}
	_, _, _, ws, _, _, err := balanceRead(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	a := keyAllowanceOf(p, ws, now)
	if used, _ := a.For("claude-sonnet-4.5", now); used != 100 {
		t.Errorf("an overseas model: %v used, want 100", used)
	}
	if used, _ := a.For("gpt-5.1", now); used != 100 {
		t.Errorf("a model named in another case: %v used, want 100", used)
	}
	if used, _ := a.For("deepseek-v3.2", now); used != 0 {
		t.Errorf("a model the full group doesn't count: %v used, want 0 (the month is statistics only)", used)
	}
	if !a.Full("claude-sonnet-4.5", 1, now).After(now) {
		t.Error("the overseas model is held till the group's reset")
	}
	if a.Full("deepseek-v3.2", 1, now).After(now) || a.Full("", 1, now).After(now) {
		t.Error("the key held for a model the full group doesn't count")
	}

	// statistics only, every group: nothing for routing to read
	q := p
	q.QuotaGroups = cloneQuotaGroups(p.QuotaGroups)
	q.QuotaGroups[1].StatsOnly = true
	if readsKeyWindows(q) {
		t.Error("groups that are all statistics only: no windows for routing")
	}
	// a group that names no models holds the key for all of them
	q.QuotaGroups[1].StatsOnly, q.QuotaGroups[1].Models = false, nil
	_, _, _, ws, _, _, _ = balanceRead(context.Background(), q)
	if used, _ := keyAllowanceOf(q, ws, now).For("deepseek-v3.2", now); used != 100 {
		t.Errorf("a group of every model: %v used, want 100", used)
	}
}

// One group that can't be read fails the reading, by its name: one with
// the group left out would be taken for the group not being there.
func TestQuotaGroupFailsTheReading(t *testing.T) {
	srv, _ := quotaGroupServer(t, func() string { return quotaGroupMonth }, func() string { return `{"other":1}` })
	p := quotaGroupRelay(srv)
	_, _, _, ws, _, ok, err := balanceRead(context.Background(), p)
	if err == nil || !ok || !strings.HasPrefix(err.Error(), "Overseas: ") || ws != nil {
		t.Errorf("read = %v %v %+v", ok, err, ws)
	}
	// a group with no limit and no share says what it needs
	p.QuotaGroups = []QuotaGroup{{Name: "Month", Used: "data.month.used"}}
	if _, _, _, _, _, _, err := balanceRead(context.Background(), p); err == nil || !strings.Contains(err.Error(), "no limit") {
		t.Errorf("no limit: %v", err)
	}
	// a share needs none
	p.QuotaGroups = []QuotaGroup{{Name: "Month", Used: "data.month.used / data.month.limit %"}}
	if _, _, _, ws, _, _, err := balanceRead(context.Background(), p); err != nil || len(ws) != 1 || ws[0].Used != 12.5 {
		t.Errorf("a share: %v %+v", err, ws)
	}
	// a group of the Balance URL's reply, with no Balance URL
	p.BalanceURL, p.BalancePath, p.NoBalanceProbe = "", "", true
	p.QuotaGroups = []QuotaGroup{{Name: "Month", Used: "data.month.used", Limit: "100"}}
	if _, _, _, _, _, _, err := balanceRead(context.Background(), p); err == nil || !strings.Contains(err.Error(), "no URL") {
		t.Errorf("no URL: %v", err)
	}
	// a group of its own URL, with no Balance URL: read all the same
	p.QuotaGroups = []QuotaGroup{{Name: "Overseas", URL: srv.URL + "/balance", Used: "data.month.used", Limit: "data.month.limit"}}
	if _, _, _, ws, _, ok, err := balanceRead(context.Background(), p); err != nil || !ok || len(ws) != 1 || ws[0].Used != 12.5 {
		t.Errorf("own URL alone: %v %v %+v", ok, err, ws)
	}
}

// A limit field present as JSON null, or a number not above 0, reads as
// unlimited instead of failing the provider's other quota groups (#10866).
func TestQuotaGroupNullOrZeroLimitIsUnlimited(t *testing.T) {
	keyLimitsHome(t)
	reply := `{"subscription":{"daily_limit_usd":100,"daily_usage_usd":25,"weekly_limit_usd":null,"weekly_usage_usd":10,"monthly_limit_usd":0,"monthly_usage_usd":5},"tiers":[{"name":"pro","used":7,"limit":null}],"data":{"left":87.5}}`
	srv, _ := quotaGroupServer(t, func() string { return reply }, func() string { return reply })
	p := Provider{
		ID: "relay", Name: "Relay", Chat: srv.URL + "/v1", Key: "sk-relay",
		BalanceURL: srv.URL + "/balance", BalancePath: "$data.left",
		QuotaGroups: []QuotaGroup{
			{Name: "daily", Used: "$subscription.daily_usage_usd", Limit: "$subscription.daily_limit_usd", Period: "day"},
			{Name: "weekly", Used: "subscription.weekly_usage_usd", Limit: "$subscription.weekly_limit_usd", Period: "week"},
			{Name: "monthly", Used: "$subscription.monthly_usage_usd", Limit: "$subscription.monthly_limit_usd", Period: "month"},
			{Name: "pro", Used: "tiers.0.used", Limit: "$tiers.0.limit", Period: "month"},
		},
	}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	var q SubscriptionQuota
	for _, c := range KeyBalances(context.Background()) {
		if c.Provider == p.ID {
			q = c
		}
	}
	if q.Provider == "" || q.Error != "" {
		t.Fatalf("card = %+v", q)
	}
	if len(q.Windows) != 4 {
		t.Fatalf("windows = %+v", q.Windows)
	}
	daily, weekly, monthly, pro := q.Windows[0], q.Windows[1], q.Windows[2], q.Windows[3]
	if daily.Unlimited || daily.Amount != 25 || daily.Limit != 100 || daily.Used != 25 || daily.Unit != "USD" {
		t.Errorf("daily = %+v", daily)
	}
	if !weekly.Unlimited || !weekly.Group || weekly.Amount != 10 || weekly.Limit != 0 || weekly.Used != 0 || weekly.Unit != "USD" {
		t.Errorf("weekly = %+v", weekly)
	}
	if !monthly.Unlimited || monthly.Amount != 5 || monthly.Limit != 0 || monthly.Used != 0 {
		t.Errorf("monthly = %+v", monthly)
	}
	if !pro.Unlimited || pro.Amount != 7 || pro.Limit != 0 || pro.Used != 0 || pro.Unit != "USD" {
		t.Errorf("pro = %+v", pro)
	}
	// a missing limit field still fails the reading by the group's name
	p.QuotaGroups = append(p.QuotaGroups, QuotaGroup{Name: "missing", Used: "$subscription.daily_usage_usd", Limit: "$subscription.missing_limit"})
	if _, _, _, ws, _, _, err := balanceRead(context.Background(), p); err == nil || !strings.HasPrefix(err.Error(), "missing: limit:") || ws != nil {
		t.Errorf("missing limit: err=%v ws=%+v", err, ws)
	}
}

// The provider's balance token goes to its Balance URL's host alone: a
// group asked elsewhere is asked with the key.
func TestQuotaGroupTokenStaysOnItsHost(t *testing.T) {
	srv, asked := quotaGroupServer(t, func() string { return quotaGroupMonth }, func() string { return quotaGroupOverseas("1") })
	other, otherAsked := quotaGroupServer(t, func() string { return quotaGroupMonth }, func() string { return quotaGroupOverseas("2") })
	p := quotaGroupRelay(srv)
	p.BalanceToken = "account-token"
	p.QuotaGroups = append(p.QuotaGroups, QuotaGroup{Name: "Elsewhere", URL: strings.Replace(other.URL, "127.0.0.1", "localhost", 1) + "/overseas", Used: "used", Limit: "10"})
	if _, _, _, _, _, _, err := balanceRead(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	for _, a := range asked() {
		if !strings.HasSuffix(a, " account-token") {
			t.Errorf("%q: its own host is asked with the token", a)
		}
	}
	for _, a := range otherAsked() {
		if strings.Contains(a, "account-token") || !strings.HasSuffix(a, "Bearer sk-frank") {
			t.Errorf("%q: another host got the token", a)
		}
	}
	if len(otherAsked()) != 1 {
		t.Errorf("other host asked %q", otherAsked())
	}
}

// Each group's share is kept over time, as an account's windows are, for
// its curve and its history; a statistics-only one too.
func TestQuotaGroupsKeptInHistory(t *testing.T) {
	keyLimitsHome(t)
	srv, _ := quotaGroupServer(t, func() string { return quotaGroupMonth }, func() string { return quotaGroupOverseas("45") })
	p := quotaGroupRelay(srv)
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	KeyBalances(context.Background())
	var h map[string]map[string][]QuotaPoint
	if err := json.Unmarshal(QuotaHistoryData(), &h); err != nil {
		t.Fatalf("history: %v %s", err, QuotaHistoryData())
	}
	lines := h[quotaHistKey(p.ID, "")]
	if len(lines["Month"]) != 1 || lines["Month"][0].Left != 87.5 || len(lines["Overseas"]) != 1 || lines["Overseas"][0].Left != 10 {
		t.Errorf("history = %+v", h)
	}
}

// A group is told of at its own share, or at Settings' where it has
// none; one set as statistics only is told of too: it was named to be
// watched.
func TestQuotaGroupAlerts(t *testing.T) {
	now := time.Now()
	ws := []QuotaWindow{
		{Name: "Month", Group: true, Aside: true, Used: 85},
		{Name: "Overseas", Group: true, AlertAt: 80, Used: 82},
		{Name: "Low", Group: true, AlertAt: 95, Used: 90},
	}
	qs := []SubscriptionQuota{{Provider: "frank", Name: "Frank's relay", Windows: ws}}
	names := func(as []QuotaAlert) string {
		var out []string
		for _, a := range as {
			if !a.Group {
				t.Errorf("%s's alert isn't told it is a quota group: its name would be translated", a.Window)
			}
			out = append(out, a.Window)
		}
		return strings.Join(out, ",")
	}
	if got := names(dueAlerts(qs, map[string]alertMark{}, 0, 0, now)); got != "Overseas" {
		t.Errorf("Settings' alert off: %q, want Overseas alone", got)
	}
	if got := names(dueAlerts(qs, map[string]alertMark{}, 80, 0, now)); got != "Month,Overseas" {
		t.Errorf("Settings' alert at 80: %q, want Month,Overseas (Low at its own 95)", got)
	}
}

// A config from before quota groups reads and saves as it did: no
// groups, no windows on its card, and nothing new written to the file.
func TestOldBalanceConfigUnchanged(t *testing.T) {
	keyLimitsHome(t)
	srv, asked := quotaGroupServer(t, func() string { return quotaGroupMonth }, func() string { return "{}" })
	old := `{"providers": [{"id": "frank", "name": "Frank's relay", "chat": "` + srv.URL + `/v1", "key": "sk-frank", "balanceURL": "` + srv.URL + `/balance", "balancePath": "$data.left"}]}`
	if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := Find("frank")
	if err != nil {
		t.Fatal(err)
	}
	if p.QuotaGroups != nil || hasQuotaGroups(*p) || readsKeyWindows(*p) {
		t.Errorf("an old config has groups: %+v", p.QuotaGroups)
	}
	var q SubscriptionQuota
	for _, c := range KeyBalances(context.Background()) {
		if c.Provider == "frank" {
			q = c
		}
	}
	if q.Balance != "$87.50" || len(q.Windows) != 0 || q.Error != "" || len(asked()) != 1 {
		t.Errorf("card = %+v, asked %q", q, asked())
	}
	if err := Save(*p); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(Path())
	if bytes.Contains(b, []byte("quotaGroups")) {
		t.Errorf("saved again: %s", b)
	}
}

// A group as saved: trimmed, named once, its method and period known
// ones or none, its alert a share.
func TestNormalQuotaGroups(t *testing.T) {
	got := normalQuotaGroups([]QuotaGroup{
		{Name: " Month ", Used: " $a.used ", Limit: " 100 ", Method: "post", Period: "Month", Alert: 140, Models: []string{" m1 ", "m1", ""}},
		{Name: "month", Used: "b"},
		{Name: "", Used: "c"},
		{Name: "No used"},
		{Name: "Odd", Used: "d", Method: "PUT", Period: "fortnight", Alert: -3},
	})
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	m, o := got[0], got[1]
	if m.Name != "Month" || m.Used != "$a.used" || m.Limit != "100" || m.Method != "POST" || m.Period != "month" || m.Alert != 100 || len(m.Models) != 1 || m.Models[0] != "m1" {
		t.Errorf("month = %+v", m)
	}
	if o.Method != "" || o.Period != "" || o.Alert != 0 {
		t.Errorf("odd = %+v", o)
	}
	var many []QuotaGroup
	for i := range 20 {
		many = append(many, QuotaGroup{Name: string(rune('a' + i)), Used: "x"})
	}
	if n := len(normalQuotaGroups(many)); n != QuotaGroupsMax {
		t.Errorf("%d kept, want %d", n, QuotaGroupsMax)
	}
	// a clone shares nothing
	c := cloneQuotaGroups(got)
	c[0].Models[0] = "changed"
	if got[0].Models[0] != "m1" {
		t.Error("a clone's models are the original's")
	}
}

func TestPeriodEnd(t *testing.T) {
	at := time.Date(2026, 12, 2, 15, 0, 0, 0, time.Local) // a Wednesday
	for period, want := range map[string]time.Time{
		"day":   time.Date(2026, 12, 3, 0, 0, 0, 0, time.Local),
		"week":  time.Date(2026, 12, 7, 0, 0, 0, 0, time.Local),
		"month": time.Date(2027, 1, 1, 0, 0, 0, 0, time.Local),
	} {
		if got := periodEnd(period, at); !got.Equal(want) {
			t.Errorf("%s: %v, want %v", period, got, want)
		}
	}
	// on a Monday, the week ends on the next one
	if got := periodEnd("week", time.Date(2026, 12, 7, 9, 0, 0, 0, time.Local)); !got.Equal(time.Date(2026, 12, 14, 0, 0, 0, 0, time.Local)) {
		t.Errorf("Monday: %v", got)
	}
}

// A group's credits that are lost unspent in batches (Meepo268, #10383):
// the soonest batch still ahead of now, over every account in the reply,
// passing over Go's zero time an account with nothing to lose tells and a
// batch already gone, read into the window as a plugin account's are, so
// routing spends it first.
func TestQuotaGroupRunsOut(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	reply := []byte(`{"accounts":[
		{"name":"a1","credits":300,"credits_total":1000,"credits_expiring":120,"credits_earliest_expiry":"2026-12-22T00:00:00Z","credits_earliest_remaining":80},
		{"credits":500,"credits_total":1000,"credits_expiring":0,"credits_earliest_expiry":"0001-01-01T00:00:00Z","credits_earliest_remaining":0},
		{"credits":200,"credits_total":1000,"credits_expiring":40,"credits_earliest_expiry":"2026-12-19T00:00:00Z","credits_earliest_remaining":40}
	]}`)
	g := QuotaGroup{
		Name:      "Credits",
		Used:      "sum(accounts.*.credits_total) - sum(accounts.*.credits)",
		Limit:     "sum(accounts.*.credits_total)",
		RunsOut:   "sum(accounts.*.credits_earliest_remaining)",
		RunsOutAt: "accounts.*.credits_earliest_expiry",
	}
	w, err := quotaGroupWindow(g, reply, now)
	if err != nil {
		t.Fatal(err)
	}
	if w.RunsOutAt == nil || !w.RunsOutAt.Equal(time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)) || w.RunsOut != 120 {
		t.Fatalf("runs out %v, %v; want 2026-12-22, 120", w.RunsOutAt, w.RunsOut)
	}
	if w.Limit != 3000 || w.Amount != 2000 {
		t.Fatalf("limit %v, amount %v", w.Limit, w.Amount)
	}
	a := allowanceOf([]QuotaWindow{w}, now)
	if got := a.Lapsing("m", now); got != 4 {
		t.Errorf("lapsing %v, want 4 (120 of 3000)", got)
	}
	if !a.Lapse("m", now).Equal(*w.RunsOutAt) {
		t.Errorf("expiring at %v", a.Lapse("m", now))
	}

	// a share of the limit, read as Used's is: 0.1 for 10%
	g.RunsOut = "0.1%"
	if w, err = quotaGroupWindow(g, reply, now); err != nil || w.RunsOut != 300 {
		t.Errorf("a share: %v, %v", w.RunsOut, err)
	}

	// every batch gone, or none told: nothing lost, and no failure
	if w, err = quotaGroupWindow(g, reply, now.AddDate(0, 0, 5)); err != nil || w.RunsOutAt != nil {
		t.Errorf("all past: %v, %v", w.RunsOutAt, err)
	}
	empty := []byte(`{"accounts":[{"credits":1,"credits_total":2,"credits_earliest_expiry":"0001-01-01T00:00:00Z"}]}`)
	if w, err = quotaGroupWindow(g, empty, now); err != nil || w.RunsOutAt != nil {
		t.Errorf("zero time only: %v, %v", w.RunsOutAt, err)
	}

	for _, c := range []struct {
		name string
		g    QuotaGroup
		want string
	}{
		{"when alone", QuotaGroup{Name: "x", Used: "1", Limit: "10", RunsOutAt: "accounts.*.credits_earliest_expiry"}, "both"},
		{"how much alone", QuotaGroup{Name: "x", Used: "1", Limit: "10", RunsOut: "5"}, "both"},
		{"no limit", QuotaGroup{Name: "x", Used: "50%", RunsOut: "5", RunsOutAt: "accounts.*.credits_earliest_expiry"}, "limit"},
		{"not a time", QuotaGroup{Name: "x", Used: "1", Limit: "10", RunsOut: "5", RunsOutAt: "accounts.*.name"}, "not a time"},
	} {
		if _, err := quotaGroupWindow(c.g, reply, now); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want an error with %q", c.name, err, c.want)
		}
	}

	// saved trimmed
	n := normalQuotaGroups([]QuotaGroup{{Name: "x", Used: "1", RunsOut: " a ", RunsOutAt: " b "}})
	if n[0].RunsOut != "a" || n[0].RunsOutAt != "b" {
		t.Errorf("normal: %+v", n[0])
	}
}
