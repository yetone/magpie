package provider

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/testenv"
)

// A card's button (auth.action) is run as its account, so it goes
// through the proxy that account's requests go through: its own, else
// its provider's, never the global one past them (chen on Discord: each
// account given a proxy of its own so they don't share one address). A
// card the plugin names differently from the sign-in is still its
// account's.
func TestPluginCardActionGoesThroughItsProxy(t *testing.T) {
	bun := testenv.Bun(t)
	home := claudeHome(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Setenv("FAKE_ACTIONS", filepath.Join(home, "actions"))
	t.Cleanup(plugin.Settle)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	for _, team := range []string{"a", "full"} {
		st, err := StartPluginSignIn("fakeco", 1, map[string]string{"where": "work", "team": team})
		if err != nil {
			t.Fatal(err)
		}
		if err := SubmitSignInCallback(st.ID, "good"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	keys := map[string]string{}
	for _, l := range pluginLogins(mustPlugin(t)) {
		keys[l.User] = l.acct.Key
	}
	if keys["a@fake"] == "" || keys["full@fake"] == "" {
		t.Fatalf("the accounts: %v", keys)
	}
	const own, prov = "http://10.0.0.7:3128", "socks5://10.0.0.8:1080"
	setProxies(t, PluginID("fakeco"), prov, map[string]string{"a@fake": own})

	was := pluginAccountAction
	t.Cleanup(func() { pluginAccountAction = was })
	via := map[string]string{}
	pluginAccountAction = func(ctx context.Context, provider, account, id string) (plugin.ActionResult, error) {
		via[account] = netproxy.Choice(ctx)
		return plugin.ActionResult{Message: "done"}, nil
	}
	press := func(user string) string {
		t.Helper()
		clear(via)
		if _, err := RunPluginAction(ctx, "fakeco", user, "top-up"); err != nil {
			t.Fatalf("%s: %v", user, err)
		}
		if len(via) != 1 {
			t.Fatalf("%s: ran %v", user, via)
		}
		for _, v := range via {
			return v
		}
		return ""
	}
	if v := press("a@fake"); v != own || via[keys["a@fake"]] != own {
		t.Errorf("the account with its own proxy: through %q (%v), want %q", v, via, own)
	}
	if v := press("Full@Fake"); v != prov || via[keys["full@fake"]] != prov {
		t.Errorf("the account following its provider: through %q (%v), want %q", v, via, prov)
	}
	// the plugin's own name for a@fake on its card
	notePluginCardKey(PluginID("fakeco"), "Team A owner", keys["a@fake"])
	t.Cleanup(func() {
		pluginCardKeys.Lock()
		delete(pluginCardKeys.m, PluginID("fakeco")+"\x00team a owner")
		pluginCardKeys.Unlock()
	})
	if v := press("Team A owner"); v != own || via[keys["a@fake"]] != own {
		t.Errorf("a card named by the plugin: through %q (%v), want a@fake's %q", v, via, own)
	}
}
