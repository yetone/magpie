package davsync

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// savedProxy is the proxy this computer keeps under id, and whether it has
// one.
func savedProxy(id string) (settings.NamedProxy, bool) {
	for _, p := range settings.Load().Proxies {
		if p.ID == id {
			return p, true
		}
	}
	return settings.NamedProxy{}, false
}

func setProxies(t *testing.T, ps []settings.NamedProxy) {
	t.Helper()
	s := settings.Load()
	s.Proxies = ps
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
}

func viaProxyGone(t *testing.T, id string) string {
	t.Helper()
	ps, err := provider.Stored()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ps {
		if p.ID == id {
			return provider.ProxyGone(p)
		}
	}
	t.Fatalf("no provider %s here", id)
	return ""
}

// A provider that chooses a saved proxy ("@px1") works on the computer a
// sync brings it to: the saved proxies come with the providers, their
// passwords only when the providers' keys do, and a password set on the
// computer a keyless sync brought one to stays there (#8634, ManTouMT).
func TestSyncBringsSavedProxies(t *testing.T) {
	for _, keys := range []bool{true, false} {
		t.Run(map[bool]string{true: "keys", false: "keyless"}[keys], func(t *testing.T) {
			fake := &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}
			srv := httptest.NewServer(fake)
			defer srv.Close()
			ctx := context.Background()
			cfg := Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse", Keys: keys}
			a, b := newComputer(t), newComputer(t)
			sync := func(c computer) {
				t.Helper()
				c.use(t)
				if err := Now(ctx); err != nil {
					t.Fatal(err)
				}
			}

			a.use(t)
			setProxies(t, []settings.NamedProxy{{ID: "px1", Name: "Home Proxy", URL: "http://127.0.0.1:7890", User: "alice", Pass: "secret-pass"}})
			id, err := provider.Add(provider.Provider{Name: "My Relay", Chat: "https://api.example.invalid/v1", Key: "sk-test", Models: []string{"gpt-4o"}, Proxy: "@px1"})
			if err != nil {
				t.Fatal(err)
			}
			if err := Configure(cfg); err != nil {
				t.Fatal(err)
			}
			sync(a)

			b.use(t)
			if err := Configure(cfg); err != nil {
				t.Fatal(err)
			}
			sync(b)
			px, ok := savedProxy("px1")
			if !ok {
				t.Fatalf("b has no saved proxy px1 after the sync: %+v", settings.Load().Proxies)
			}
			if px.URL != "http://127.0.0.1:7890" || px.User != "alice" || px.Name != "Home Proxy" {
				t.Fatalf("b's px1 = %+v", px)
			}
			if keys != (px.Pass == "secret-pass") {
				t.Fatalf("b's password %q with keys=%v", px.Pass, keys)
			}
			if gone := viaProxyGone(t, id); gone != "" {
				t.Fatalf("b's provider names a proxy b lacks: %s", gone)
			}

			// b sets its own password for a keyless one
			if !keys {
				px.Pass = "b-pass"
				setProxies(t, []settings.NamedProxy{px})
				sync(b)
			}
			// a moves the proxy: b follows, its own password kept
			a.use(t)
			pa, _ := savedProxy("px1")
			pa.URL = "http://127.0.0.1:7891"
			setProxies(t, []settings.NamedProxy{pa})
			sync(a)
			sync(b)
			px, _ = savedProxy("px1")
			if px.URL != "http://127.0.0.1:7891" {
				t.Fatalf("b's px1 after a moved it = %+v", px)
			}
			if want := map[bool]string{true: "secret-pass", false: "b-pass"}[keys]; px.Pass != want {
				t.Fatalf("b's password %q, want %q", px.Pass, want)
			}
		})
	}
}

// A computer whose syncs came from a magpie before #8634 has the providers
// and not the saved proxies they choose. Its next sync puts the server's
// in once, though nothing changed on either side, and writes nothing to
// the server. After that a proxy taken out here stays out until a sync
// brings the providers in again.
func TestSyncPutsInProxiesOlderSyncsLeftOut(t *testing.T) {
	// cond: the server answers an unchanged file 304, and the sync merges
	// with its own copy of it
	for _, cond := range []bool{false, true} {
		t.Run(map[bool]string{false: "read", true: "not-modified"}[cond], func(t *testing.T) {
			putsInOlderSyncs(t, cond)
		})
	}
}

