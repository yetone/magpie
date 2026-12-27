package provider

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	fireworksTestUsers = `{"users":[{"name":"accounts/acct-one/users/user-one"}]}`
	fireworksTestMonth = `"monthly":{"startTime":"2026-12-01T00:00:00Z","endTime":"2026-12-31T00:00:00Z","usedPercent":42.5}`
)

// fireworksFake answers as Fireworks' API does for one key.
type fireworksFake struct {
	mu            sync.Mutex
	email, users  string
	usage         string
	status        int   // nexusPlanUsage's, 200 when 0
	fail          error // nexusPlanUsage doesn't answer
	plans         string
	plansStatus   int
	account       string
	accountStatus int
	balance       string
	balanceStatus int
	verify        int    // verifyApiKey's, 200 when 0
	accountID     string // verifyApiKey's, acct-one's when ""
	asked         []string
}

func (f *fireworksFake) set(change func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change()
}

func fireworksReply(w http.ResponseWriter, status int, body string) {
	if status != 0 {
		w.WriteHeader(status)
		return
	}
	if body == "" {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	io.WriteString(w, body)
}

func fireworksAsked(f *fireworksFake, path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, p := range f.asked {
		if p == path {
			n++
		}
	}
	return n
}

func fireworksNames(s string) bool {
	return strings.Contains(s, "person") || strings.Contains(s, "acct-one") || strings.Contains(s, "user-one")
}

func fireworksUSDBalance(units string, nanos int) string {
	return `{"money":{"currencyCode":"USD","units":"` + units + `","nanos":` + strconv.Itoa(nanos) + `}}`
}

func fireworksExpire(key string) {
	c, h := &fireworksTiers, sha256.Sum256([]byte(key))
	c.Lock()
	defer c.Unlock()
	if last, ok := c.m[h]; ok {
		last.at = time.Now().Add(-fireworksTierAge - time.Minute)
		c.m[h] = last
	}
}

const fireworksActivePlan = `{"nexusPlans":[{"tier":"PRO","state":"ACTIVE"}]}`

func (f *fireworksFake) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w := httptest.NewRecorder()
	if r.URL.Host != "api.fireworks.ai" {
		w.WriteHeader(http.StatusNotFound)
		return w.Result(), nil
	}
	f.asked = append(f.asked, r.URL.Path)
	switch r.URL.Path {
	case "/verifyApiKey":
		if f.verify != 0 {
			w.WriteHeader(f.verify)
			break
		}
		w.Header().Set("x-fireworks-account-id", cmp.Or(f.accountID, "accounts/acct-one"))
		if f.email != "" {
			w.Header().Set("x-fireworks-developer-email", f.email)
		}
	case "/v1/accounts/acct-one/users":
		if q := r.URL.Query(); q.Get("filter") != `email="`+strings.ReplaceAll(f.email, `"`, `\"`)+`"` {
			w.WriteHeader(http.StatusBadRequest)
		}
		io.WriteString(w, f.users)
	case "/v1/accounts/acct-one/nexusPlans":
		fireworksReply(w, f.plansStatus, f.plans)
	case "/v1/accounts/acct-one":
		fireworksReply(w, f.accountStatus, f.account)
	case "/v1/accounts/acct-one/balance":
		fireworksReply(w, f.balanceStatus, f.balance)
	case "/v1/accounts/acct-one/users/user-one/nexusPlanUsage":
		if f.fail != nil {
			return nil, f.fail
		}
		if f.status != 0 {
			w.WriteHeader(f.status)
			io.WriteString(w, `{"error":{"message":"person@example.com user-one of acct-one"}}`)
			break
		}
		io.WriteString(w, f.usage)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
	return w.Result(), nil
}

// fireworksOn saves a Fireworks provider whose key f answers.
func fireworksOn(t *testing.T, f *fireworksFake) Provider {
	t.Helper()
	keyLimitsHome(t)
	old := http.DefaultClient.Transport
	http.DefaultClient.Transport = f
	t.Cleanup(func() { http.DefaultClient.Transport = old })
	p := Provider{ID: "fw", Name: "Fireworks", Key: "fw-" + t.Name(), Chat: "https://api.fireworks.ai/inference/v1", Models: []string{"m"}}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	return p
}

func fireworksCards(t *testing.T) []SubscriptionQuota {
	t.Helper()
	ForgetPlanQuotas()
	var out []SubscriptionQuota
	for _, q := range Quotas(context.Background()) {
		if q.Provider == "fw" {
			out = append(out, q)
		}
	}
	return out
}

func TestFireworksPlan(t *testing.T) {
	const me = "person@example.com"
	const day = 24 * time.Hour
	short := func(end string) string {
		return `"rollingWindow":{"startTime":"2026-12-30T00:00:00Z","endTime":"` + end + `","usedPercent":100}`
	}
	month := QuotaWindow{Name: "Month", Used: 42.5, Span: 30 * day}
	wallet, none := 12.34, 0.0
	for name, c := range map[string]struct {
		fake *fireworksFake
		want []QuotaWindow
	}{
		"month": {&fireworksFake{email: me, users: fireworksTestUsers, usage: `{` + fireworksTestMonth + `,"overageStatus":"OVERAGE_STATUS_DISABLED"}`},
			[]QuotaWindow{month, {Name: "Extra usage", Display: "Off", Text: true, Aside: true}}},
		"both": {&fireworksFake{email: me, users: fireworksTestUsers, usage: `{` + fireworksTestMonth + `,` + short("2026-12-30T05:00:00Z") + `}`},
			[]QuotaWindow{{Name: "5 hours", Used: 100, Span: 5 * time.Hour}, month}},
		"another short window": {&fireworksFake{email: me, users: fireworksTestUsers, usage: `{` + short("2026-12-30T02:00:00Z") + `}`},
			[]QuotaWindow{{Name: "2 hours", Used: 100, Span: 2 * time.Hour}}},
		"a trial's month": {&fireworksFake{email: me, users: fireworksTestUsers, usage: `{"monthly":{"startTime":"2026-12-24T00:00:00Z","endTime":"2026-12-31T00:00:00Z","usedPercent":0},"rollingWindow":null}`},
			[]QuotaWindow{{Name: "Month", Span: 7 * day}}},
		"no start":                  {&fireworksFake{email: me, users: fireworksTestUsers, usage: `{"monthly":{"endTime":"2026-12-31T00:00:00Z","usedPercent":1}}`}, []QuotaWindow{{Name: "Month", Used: 1}}},
		"a start after its end":     {&fireworksFake{email: me, users: fireworksTestUsers, usage: `{"rollingWindow":{"startTime":"2027-01-02T00:00:00Z","endTime":"2026-12-31T00:00:00Z","usedPercent":-3}}`}, []QuotaWindow{{Name: "Allowance"}}},
		"a second short of 5 hours": {&fireworksFake{email: me, users: fireworksTestUsers, usage: `{` + short("2026-12-30T04:59:59.5Z") + `}`}, []QuotaWindow{{Name: "5 hours", Used: 100, Span: 5*time.Hour - 500*time.Millisecond}}},
		"nothing told":              {&fireworksFake{email: me, users: fireworksTestUsers, usage: `{"monthly":{}}`}, nil},
		"no plan, 403":              {&fireworksFake{email: me, users: fireworksTestUsers, status: 403}, nil},
		"no plan, 404":              {&fireworksFake{email: me, users: fireworksTestUsers, status: 404}, nil},
		"a service account":         {&fireworksFake{}, nil},
		"no user":                   {&fireworksFake{email: me, users: `{}`}, nil},
		"two users":                 {&fireworksFake{email: me, users: `{"users":[{"name":"accounts/acct-one/users/user-one"},{"name":"accounts/acct-one/users/user-two"}]}`, usage: `{` + fireworksTestMonth + `}`}, nil},
		"a user of another account": {&fireworksFake{email: me, users: `{"users":[{"name":"accounts/acct-two/users/user-one"}]}`, usage: `{` + fireworksTestMonth + `}`}, nil},
		"a quote in the email":      {&fireworksFake{email: `me" OR email!="@example.com`, users: fireworksTestUsers, usage: `{` + fireworksTestMonth + `}`}, []QuotaWindow{month}},
		"a user that is a path":     {&fireworksFake{email: me, users: `{"users":[{"name":"accounts/acct-one/users/../../acct-one/users/user-one"}]}`, usage: `{` + fireworksTestMonth + `}`}, nil},
		"overage active": {&fireworksFake{email: me, users: fireworksTestUsers, usage: `{` + fireworksTestMonth + `,"overageStatus":"OVERAGE_STATUS_ACTIVE"}`, plans: fireworksActivePlan, account: `{"organization":""}`, balance: fireworksUSDBalance("12", 340000000)},
			[]QuotaWindow{month, {Name: "Extra usage", Balance: &wallet, Unit: "USD", Aside: true}}},
		"overage active, zero": {&fireworksFake{email: me, users: fireworksTestUsers, usage: `{` + fireworksTestMonth + `,"overageStatus":"OVERAGE_STATUS_ACTIVE"}`, plans: fireworksActivePlan, account: `{"organization":""}`, balance: fireworksUSDBalance("0", 0)},
			[]QuotaWindow{month, {Name: "Extra usage", Balance: &none, Unit: "USD", Aside: true}}},
		"overage active, org": {&fireworksFake{email: me, users: fireworksTestUsers, usage: `{` + fireworksTestMonth + `,"overageStatus":"OVERAGE_STATUS_ACTIVE"}`, plans: fireworksActivePlan, account: `{"organization":"org"}`, balance: fireworksUSDBalance("99", 0)},
			[]QuotaWindow{month, {Name: "Extra usage", Display: "On", Text: true, Aside: true}}},
		"overage active, unreadable": {&fireworksFake{email: me, users: fireworksTestUsers, usage: `{` + fireworksTestMonth + `,"overageStatus":"OVERAGE_STATUS_ACTIVE"}`, plans: fireworksActivePlan, account: `{"organization":""}`, balanceStatus: 503},
			[]QuotaWindow{month, {Name: "Extra usage", Display: "On", Text: true, Aside: true}}},
		"overage off": {&fireworksFake{email: me, users: fireworksTestUsers, usage: `{` + fireworksTestMonth + `,"overageStatus":"OVERAGE_STATUS_DISABLED"}`},
			[]QuotaWindow{month, {Name: "Extra usage", Display: "Off", Text: true, Aside: true}}},
		"overage unknown": {&fireworksFake{email: me, users: fireworksTestUsers, usage: `{` + fireworksTestMonth + `,"overageStatus":"OVERAGE_STATUS_UNSPECIFIED"}`},
			[]QuotaWindow{month}},
	} {
		walletReqs := map[string][2]int{
			"month": {0, 0}, "overage active": {1, 1}, "overage active, zero": {1, 1},
			"overage active, org": {1, 0}, "overage active, unreadable": {1, 1}, "overage unknown": {0, 0},
		}
		t.Run(name, func(t *testing.T) {
			f := c.fake
			p := fireworksOn(t, f)
			cards := fireworksCards(t)
			if len(c.want) == 0 {
				if _, ws, err := nexusKeyWindows(context.Background(), p.Key); len(cards) != 0 || len(ws) != 0 || err != nil {
					t.Fatalf("cards %+v, windows %+v, error %v; want none", cards, ws, err)
				}
				return
			}
			if len(cards) != 1 || cards[0].Error != "" || len(cards[0].Windows) != len(c.want) {
				t.Fatalf("cards %+v; want one of %+v", cards, c.want)
			}
			if req, ok := walletReqs[name]; ok {
				if n := fireworksAsked(f, "/v1/accounts/acct-one"); n != req[0] {
					t.Fatalf("account asked %d; want %d: %v", n, req[0], f.asked)
				}
				if n := fireworksAsked(f, "/v1/accounts/acct-one/balance"); n != req[1] {
					t.Fatalf("balance asked %d; want %d: %v", n, req[1], f.asked)
				}
			}
			for i, w := range cards[0].Windows {
				want := c.want[i]
				// a wallet has no share to draw in Left over time
				if _, drawn := pointOf(w, time.Now(), time.Now()); drawn != (want.Name != "Extra usage") {
					t.Errorf("window %s: in Left over time %v", w.Name, drawn)
				}
				if want.Name == "Extra usage" {
					if want.Balance != nil && (w.Balance == nil || math.Abs(*w.Balance-*want.Balance) > 1e-9) {
						t.Errorf("extra usage %+v; want %v left", w, *want.Balance)
					}
					if w.Name != want.Name || w.Display != want.Display || w.Text != want.Text || (w.Balance == nil) != (want.Balance == nil) || w.Unit != want.Unit || !w.Aside || w.Used != 0 {
						t.Errorf("extra usage %+v; want %+v", w, want)
					}
					continue
				}
				if w.Name != want.Name || w.Used != want.Used || w.Span != want.Span || w.ResetsAt == nil || !w.Aside {
					t.Errorf("window %+v; want %+v, reset and aside", w, want)
				}
			}
			if a := keyAllowanceOf(p, cards[0].Windows, time.Now()); len(a) != 0 {
				t.Errorf("the plan's windows hold the key: %+v", a)
			}
			if c.want[len(c.want)-1].Name == "Extra usage" {
				extraCard := cards[0]
				extraCard.Windows = []QuotaWindow{cards[0].Windows[len(cards[0].Windows)-1]}
				if alerts := dueAlerts([]SubscriptionQuota{extraCard}, map[string]alertMark{}, 1, 0, time.Now()); len(alerts) != 0 {
					t.Errorf("Extra usage raised alerts: %+v", alerts)
				}
			}
		})
	}
}

// Whose a key is is asked once. A failure that passes keeps the card's
// windows, a refused key's card says so, and neither names anybody.
func TestFireworksPlanKept(t *testing.T) {
	f := &fireworksFake{email: "person@example.com", users: fireworksTestUsers, usage: `{` + fireworksTestMonth + `}`}
	p := fireworksOn(t, f)
	names := fireworksNames
	if cards := fireworksCards(t); len(cards) != 1 {
		t.Fatalf("cards %+v; want the plan's", cards)
	}
	// the plan's card and the wallet's are read at once, and may both ask
	first := fireworksAsked(f, "/verifyApiKey")
	address := "https://api.fireworks.ai/v1/accounts/acct-one/users/user-one/nexusPlanUsage"
	for _, c := range []struct {
		status int
		fail   error
		kept   int
	}{{status: 429, kept: 1}, {status: 503, kept: 1}, {status: 401},
		{fail: &url.Error{Op: "Get", URL: address, Err: errors.New("connection refused")}, kept: 1}} {
		f.set(func() { f.status, f.fail = c.status, c.fail })
		if _, _, err := nexusKeyWindows(context.Background(), p.Key); err == nil || names(err.Error()) {
			t.Errorf("%+v: error %v; want one that names nobody", c, err)
		}
		cards := fireworksCards(t)
		if len(cards) != 1 || len(cards[0].Windows) != c.kept || names(cards[0].User+cards[0].Balance+cards[0].Error+cards[0].ReadError) {
			t.Errorf("%+v: cards %+v; want the card with %d windows, naming nobody", c, cards, c.kept)
		}
	}
	if n := fireworksAsked(f, "/verifyApiKey"); n != first {
		t.Errorf("whose the key is asked %d times; want no more than the first %d", n, first)
	}
	filepath.WalkDir(os.Getenv("HOME"), func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if b, _ := os.ReadFile(path); names(string(b)) {
				t.Errorf("%s names the key's user", path)
			}
		}
		return nil
	})
}

