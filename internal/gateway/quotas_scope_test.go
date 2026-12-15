package gateway

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// #2216 (Kenoia): a key held to models or accounts on a shared magpie was
// told no quota at all (#1981), so the remote magpie it was set up on
// showed none of the providers it may use. A key whose owner turns its
// quotas on is told the cards of the providers it may use a model of
// (Yi_timeL on X: some of them is enough, TestKeyHeldToSomeModelsToldTheirQuotas),
// of the accounts and keys it may use, and nothing else: not another
// provider's, not an account's it may not use.
func TestHeldKeyToldItsOwnQuotas(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	seedKeptBalances(t)

	ref := func(id, user string) string {
		t.Helper()
		p, err := provider.Find(id)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range p.AccountIDs() {
			if a.User == user {
				return id + "/" + a.ID
			}
		}
		t.Fatalf("%s has no key %q", id, user)
		return ""
	}
	keys, secrets := newCaller(t, "Owner", "AlphaAll", "AlphaSome", "AlphaTwo", "BetaKey", "Budget", "Nothing")
	set := func(action string, c access.Change) {
		t.Helper()
		if _, err := access.Update(action, c); err != nil {
			t.Fatal(action, err)
		}
	}
	set("models-key", access.Change{Key: keys[1].ID, Models: []string{"alpha/*"}})
	set("models-key", access.Change{Key: keys[2].ID, Models: []string{"alpha/m1", "beta/*"}})
	set("models-key", access.Change{Key: keys[3].ID, Models: []string{"alpha/*"}})
	set("accounts-key", access.Change{Key: keys[3].ID, Accounts: []string{ref("alpha", "Two")}})
	set("accounts-key", access.Change{Key: keys[4].ID, Accounts: []string{ref("beta", provider.Mask("beta-key"))}})
	set("limit-key", access.Change{Key: keys[5].ID, Limit: &access.Limit{Period: "day", Tokens: 1_000_000}})
	set("models-key", access.Change{Key: keys[6].ID, Models: []string{"gamma/x"}})
	for _, k := range append(keys[1:5:5], keys[6]) {
		set("quotas-key", access.Change{Key: k.ID, Quotas: true})
	}

	h := lanGuard(New().Handler())
	do := func(method, path, secret string) (int, string) {
		r := httptest.NewRequest(method, path, nil)
		r.RemoteAddr = "192.168.1.9:5000"
		r.Header.Set("Authorization", "Bearer "+secret)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	told := func(path, b string) []string {
		t.Helper()
		var out struct {
			Data []struct{ Provider, User string }
		}
		if err := json.Unmarshal([]byte(b), &out); err != nil {
			t.Fatal(path, err, b)
		}
		var cards []string
		for _, q := range out.Data {
			if q.Provider == "alpha" || q.Provider == "beta" || q.Provider == "" {
				cards = append(cards, q.Provider+":"+strings.ToLower(q.User))
				continue
			}
			// another provider's card (an account another test signed in)
			cards = append(cards, q.Provider+":?")
		}
		slices.Sort(cards)
		return cards
	}
	every := []string{"alpha:one", "alpha:two", "beta:"}
	want := map[string][]string{
		"AlphaAll":  {"alpha:one", "alpha:two"},
		"AlphaSome": {"alpha:one", "alpha:two", "beta:"}, // m1 is on both of alpha's keys
		"AlphaTwo":  {"alpha:two"},
		// beta's key alone and no model: beta's models alone are the
		// key's (Linka on Discord), so alpha's cards are not its
		"BetaKey": {"beta:"},
	}
	for _, path := range []string{"/v1/magpie/quotas?kept=1", provider.RemoteCardsPath} {
		for i, s := range secrets {
			name := keys[i].Name
			c, b := do("GET", path, s)
			switch name {
			case "Owner":
				if c != 200 {
					t.Fatalf("%s %s: %d %s", name, path, c, b)
				}
				got := told(path, b)
				for _, w := range every {
					if !slices.Contains(got, w) {
						t.Fatalf("%s %s: no %s card in %v", name, path, w, got)
					}
				}
			case "Nothing":
				// told no card here: the other magpie shows its own limit,
				// not "nothing read on that magpie yet"
				if path == provider.RemoteCardsPath {
					if c != http.StatusForbidden || !strings.Contains(b, provider.KeyHeldCode) {
						t.Errorf("%s %s: %d %s", name, path, c, b)
					}
				} else if c != 200 || len(told(path, b)) != 0 {
					t.Errorf("%s %s: %d %s", name, path, c, b)
				}
			case "Budget":
				if c != http.StatusForbidden || !strings.Contains(b, provider.KeyHeldCode) {
					t.Errorf("%s %s, quotas off: %d %s", name, path, c, b)
				}
			default:
				if c != 200 {
					t.Fatalf("%s %s: %d %s", name, path, c, b)
				}
				if got := told(path, b); !slices.Equal(got, want[name]) {
					t.Errorf("%s %s: told %v, want %v", name, path, got, want[name])
				}
			}
		}
	}
	// the history and the report read afresh go by the same cards
	for _, path := range []string{"/v1/magpie/quotas", "/v1/magpie/quotas/history"} {
		for i, s := range secrets[1:5] {
			name := keys[i+1].Name
			c, b := do("GET", path, s)
			if c != 200 {
				t.Fatalf("%s %s: %d %s", name, path, c, b)
			}
			for _, card := range told(path, b) {
				if !slices.Contains(want[name], card) {
					t.Errorf("%s %s: told %s, may be told only %v", name, path, card, want[name])
				}
			}
		}
	}
	// the accounts list names the same accounts and keys, and nothing else
	for i, s := range secrets[1:5] {
		name := keys[i+1].Name
		c, b := do("GET", AccountsPath, s)
		if c != 200 {
			t.Fatalf("%s accounts: %d %s", name, c, b)
		}
		var out struct{ Data []listedAccount }
		if err := json.Unmarshal([]byte(b), &out); err != nil {
			t.Fatal(err, b)
		}
		var got []string
		for _, a := range out.Data {
			switch a.Provider {
			case "alpha":
				got = append(got, "alpha:"+strings.ToLower(a.Label))
			case "beta":
				got = append(got, "beta:")
			default:
				got = append(got, a.Provider+":?")
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, want[name]) {
			t.Errorf("%s accounts: told %v, want %v", name, got, want[name])
		}
	}
	if c, b := do("GET", AccountsPath, secrets[5]); c != http.StatusForbidden || !strings.Contains(b, provider.KeyHeldCode) {
		t.Errorf("Budget accounts, quotas off: %d %s", c, b)
	}
	// a card the key isn't told isn't read again for it
	for _, x := range []struct{ secret, card string }{
		{secrets[3], "provider=alpha&user=One"},
		{secrets[3], "provider=beta"},
		{secrets[4], "provider=alpha&user=Two"},
		{secrets[1], "provider=beta"},
	} {
		if c, b := do("POST", provider.RemoteRefreshPath+"?"+x.card, x.secret); c != http.StatusForbidden || !strings.Contains(b, provider.KeyHeldCode) {
			t.Errorf("refresh %s: %d %s", x.card, c, b)
		}
	}
	c, b := do("POST", provider.RemoteRefreshPath+"?provider=alpha&user=Two", secrets[3])
	if c != 200 {
		t.Fatalf("refresh its own card: %d %s", c, b)
	}
	// read again, a key with no balance to read has no card: only what
	// it is told may be left
	for _, card := range told("refresh", b) {
		if !slices.Contains(want["AlphaTwo"], card) {
			t.Errorf("refresh its own card: told %s", card)
		}
	}
	c, b = do("POST", provider.RemoteRefreshPath, secrets[1])
	if c != 200 {
		t.Fatalf("refresh every card it is told: %d %s", c, b)
	}
	for _, card := range told("refresh", b) {
		if !slices.Contains(want["AlphaAll"], card) {
			t.Errorf("refresh every card it is told: told %s", card)
		}
	}
}

// seedKeptBalances saves provider alpha with two keys, One and Two (models
// m1 and m2), and beta with one key (o1), each key's balance kept on disk
// (quotas.json) as last read.
func seedKeptBalances(t *testing.T) {
	t.Helper()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "alpha", Name: "Alpha", Key: "alpha-one", KeyName: "One",
		Keys: []provider.KeyAccount{{Name: "Two", Key: "alpha-two"}}, Chat: up.URL + "/v1", Models: []string{"m1", "m2"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "beta", Name: "Beta", Key: "beta-key", Chat: up.URL + "/v1", Models: []string{"o1"}}); err != nil {
		t.Fatal(err)
	}
	// each key's balance as last read, kept on disk (quotas.json)
	tag := func(key string) string {
		sum := sha256.Sum256([]byte(key))
		return "balance " + hex.EncodeToString(sum[:8])
	}
	at := time.Now().Add(-time.Minute)
	kept := map[string]any{}
	for _, k := range []struct{ id, key, user string }{{"alpha", "alpha-one", "One"}, {"alpha", "alpha-two", "Two"}, {"beta", "beta-key", ""}} {
		kept[k.id+"/"+tag(k.key)] = map[string]any{"at": at, "quota": provider.SubscriptionQuota{Provider: k.id, User: k.user, Balance: "$5.00", Windows: []provider.QuotaWindow{}}}
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(provider.Path()), "quotas.json"), mustJSON(kept), 0o600); err != nil {
		t.Fatal(err)
	}
	provider.ForgetKeptCardsForTest()
	provider.ForgetBalances()
	provider.ForgetPlanQuotas()

}

