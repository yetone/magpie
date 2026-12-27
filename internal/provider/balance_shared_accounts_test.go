package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agentenv"
)

// walletRelay is a relay as the reporters of #4413 have one: several keys,
// each drawing on an account, whose balance every key's query tells.
type walletRelay struct {
	home  string
	mu    sync.Mutex
	of    map[string]string  // the account of each key
	holds map[string]float64 // what each account has left
	less  map[string]float64 // what a call made just before a key's reading took
	down  map[string]bool    // keys the relay answers with an error
	reply func(account string, left float64) string
}

func (r *walletRelay) set(change func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	change()
}

// newWalletRelay is the relay with its provider saved, a key named as each of
// keys ("k1=account"), its balance asked at end with field.
func newWalletRelay(t *testing.T, end, field string, keys []string, reply func(account string, left float64) string) *walletRelay {
	t.Helper()
	isolate(t)
	r := &walletRelay{home: t.TempDir(), of: map[string]string{}, holds: map[string]float64{}, less: map[string]float64{}, down: map[string]bool{}, reply: reply}
	t.Setenv("HOME", r.home)
	t.Setenv("USERPROFILE", r.home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(r.home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(r.home, ".cache"))
	t.Setenv("PATH", r.home)
	for _, v := range agentenv.Vars {
		t.Setenv(v, "")
	}
	ForgetBalances()
	t.Cleanup(ForgetBalances)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		key := strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")
		key = strings.TrimPrefix(strings.TrimPrefix(key, "sk-"), "tok-")
		r.mu.Lock()
		defer r.mu.Unlock()
		account, ok := r.of[key]
		switch {
		case !ok || req.URL.Path != end:
			w.WriteHeader(http.StatusNotFound)
		case r.down[key]:
			w.WriteHeader(http.StatusBadGateway)
		default:
			w.Write([]byte(r.reply(account, r.holds[account]-r.less[key])))
		}
	}))
	t.Cleanup(srv.Close)
	p := Provider{ID: "relay", Name: "Relay", Chat: srv.URL + "/v1", BalanceURL: srv.URL + end, BalancePath: field}
	for i, k := range keys {
		name, account, _ := strings.Cut(k, "=")
		r.of[name] = account
		if i == 0 {
			p.Key, p.KeyName = "sk-"+name, name
		} else {
			p.Keys = append(p.Keys, KeyAccount{Name: name, Key: "sk-" + name})
		}
	}
	if strings.HasSuffix(end, newAPIUserSelf) {
		// asked with each key's own account token, "tok-<key>"
		p.KeyBalanceAuth = map[string]KeyBalanceAuth{}
		for name := range r.of {
			p.KeyBalanceAuth[KeyID("sk-"+name)] = KeyBalanceAuth{Token: "tok-" + name, User: "7"}
		}
	}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	return r
}

// read is the cards of a reading made an hour after the last, a word each:
// "k2=k1" a key told on k1's card, "k2?" one that may be of another's
// account, "k2" one on its own, "(kept)" after one not read this time.
func (r *walletRelay) read() string {
	balanceHistMu.Lock()
	aged := balanceHist{}
	for k, pts := range balanceHistShared() {
		for _, p := range pts {
			aged[k] = append(aged[k], BalancePoint{At: p.At.Add(-time.Hour), Amount: p.Amount})
		}
	}
	writeBalanceHist(aged)
	balanceHistMu.Unlock()
	ForgetBalances()
	var out []string
	for _, q := range KeyBalances(context.Background()) {
		s := q.User
		if q.SharedBalance != "" {
			s += "=" + q.SharedBalance
		}
		if q.MaybeShared {
			s += "?"
		}
		if q.AsOf != nil {
			s += "(kept)"
		}
		if q.Balance == "" {
			s += "(" + q.Error + ")"
		}
		out = append(out, s)
	}
	return strings.Join(out, " ")
}

