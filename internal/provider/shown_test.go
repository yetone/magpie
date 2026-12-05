package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agentenv"
)

// keyHome is a HOME of the test's own, with nothing signed in.
func keyHome(t *testing.T) {
	t.Helper()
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
}

// quentin_hsu on X: a key is shown by the name the user gave it, its mask
// only when it has none.
func TestKeyShown(t *testing.T) {
	if got := KeyShown("team", "sk-abcdef1234567890"); got != "team" {
		t.Fatalf("named key shown as %q", got)
	}
	if got, want := KeyShown("", "sk-abcdef1234567890"), Mask("sk-abcdef1234567890"); got != want || got == "sk-abcdef1234567890" {
		t.Fatalf("unnamed key shown as %q, want its mask %q", got, want)
	}
	for _, c := range []struct {
		k    KeyInfo
		want string
	}{
		{KeyInfo{ID: "abc", Name: "team", Masked: "sk-…7890"}, "team"},
		{KeyInfo{ID: "abc", Masked: "sk-…7890"}, "sk-…7890"},
		{KeyInfo{ID: "abc"}, "abc"},
	} {
		if got := c.k.Shown(); got != c.want {
			t.Errorf("%+v shown as %q, want %q", c.k, got, c.want)
		}
	}
}

// A record keeps a key's name as it was; KeyShownOf names it as it is
// now, falling back to what was kept for a key magpie no longer has.
func TestKeyShownOfFollowsARename(t *testing.T) {
	keyHome(t)
	if err := Save(Provider{ID: "relay", Name: "Relay", Chat: "https://relay.test/v1", Key: "sk-one-1111", KeyName: "main",
		Keys: []KeyAccount{{Name: "spare", Key: "sk-two-2222"}, {Key: "sk-three-3333"}}}); err != nil {
		t.Fatal(err)
	}
	two, three := keyID("sk-two-2222"), keyID("sk-three-3333")
	if got := KeyShownOf("relay", two, "old"); got != "spare" {
		t.Fatalf("shown as %q", got)
	}
	if err := RenameKey("relay", two, "B"); err != nil {
		t.Fatal(err)
	}
	if got := KeyShownOf("relay", two, "spare"); got != "B" {
		t.Fatalf("after the rename shown as %q", got)
	}
	if got := KeyShownOf("relay", keyID("sk-one-1111"), ""); got != "main" {
		t.Fatalf("the key in use shown as %q", got)
	}
	if got := KeyShownOf("relay", three, ""); got != Mask("sk-three-3333") {
		t.Fatalf("an unnamed key shown as %q", got)
	}
	if got := KeyShownOf("relay", "0123456789", "kept"); got != "kept" {
		t.Fatalf("a key gone shown as %q, want what was kept", got)
	}
	if got := KeyShownOf("gone", "0123456789", ""); got != "0123456789" {
		t.Fatalf("a key of no provider shown as %q, want its fingerprint", got)
	}
}

func TestRestShown(t *testing.T) {
	keyHome(t)
	if err := Save(Provider{ID: "relay", Name: "Relay", Chat: "https://relay.test/v1", Key: "sk-one-1111", KeyName: "main",
		Keys: []KeyAccount{{Name: "spare", Key: "sk-two-2222"}}}); err != nil {
		t.Fatal(err)
	}
	kid := keyID("sk-two-2222")
	for _, c := range []struct {
		id, pid, user, kid, model, shown string
	}{
		{"relay", "relay", "", "", "", "Relay"},
		{"relay/m-1", "relay", "", "", "m-1", "Relay · m-1"},
		{"relay#" + kid, "relay", "", kid, "", "Relay (spare)"},
		// a model's id may hold "@" and "/": the first "/" after the
		// account or key ends it
		{"relay#" + kid + "/org/m@v2", "relay", "", kid, "org/m@v2", "Relay (spare) · org/m@v2"},
		{"relay@dee@example.com", "relay", "dee@example.com", "", "", "Relay (dee@example.com)"},
		{"relay@dee@example.com/m@v2", "relay", "dee@example.com", "", "m@v2", "Relay (dee@example.com) · m@v2"},
		{"nowhere#0123456789", "nowhere", "", "0123456789", "", "nowhere (0123456789)"},
	} {
		pid, user, k, model := RestParts(c.id)
		if pid != c.pid || user != c.user || k != c.kid || model != c.model {
			t.Errorf("RestParts(%q) = %q %q %q %q", c.id, pid, user, k, model)
		}
		if got := RestShown(c.id); got != c.shown {
			t.Errorf("RestShown(%q) = %q, want %q", c.id, got, c.shown)
		}
	}
}