// #2216 from the other side: a magpie with that magpie as its provider,
// through a key let see its quotas, shows the cards of what the key may
// use beside the key's own; a key told none is answered as held, so it
// shows its own card and the remote's saying why (yi_time), not "nothing
// read on that magpie yet", which a refresh wouldn't change.
func TestRemoteMagpieShowsHeldKeyItsQuotas(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	seedKeptBalances(t)
	keys, secrets := newCaller(t, "AlphaTwo", "Nothing")
	p, err := provider.Find("alpha")
	if err != nil {
		t.Fatal(err)
	}
	var two string
	for _, a := range p.AccountIDs() {
		if a.User == "Two" {
			two = "alpha/" + a.ID
		}
	}
	for _, c := range []struct {
		action string
		in     access.Change
	}{
		{"models-key", access.Change{Key: keys[0].ID, Models: []string{"alpha/*"}}},
		{"accounts-key", access.Change{Key: keys[0].ID, Accounts: []string{two}}},
		{"models-key", access.Change{Key: keys[1].ID, Models: []string{"gamma/x"}}},
		{"quotas-key", access.Change{Key: keys[0].ID, Quotas: true}},
		{"quotas-key", access.Change{Key: keys[1].ID, Quotas: true}},
	} {
		if _, err := access.Update(c.action, c.in); err != nil {
			t.Fatal(c.action, err)
		}
	}
	gw := httptest.NewServer(lanGuard(New().Handler()))
	defer gw.Close()
	ctx := t.Context()
	shown := func(secret string) []string {
		t.Helper()
		if err := provider.Save(provider.Provider{ID: "office", Name: "Office", Preset: provider.RemoteMagpiePreset, Key: secret, Chat: gw.URL}); err != nil {
			t.Fatal(err)
		}
		provider.ForgetRemoteCardsForTest()
		var out []string
		for _, q := range provider.RemoteCards(ctx) {
			switch {
			case q.Provider == "office/~keys":
				out = append(out, q.Provider+":"+q.Error) // the key's own
			case strings.HasPrefix(q.Provider, "office"):
				out = append(out, q.Provider+":"+strings.ToLower(q.User)+":"+q.Error)
			}
		}
		slices.Sort(out)
		return out
	}
	if got := shown(secrets[0]); !slices.Equal(got, []string{"office/alpha:two:", "office/~keys:"}) {
		t.Errorf("a key held to alpha's Two: %v", got)
	}
	if got := shown(secrets[1]); len(got) != 2 || got[0] != "office/~keys:" ||
		!strings.HasPrefix(got[1], "office::remote magpie tells this key none of its quotas") {
		t.Errorf("a key told no card: %v", got)
	}
}