// The reporters' keys (#4413) weren't folded for three reasons, each here:
// the relay's reply says nothing of whose the balance is (a /v1/usage with
// no "mode", a user_quota field typed, a query of the relay's own), so it
// was taken for the key's own and never compared; a call made between two
// keys' readings, or a reading that failed, left their last changes unlike,
// and the keys fell apart again; and nothing was said of keys that hadn't
// moved yet, whose balances were added up.
func TestRelayKeysShareTheirAccountsBalance(t *testing.T) {
	usage := func(_ string, left float64) string {
		return fmt.Sprintf(`{"isValid":true,"planName":"钱包余额","remaining":%.6f,"unit":"USD","balance":%.6f}`, left, left)
	}
	for _, c := range []struct {
		name, end, field string
		reply            func(string, float64) string
	}{
		{"sub2api's, no mode told (QingLong-C, tianhuanyun)", "/v1/usage", "", usage},
		{"sub2api's, unrestricted (mimi)", "/v1/usage", "", func(a string, left float64) string {
			return strings.Replace(usage(a, left), "{", `{"mode":"unrestricted",`, 1)
		}},
		{"new-api's user_quota, typed (WangHunter)", "/api/usage/token", "$data.user_quota.total_available / 500000", func(_ string, left float64) string {
			return fmt.Sprintf(`{"code":true,"data":{"object":"token_usage","total_available":%d,"unlimited_quota":true,"user_quota":{"total_available":%d}}}`, int(1e6), int(left*500000+0.5))
		}},
		{"a relay's own query (JJasonSun)", "/me/wallet", "$wallet.left", func(_ string, left float64) string {
			return fmt.Sprintf(`{"wallet":{"left":"%.6f"}}`, left)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			// three keys of one account; another account holds as much
			r := newWalletRelay(t, c.end, c.field, []string{"k1=mine", "k2=mine", "k3=mine", "k4=else"}, c.reply)
			r.holds["mine"], r.holds["else"] = 14.741628, 14.741628
			want := func(when, cards string) {
				t.Helper()
				if got := r.read(); got != cards {
					t.Errorf("%s:\n%s\nwant\n%s", when, got, cards)
				}
			}
			want("the first reading", "k1? k2? k3? k4?")
			want("nothing used", "k1? k2? k3? k4?")
			r.holds["mine"] = 14.422856
			want("once the account was used", "k1=k1 k2=k1 k3=k1 k4")
			want("at rest", "k1=k1 k2=k1 k3=k1 k4")
			r.set(func() { r.less["k2"] = 0.017304 })
			want("a call made between two keys' readings", "k1=k1 k2=k1 k3=k1 k4")
			r.set(func() { r.less = map[string]float64{}; r.holds["mine"] = 14.401112 })
			want("the call in every reading", "k1=k1 k2=k1 k3=k1 k4")
			r.set(func() { r.down["k3"] = true; r.holds["mine"] = 13.870004 })
			want("a reading that failed", "k1=k1 k2=k1 k3=k1(kept) k4")
			r.set(func() { r.down = map[string]bool{} })
			want("read again", "k1=k1 k2=k1 k3=k1 k4")
			r.set(func() { r.holds["mine"] = 33.870004 })
			want("topped up", "k1=k1 k2=k1 k3=k1 k4")
			r.set(func() { r.of["k2"] = "else" })
			want("a key replaced by another account's", "k1=k1 k2 k3=k1 k4")
		})
	}
}

// Two accounts that merely show the same amount are never one: with the
// same grant, with one small request sent through each at once, or the
// same few; they are said to be two once they were seen different, though
// they show the same again.
func TestAccountsOfOneAmountStayApart(t *testing.T) {
	r := newWalletRelay(t, "/v1/usage", "", []string{"k1=a", "k2=b"}, func(_ string, left float64) string {
		return fmt.Sprintf(`{"mode":"unrestricted","planName":"钱包余额","remaining":%.6f,"unit":"USD","balance":%.6f}`, left, left)
	})
	want := func(when string, a, b float64, cards string) {
		t.Helper()
		r.set(func() { r.holds["a"], r.holds["b"] = a, b })
		if got := r.read(); got != cards {
			t.Errorf("%s:\n%s\nwant\n%s", when, got, cards)
		}
	}
	want("the same grant", 5, 5, "k1? k2?")
	want("a key check through both", 4.999683, 4.999683, "k1? k2?")
	want("a request of a cent through both", 4.99, 4.99, "k1? k2?")
	want("another", 4.98, 4.98, "k1? k2?")
	want("two more", 4.96, 4.96, "k1? k2?")
	want("one of them used", 3.11, 4.96, "k1 k2")
	want("at rest", 3.11, 4.96, "k1 k2")
	want("the other as much", 3.11, 3.11, "k1 k2")
	want("both used up", 0, 0, "k1 k2")
	want("both given $5 again", 5, 5, "k1 k2")
}

