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
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// #9883 (Infinitary, jinpwng on X): a client showing what is left of a
// model's allowance finds the accounts that serve the model in
// /v1/magpie/accounts?models=1 and each one's card in /v1/magpie/quotas by
// its pin. Before, a card named its account by User alone: two keys of
// one name read the same, and a provider's one key's card named none, so
// no client could tell whose allowance a card was.
func TestQuotaCardsNameTheirAccountPin(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNotFound) }))
	t.Cleanup(up.Close)
	// alpha: two keys of one name, each its own balance; beta: one key
	if err := provider.Save(provider.Provider{ID: "alpha", Name: "Alpha", Key: "alpha-one", KeyName: "Same",
		Keys: []provider.KeyAccount{{Name: "Same", Key: "alpha-two"}}, Chat: up.URL + "/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "beta", Name: "Beta", Key: "beta-key", Chat: up.URL + "/v1", Models: []string{"o1"}}); err != nil {
		t.Fatal(err)
	}
	for id, ms := range map[string][]catalog.Model{"alpha": {{ID: "m1"}}, "beta": {{ID: "o1"}}} {
		if err := catalog.SaveLive(id, up.URL+"/v1", ms); err != nil {
			t.Fatal(err)
		}
	}
	tag := func(key string) string {
		sum := sha256.Sum256([]byte(key))
		return "balance " + hex.EncodeToString(sum[:8])
	}
	at := time.Now().Add(-time.Minute)
	kept := map[string]any{}
	for _, k := range []struct{ id, key, user, balance string }{
		{"alpha", "alpha-one", "Same", "$1.00"}, {"alpha", "alpha-two", "Same", "$2.00"}, {"beta", "beta-key", "", "$5.00"},
	} {
		kept[k.id+"/"+tag(k.key)] = map[string]any{"at": at, "quota": provider.SubscriptionQuota{Provider: k.id, User: k.user, Balance: k.balance, Windows: []provider.QuotaWindow{}}}
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(provider.Path()), "quotas.json"), mustJSON(kept), 0o600); err != nil {
		t.Fatal(err)
	}
	provider.ForgetKeptCardsForTest()
	provider.ForgetBalances()
	provider.ForgetPlanQuotas()
	pinOf := func(id, key string) string { return id + "/" + provider.KeyID(key) }

	h := lanGuard(New().Handler())
	get := func(path, secret string) []byte {
		t.Helper()
		r := httptest.NewRequest("GET", path, nil)
		r.RemoteAddr = "127.0.0.1:5000"
		if secret != "" {
			r.RemoteAddr = "192.168.1.9:5000"
			r.Header.Set("Authorization", "Bearer "+secret)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
		return w.Body.Bytes()
	}
	type account struct {
		Provider, Pin string
		On            bool
		Models        []string
	}
	type card struct{ Provider, User, Balance, Pin string }
	accounts := func(secret string) []account {
		var out struct{ Data []account }
		if err := json.Unmarshal(get(AccountsPath+"?models=1", secret), &out); err != nil {
			t.Fatal(err)
		}
		return out.Data
	}
	cards := func(secret string) []card {
		var out struct{ Data []card }
		if err := json.Unmarshal(get("/v1/magpie/quotas?kept=1", secret), &out); err != nil {
			t.Fatal(err)
		}
		return out.Data
	}
	// the documented walk: the model's accounts that are on, then the card
	// of each by its pin
	allowance := func(model string, as []account, cs []card) []string {
		var out []string
		for _, a := range as {
			m, ok := strings.CutPrefix(model, a.Provider+"/")
			if !a.On || !ok || !slices.Contains(a.Models, m) {
				continue
			}
			for _, c := range cs {
				if c.Pin == a.Pin {
					out = append(out, a.Pin+" "+c.Balance)
				}
			}
		}
		slices.Sort(out)
		return out
	}

	// the ids the walk starts from are /v1/models' own: owned_by, a
	// slash, and the model's id in the accounts' lists
	type model struct {
		ID      string `json:"id"`
		OwnedBy string `json:"owned_by"`
	}
	var listed struct{ Data []model }
	if err := json.Unmarshal(get("/v1/models", ""), &listed); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"alpha/m1", "beta/o1"} {
		if !slices.ContainsFunc(listed.Data, func(m model) bool {
			return m.ID == want && strings.HasPrefix(want, m.OwnedBy+"/")
		}) {
			t.Errorf("/v1/models lists no %s: %+v", want, listed.Data)
		}
	}

	as, cs := accounts(""), cards("")
	for _, want := range []card{
		{"alpha", "Same", "$1.00", pinOf("alpha", "alpha-one")},
		{"alpha", "Same", "$2.00", pinOf("alpha", "alpha-two")},
		{"beta", "", "$5.00", pinOf("beta", "beta-key")},
	} {
		if !slices.Contains(cs, want) {
			t.Errorf("no card %+v in %+v", want, cs)
		}
	}
	// every pin a card names is an account the list has
	for _, c := range cs {
		if c.Pin != "" && !slices.ContainsFunc(as, func(a account) bool { return a.Pin == c.Pin }) {
			t.Errorf("card %+v names an account the list hasn't", c)
		}
	}
	if got, want := allowance("beta/o1", as, cs), []string{pinOf("beta", "beta-key") + " $5.00"}; !slices.Equal(got, want) {
		t.Errorf("beta/o1, one account: %v, want %v", got, want)
	}
	// two keys serve alpha/m1: two cards, no single allowance
	if got := allowance("alpha/m1", as, cs); len(got) != 2 {
		t.Errorf("alpha/m1, two keys: %v", got)
	}

	// a key held to beta and told its quotas sees beta's account, its
	// card by the same pin, and nothing of alpha
	keys, secrets := newCaller(t, "Beta")
	for _, c := range []struct {
		action string
		in     access.Change
	}{
		{"models-key", access.Change{Key: keys[0].ID, Models: []string{"beta/*"}}},
		{"accounts-key", access.Change{Key: keys[0].ID, Accounts: []string{pinOf("beta", "beta-key")}}},
		{"quotas-key", access.Change{Key: keys[0].ID, Quotas: true}},
	} {
		if _, err := access.Update(c.action, c.in); err != nil {
			t.Fatal(c.action, err)
		}
	}
	as, cs = accounts(secrets[0]), cards(secrets[0])
	if got, want := allowance("beta/o1", as, cs), []string{pinOf("beta", "beta-key") + " $5.00"}; !slices.Equal(got, want) {
		t.Errorf("held key, beta/o1: %v, want %v (accounts %+v, cards %+v)", got, want, as, cs)
	}
	if got := allowance("alpha/m1", as, cs); len(got) != 0 {
		t.Errorf("held key told alpha's allowance: %v", got)
	}
	for _, c := range cs {
		if c.Provider == "alpha" {
			t.Errorf("held key told %+v", c)
		}
	}
}
