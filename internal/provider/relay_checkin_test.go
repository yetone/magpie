package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// fakeNewAPICheckin is a new-api relay's check-in as its
// controller/checkin.go answers it: GET /api/user/checkin says whether the
// check-in is on and the account is in today, POST presses it (behind
// Turnstile where the relay turned it on), both to the account's access
// token with its user id in New-Api-User. Each account (by its token)
// answers as want says: "claim" pays 250000 quota ($0.50) once, then says
// it is in; "in" is in already; "off" has the check-in turned off;
// "turnstile" wants the captcha; "already" says so to the press;
// "scope" is a token without wallet:write. It counts each POST by token.
func fakeNewAPICheckin(t *testing.T, want map[string]string) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var asked []string
	in := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, user := r.Header.Get("Authorization"), r.Header.Get("New-Api-User")
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, r.Method+" "+r.URL.Path+" "+auth+" "+user)
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/api/user/self" {
			w.Write([]byte(`{"success":true,"data":{"id":1,"quota":1500000}}`))
			return
		}
		if r.URL.Path != "/api/user/checkin" {
			http.NotFound(w, r)
			return
		}
		if user == "" {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"success":false,"message":"无权进行此操作，未提供 New-Api-User"}`))
			return
		}
		mode, ok := want[auth]
		if !ok {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"success":false,"message":"无权进行此操作，access token 无效"}`))
			return
		}
		if mode == "scope" && r.Method == http.MethodPost {
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"success":false,"message":"access token scope denied: wallet:write required","code":"ACCESS_TOKEN_SCOPE_DENIED"}`))
			return
		}
		if r.Method == http.MethodGet {
			enabled := mode != "off"
			today := mode == "in" || in[auth]
			w.Write([]byte(`{"success":true,"message":"","data":{"enabled":` + map[bool]string{true: "true", false: "false"}[enabled] +
				`,"min_quota":100000,"max_quota":500000,"stats":{"checked_in_today":` + map[bool]string{true: "true", false: "false"}[today] + `,"total_checkins":3}}}`))
			return
		}
		switch {
		case mode == "turnstile":
			w.Write([]byte(`{"success":false,"message":"Turnstile token 为空"}`))
		case mode == "already" || in[auth]:
			w.Write([]byte(`{"success":false,"message":"Already checked in today"}`))
		case mode == "off":
			w.Write([]byte(`{"success":false,"message":"Check-in feature is not enabled"}`))
		default:
			in[auth] = true
			w.Write([]byte(`{"success":true,"message":"签到成功","data":{"quota_awarded":250000,"checkin_date":"2026-12-05"}}`))
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := asked
		asked = nil
		return out
	}
}

// dsl_492 on X: a New API relay's 签到, pressed with the access token and
// user id magpie keeps for the account's balance, said as the relay
// answers it: paid, in already, off at the relay, a captcha only the user
// can answer, a token that can't press it, a relay with no check-in.
func TestRelayCheckinOutcomes(t *testing.T) {
	probeSandbox(t)
	srv, asked := fakeNewAPICheckin(t, map[string]string{"tok-claim": "claim", "tok-in": "in", "tok-off": "off", "tok-ts": "turnstile", "tok-al": "already", "tok-scope": "scope"})
	for _, tc := range []struct {
		token, user, outcome, msg string
		credit                    float64
		posts                     int
	}{
		{"tok-claim", "7", CheckinClaimed, "", 0.5, 1},
		{"tok-in", "7", CheckinDone, "", 0, 0},
		{"tok-off", "7", CheckinInactive, "turned off", 0, 0},
		{"tok-ts", "7", CheckinCaptcha, "Turnstile", 0, 1},
		{"tok-al", "7", CheckinDone, "", 0, 1},
		{"tok-scope", "7", CheckinFailed, "wallet:write", 0, 1},
		// a token the relay doesn't know, and no user id: said as it is
		{"tok-nobody", "7", CheckinFailed, "401", 0, 0},
		{"tok-claim", "", CheckinFailed, "user ID", 0, 0},
	} {
		t.Run(tc.token+"/"+tc.user, func(t *testing.T) {
			q := Provider{ID: "relay", Chat: srv.URL + "/v1", Key: "sk-x", BalanceURL: srv.URL + "/api/user/self", BalanceToken: tc.token}
			if tc.user != "" {
				q.Headers = map[string]string{"New-Api-User": tc.user}
			}
			u := relayCheckinURL(q)
			if u != srv.URL+"/api/user/checkin" {
				t.Fatalf("check-in URL %q", u)
			}
			r := relayCheckin(context.Background(), q, u)
			if r.Outcome != tc.outcome || !strings.Contains(r.Msg, tc.msg) || r.Credit != tc.credit {
				t.Fatalf("got %+v, want %s %q +%g", r, tc.outcome, tc.msg, tc.credit)
			}
			posts := 0
			for _, a := range asked() {
				// the token as new-api takes an access token (bare), the
				// user id beside it, never the API key
				if !strings.HasSuffix(a, " "+tc.token+" "+tc.user) {
					t.Fatalf("asked %q, want the token %s and user %q", a, tc.token, tc.user)
				}
				if strings.HasPrefix(a, "POST ") {
					posts++
				}
			}
			if posts != tc.posts {
				t.Fatalf("pressed %d times, want %d", posts, tc.posts)
			}
		})
	}

	// a site that isn't new-api, or one too old to check in: no check-in
	// there, never a failure asked again all day
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/user/checkin" {
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<!doctype html><title>relay</title>"))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(page.Close)
	missing := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(missing.Close)
	for _, base := range []string{page.URL, missing.URL} {
		q := Provider{ID: "relay", Key: "sk-x", BalanceURL: base + "/api/user/self", BalanceToken: "tok", Headers: map[string]string{"New-Api-User": "1"}}
		if r := relayCheckin(context.Background(), q, relayCheckinURL(q)); r.Outcome != CheckinInactive || !strings.Contains(r.Msg, "no daily check-in") {
			t.Fatalf("%s: %+v", base, r)
		}
	}
}

// Which accounts a relay's check-in reaches: one asked with an access
// token at a new-api balance query, each account of a provider whose keys
// carry their own, none asked with the key alone or at another panel.
func TestRelayCheckinAccounts(t *testing.T) {
	probeSandbox(t)
	base := "https://relay.example"
	for _, tc := range []struct {
		name string
		p    Provider
		want []string // key|user|URL
	}{
		{"the account's token", Provider{ID: "r", Key: "sk-1", BalanceURL: base + "/api/user/self", BalanceToken: "tok", Headers: map[string]string{"New-Api-User": "12"}},
			[]string{"r|12||" + base + "/api/user/checkin"}},
		{"the user id typed as a header's name", Provider{ID: "r", Key: "sk-1", BalanceURL: base + "/api/user/self/", BalanceToken: "tok", Headers: map[string]string{"12": ""}},
			[]string{"r|12||" + base + "/api/user/checkin"}},
		{"a key query, with a token beside it", Provider{ID: "r", Key: "sk-1", BalanceURL: base + "/sub/api/usage/token", BalanceToken: "tok", Headers: map[string]string{"New-Api-User": "12"}},
			[]string{"r|12||" + base + "/sub/api/user/checkin"}},
		{"no token", Provider{ID: "r", Key: "sk-1", BalanceURL: base + "/api/user/self", Headers: map[string]string{"New-Api-User": "12"}}, nil},
		{"the key pasted as the token", Provider{ID: "r", Key: "sk-1", BalanceURL: base + "/api/user/self", BalanceToken: "Bearer sk-1"}, nil},
		{"a sub2api panel", Provider{ID: "r", Key: "sk-1", BalanceURL: base + "/api/v1/user/profile", BalanceToken: "eyJa.b.c"}, nil},
		{"switched off", Provider{ID: "r", Key: "sk-1", Off: true, BalanceURL: base + "/api/user/self", BalanceToken: "tok"}, nil},
		{"keys of two accounts", Provider{ID: "r", Key: "sk-a1", KeyName: "A1", Keys: []KeyAccount{{Name: "B1", Key: "sk-b1"}}, BalanceURL: base + "/api/user/self", BalanceToken: "tok-a", Headers: map[string]string{"New-Api-User": "1"},
			KeyBalanceAuth: map[string]KeyBalanceAuth{keyID("sk-b1"): {Token: "tok-b", User: "2"}}},
			[]string{"r|1|A1|" + base + "/api/user/checkin", "r|2|B1|" + base + "/api/user/checkin"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, a := range relayCheckinAccounts(tc.p) {
				got = append(got, a.key+"|"+a.User+"|"+a.u)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
	// a token without a user id is told apart by its fingerprint, never
	// written as it is
	as := relayCheckinAccounts(Provider{ID: "r", Key: "sk-1", BalanceURL: base + "/api/user/self", BalanceToken: "tok-secret"})
	if len(as) != 1 || strings.Contains(as[0].key, "tok-secret") || !strings.HasPrefix(as[0].key, "r|t") {
		t.Fatalf("accounts %+v", as)
	}
}

// The daily loop presses a relay's check-in only once the user turned it
// on for that provider, once a Beijing day, from the provider's own time
// of day when one is set; the card and Settings say what came of it, and
// the file never holds the token.
func TestRelayCheckinRunsDaily(t *testing.T) {
	probeSandbox(t)
	srv, asked := fakeNewAPICheckin(t, map[string]string{"tok-a": "claim"})
	if err := Save(Provider{ID: "relay", Name: "Relay", Chat: srv.URL + "/v1", Key: "sk-a1",
		Headers: map[string]string{"New-Api-User": "1"}, BalanceURL: srv.URL + "/api/user/self", BalanceToken: "tok-a"}); err != nil {
		t.Fatal(err)
	}
	// a relay asked with the key alone is no check-in's
	if err := Save(Provider{ID: "plain", Name: "Plain", Chat: srv.URL + "/v1", Key: "sk-p"}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 5, 8, 0, 0, 0, beijing)
	loop := relayLoop(func() time.Time { return now })
	ctx := context.Background()

	// off, as it is until the user turns it on: nothing asked, the card
	// says nothing of a check-in
	if rs := loop.checkinNow(ctx, false); len(rs) != 0 {
		t.Fatalf("off, the loop asked: %+v", rs)
	}
	if got := asked(); len(got) != 0 {
		t.Fatalf("off, the relay was asked %q", got)
	}
	if qs := WithCheckins([]SubscriptionQuota{{Provider: "relay"}}); qs[0].Checkins {
		t.Fatalf("off, the card is marked: %+v", qs[0])
	}
	rc := RelayCheckins()
	if len(rc) != 1 || rc[0].ID != "relay" || rc[0].On {
		t.Fatalf("Settings' relays: %+v", rc)
	}

	if err := SetRelayCheckin("relay", true); err != nil {
		t.Fatal(err)
	}
	// its own time, 21:00 in Beijing; every vendor's stays as the day turns
	if err := SetCheckinAt(relayCheckinBy("relay"), "21:00", "Asia/Shanghai"); err != nil {
		t.Fatal(err)
	}
	if s := settings.Load(); s.CheckinAt != "" || s.CheckinAtOf["relay:relay"] != "21:00" {
		t.Fatalf("settings: %q %v", s.CheckinAt, s.CheckinAtOf)
	}
	if g := nextCheckinGate(loop, now); !g.Equal(time.Date(2026, 12, 5, 21, 0, 0, 0, beijing)) {
		t.Fatalf("the loop wakes at %v", g)
	}
	if rs := loop.checkinNow(ctx, false); len(rs) != 0 || len(asked()) != 0 {
		t.Fatalf("at 08:00 the loop asked for 21:00: %+v", rs)
	}
	now = time.Date(2026, 12, 5, 21, 0, 0, 0, beijing)
	rs := loop.checkinNow(ctx, false)
	if len(rs) != 1 || rs[0].Outcome != CheckinClaimed || rs[0].Credit != 0.5 || !rs[0].Asked || rs[0].By != "relay:relay" || rs[0].Vendor != "Relay" {
		t.Fatalf("at 21:00: %+v", rs)
	}
	if got := asked(); !slices.Equal(got, []string{"GET /api/user/checkin tok-a 1", "POST /api/user/checkin tok-a 1"}) {
		t.Fatalf("asked %q", got)
	}
	// once a day: the loop later that day asks nothing
	now = now.Add(2 * time.Hour)
	if loop.checkinNow(ctx, false); len(asked()) != 0 {
		t.Fatal("asked again the same day")
	}
	qs := WithCheckins([]SubscriptionQuota{{Provider: "relay"}, {Provider: "plain"}})
	if !qs[0].Checkins || qs[0].CheckinBy != "relay:relay" || qs[0].Checkin == nil || qs[0].Checkin.Outcome != CheckinClaimed || qs[1].Checkins {
		t.Fatalf("cards: %+v", qs)
	}
	if rc := RelayCheckins(); len(rc) != 1 || !rc[0].On || len(rc[0].Checkins) != 1 {
		t.Fatalf("Settings' relays: %+v", rc)
	}
	if !slices.ContainsFunc(CheckinAccounts(), func(a CheckinAccount) bool { return a.By == "relay:relay" && a.Key == "relay|1" }) {
		t.Fatalf("accounts: %+v", CheckinAccounts())
	}
	b, err := os.ReadFile(relayCheckinPath())
	if err != nil || strings.Contains(string(b), "tok-a") || !strings.Contains(string(b), `"relay|1"`) {
		t.Fatalf("kept %s (%v)", b, err)
	}
	// the next day, at its time again
	now = time.Date(2026, 12, 6, 20, 59, 0, 0, beijing)
	if loop.checkinNow(ctx, false); len(asked()) != 0 {
		t.Fatal("asked before the provider's time")
	}
	// a press for one account asks at once; it reads the real clock, by
	// which the fixture's 12-05 claim may be today, so that is gone first
	if err := os.Remove(relayCheckinPath()); err != nil {
		t.Fatal(err)
	}
	if rs := CheckInAccount(ctx, "relay:relay", "relay|1"); len(rs) != 1 || !rs[0].Asked {
		t.Fatalf("a press: %+v", rs)
	}
	asked()

	// its time taken away, it follows every vendor's again
	if err := SetCheckinAt(relayCheckinBy("relay"), "", ""); err != nil {
		t.Fatal(err)
	}
	if s := settings.Load(); s.CheckinAtOf != nil || s.ClockZones["checkinAtOf/relay:relay"] != "" {
		t.Fatalf("settings: %v %v", s.CheckinAtOf, s.ClockZones)
	}
	if err := SetCheckinAt("relay:relay", "25:00", ""); err == nil {
		t.Fatal("25:00 was taken")
	}
	// turned off, the loop leaves it
	if err := SetRelayCheckin("relay", false); err != nil {
		t.Fatal(err)
	}
	if s := settings.Load(); s.RelayCheckins != nil {
		t.Fatalf("kept %v", s.RelayCheckins)
	}
	now = time.Date(2026, 12, 7, 9, 0, 0, 0, beijing)
	if rs := loop.checkinNow(ctx, false); len(rs) != 0 || len(asked()) != 0 {
		t.Fatalf("off, the loop asked: %+v", rs)
	}
}

// One check-in's own time leaves the others on every vendor's time.
func TestCheckinAtOfIsOneCheckinsOwn(t *testing.T) {
	claudeHome(t)
	checkinAtSet(t, "09:00")
	if err := SetCheckinAt("plugin:fakeco", "21:30", "Asia/Shanghai"); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 5, 1, 0, 0, 0, beijing)
	if g := checkinGate(now, "plugin:fakeco"); !g.Equal(time.Date(2026, 12, 5, 21, 30, 0, 0, beijing)) {
		t.Fatalf("its own: %v", g)
	}
	// WorkBuddy's ("") and another plugin's follow every vendor's 09:00,
	// on this computer's clock
	for _, by := range []string{"", "plugin:other", "relay:x"} {
		want := checkinGateAt(now, "09:00", now.Location())
		if g := checkinGate(now, by); !g.Equal(want) {
			t.Fatalf("%q: %v, want %v", by, g, want)
		}
	}
	// WorkBuddy's own is kept by its name
	if err := SetCheckinAt("", "07:00", "Asia/Shanghai"); err != nil {
		t.Fatal(err)
	}
	if s := settings.Load(); s.CheckinAtOf["workbuddy"] != "07:00" || s.CheckinAtOf["plugin:fakeco"] != "21:30" {
		t.Fatalf("kept %v", s.CheckinAtOf)
	}
}