// An account the reply names goes before all that: two of them with one
// amount are two at once, one is one at the first reading where the reply
// is the account's own, and its id is nowhere: not on the cards, nor in a
// file magpie keeps.
func TestRepliesNameTheAccount(t *testing.T) {
	ids := map[string]int{"a": 918273645, "b": 564738291}
	r := newWalletRelay(t, "/api/user/self", "", []string{"k1=a", "k2=a", "k3=b"}, func(a string, left float64) string {
		return fmt.Sprintf(`{"success":true,"data":{"id":%d,"username":"u%d","quota":%d}}`, ids[a], ids[a], int(left*500000))
	})
	r.holds["a"], r.holds["b"] = 5, 5
	if got := r.read(); got != "k1=k1 k2=k1 k3" {
		t.Errorf("new-api's account query: %s", got)
	}
	told, err := json.Marshal(KeyBalances(context.Background()))
	if err != nil {
		t.Fatal(err)
	}
	hash := ""
	for _, q := range KeyBalances(context.Background()) {
		if q.User == "k1" {
			hash = q.whose.account
		}
	}
	if hash == "" || strings.Contains(hash, "918273645") {
		t.Fatalf("the account's id is kept as %q", hash)
	}
	files := map[string][]byte{"the cards": told}
	_ = filepath.WalkDir(r.home, func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			files[path], _ = os.ReadFile(path)
		}
		return nil
	})
	for name, b := range files {
		if bytes.Contains(b, []byte("918273645")) || bytes.Contains(b, []byte(hash)) {
			t.Errorf("%s tell the account's id", name)
		}
	}

	// a user named in a reply that may be of the key: two are two at once,
	// one is not enough to fold what may be each key's own
	r = newWalletRelay(t, "/key", "$data.left", []string{"k1=a", "k2=a", "k3=b"}, func(a string, left float64) string {
		return fmt.Sprintf(`{"data":{"id":1,"user_id":%d,"left":%.6f}}`, ids[a], left)
	})
	r.holds["a"], r.holds["b"] = 5, 5
	if got := r.read(); got != "k1? k2? k3" {
		t.Errorf("a reply with a user_id: %s", got)
	}
}

// What a query told is the key's own quota is one key's, however alike two
// read and moved: never folded, and no doubt either, so they are added up.
func TestKeysOwnQuotasAreNeverShared(t *testing.T) {
	for _, c := range []struct{ name, end, field, reply string }{
		{"new-api's", "/api/usage/token", "", `{"data":{"total_available":%d,"unlimited_quota":false,"user_quota":{"total_available":9000000}}}`},
		{"new-api's, typed", "/api/usage/token", "$data.total_available / 500000", `{"data":{"total_available":%d}}`},
		{"sub2api's quota_limited", "/v1/usage", "$remaining / 500000", `{"mode":"quota_limited","quota":{"limit":20,"unit":"USD"},"remaining":%d,"unit":"USD"}`},
	} {
		r := newWalletRelay(t, c.end, c.field, []string{"k1=a", "k2=a"}, func(_ string, left float64) string {
			return fmt.Sprintf(c.reply, int(left*500000+0.5))
		})
		for _, left := range []float64{8.803412, 8.391278, 7.120046} {
			r.holds["a"] = left
			if got := r.read(); got != "k1 k2" {
				t.Errorf("%s at %v: %s", c.name, left, got)
			}
		}
	}
	// AiHubMix's for a key, and new-api's account in a key's own query
	body := []byte(`{"data":{"total_available":1,"unlimited_quota":true,"user_quota":{"total_available":4195639}}}`)
	if !balanceKeysOwn(Provider{}, balanceSource{url: aiHubMixKeyRemain}, []byte(`{"total_usage":-1}`)) {
		t.Error("AiHubMix's query for a key isn't taken as the key's own")
	}
	if balanceKeysOwn(Provider{BalanceURL: "https://relay.example/api/usage/token"}, balanceSource{url: "https://relay.example/api/usage/token"}, body) {
		t.Error("the account's quota in an unlimited key's reply is taken as the key's own")
	}
}

