package davsync

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/settings"
)

// Sync and backup takes a proxy of its own (yue_chen_0218 on X: the sync
// server wants another route than the vendors). SyncProxy is used while
// the global proxy is direct and while it is another proxy, a saved proxy
// is taken by reference, unset follows the global proxy as sync always
// did, and direct goes through neither. Every server's client is
// syncClient (WebDAV wraps its transport for digest logins, GitHub copies
// it), so the choice is made there.
func TestSyncTakesItsOwnProxy(t *testing.T) {
	h := t.TempDir()
	t.Setenv("HOME", h)
	t.Setenv("USERPROFILE", h)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(h, ".config"))
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(k, "")
	}
	var mu sync.Mutex
	hits := map[string]int{}
	serve := func(name string) *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			hits[name]++
			mu.Unlock()
			fmt.Fprint(w, "ok")
		}))
		t.Cleanup(s.Close)
		return s
	}
	own, global, saved := serve("own"), serve("global"), serve("saved")

	// magpie's own transport, as the app installs it, put back after
	tr := http.DefaultTransport.(*http.Transport)
	wasProxy, wasClient := tr.Proxy, http.DefaultClient.Transport
	t.Cleanup(func() { tr.Proxy, http.DefaultClient.Transport = wasProxy, wasClient })
	netproxy.Install()

	// a server that resolves nowhere: only a proxy can answer for it
	const server = "http://dav.magpie.invalid/magpie/"
	ask := func(s settings.Settings) error {
		t.Helper()
		if err := settings.Save(s); err != nil {
			t.Fatal(err)
		}
		res, err := syncClient.Get(server)
		if err == nil {
			res.Body.Close()
		}
		return err
	}
	want := func(own_, global_, saved_ int) {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		if hits["own"] != own_ || hits["global"] != global_ || hits["saved"] != saved_ {
			t.Fatalf("hits own/global/saved = %d/%d/%d, want %d/%d/%d", hits["own"], hits["global"], hits["saved"], own_, global_, saved_)
		}
	}
	// global direct, sync through its own proxy
	if err := ask(settings.Settings{Proxy: "direct", SyncProxy: own.URL}); err != nil {
		t.Fatal(err)
	}
	want(1, 0, 0)
	// the global proxy elsewhere: sync's own still wins
	if err := ask(settings.Settings{Proxy: global.URL, SyncProxy: own.URL}); err != nil {
		t.Fatal(err)
	}
	want(2, 0, 0)
	// a saved proxy, by reference
	px := []settings.NamedProxy{{ID: "nas", Name: "NAS route", URL: saved.URL}}
	if err := ask(settings.Settings{Proxy: global.URL, Proxies: px, SyncProxy: settings.ProxyRef("nas")}); err != nil {
		t.Fatal(err)
	}
	want(2, 0, 1)
	// unset: the global proxy, as before
	if err := ask(settings.Settings{Proxy: global.URL}); err != nil {
		t.Fatal(err)
	}
	want(2, 1, 1)
	// direct for sync while the global proxy is set: neither proxy is asked,
	// and the server, resolving nowhere, can't be reached
	if err := ask(settings.Settings{Proxy: global.URL, SyncProxy: "direct"}); err == nil {
		t.Fatal("a direct sync reached a server that resolves nowhere")
	}
	want(2, 1, 1)
}
