package usage

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
)

// A plugin account's calls made outside magpie are read as that account,
// through the proxy its requests go through: its own, else its
// provider's, never the global one past them (chen on Discord: each
// account given a proxy of its own so they don't share one address).
func TestOutsideCallsGoThroughTheAccountsProxy(t *testing.T) {
	settleHome(t)
	forgetOutside()
	t.Cleanup(forgetOutside)
	const own, prov = "http://10.0.0.7:3128", "socks5://10.0.0.8:1080"
	// the plugin's proxies, as the editor keeps them, and its sign-ins, as
	// the accounts list does
	dir := filepath.Dir(provider.Path())
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	providers := `{"providers":[{"id":"fakeco","proxy":"` + prov + `","accountProxies":{"own@fake":"` + own + `"}}]}`
	logins := `[{"agent":"plugin:fakeco","user":"Own@Fake","home":"k-own"},{"agent":"plugin:fakeco","user":"prov@fake","home":"k-prov"}]`
	for name, body := range map[string]string{"providers.json": providers, "logins.json": logins} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if u := provider.PluginAccountUser("fakeco", "k-own"); u != "Own@Fake" {
		t.Fatalf("k-own's account is %q", u)
	}
	was := outsideIO
	t.Cleanup(func() { outsideIO = was })
	via := map[string]string{}
	outsideIO.providers = func() []plugin.Provider {
		return []plugin.Provider{{ID: "fakeco", Calls: true, Accounts: []plugin.Account{{Key: "k-own"}, {Key: "k-prov"}}}}
	}
	outsideIO.calls = func(ctx context.Context, id, account string, since time.Time) ([]plugin.OutsideCall, error) {
		via[account] = netproxy.Choice(ctx)
		return nil, nil
	}
	outsideIO.now = time.Now
	ReadOutsideCalls(context.Background())
	if via["k-own"] != own || via["k-prov"] != prov || len(via) != 2 {
		t.Fatalf("read through %v, want k-own through %q and k-prov through %q", via, own, prov)
	}
}