// balancesKin over histories: made at t0 and each an hour after the one
// before, unless a time is given.
func TestBalancesKin(t *testing.T) {
	t0 := time.Date(2026, 10, 28, 8, 0, 0, 0, time.UTC)
	pts := func(at time.Time, amounts ...float64) []BalancePoint {
		var out []BalancePoint
		for i, a := range amounts {
			out = append(out, BalancePoint{At: at.Add(time.Duration(i) * time.Hour), Amount: a})
		}
		return out
	}
	soon := t0.Add(3 * time.Second)
	for _, c := range []struct {
		name string
		a, b []BalancePoint
		want balanceKin
	}{
		{"nothing", nil, nil, kinUnknown},
		{"one point each", pts(t0, 8.391277), pts(soon, 8.391277), kinUnknown},
		{"never moved", pts(t0, 8.391277, 8.391277), pts(soon, 8.391277, 8.391277), kinUnknown},
		{"moved together", pts(t0, 8.803412, 8.391277), pts(soon, 8.803412, 8.391277), kinSame},
		{"a key added later", pts(t0, 9.1, 8.803412, 8.391277), pts(t0.Add(time.Hour), 8.803412, 8.391277), kinSame},
		{"in cents, one small step", pts(t0, 5, 4.99), pts(soon, 5, 4.99), kinUnknown},
		{"in cents, an odd step", pts(t0, 8.80, 5.43), pts(soon, 8.80, 5.43), kinSame},
		{"in cents, some steps", pts(t0, 8.80, 8.39, 7.72), pts(soon, 8.80, 8.39, 7.72), kinSame},
		{"the same price again and again", pts(t0, 5, 4.98, 4.96, 4.94, 4.92, 4.90, 4.88, 4.86, 4.84, 4.82, 4.80), pts(soon, 5, 4.98, 4.96, 4.94, 4.92, 4.90, 4.88, 4.86, 4.84, 4.82, 4.80), kinUnknown},
		{"used up alike", pts(t0, 5, 0), pts(soon, 5, 0), kinUnknown},
		{"topped up alike", pts(t0, 0, 10, 0, 25), pts(soon, 0, 10, 0, 25), kinUnknown},
		{"used up an odd amount alike", pts(t0, 8.803412, 0), pts(soon, 8.803412, 0), kinUnknown},
		{"one reading missed", pts(t0, 8.803412, 8.391277, 8.114002), []BalancePoint{{At: soon, Amount: 8.803412}, {At: soon.Add(2 * time.Hour), Amount: 8.114002}}, kinSame},
		{"a call between the readings", pts(t0, 8.803412, 8.391277, 8.114002, 8.114002), pts(soon, 8.803412, 8.391277, 8.112001, 8.112001), kinApart},
		{"a call between the last readings", pts(t0, 8.803412, 8.391277, 8.114002), pts(soon, 8.803412, 8.391277, 8.112001), kinSame},
		{"another account at rest", pts(t0, 8.803412, 8.391277, 8.114002), pts(soon, 8.391277, 8.391277, 8.391277), kinUnknown},
		{"another account at rest, both read again", pts(t0, 8.803412, 8.391277, 8.114002, 8.114002), pts(soon, 8.391277, 8.391277, 8.391277, 8.391277), kinApart},
		{"never the same", pts(t0, 9, 8, 7), pts(soon, 3, 2, 1), kinApart},
		{"a key moved to the account", pts(t0, 8.803412, 8.803412, 8.391277, 8.114002), pts(soon, 2, 2, 8.391277, 8.114002), kinSame},
		{"apart for minutes only", pts(t0, 8.803412, 8.391277),
			[]BalancePoint{{At: soon, Amount: 8.803412}, {At: t0.Add(50 * time.Minute), Amount: 8.391277}, {At: t0.Add(time.Hour), Amount: 8.391277}}, kinSame},
	} {
		if got := balancesKin(c.a, c.b); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
		if got := balancesKin(c.b, c.a); got != c.want {
			t.Errorf("%s, the other way round: %v, want %v", c.name, got, c.want)
		}
	}
}