// What the user set for the provider is its card, and a key on no plan
// still takes a balance typed by hand.
func TestFireworksOwnCard(t *testing.T) {
	f := &fireworksFake{email: "person@example.com", users: fireworksTestUsers, usage: `{` + fireworksTestMonth + `}`}
	p := fireworksOn(t, f)
	if _, ok := planQuotaSourceOf(p); !ok || !p.TakesOwnBalance() {
		t.Errorf("plan read %v, takes a typed balance %v; want both", ok, p.TakesOwnBalance())
	}
	group, balance, typed := p, p, p
	group.QuotaGroups = []QuotaGroup{{Name: "Mine", URL: "https://api.fireworks.ai/mine", Used: "$used", Limit: "50"}}
	balance.BalanceURL, balance.BalancePath = "https://api.fireworks.ai/balance", "$left"
	typed.KeyOwnBalances = map[string]OwnBalance{keyID(p.Key): {USD: 5, At: time.Now()}}
	for name, p := range map[string]Provider{"a quota group": group, "a Balance URL": balance, "a typed balance": typed} {
		if _, ok := planQuotaSourceOf(p); ok || keyWindowsOfPlan(p) {
			t.Errorf("%s: the plan is read too", name)
		}
	}
	if !typed.TakesOwnBalance() || balance.TakesOwnBalance() {
		t.Error("who takes a typed balance changed")
	}
	if fireworksBalanceKey(group) || fireworksBalanceKey(balance) || !fireworksBalanceKey(typed) {
		t.Error("the Fireworks wallet predicate changed")
	}
}