// #2333: a window's whole is reckoned from every call routed through the
// account, so a held key told the card isn't told it, while this machine's
// owner (no scope) is; the caller's windows are left as they are.
func TestHeldKeyToldNoWindowHolds(t *testing.T) {
	qs := []provider.Quota{{Provider: "alpha", User: "a@example.com", Windows: []provider.QuotaSpan{
		{Name: "5 hours", Used: 40, Holds: &provider.WindowHolds{Tokens: 900000, Priced: true}},
		{Name: "7 days", Used: 2, HoldsWhy: provider.HoldsLow},
	}}}
	if got := (*quotaScope)(nil).quotas(qs); got[0].Windows[0].Holds == nil || got[0].Windows[1].HoldsWhy == "" {
		t.Fatalf("the owner wasn't told the whole: %+v", got[0].Windows)
	}
	s := &quotaScope{every: map[string]bool{"alpha": true}, refs: map[string][]provider.AccountRef{}}
	got := s.quotas(qs)
	if len(got) != 1 {
		t.Fatalf("the key wasn't told its card: %+v", got)
	}
	for _, w := range got[0].Windows {
		if w.Holds != nil || w.HoldsWhy != "" {
			t.Errorf("a held key was told %s's whole: %+v", w.Name, w)
		}
	}
	if qs[0].Windows[0].Holds == nil || qs[0].Windows[1].HoldsWhy == "" {
		t.Errorf("the caller's windows were written to: %+v", qs[0].Windows)
	}
}

