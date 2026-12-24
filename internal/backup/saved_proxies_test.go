package backup

import (
	"encoding/json"
	"net"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// A provider that names a saved proxy ("@id") works on the computer it is
// carried to with no setup: the list goes with the providers, the passwords
// only when their keys do. One that still names a proxy this computer lacks
// fails, and says which (@tsingchao on X).
func TestSavedProxiesTravelWithProviders(t *testing.T) {
	for _, keys := range []bool{false, true} {
		t.Run(map[bool]string{false: "keyless", true: "keys"}[keys], func(t *testing.T) {
			home(t)
			s := settings.Load()
			s.Proxies = []settings.NamedProxy{{ID: "px1", Name: "Office", URL: "http://10.0.0.1:8080", User: "me", Pass: "hunter2"}}
			if err := settings.Save(s); err != nil {
				t.Fatal(err)
			}
			id, err := provider.Add(provider.Provider{Name: "Via office", Chat: "https://a.example.com/v1", Key: "sk-a", Models: []string{"m"}, Proxy: "@px1"})
			if err != nil {
				t.Fatal(err)
			}
			b, err := Collect(keys, "test")
			if err != nil {
				t.Fatal(err)
			}
			if b.Proxies == nil || len(*b.Proxies) != 1 {
				t.Fatalf("the bundle holds no saved proxy: %+v", b.Proxies)
			}
			if b.Settings != nil && len(b.Settings.Proxies) != 0 {
				t.Fatal("the list rides in Settings too, passwords and all")
			}
			if got := (*b.Proxies)[0].Pass; keys != (got != "") {
				t.Fatalf("password in the bundle = %q with keys=%v", got, keys)
			}

			home(t) // the other computer, which has no proxies
			if _, err := Restore(b, Parts{Providers: true}); err != nil {
				t.Fatal(err)
			}
			if provider.ProxyGone(mustProvider(t, id)) != "" {
				t.Fatal("the provider's proxy is missing after the restore")
			}
			u, err := netproxy.Parse("@px1")
			if err != nil || u.Host != "10.0.0.1:8080" {
				t.Fatalf("Parse(@px1) = %v, %v", u, err)
			}
			if pass, _ := u.User.Password(); keys != (pass == "hunter2") {
				t.Fatalf("restored password %q with keys=%v", pass, keys)
			}

			// no list came (an older magpie): fails closed, naming the proxy it was
			s2 := settings.Load()
			s2.Proxies = nil
			if err := settings.Save(s2); err != nil {
				t.Fatal(err)
			}
			if _, err := netproxy.Parse("@px1"); err == nil || !strings.Contains(err.Error(), "Office") {
				t.Fatalf("a missing proxy's error must name it: %v", err)
			}
			if got := provider.ProxyGone(mustProvider(t, id)); got != "Office" {
				t.Fatalf("ProxyGone = %q, want Office", got)
			}
		})
	}
}

func mustProvider(t *testing.T, id string) provider.Provider {
	t.Helper()
	for _, p := range provider.All() {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("no provider %q", id)
	return provider.Provider{}
}

func TestMergeProxies(t *testing.T) {
	cur := []settings.NamedProxy{{ID: "a", Name: "Home", URL: "http://h:1", Pass: "mine"}, {ID: "b", Name: "Lab", URL: "http://l:1"}}
	in := []settings.NamedProxy{{ID: "a", Name: "Home", URL: "http://h:2"}, {ID: "c", Name: "lab", URL: "http://c:1", Pass: "theirs"}}
	got := settings.MergeProxies(cur, in, false)
	if len(got) != 3 || got[0].URL != "http://h:2" || got[0].Pass != "mine" || got[1].ID != "b" || got[2].Pass != "" || got[2].Name == "lab" {
		t.Fatalf("%+v", got)
	}
	if got = settings.MergeProxies(cur, in, true); got[0].Pass != "" && got[2].Pass != "theirs" {
		t.Fatalf("%+v", got)
	}
}

// The update webhook of a magpie in a container is its own: a backup, with
// keys or without, never carries its address or token (a redeploy
// webhook's path is its key), and a restore keeps the one set here.
func TestUpdateHookStaysHome(t *testing.T) {
	for _, keys := range []bool{false, true} {
		home(t)
		s := settings.Load()
		s.UpdateHook, s.UpdateHookToken = "http://watchtower:8080/v1/update/s3cr3t-path", "s3cr3t-token"
		if err := settings.Save(s); err != nil {
			t.Fatal(err)
		}
		b, err := Collect(keys, "test")
		if err != nil {
			t.Fatal(err)
		}
		if b.Settings == nil || b.Settings.UpdateHook != "" || b.Settings.UpdateHookToken != "" {
			t.Fatalf("keys=%v: the bundle carries the update webhook: %+v", keys, b.Settings)
		}
		// restored over another container's: that one's is kept
		home(t)
		s = settings.Load()
		s.UpdateHook, s.UpdateHookToken = "http://watchtower:8080/v1/update", "here"
		if err := settings.Save(s); err != nil {
			t.Fatal(err)
		}
		incoming := *b.Settings
		incoming.UpdateHook, incoming.UpdateHookToken = "http://elsewhere/hook", "theirs"
		b.Settings = &incoming
		if _, err := Restore(b, Parts{Settings: true}); err != nil {
			t.Fatal(err)
		}
		if s := settings.Load(); s.UpdateHook != "http://watchtower:8080/v1/update" || s.UpdateHookToken != "here" {
			t.Fatalf("keys=%v: a restore changed this container's webhook: %q %q", keys, s.UpdateHook, s.UpdateHookToken)
		}
	}
}

// A failover group goes into a backup with its proxies and comes back a
// group. An older magpie, which doesn't know groups, reads one as its
// first proxy; what it writes back (the same entry, no members) leaves
// the group a group here, and an address it changed makes it that proxy.
//
// Both proxies take connections: a group's members are measured in the
// background as it is first used, and of two that take none the one
// refused first would be the group's first.
func TestFailoverGroupInABackup(t *testing.T) {
	home(t)
	var addr [2]string
	for i := range addr {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		addr[i] = l.Addr().String()
	}
	s := settings.Load()
	s.Proxies = []settings.NamedProxy{
		{ID: "px1", Name: "Home", URL: "http://" + addr[0], User: "me", Pass: "hunter2"},
		{ID: "px2", Name: "Office", URL: "http://" + addr[1]},
		{ID: "px3", Name: "Either", Members: []string{"px1", "px2"}},
	}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Add(provider.Provider{Name: "Via either", Chat: "https://a.example.com/v1", Key: "sk-a", Models: []string{"m"}, Proxy: "@px3"}); err != nil {
		t.Fatal(err)
	}
	b, err := Collect(true, "test")
	if err != nil {
		t.Fatal(err)
	}
	// what an older magpie keeps of each: the fields it knows
	type older struct {
		ID, Name, URL, User, Pass, Key, HostKey string
	}
	raw, _ := json.Marshal(*b.Proxies)
	var old []older
	if err := json.Unmarshal(raw, &old); err != nil || len(old) != 3 || old[2].URL != "http://"+addr[0] || old[2].User != "me" || old[2].Pass != "hunter2" {
		t.Fatalf("an older magpie reads the group as %+v (%v)", old, err)
	}
	home(t)
	if _, err := Restore(b, Parts{Providers: true}); err != nil {
		t.Fatal(err)
	}
	g := settings.Load().Proxies[2]
	if !g.IsGroup() || len(g.Members) != 2 || g.Members[1] != "px2" {
		t.Fatalf("restored: %+v", g)
	}
	if u, err := netproxy.Parse("@px3"); err != nil || u.Host != addr[0] {
		t.Fatalf("Parse(@px3) = %v, %v", u, err)
	}
	back := func(url string) []settings.NamedProxy {
		var in []settings.NamedProxy
		for _, o := range old {
			if o.ID == "px3" && url != "" {
				o.URL = url
			}
			in = append(in, settings.NamedProxy{ID: o.ID, Name: o.Name, URL: o.URL, User: o.User, Pass: o.Pass})
		}
		return in
	}
	if err := settings.RestoreProxies(back(""), true); err != nil {
		t.Fatal(err)
	}
	if g := settings.Load().Proxies[2]; !g.IsGroup() || len(g.Members) != 2 {
		t.Fatalf("an older magpie's copy undid the group: %+v", g)
	}
	if err := settings.RestoreProxies(back("http://10.0.0.9:8080"), true); err != nil {
		t.Fatal(err)
	}
	if g := settings.Load().Proxies[2]; g.IsGroup() || g.URL != "http://10.0.0.9:8080" {
		t.Fatalf("an older magpie's edit is lost: %+v", g)
	}
}
