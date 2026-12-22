package gateway

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Cheapest first weighs each key of a relay at its own price rate, on a
// price the user set for the model too (cxzlw on Discord: keys 008 and
// 015 of one relay, at 0.08 and 0.15, were both shown at the model's
// $0.30/$1.20 and sent in the list's order). A key with no rate of its
// own bills the set price as set, the provider's rate left out of it.
func TestCheapestFirstPricesEachKeyAtItsRate(t *testing.T) {
	fresh(t)
	up := httptest.NewServer(http.HandlerFunc(streamed))
	t.Cleanup(up.Close)
	to, _ := url.Parse(up.URL)
	if err := provider.Save(provider.Provider{ID: "cy", Name: "ciyuanshen", Key: "sk-plain", KeyName: "plain", Chat: "https://relay.example/v1",
		Models: []string{"deepseek-v4-flash"}, PriceRate: 0.5,
		Keys: []provider.KeyAccount{{Name: "015", Key: "sk-015"}, {Name: "008", Key: "sk-008"}}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetKeyPriceRate("cy", "008", new(0.08)); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetKeyPriceRate("cy", "015", new(0.15)); err != nil {
		t.Fatal(err)
	}
	f := func(v float64) *float64 { return &v }
	if err := settings.Save(settings.Settings{ModelPrices: map[string]settings.ModelPrice{
		"cy/deepseek-v4-flash": {Input: f(0.30), Output: f(1.20), CacheRead: f(0.03), CacheWrite: f(0)},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{Name: "C", Members: []string{"cy/deepseek-v4-flash"}, Routing: provider.Cheapest}); err != nil {
		t.Fatal(err)
	}
	s := New()
	s.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		r.URL.Scheme, r.URL.Host = to.Scheme, to.Host
		return http.DefaultTransport.RoundTrip(r)
	})}
	old := priceClock
	priceClock = func() time.Time { return time.Date(2026, 10, 28, 14, 0, 0, 0, time.UTC) }
	defer func() { priceClock = old }()
	code, body := postAs(t, s, "", `{"model":"group/c","stream":true,"messages":[{"role":"user","content":"x"}]}`)
	if code != 200 {
		t.Fatalf("code %d: %s", code, body)
	}
	r := s.trace.routes[len(s.trace.routes)-1]
	want := []struct {
		who     string
		in, out float64
	}{{"008", 0.024, 0.096}, {"015", 0.045, 0.18}, {"plain", 0.30, 1.20}}
	if len(r.Order) != len(want) {
		t.Fatalf("%d rows: %+v", len(r.Order), r.Order)
	}
	near := func(a, b float64) bool { return a-b < 1e-9 && b-a < 1e-9 }
	for i, w := range want {
		g := r.Order[i]
		if g.Who != w.who || g.Price == nil || !near(g.Price.Input, w.in) || !near(g.Price.Output, w.out) {
			t.Errorf("row %d: %s %+v, want %s at $%v/$%v", i, g.Who, g.Price, w.who, w.in, w.out)
		}
	}
}