func TestFireworksPlanTier(t *testing.T) {
	for name, c := range map[string]struct {
		plans  string
		status int
		want   string
		ok     bool
	}{
		"active before pending": {`{"nexusPlans":[{"tier":"PRO","state":"PAST_DUE"},{"tier":"MAX","state":"ACTIVE"}]}`, 0, "Max", true},
		"canceling first":       {`{"nexusPlans":[{"tier":"PRO","state":"PAST_DUE"},{"tier":"MAX","state":"CANCELING"}]}`, 0, "Max", true},
		"only ended":            {`{"nexusPlans":[{"tier":"PRO","state":"ENDED"},{"tier":"MAX","state":"ENDED"}]}`, 0, "", true},
		"empty":                 {`{"nexusPlans":[]}`, 0, "", true},
		"lowercase":             {`{"nexusPlans":[{"tier":"teams","state":"CANCELING"}]}`, 0, "Teams", true},
		"no tier named":         {`{"nexusPlans":[{"state":"ACTIVE"}]}`, 0, "", false},
		"malformed":             {`{`, 0, "", false},
		"403":                   {``, 403, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fireworksFake{plans: c.plans, plansStatus: c.status}
			p := fireworksOn(t, f)
			tier, err := fireworksPlan(context.Background(), p.Key, "acct-one")
			if tier != c.want || (err == nil) != c.ok {
				t.Fatalf("plan %q %v; want %q, read %v", tier, err, c.want, c.ok)
			}
		})
	}
}