func putsInOlderSyncs(t *testing.T, cond bool) {
	fake := &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}, cond: cond}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	ctx := context.Background()
	cfg := Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse", Keys: true}
	a, b := newComputer(t), newComputer(t)
	sync := func(c computer) {
		t.Helper()
		c.use(t)
		if err := Now(ctx); err != nil {
			t.Fatal(err)
		}
	}

	a.use(t)
	setProxies(t, []settings.NamedProxy{{ID: "px1", Name: "Home Proxy", URL: "http://127.0.0.1:7890", User: "alice", Pass: "secret-pass"}})
	id, err := provider.Add(provider.Provider{Name: "My Relay", Chat: "https://api.example.invalid/v1", Key: "sk-test", Models: []string{"gpt-4o"}, Proxy: "@px1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	sync(a)
	b.use(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	sync(b)

	// b as an older magpie's syncs left it: no proxies, synced since
	setProxies(t, nil)
	sync(b)
	if _, ok := savedProxy("px1"); ok {
		t.Fatal("a sync brought back a proxy taken out here with nothing changed")
	}
	st := loadState()
	st.Proxies = false // a state file from before the field
	saveState(st)
	puts := func() int {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		return fake.puts
	}
	before := puts()

	sync(b)
	px, ok := savedProxy("px1")
	if !ok || px.URL != "http://127.0.0.1:7890" || px.Pass != "secret-pass" {
		t.Fatalf("b's px1 after its next sync = %+v, %v", px, ok)
	}
	if gone := viaProxyGone(t, id); gone != "" {
		t.Fatalf("b's provider still names a proxy b lacks: %s", gone)
	}
	if n := puts() - before; n != 0 {
		t.Fatalf("putting the proxies in wrote to the server %d times", n)
	}
	if !loadState().Proxies {
		t.Fatal("the state doesn't say the proxies were put in")
	}

	// once only: taken out again here, they stay out
	setProxies(t, nil)
	sync(b)
	sync(b)
	if _, ok := savedProxy("px1"); ok {
		t.Fatal("the proxies were put in again")
	}
}

// Restore from the server brings the saved proxies with the providers, as
// a sync does (#8634).
func TestRestoreBringsSavedProxies(t *testing.T) {
	fake := &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	ctx := context.Background()
	cfg := Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse", Keys: true}
	a, b := newComputer(t), newComputer(t)

	a.use(t)
	setProxies(t, []settings.NamedProxy{{ID: "px1", Name: "Home Proxy", URL: "http://127.0.0.1:7890", User: "alice", Pass: "secret-pass"}})
	id, err := provider.Add(provider.Provider{Name: "My Relay", Chat: "https://api.example.invalid/v1", Key: "sk-test", Models: []string{"gpt-4o"}, Proxy: "@px1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	if err := Now(ctx); err != nil {
		t.Fatal(err)
	}

	b.use(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	if err := Now(ctx); err != nil {
		t.Fatal(err)
	}
	setProxies(t, nil) // as an older magpie's sync left it
	if _, err := Restore(ctx); err != nil {
		t.Fatal(err)
	}
	if px, ok := savedProxy("px1"); !ok || px.Pass != "secret-pass" {
		t.Fatalf("b's px1 after Restore = %+v, %v", px, ok)
	}
	if gone := viaProxyGone(t, id); gone != "" {
		t.Fatalf("b's provider names a proxy b lacks after Restore: %s", gone)
	}
}

// A failover group a provider chooses comes with a sync, its proxies and
// how it picks one with it, and a change to its order on one computer
// reaches the other (Antony Starr on Discord).
func TestSyncBringsAFailoverGroup(t *testing.T) {
	fake := &fakeDAV{files: map[string][]byte{}, etags: map[string]string{}, dirs: map[string]bool{"/dav": true}}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	ctx := context.Background()
	cfg := Config{URL: srv.URL + "/dav/", User: "me", Password: "pw", Passphrase: "correct horse"}
	a, b := newComputer(t), newComputer(t)
	sync := func(c computer) {
		t.Helper()
		c.use(t)
		if err := Now(ctx); err != nil {
			t.Fatal(err)
		}
	}
	a.use(t)
	setProxies(t, []settings.NamedProxy{
		{ID: "px1", Name: "Home", URL: "http://127.0.0.1:7890"},
		{ID: "px2", Name: "Office", URL: "socks5://127.0.0.1:1080"},
		{ID: "px3", Name: "Either", Members: []string{"px1", "px2"}, Mode: settings.ProxyLowestLatency},
	})
	id, err := provider.Add(provider.Provider{Name: "My Relay", Chat: "https://api.example.invalid/v1", Key: "sk-test", Models: []string{"gpt-4o"}, Proxy: "@px3"})
	if err != nil {
		t.Fatal(err)
	}
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	sync(a)
	b.use(t)
	if err := Configure(cfg); err != nil {
		t.Fatal(err)
	}
	sync(b)
	g, ok := savedProxy("px3")
	if !ok || !g.IsGroup() || g.Mode != settings.ProxyLowestLatency || len(g.Members) != 2 || g.Members[0] != "px1" {
		t.Fatalf("b's group = %+v (%v)", g, ok)
	}
	if gone := viaProxyGone(t, id); gone != "" {
		t.Fatalf("b's provider names a proxy b lacks: %s", gone)
	}
	a.use(t)
	ps := settings.Load().Proxies
	for i := range ps {
		if ps[i].ID == "px3" {
			ps[i].Members, ps[i].Mode = []string{"px2", "px1"}, settings.ProxyInOrder
		}
	}
	setProxies(t, ps)
	sync(a)
	sync(b)
	if g, _ := savedProxy("px3"); g.Mode != settings.ProxyInOrder || len(g.Members) != 2 || g.Members[0] != "px2" || g.URL != "socks5://127.0.0.1:1080" {
		t.Fatalf("b's group after a reordered it = %+v", g)
	}
}
