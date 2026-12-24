package gateway

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// #9997: a provider's keys not read yet are asked for their lists first,
// but not one the gateway passes over: resting, or at the usage or spend
// cap set on it. A rest of one of its models alone doesn't hold the key.
func TestHeldKeyIsNotAskedForItsList(t *testing.T) {
	fresh(t)
	s := settings.Load()
	s.ModelPrices = map[string]settings.ModelPrice{"relay/m1": {Input: new(1.0), Output: new(1.0), CacheRead: new(0.0), CacheWrite: new(0.0)}}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	of := map[string]provider.Allowance{"k-capped": week(99, now.Add(time.Hour)), "k-free": week(10, now.Add(time.Hour))}
	keyWindows(t, of)
	var mu sync.Mutex
	var asked []string
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		mu.Unlock()
		w.Write([]byte(`{"data":[{"id":"m1"}]}`))
	}))
	t.Cleanup(up.Close)
	since := now.Add(-time.Hour).UTC().Truncate(time.Second)
	p := provider.Provider{ID: "relay", Name: "Relay", Chat: up.URL + "/v1", Key: "k-free",
		Keys:         []provider.KeyAccount{{Key: "k-resting"}, {Key: "k-capped"}, {Key: "k-spent"}, {Key: "k-model"}, {Key: "k-off", Off: true}},
		AccountCaps:  map[string]int{provider.KeyID("k-capped"): 90, provider.KeyID("k-free"): 90},
		KeySpendCaps: map[string]provider.SpendCap{provider.KeyID("k-spent"): {USD: 0.5, Period: provider.SpendTotal, Since: since}}}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	// a dollar spent on k-spent
	usage.Append(usage.Record{Time: now.Add(-time.Minute), Agent: "codex", Provider: "relay", Model: "m1", ProviderKeyID: provider.KeyID("k-spent"), Input: 1e6, Status: 200})
	rest := func(k string) {
		restingUntil.Lock()
		defer restingUntil.Unlock()
		restingUntil.m[k] = time.Now().Add(time.Hour)
	}
	rest("relay#" + provider.KeyID("k-resting"))
	rest("relay#" + provider.KeyID("k-model") + "/m1")
	fetch := func() (string, *provider.KeysRead) {
		t.Helper()
		asked = nil
		ctx, read := provider.CountKeysRead(t.Context())
		if _, err := p.Fetch(ctx); err != nil {
			t.Fatal(err)
		}
		slices.Sort(asked)
		return strings.Join(asked, " "), read
	}
	if got, read := fetch(); got != "k-free k-model" || read.Keys != 5 || read.Unread != 3 {
		t.Errorf("asked %q, %+v, want k-free and k-model alone, 3 of 5 not read", got, *read)
	}
	// each let go: all are asked
	restingUntil.Lock()
	clear(restingUntil.m)
	restingUntil.Unlock()
	delete(of, "k-capped")
	p.KeySpendCaps = nil
	if got, read := fetch(); got != "k-capped k-free k-model k-resting k-spent" || read.Unread != 0 {
		t.Errorf("none held: asked %q, %+v", got, *read)
	}
}