func TestFireworksPlanCache(t *testing.T) {
	f := &fireworksFake{plans: fireworksActivePlan}
	p := fireworksOn(t, f)
	if tier, err := fireworksPlan(context.Background(), p.Key, "acct-one"); tier != "Pro" || err != nil {
		t.Fatalf("first %q %v", tier, err)
	}
	if tier, err := fireworksPlan(context.Background(), p.Key, "acct-one"); tier != "Pro" || err != nil {
		t.Fatalf("cached %q %v", tier, err)
	}
	if n := fireworksAsked(f, "/v1/accounts/acct-one/nexusPlans"); n != 1 {
		t.Fatalf("plans asked %d; want once: %v", n, f.asked)
	}
	fireworksExpire(p.Key)
	f.set(func() { f.plansStatus = 503 })
	if tier, err := fireworksPlan(context.Background(), p.Key, "acct-one"); tier != "Pro" || err != nil {
		t.Fatalf("failed refresh %q %v; want the last tier, no error", tier, err)
	}
	if n := fireworksAsked(f, "/v1/accounts/acct-one/nexusPlans"); n != 2 {
		t.Fatalf("failed refresh asked %d; want 2: %v", n, f.asked)
	}
	f.set(func() { f.plansStatus, f.plans = 0, `{"nexusPlans":[{"tier":"MAX","state":"ACTIVE"}]}` })
	if tier, err := fireworksPlan(context.Background(), p.Key, "acct-one"); tier != "Max" || err != nil {
		t.Fatalf("retry %q %v; want Max", tier, err)
	}
}