// The parent's GUI race: a key card kept the name its key had when it
// was read, so a rename showed only after the next read. Every card
// served is named as its key is now; the card kept is not rewritten.
func TestKeyCardRenamedWhenServed(t *testing.T) {
	keyHome(t)
	keyBalanceCache.data = nil
	t.Cleanup(func() { keyBalanceCache.data = nil })
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.Header.Get("Authorization") {
		case "Bearer sk-one":
			w.Write([]byte(`{"data":{"total_available":1000000}}`))
		default:
			w.Write([]byte(`{"data":{"total_available":250000}}`))
		}
	}))
	defer srv.Close()
	if err := Save(Provider{ID: "relay", Name: "Relay", Chat: srv.URL + "/v1", Key: "sk-one", KeyName: "main",
		Keys:       []KeyAccount{{Name: "A", Key: "sk-two"}},
		BalanceURL: srv.URL + "/api/usage/token", BalancePath: "$data.total_available / 500000"}); err != nil {
		t.Fatal(err)
	}
	two := keyID("sk-two")
	card := func(qs []SubscriptionQuota) SubscriptionQuota {
		t.Helper()
		for _, q := range qs {
			if q.Provider == "relay" && q.Key == two {
				return q
			}
		}
		t.Fatalf("no card of the key %s in %+v", two, qs)
		return SubscriptionQuota{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if q := card(Quotas(ctx)); q.User != "A" || q.Balance != "$0.50" {
		t.Fatalf("read as %q %q", q.User, q.Balance)
	}
	read := hits.Load()
	if err := RenameKey("relay", two, "B"); err != nil {
		t.Fatal(err)
	}
	if q := card(Quotas(ctx)); q.User != "B" {
		t.Fatalf("served as %q after the rename", q.User)
	}
	if hits.Load() != read {
		t.Fatal("the balance was read again: the card served is a new reading, not the kept one renamed")
	}
	if q := card(CachedCards(time.Now())); q.User != "B" {
		t.Fatalf("told another magpie as %q", q.User)
	}
	found := false
	for _, q := range KeptQuotaReport(time.Now()) {
		if q.Provider == "relay" && q.Kind == "balance" && q.Balance == "$0.50" {
			found = true
			if q.User != "B" {
				t.Fatalf("the status line's report says %q", q.User)
			}
		}
	}
	if !found {
		t.Fatal("no balance of the key in KeptQuotaReport")
	}
	// the kept card stays as it was read
	keyBalanceCache.Lock()
	kept := card(keyBalanceCache.data)
	keyBalanceCache.Unlock()
	if kept.User != "A" {
		t.Fatalf("the kept card was rewritten to %q", kept.User)
	}
}

// A key card carries its key's fingerprint (Key), in quotas.json too:
// after a restart the kept card is the key's, renamed since or not.
func TestKeyCardKeptByItsKey(t *testing.T) {
	keyHome(t)
	forgetKept := func() {
		keyBalanceCache.Lock()
		keyBalanceCache.data = nil
		keyBalanceCache.Unlock()
		lastQuotas.Lock()
		lastQuotas.m, lastQuotas.loaded = nil, false
		lastQuotas.Unlock()
	}
	forgetKept()
	t.Cleanup(forgetKept)
	var back SubscriptionQuota
	if b, err := json.Marshal(SubscriptionQuota{User: "A", Key: "0123456789"}); err != nil || json.Unmarshal(b, &back) != nil || back.Key != "0123456789" || !strings.Contains(string(b), `"key":"0123456789"`) {
		t.Fatalf("Key in JSON: %s, back %q", b, back.Key)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data":{"total_available":250000}}`))
	}))
	defer srv.Close()
	if err := Save(Provider{ID: "relay", Name: "Relay", Chat: srv.URL + "/v1", Key: "sk-one", KeyName: "main",
		Keys:       []KeyAccount{{Name: "A", Key: "sk-two"}},
		BalanceURL: srv.URL + "/api/usage/token", BalancePath: "$data.total_available / 500000"}); err != nil {
		t.Fatal(err)
	}
	two := keyID("sk-two")
	got := KeyBalances(context.Background())
	keys := map[string]string{}
	for _, q := range got {
		keys[q.User] = q.Key
	}
	if keys["main"] != keyID("sk-one") || keys["A"] != two {
		t.Fatalf("cards' keys %v", keys)
	}
	// a restart: nothing in memory, what quotas.json kept
	forgetKept()
	if err := RenameKey("relay", two, "B"); err != nil {
		t.Fatal(err)
	}
	_, balances := keptKeyCards(keyCardProviders())
	var q *SubscriptionQuota
	for i := range balances {
		if balances[i].Key == two {
			q = &balances[i]
		}
	}
	if q == nil || q.User != "B" || q.Balance != "$0.50" {
		t.Fatalf("kept cards %+v", balances)
	}
}

// Every card served names its account as the user named it, the cards
// read outside the Usage page's (LoginUsage's, check-ins') too.
func TestNamedCards(t *testing.T) {
	keyHome(t)
	// as the editor's name field keeps it, Codex signed in or not here
	if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), []byte(`{"providers":[{"id":"codex","accountNames":{"dee@example.com":"work"}}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	qs := Named([]SubscriptionQuota{{Provider: "codex", User: "dee@example.com"}, {Provider: "codex", User: "other@example.com"}, {Provider: "codex", User: "dee@example.com", From: "remote"}})
	if qs[0].Alias != "work" || !qs[0].Named || qs[0].Shown() != "work" {
		t.Fatalf("named card %+v", qs[0])
	}
	if qs[1].Alias != "" || qs[1].Shown() != "other@example.com" {
		t.Fatalf("unnamed card %+v", qs[1])
	}
	if qs[2].Alias != "" {
		t.Fatalf("a remote magpie's card named here: %+v", qs[2])
	}
	m := NamedBy(map[string]SubscriptionQuota{"dee@example.com": {Provider: "codex", User: "dee@example.com"}})
	if m["dee@example.com"].Alias != "work" {
		t.Fatalf("LoginUsage's card %+v", m["dee@example.com"])
	}
	if got := checkinName("codex", "dee@example.com"); got != "work" {
		t.Fatalf("check-in name %q", got)
	}
	if got := checkinName("codex", "other@example.com"); got != "" {
		t.Fatalf("an unnamed account's check-in name %q", got)
	}
	if got := AccountAlias("codex", "other@example.com", "seat"); got != "seat" {
		t.Fatalf("a seat's alias %q", got)
	}
}
