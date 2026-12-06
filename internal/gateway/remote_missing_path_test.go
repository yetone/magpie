package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/provider"
)

// TestRemotePathNotPassedIsNotTooOld: a Remote magpie whose reads of its
// key's limit and its cards were answered 404 was told to update magpie
// there, while both computers ran v0.1.5452 (yunma1688 on X, a gateway
// shared through a Cloudflare tunnel). A 404 says only that what answered
// at the address didn't have the path. Here a tunnel in front of a
// current magpie passes its model routes and not /v1/magpie/…: the cards
// name the release the magpie runs and what answered, never "too old".
// A magpie that does run a release from before the reads is still told
// to update, and an address where no magpie answers is said as such.
func TestRemotePathNotPassedIsNotTooOld(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	budget.Forget()
	limitedUpstream(t, 0)
	was := Version
	Version = "0.1.5452"
	t.Cleanup(func() { Version = was })
	keys, secrets := newCaller(t, "Magpie", "Cloudflare Share")
	for _, k := range keys {
		if _, err := access.Update("quotas-key", access.Change{Key: k.ID, Quotas: true}); err != nil {
			t.Fatal(err)
		}
	}
	gw := httptest.NewServer(lanGuard(New().Handler()))
	defer gw.Close()
	u, _ := url.Parse(gw.URL)
	rp := httputil.NewSingleHostReverseProxy(u)
	pass := rp.Director
	rp.Director = func(r *http.Request) {
		pass(r)
		r.Host = "magpie.example.com"
		r.Header.Set("Cf-Connecting-IP", "203.0.113.9")
		r.Header.Set("X-Forwarded-For", "203.0.113.9")
		r.Header.Set("X-Forwarded-Proto", "https")
	}
	// the tunnel passes the model routes and the info at /v1, as an
	// ingress with path rules would, and answers anything else itself
	tunnel := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/magpie/") {
			http.NotFound(w, r)
			return
		}
		rp.ServeHTTP(w, r)
	}))
	defer tunnel.Close()
	// a magpie from before either read: its info at its root (GET /v1
	// came after), and nothing else
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			writeJSON(w, 200, map[string]any{"name": "magpie", "version": "0.1.600"})
			return
		}
		http.NotFound(w, r)
	}))
	defer old.Close()
	// no magpie at all
	other := httptest.NewServer(http.NotFoundHandler())
	defer other.Close()
	for _, p := range []provider.Provider{
		{ID: "tun", Name: "Cloudflare Share", Key: secrets[1], Chat: tunnel.URL},
		{ID: "old", Name: "Old", Key: secrets[0], Chat: old.URL},
		{ID: "other", Name: "Other", Key: secrets[0], Chat: other.URL},
	} {
		p.Preset = provider.RemoteMagpiePreset
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	provider.ForgetRemoteCardsForTest()
	got := map[string]string{}
	for _, q := range provider.RemoteCards(context.Background()) {
		got[q.Provider] = q.Error
	}
	want := map[string]string{
		"tun/~keys":   "remote magpie runs 0.1.5452, which serves this read, but " + tunnel.URL + "/v1/magpie/limit answered 404 Not Found",
		"tun":         "remote magpie runs 0.1.5452, which serves this read, but " + tunnel.URL + "/v1/magpie/quotas/cards answered 404 Not Found",
		"old/~keys":   "remote magpie is too old to tell this key's limit",
		"old":         "remote magpie doesn't share its quotas",
		"other/~keys": "remote magpie's address answered 404 Not Found for " + other.URL + "/v1/magpie/limit, and 404 Not Found for GET /v1 and 404 Not Found for GET /",
		"other":       "remote magpie's address answered 404 Not Found for " + other.URL + "/v1/magpie/quotas/cards, and 404 Not Found for GET /v1 and 404 Not Found for GET /",
	}
	for id, w := range want {
		if !strings.HasPrefix(got[id], w) {
			t.Errorf("%s's card says %q, want it to start %q", id, got[id], w)
		}
	}
	// the same magpie through no tunnel reads as it should
	if err := provider.Save(provider.Provider{ID: "home", Name: "magpie", Preset: provider.RemoteMagpiePreset, Key: secrets[0], Chat: gw.URL}); err != nil {
		t.Fatal(err)
	}
	provider.ForgetRemoteCardsForTest()
	for _, q := range provider.RemoteCards(context.Background()) {
		if q.Provider == "home/~keys" && q.Error != "" {
			t.Errorf("home/~keys: %q, want its key's limit read", q.Error)
		}
	}
}