func TestFireworksPaygPlanKeepsBalance(t *testing.T) {
	f := &fireworksFake{email: "person@example.com", users: fireworksTestUsers, plans: `{"nexusPlans":[]}`, status: 403, account: `{"organization":""}`, balance: fireworksUSDBalance("7", 0)}
	p := fireworksOn(t, f)
	if cards := fireworksCards(t); len(cards) != 1 || cards[0].Balance != "$7.00" {
		t.Fatalf("first cards %+v", cards)
	}
	fireworksExpire(p.Key)
	f.set(func() { f.plansStatus = 503 })
	ForgetBalances()
	if cards := fireworksCards(t); len(cards) != 1 || cards[0].Balance != "$7.00" {
		t.Fatalf("cards after plans 503 %+v", cards)
	}
}

func TestFireworksPaygBalanceKeepsLast(t *testing.T) {
	f := &fireworksFake{email: "person@example.com", users: fireworksTestUsers, plans: `{"nexusPlans":[]}`, status: 403, account: `{"organization":""}`, balance: fireworksUSDBalance("7", 0)}
	fireworksOn(t, f)
	if cards := fireworksCards(t); len(cards) != 1 || cards[0].Balance != "$7.00" {
		t.Fatalf("first cards %+v", cards)
	}
	f.set(func() { f.balanceStatus = 503 })
	ForgetBalances()
	if cards := fireworksCards(t); len(cards) != 1 || cards[0].Balance != "$7.00" {
		t.Fatalf("cards after balance 503 %+v", cards)
	}
}

