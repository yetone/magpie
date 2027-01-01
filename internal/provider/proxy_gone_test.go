package provider

import (
	"fmt"
	"os"
	"testing"

	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/testenv"
)

func proxyGoneHome(t *testing.T, s settings.Settings) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
}

// Of several saved proxies that aren't here, ProxyGone names the
// provider's own, then the first account's by id, then the first model's
// of its own by id, whatever order a map is walked in.
func TestProxyGoneNamesFirstByKey(t *testing.T) {
	s := settings.Load()
	s.ProxyNames = map[string]string{"a": "Ann", "m": "Mid", "z": "Zed", "o": "Own"}
	s.ModelProxies = map[string]string{"relay/b": "@z", "relay/a": "@a", "other/0": "@m", "relayx/0": "@m"}
	proxyGoneHome(t, s)
	cases := []struct {
		p    Provider
		want string
	}{
		{Provider{ID: "relay", Proxy: "@o", AccountProxies: map[string]string{"acc1": "@m"}}, "Own"},
		{Provider{ID: "relay", AccountProxies: map[string]string{"acc2": "@z", "acc1": "@m", "acc0": "http://direct"}}, "Mid"},
		{Provider{ID: "relay"}, "Ann"},
		{Provider{ID: "other"}, "Mid"},
		{Provider{ID: "none", AccountProxies: map[string]string{"a": "", "b": "direct"}}, ""},
	}
	for i, c := range cases {
		for range 50 {
			if got := ProxyGone(c.p); got != c.want {
				t.Fatalf("case %d: ProxyGone = %q, want %q", i, got, c.want)
			}
		}
	}
}

// With nothing missing, ProxyGone allocates nothing beyond reading the
// settings: it sorted each map's keys into a list first, for every
// provider of every Providers refresh.
func TestProxyGoneMakesNoLists(t *testing.T) {
	if raceOn {
		t.Skip("allocation counts differ under -race")
	}
	s := settings.Load()
	s.ModelProxies = map[string]string{}
	acc := map[string]string{}
	for i := range 20 {
		s.ModelProxies[fmt.Sprintf("relay/m%d", i)] = "http://127.0.0.1:8080"
		acc[fmt.Sprintf("acc%d", i)] = "http://127.0.0.1:8080"
	}
	proxyGoneHome(t, s)
	p := Provider{ID: "relay", AccountProxies: acc}
	ProxyGone(p)
	base := testenv.AllocsPerRun(50, func() { _ = settings.Shared() })
	got := testenv.AllocsPerRun(50, func() {
		if ProxyGone(p) != "" {
			t.Fatal("a proxy is missing")
		}
	})
	if got > base {
		t.Fatalf("ProxyGone made %v allocations, reading the settings %v", got, base)
	}
}
