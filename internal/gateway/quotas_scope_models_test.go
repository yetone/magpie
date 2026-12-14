package gateway

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// Yi_timeL on X: a key let see its quotas was told them while it could
// use every model, and none once held to one model. A key held to some
// models is told the cards of the accounts and keys that serve one of
// them, directly or through a routing group it may use, and nothing
// else: not another provider's, not an account's that serves none of
// them, not one a group it reaches them through leaves out.
func TestKeyHeldToSomeModelsToldTheirQuotas(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	seedKeptBalances(t)
	p, err := provider.Find("alpha")
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, a := range p.AccountIDs() {
		ids[a.User] = a.ID
	}
	// alpha's key Two serves m2 alone; One serves both
	if err := provider.SetAccountModels("alpha", ids["Two"], []string{"m2"}); err != nil {
		t.Fatal(err)
	}
	// a group of m2 held to key Two, and one of beta's model
	if err := provider.SaveGroup(provider.Group{ID: "twos", Name: "Twos", Members: []string{"alpha/m2"}, Accounts: []string{"alpha/" + ids["Two"]}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "betas", Name: "Betas", Members: []string{"beta/o1"}}); err != nil {
		t.Fatal(err)
	}

	keys, secrets := newCaller(t, "M2", "M1", "O1", "Twos", "TwoOfM2", "Elsewhere")
	set := func(action string, c access.Change) {
		t.Helper()
		if _, err := access.Update(action, c); err != nil {
			t.Fatal(action, err)
		}
	}
	set("models-key", access.Change{Key: keys[0].ID, Models: []string{"alpha/m2"}})
	set("models-key", access.Change{Key: keys[1].ID, Models: []string{"alpha/m1"}})
	set("models-key", access.Change{Key: keys[2].ID, Models: []string{"beta/o1"}})
	set("models-key", access.Change{Key: keys[3].ID, Models: []string{"group/twos"}})
	set("models-key", access.Change{Key: keys[4].ID, Models: []string{"alpha/m2"}})
	set("accounts-key", access.Change{Key: keys[4].ID, Accounts: []string{"alpha/" + ids["Two"]}})
	set("models-key", access.Change{Key: keys[5].ID, Models: []string{"gamma/x"}})
	for _, k := range keys {
		set("quotas-key", access.Change{Key: k.ID, Quotas: true})
	}
	want := map[string][]string{
		"M2":        {"alpha:one", "alpha:two"}, // the reporter's: one model
		"M1":        {"alpha:one"},              // Two doesn't serve m1
		"O1":        {"beta:"},                  // B's model: none of A's
		"Twos":      {"alpha:two"},              // the group is held to Two
		"TwoOfM2":   {"alpha:two"},              // the key's accounts still hold
		"Elsewhere": nil,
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
			Data []struct{ Provider, User, Label string }
		}
		if err := json.Unmarshal([]byte(b), &out); err != nil {
			t.Fatal(path, err, b)
		}
		var cards []string
		for _, q := range out.Data {
			switch q.Provider {
			case "alpha":
				cards = append(cards, "alpha:"+strings.ToLower(q.User+q.Label))
			case "beta":
				cards = append(cards, "beta:")
			default:
				cards = append(cards, q.Provider+":?")
			}
		}
		slices.Sort(cards)
		return slices.Compact(cards)
	}
	for _, path := range []string{"/v1/magpie/quotas?kept=1", provider.RemoteCardsPath, AccountsPath} {
		for i, s := range secrets {
			name := keys[i].Name
			c, b := do("GET", path, s)
			if path == provider.RemoteCardsPath && want[name] == nil {
				if c != http.StatusForbidden || !strings.Contains(b, provider.KeyHeldCode) {
					t.Errorf("%s %s: %d %s", name, path, c, b)
				}
				continue
			}
			if c != 200 {
				t.Fatalf("%s %s: %d %s", name, path, c, b)
			}
			if got := told(path, b); !slices.Equal(got, want[name]) {
				t.Errorf("%s %s: told %v, want %v", name, path, got, want[name])
			}
		}
	}
	// read afresh, and the history, go by the same cards
	for _, path := range []string{"/v1/magpie/quotas", "/v1/magpie/quotas/history"} {
		for i, s := range secrets {
			name := keys[i].Name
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
	// /v1/magpie/limit names the same providers
	for i, want := range []string{"[alpha]", "[alpha]", "[beta]", "[alpha]", "[alpha]", "[]"} {
		c, b := do("GET", "/v1/magpie/limit", secrets[i])
		var out map[string]any
		if c != 200 || json.Unmarshal([]byte(b), &out) != nil || fmt.Sprint(out["quotaProviders"]) != want {
			t.Errorf("%s limit: %d %s, want quotaProviders %s", keys[i].Name, c, b, want)
		}
	}
	// a pin to no account names those the key is told, and no other
	pin := func(secret, model string) (int, string) {
		r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"`+model+`","messages":[{"role":"user","content":"ping"}]}`))
		r.RemoteAddr = "192.168.1.9:5000"
		r.Header.Set("Authorization", "Bearer "+secret)
		r.Header.Set(AccountHeader, "nobody")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	if c, b := pin(secrets[1], "alpha/m1"); c != http.StatusNotFound || !strings.Contains(b, "One") || strings.Contains(b, "Two") || strings.Contains(b, ids["Two"]) {
		t.Errorf("M1 pinned to none: %d %s", c, b)
	}
	// a card it isn't told isn't read again for it; one it is, is
	for _, x := range []struct {
		secret, card string
		ok           bool
	}{
		{secrets[0], "provider=alpha&user=Two", true},
		{secrets[0], "provider=beta", false},
		{secrets[1], "provider=alpha&user=Two", false},
		{secrets[2], "provider=alpha&user=One", false},
		{secrets[3], "provider=alpha&user=One", false},
		{secrets[3], "provider=beta", false},
	} {
		c, b := do("POST", provider.RemoteRefreshPath+"?"+x.card, x.secret)
		if x.ok != (c == 200) || !x.ok && !strings.Contains(b, provider.KeyHeldCode) {
			t.Errorf("refresh %s (may: %v): %d %s", x.card, x.ok, c, b)
		}
	}
}