func TestFireworksPaygBalance(t *testing.T) {
	base := func() *fireworksFake {
		return &fireworksFake{email: "person@example.com", users: fireworksTestUsers, plans: `{"nexusPlans":[]}`, status: 403, account: `{"organization":""}`, balance: fireworksUSDBalance("7", 0)}
	}
	for name, c := range map[string]struct {
		want    string
		wantErr bool
		set     func(*fireworksFake)
	}{
		"payg":            {want: "$7.00"},
		"service account": {want: "$5.00", set: func(f *fireworksFake) { f.email, f.users, f.balance = "", "", fireworksUSDBalance("5", 0) }},
		"org":             {set: func(f *fireworksFake) { f.account = `{"organization":"org"}` }},
		"blank org":       {want: "$7.00", set: func(f *fireworksFake) { f.account = `{"organization":" "}` }},
		"balance 404":     {set: func(f *fireworksFake) { f.balanceStatus = 404 }},
		"balance 503":     {wantErr: true, set: func(f *fireworksFake) { f.balanceStatus = 503 }},
		"balance bad":     {wantErr: true, set: func(f *fireworksFake) { f.balance = `{` }},
		"plans unknown":   {set: func(f *fireworksFake) { f.plansStatus = 404 }},
		"active plan":     {set: func(f *fireworksFake) { f.plans = fireworksActivePlan }},
	} {
		t.Run(name, func(t *testing.T) {
			f := base()
			if c.set != nil {
				c.set(f)
			}
			p := fireworksOn(t, f)
			cards := fireworksCards(t)
			amount, ok, err := Balance(context.Background(), p)
			if (err != nil) != c.wantErr || ok != (c.want != "" || c.wantErr) || amount != c.want {
				t.Fatalf("Balance %q %v %v; want %q (err %v)", amount, ok, err, c.want, c.wantErr)
			}
			if c.want == "" {
				if c.wantErr {
					if len(cards) != 1 || cards[0].Error == "" || cards[0].Balance != "" || fireworksNames(cards[0].Error) {
						t.Fatalf("cards %+v; want one error card naming nobody", cards)
					}
				} else if len(cards) != 0 {
					t.Fatalf("cards %+v; want none", cards)
				}
				return
			}
			if len(cards) != 1 || cards[0].Balance != c.want || len(cards[0].Windows) != 0 || cards[0].Error != "" {
				t.Fatalf("cards %+v; want balance %s", cards, c.want)
			}
			if fireworksNames(cards[0].User + cards[0].Balance + cards[0].Error + cards[0].ReadError) {
				t.Fatalf("card names someone: %+v", cards[0])
			}
		})
	}
}

func TestFireworksBalancePriority(t *testing.T) {
	f := &fireworksFake{email: "person@example.com", users: fireworksTestUsers, plans: `{"nexusPlans":[]}`, status: 403, account: `{"organization":""}`, balance: fireworksUSDBalance("7", 0)}
	p := fireworksOn(t, f)
	p.KeyOwnBalances = map[string]OwnBalance{keyID(p.Key): {USD: 5, At: time.Now()}}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	cards := fireworksCards(t)
	if len(cards) != 1 || cards[0].Estimate == nil || cards[0].Balance != "≈$5.00" {
		t.Fatalf("typed card %+v", cards)
	}
	if n := fireworksAsked(f, "/v1/accounts/acct-one/balance"); n != 0 {
		t.Fatalf("auto balance asked with typed balance: %v", f.asked)
	}

}

func TestFireworksMoney(t *testing.T) {
	for name, c := range map[string]struct {
		balance   string
		status    int
		want      string
		wantErr   bool
		noBalance bool
	}{
		"USD":            {balance: fireworksUSDBalance("12", 340000000), want: "$12.34"},
		"nanos only":     {balance: `{"money":{"currencyCode":"USD","nanos":-500000000}}`, want: "$-0.50"},
		"units only":     {balance: `{"money":{"currencyCode":"USD","units":"2"}}`, want: "$2.00"},
		"negative both":  {balance: fireworksUSDBalance("-1", -500000000), want: "$-1.50"},
		"CNY":            {balance: `{"money":{"currencyCode":"CNY","units":"1"}}`, want: "¥1.00"},
		"large nanos":    {balance: `{"money":{"currencyCode":"USD","nanos":1000000000}}`, want: "$1.00"},
		"units a number": {balance: `{"money":{"currencyCode":"USD","units":3}}`, want: "$3.00"},
		"nothing left":   {balance: `{"money":{"currencyCode":"USD"}}`, want: "$0.00"},
		"no money":       {balance: `{}`, wantErr: true},
		"empty money":    {balance: `{"money":{}}`, wantErr: true},
		"no currency":    {balance: `{"money":{"units":"3"}}`, wantErr: true},
		"infinite":       {balance: `{"money":{"currencyCode":"USD","units":"Infinity"}}`, wantErr: true},
		"bad units":      {balance: `{"money":{"currencyCode":"USD","units":"x"}}`, wantErr: true},
		"404":            {status: 404, wantErr: true, noBalance: true},
		"503":            {status: 503, wantErr: true},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fireworksFake{account: `{"organization":""}`, balance: c.balance, balanceStatus: c.status}
			p := fireworksOn(t, f)
			var left string
			n, currency, err := fireworksWallet(context.Background(), p.Key, "acct-one")
			if err == nil {
				left = money(currencySign(currency), n)
			}
			if (err != nil) != (c.wantErr || c.noBalance) || left != c.want || errors.Is(err, errNoBalance) != c.noBalance {
				t.Fatalf("wallet %q %v; want %q, error %v, noBalance %v", left, err, c.want, c.wantErr || c.noBalance, c.noBalance)
			}
		})
	}
}