// One account's keys are one line, with the balance as last read: never one
// kept from before while another was read now. The Usage page folds its
// cards the same way (usage-shared-balance.test.cjs).
func TestFoldSharedTellsTheLatestReading(t *testing.T) {
	now := time.Now()
	ago := func(d time.Duration) *time.Time { at := now.Add(-d); return &at }
	card := func(user, balance, shared string, asOf, readAt *time.Time) SubscriptionQuota {
		return SubscriptionQuota{Provider: "site", User: user, Balance: balance, SharedBalance: shared, AsOf: asOf, ReadAt: readAt}
	}
	cards := []SubscriptionQuota{
		card("k1", "$8.80", "k1", ago(time.Hour), ago(time.Hour)),
		card("k2", "$8.41", "k1", nil, ago(5*time.Second)),
		card("other", "$8.39", "", nil, ago(0)),
		card("k3", "$8.39", "k1", nil, ago(time.Second)),
	}
	got, more := FoldShared(cards)
	if len(got) != 2 || got[0].User != "k1" || got[0].Balance != "$8.39" || got[0].AsOf != nil || got[1].User != "other" || more[0] != 2 || more[1] != 0 {
		t.Fatalf("%+v %v", got, more)
	}
	if cards[0].Balance != "$8.80" {
		t.Fatal("the cards given were changed")
	}
	report, more := FoldSharedReport(quotaReport(nil, nil, cards, now))
	if len(report) != 2 || report[0].Balance != "$8.39" || report[0].AsOf != nil || more[0] != 2 {
		t.Fatalf("the report: %+v %v", report, more)
	}

	// a balance alert tells the account once, and not again as another key
	// is the first to be read
	marks := map[string]alertMark{}
	if a := dueAlerts(cards, marks, 80, 8.5, now); len(a) != 2 || a[0].User != "k1" || a[0].Balance != "$8.39" {
		t.Fatalf("the alerts: %+v", a)
	}
	cards[0].AsOf, cards[0].ReadAt = nil, ago(0)
	cards[0].Balance = "$8.38"
	if a := dueAlerts(cards, marks, 80, 8.5, now); len(a) != 0 {
		t.Fatalf("alerted again: %+v", a)
	}
	// none of them read now: nothing new is known, and nothing forgotten
	for i := range cards {
		cards[i].AsOf = ago(time.Hour)
	}
	if a := dueAlerts(cards, marks, 80, 8.5, now.Add(2*alertKeep)); len(a) != 0 || len(marks) != 2 {
		t.Fatalf("kept readings: %+v, %v", a, marks)
	}
}

// Balances kept in cents, then with their fractions, a third of a cent up:
// no top-up, so the day it runs out on is still told from every reading.
func TestTrendAcrossTheFirstExactReading(t *testing.T) {
	now := time.Date(2026, 12, 27, 8, 0, 0, 0, time.UTC)
	var pts []BalancePoint
	for i, n := range []float64{5, 4.8, 4.6, 4.4, 4.2, 4.203115, 4.151207} {
		pts = append(pts, BalancePoint{At: now.Add(time.Duration(i-6) * 12 * time.Hour), Amount: n})
	}
	tr := balanceTrend(pts, now)
	if tr == nil || tr.RunsOut == nil || tr.FitFrom == nil || !tr.FitFrom.Equal(pts[0].At) {
		t.Fatalf("%+v", tr)
	}
	if up := balanceFitReadings([]BalancePoint{{Amount: 5}, {Amount: 4}, {Amount: 4.01}}); len(up) != 1 {
		t.Fatalf("a cent more is a top-up: %v", up)
	}
}