// huige545 on X: a provider ticked "Only through routing groups" (Unlisted)
// has no direct catalog entry, only routing group entries. A held gateway key
// with Quotas on (e.g. all models + excluded accounts, or naming the group)
// must still see the provider in quotaProviders and its non-excluded quota
// cards, while keeping excluded accounts hidden and refusing keys that can use
// none of the provider's cataloged models or whose group is bound elsewhere.
func TestHeldKeyQuotasForUnlistedProviderInRoutingGroup(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	seedKeptBalances(t)

	// Mark alpha as "Only through routing groups" and expose it via group/astra.
	alpha, err := provider.Find("alpha")
	if err != nil {
		t.Fatal(err)
	}
	alpha.Unlisted = true
	if err := provider.Save(*alpha); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{
		Name:    "Astra",
		Members: []string{"alpha/m1", "alpha/m2"},
	}); err != nil {
		t.Fatal(err)
	}

	var oneRef string
	for _, a := range alpha.AccountIDs() {
		if a.User == "One" {
			oneRef = "alpha/!" + a.ID
		}
	}
	if oneRef == "" {
		t.Fatal("alpha has no One key")
	}

	keys, secrets := newCaller(t, "AllModelsExcludeOne", "GroupOnlyExcludeOne", "BetaOnly", "OtherKeyBound")
	set := func(action string, c access.Change) {
		t.Helper()
		if _, err := access.Update(action, c); err != nil {
			t.Fatal(action, err)
		}
	}
	// Key 0: all models, quotas on, excludes alpha's One (huige545's exact setup).
	set("accounts-key", access.Change{Key: keys[0].ID, Accounts: []string{oneRef}})
	set("quotas-key", access.Change{Key: keys[0].ID, Quotas: true})
	// Key 1: restricted to group/astra, quotas on, excludes alpha's One.
	set("models-key", access.Change{Key: keys[1].ID, Models: []string{"group/astra"}})
	set("accounts-key", access.Change{Key: keys[1].ID, Accounts: []string{oneRef}})
	set("quotas-key", access.Change{Key: keys[1].ID, Quotas: true})
	// Key 2: restricted to beta/* only (cannot use group/astra).
	set("models-key", access.Change{Key: keys[2].ID, Models: []string{"beta/*"}})
	set("quotas-key", access.Change{Key: keys[2].ID, Quotas: true})
	// Key 3: all models + excluded account, used below to check groupBarred.
	set("accounts-key", access.Change{Key: keys[3].ID, Accounts: []string{oneRef}})
	set("quotas-key", access.Change{Key: keys[3].ID, Quotas: true})

	h := lanGuard(New().Handler())
	do := func(path, secret string) (int, string) {
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = "192.168.1.9:5000"
		r.Header.Set("Authorization", "Bearer "+secret)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	quotaProviders := func(secret string) []string {
		t.Helper()
		c, b := do("/v1/magpie/limit", secret)
		if c != 200 {
			t.Fatalf("/v1/magpie/limit: %d %s", c, b)
		}
		var out struct {
			QuotaProviders []string `json:"quotaProviders"`
		}
		if err := json.Unmarshal([]byte(b), &out); err != nil {
			t.Fatal(err, b)
		}
		return out.QuotaProviders
	}
	cards := func(secret string) []string {
		t.Helper()
		c, b := do(provider.RemoteCardsPath, secret)
		if c != 200 {
			t.Fatalf("%s: %d %s", provider.RemoteCardsPath, c, b)
		}
		var out struct {
			Data []struct{ Provider, User string }
		}
		if err := json.Unmarshal([]byte(b), &out); err != nil {
			t.Fatal(err, b)
		}
		var got []string
		for _, q := range out.Data {
			if q.Provider == "alpha" || q.Provider == "beta" {
				got = append(got, q.Provider+":"+strings.ToLower(q.User))
			}
		}
		slices.Sort(got)
		return got
	}

	// Key 0 (all models, exclude One): alpha and beta in quotaProviders; alpha:two and beta: shown; alpha:one hidden.
	if got := quotaProviders(secrets[0]); !slices.Contains(got, "alpha") || !slices.Contains(got, "beta") {
		t.Fatalf("AllModelsExcludeOne quotaProviders = %v, want alpha and beta", got)
	}
	if got := cards(secrets[0]); !slices.Equal(got, []string{"alpha:two", "beta:"}) {
		t.Fatalf("AllModelsExcludeOne cards = %v, want [alpha:two beta:]", got)
	}

	// Key 1 (group/astra only, exclude One): alpha in quotaProviders (not beta); alpha:two shown; alpha:one hidden.
	if got := quotaProviders(secrets[1]); !slices.Equal(got, []string{"alpha"}) {
		t.Fatalf("GroupOnlyExcludeOne quotaProviders = %v, want [alpha]", got)
	}
	if got := cards(secrets[1]); !slices.Equal(got, []string{"alpha:two"}) {
		t.Fatalf("GroupOnlyExcludeOne cards = %v, want [alpha:two]", got)
	}

	// Key 2 (beta/* only): must NOT see unlisted alpha.
	if got := quotaProviders(secrets[2]); slices.Contains(got, "alpha") || !slices.Contains(got, "beta") {
		t.Fatalf("BetaOnly quotaProviders = %v, want beta without alpha", got)
	}
	if got := cards(secrets[2]); !slices.Equal(got, []string{"beta:"}) {
		t.Fatalf("BetaOnly cards = %v, want [beta:]", got)
	}

	// Adding a second group exposing another alpha model (m2) while Key 1 only
	// has a group with m1 still tells Key 1 alpha's accounts that serve m1
	// (Yi_timeL on X: a key held to some models is told their quotas).
	if err := provider.SaveGroup(provider.Group{
		ID:      "astra",
		Name:    "Astra",
		Members: []string{"alpha/m1"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{
		Name:    "Secret",
		Members: []string{"alpha/m2"},
	}); err != nil {
		t.Fatal(err)
	}
	if got := quotaProviders(secrets[1]); !slices.Equal(got, []string{"alpha"}) {
		t.Fatalf("GroupOnlyExcludeOne with m1 alone: quotaProviders = %v, want [alpha]", got)
	}
	if got := cards(secrets[1]); !slices.Equal(got, []string{"alpha:two"}) {
		t.Fatalf("GroupOnlyExcludeOne with m1 alone: cards = %v, want [alpha:two]", got)
	}
	// Key 0 still has all models (can use both groups), so alpha stays visible.
	if got := quotaProviders(secrets[0]); !slices.Contains(got, "alpha") {
		t.Fatalf("AllModelsExcludeOne lost alpha with two groups: %v", got)
	}

	// Binding both groups to Key 0 bars Key 3 from alpha even though Key 3 has all models.
	if err := provider.SaveGroup(provider.Group{
		ID:      "astra",
		Name:    "Astra",
		Members: []string{"alpha/m1"},
		Keys:    []string{keys[0].ID},
	}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{
		ID:      "secret",
		Name:    "Secret",
		Members: []string{"alpha/m2"},
		Keys:    []string{keys[0].ID},
	}); err != nil {
		t.Fatal(err)
	}
	if got := quotaProviders(secrets[3]); slices.Contains(got, "alpha") {
		t.Fatalf("groupBarred key leaked alpha in quotaProviders: %v", got)
	}
	if got := quotaProviders(secrets[0]); !slices.Contains(got, "alpha") {
		t.Fatalf("bound key lost alpha in quotaProviders: %v", got)
	}
}