// An id goes into the path of the next question, which goes with the key:
// one that isn't a single part of a path is asked nothing about.
func TestFireworksIDs(t *testing.T) {
	for name, c := range map[string]struct{ account, user string }{
		"a user that is a path":      {"acct-one", "../../acct-one/users/user-one"},
		"a user above it":            {"acct-one", ".."},
		"a user with a line's end":   {"acct-one", `user\none`},
		"no user":                    {"acct-one", ""},
		"an account that is a path":  {"acct-one/users/x", "user-one"},
		"an account above it":        {"..", "user-one"},
		"an account with a space in": {"acct one", "user-one"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fireworksFake{email: "person@example.com", accountID: "accounts/" + c.account, usage: `{` + fireworksTestMonth + `}`,
				users: `{"users":[{"name":"accounts/` + c.account + `/users/` + c.user + `"}]}`}
			p := fireworksOn(t, f)
			nexusKeyWindows(context.Background(), p.Key)
			want := []string{"/verifyApiKey"}
			if c.account == "acct-one" {
				want = append(want, "/v1/accounts/acct-one/users")
			}
			if !slices.Equal(f.asked, want) {
				t.Fatalf("asked %q; want %q", f.asked, want)
			}
		})
	}
}

// A key whose user isn't found is asked about again after a while, a key
// whose user is known never.
func TestFireworksOwnerAskedAgain(t *testing.T) {
	f := &fireworksFake{email: "person@example.com", users: `{}`, usage: `{` + fireworksTestMonth + `}`}
	p := fireworksOn(t, f)
	asked := func() int { return fireworksAsked(f, "/verifyApiKey") }
	expire := func() {
		h := sha256.Sum256([]byte(p.Key))
		v, _ := fireworksOwners.Load(h)
		if seen := v.(fireworksOwnerSeen); !seen.until.IsZero() {
			seen.until = time.Now().Add(-time.Second)
			fireworksOwners.Store(h, seen)
		}
	}
	if cards := fireworksCards(t); len(cards) != 0 {
		t.Fatalf("cards %+v; want none for a key whose user isn't told", cards)
	}
	f.set(func() { f.users = fireworksTestUsers })
	before := asked()
	if cards := fireworksCards(t); len(cards) != 0 || asked() != before {
		t.Fatalf("cards %+v, asked %d times; want none and %d", cards, asked(), before)
	}
	expire()
	if cards := fireworksCards(t); len(cards) != 1 || len(cards[0].Windows) != 1 {
		t.Fatalf("cards %+v; want the plan's once the user is told", cards)
	}
	before = asked()
	expire()
	if cards := fireworksCards(t); len(cards) != 1 || asked() != before {
		t.Fatalf("cards %+v, asked %d times; want one and %d", cards, asked(), before)
	}
}

