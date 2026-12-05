package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// A request pinned to an account that can't serve it was answered with
// every account and the name the user gave each, whoever asked: a gateway
// key held to one account, and kept from the quotas, learned every other
// account and its label by naming one that isn't there, and found out one
// it named exists from a 403 that named it back. Now it is told only what
// AccountsPath tells it (accountsList): none with the quotas off, those it
// may use with them on, and an account it may not use is no such account.
func TestPinnedAccountTellsAHeldKeyOnlyItsOwn(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	v := &keyVendor{bad: map[string]bool{}}
	up := httptest.NewServer(v)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "keyed", Name: "Keyed", Chat: up.URL + "/v1", Models: []string{"m"},
		Key: firstKey, Keys: []provider.KeyAccount{{Key: secondKey, Name: "bob-private"}}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	first, second := provider.KeyID(firstKey), provider.KeyID(secondKey)
	keys, secrets := newCaller(t, "Owner", "Held")
	if _, err := access.Update("accounts-key", access.Change{Key: keys[1].ID, Accounts: []string{"keyed/" + first}}); err != nil {
		t.Fatal(err)
	}
	h := lanGuard(s.Handler())
	lan := func(secret, pin string) (int, string) {
		t.Helper()
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"keyed/m","messages":[{"role":"user","content":"ping"}]}`))
		req.RemoteAddr = "192.168.1.9:5000"
		req.Header.Set("Authorization", "Bearer "+secret)
		req.Header.Set(AccountHeader, pin)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	leaks := func(body string) bool {
		return strings.Contains(body, "bob-private") || strings.Contains(body, second) || strings.Contains(body, secondKey)
	}

	// its own account it reaches, by its id
	if code, body := lan(secrets[1], "keyed/"+first); code != 200 || !strings.Contains(body, "from "+firstKey) {
		t.Fatalf("the held key pinned to its own account: %d %s", code, body)
	}
	// quotas off: told no account at all
	code, none := lan(secrets[1], "nobody")
	if code != http.StatusNotFound || leaks(none) || strings.Contains(none, "its accounts are") {
		t.Fatalf("the held key, quotas off, pinned to none: %d %s", code, none)
	}
	// one it may not use, by its name or id, is answered as no such account
	v.asked = nil
	for _, pin := range []string{"bob-private", "keyed/" + second, second} {
		code, body := lan(secrets[1], pin)
		if code != http.StatusNotFound || strings.ReplaceAll(body, pin, "nobody") != none {
			t.Fatalf("the held key pinned to %q it may not use: %d %s, want as for none: %s", pin, code, body, none)
		}
	}
	if got := v.seen(); len(got) != 0 {
		t.Fatalf("asked %v for a pin the key may not use", got)
	}
	// quotas on: told the accounts it may use, and those alone
	if _, err := access.Update("quotas-key", access.Change{Key: keys[1].ID, Quotas: true}); err != nil {
		t.Fatal(err)
	}
	if code, body := lan(secrets[1], "nobody"); code != http.StatusNotFound || leaks(body) || !strings.Contains(body, "its accounts are") {
		t.Fatalf("the held key, quotas on, pinned to none: %d %s", code, body)
	}
	if code, body := lan(secrets[1], "bob-private"); code != http.StatusNotFound || strings.Count(body, "bob-private") != 1 || strings.Contains(body, second) {
		t.Fatalf("the held key, quotas on, pinned to one it may not use: %d %s", code, body)
	}
	// a key held to nothing, and this computer, are told every account
	if code, body := lan(secrets[0], "nobody"); code != http.StatusNotFound || !strings.Contains(body, "bob-private") {
		t.Fatalf("a key held to nothing, pinned to none: %d %s", code, body)
	}
	if code, body := keyedPost(t, s, "keyed/m", "nobody"); code != http.StatusNotFound || !strings.Contains(body, "bob-private") {
		t.Fatalf("this computer, pinned to none: %d %s", code, body)
	}
}