// A pay-as-you-go key's card stays when, after a restart, whose the key is
// or which plan it is on can't be read; a key never read as one has no
// second card beside its plan's.
func TestFireworksWalletKeptUnread(t *testing.T) {
	forget := func(key string) {
		h := sha256.Sum256([]byte(key))
		fireworksOwners.Delete(h)
		fireworksTiers.Lock()
		delete(fireworksTiers.m, h)
		fireworksTiers.Unlock()
		ForgetBalances()
	}
	f := &fireworksFake{email: "person@example.com", users: fireworksTestUsers, plans: `{"nexusPlans":[]}`, status: 403, account: `{"organization":""}`, balance: fireworksUSDBalance("7", 0)}
	p := fireworksOn(t, f)
	f.set(func() { f.plansStatus = 503 })
	if cards := fireworksCards(t); len(cards) != 0 {
		t.Fatalf("cards %+v; want none for a key not known to be pay-as-you-go", cards)
	}
	f.set(func() { f.plansStatus = 0 })
	forget(p.Key)
	if cards := fireworksCards(t); len(cards) != 1 || cards[0].Balance != "$7.00" {
		t.Fatalf("cards %+v; want its wallet", cards)
	}
	for name, change := range map[string]func(){
		"the plan unread":     func() { f.plansStatus = 503 },
		"whose it is, unread": func() { f.verify = 503 },
	} {
		f.set(func() { f.plansStatus, f.verify = 0, 0; change() })
		forget(p.Key)
		cards := fireworksCards(t)
		if len(cards) != 1 || cards[0].Balance != "$7.00" || cards[0].AsOf == nil || fireworksNames(cards[0].Error+cards[0].ReadError) {
			t.Errorf("%s: cards %+v; want the $7.00 last read, as of then", name, cards)
		}
	}
}

// Two keys of one account read one wallet, told as shared rather than
// counted twice; a key with a balance typed by hand shows that, and the key
// beside it still its own.
func TestFireworksTwoKeys(t *testing.T) {
	f := &fireworksFake{email: "person@example.com", users: fireworksTestUsers, plans: `{"nexusPlans":[]}`, status: 403, account: `{"organization":""}`, balance: fireworksUSDBalance("7", 0)}
	p := fireworksOn(t, f)
	p.KeyName, p.Keys = "One", []KeyAccount{{Name: "Two", Key: "fw-two-" + t.Name()}}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	ForgetBalances()
	cards := fireworksCards(t)
	if len(cards) != 2 || cards[0].Balance != "$7.00" || cards[1].Balance != "$7.00" || cards[0].SharedBalance == "" || cards[0].SharedBalance != cards[1].SharedBalance {
		t.Fatalf("cards %+v; want the one wallet, shared", cards)
	}
	p.KeyOwnBalances = map[string]OwnBalance{keyID(p.Key): {USD: 5, At: time.Now()}}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	ForgetBalances()
	cards = fireworksCards(t)
	if len(cards) != 2 || cards[0].Balance != "≈$5.00" || cards[0].Estimate == nil || cards[1].Balance != "$7.00" || cards[1].SharedBalance != "" {
		t.Fatalf("cards %+v; want the typed balance, and the other key's wallet", cards)
	}
	// the other key on a plan: its windows beside the typed balance
	f.set(func() { f.plans, f.status, f.usage = fireworksActivePlan, 0, `{`+fireworksTestMonth+`}` })
	fireworksExpire(p.Keys[0].Key)
	ForgetBalances()
	cards = fireworksCards(t)
	var typed, plan int
	for _, q := range cards {
		if q.Balance == "≈$5.00" {
			typed++
		}
		if q.Plan == "Pro" && len(q.Windows) == 1 && q.Balance == "" {
			plan++
		}
	}
	if len(cards) != 2 || typed != 1 || plan != 1 {
		t.Fatalf("cards %+v; want the typed balance and the other key's plan", cards)
	}
}

// Auto-detect off is a wallet not looked for, and the editor offers to turn
// it on again, and a Balance URL of the user's own.
func TestFireworksAutoDetectOff(t *testing.T) {
	f := &fireworksFake{email: "person@example.com", users: fireworksTestUsers, plans: `{"nexusPlans":[]}`, status: 403, account: `{"organization":""}`, balance: fireworksUSDBalance("7", 0)}
	p := fireworksOn(t, f)
	p.Preset, p.NoBalanceProbe = "fireworks", true
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	ForgetBalances()
	if cards := fireworksCards(t); len(cards) != 0 || fireworksAsked(f, "/v1/accounts/acct-one/balance") != 0 {
		t.Fatalf("cards %+v, asked %v; want none, not asked", cards, f.asked)
	}
	for _, off := range []bool{true, false} {
		p.NoBalanceProbe = off
		if on, undetected := BalanceProbeState(p); !on || undetected || !TakesBalanceQuery(p) {
			t.Errorf("off %v: offered %v, undetected %v, takes a query %v; want offered, and taken", off, on, undetected, TakesBalanceQuery(p))
		}
	}
}
