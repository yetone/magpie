package settings

import "testing"

// The remembered custom proxy holds the proxy's login, so it is this
// computer's own as the proxy is: a sync or a restored backup keeps the
// one here and never brings another computer's.
func TestProxyCustomOwn(t *testing.T) {
	from := Settings{Theme: "dark", Proxy: "direct", ProxyCustom: "socks5://a:b@there:1080"}
	from.KeepOwn(Settings{ProxyCustom: "socks5://c:d@here:1080"})
	if from.ProxyCustom != "socks5://c:d@here:1080" || from.Theme != "dark" {
		t.Fatalf("KeepOwn: %+v", from)
	}
	from.KeepOwn(Settings{})
	if from.ProxyCustom != "" {
		t.Fatal("another computer's proxy login taken here")
	}
}

// Plugin downloads' proxy, and the one remembered for its Custom, are
// this computer's own as the proxy is.
func TestPluginProxyOwn(t *testing.T) {
	from := Settings{Theme: "dark", PluginProxy: "socks5://a:b@there:1080", PluginProxyCustom: "socks5://a:b@there:1080"}
	from.KeepOwn(Settings{PluginProxy: "direct", PluginProxyCustom: "http://c:d@here:8080"})
	if from.PluginProxy != "direct" || from.PluginProxyCustom != "http://c:d@here:8080" || from.Theme != "dark" {
		t.Fatalf("KeepOwn: %+v", from)
	}
	from.KeepOwn(Settings{})
	if from.PluginProxy != "" || from.PluginProxyCustom != "" {
		t.Fatal("another computer's plugin proxy taken here")
	}
}

// Plugin downloads' proxy is checked as the proxy is, and the last of the
// user's own is remembered for Custom while it follows or goes direct.
func TestPluginProxySaved(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := Save(Settings{PluginProxy: " socks5://u:p@127.0.0.1:1080 "}); err != nil {
		t.Fatal(err)
	}
	if s := Load(); s.PluginProxy != "socks5://u:p@127.0.0.1:1080" || s.PluginProxyCustom != s.PluginProxy || s.Proxy != "" {
		t.Fatalf("%+v", s)
	}
	if err := Save(Settings{PluginProxy: "direct", PluginProxyCustom: Load().PluginProxyCustom}); err != nil {
		t.Fatal(err)
	}
	if s := Load(); s.PluginProxy != "direct" || s.PluginProxyCustom != "socks5://u:p@127.0.0.1:1080" {
		t.Fatalf("%+v", s)
	}
	if Save(Settings{PluginProxy: "ftp://x:21"}) == nil {
		t.Fatal("an ftp proxy accepted")
	}
	if Load().PluginProxy != "direct" {
		t.Fatal("a refused value overwrote the saved one")
	}
}

func TestUpdateProxyOwn(t *testing.T) {
	from := Settings{Theme: "dark", UpdateProxy: "socks5://a:b@there:1080", UpdateProxyCustom: "socks5://a:b@there:1080"}
	from.KeepOwn(Settings{UpdateProxy: "direct", UpdateProxyCustom: "http://c:d@here:8080"})
	if from.UpdateProxy != "direct" || from.UpdateProxyCustom != "http://c:d@here:8080" || from.Theme != "dark" {
		t.Fatalf("a sync changed this computer's update proxy: %+v", from)
	}
}

func TestUpdateProxySaved(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := Save(Settings{UpdateProxy: " socks5://u:p@127.0.0.1:1080 "}); err != nil {
		t.Fatal(err)
	}
	if s := Load(); s.UpdateProxy != "socks5://u:p@127.0.0.1:1080" || s.UpdateProxyCustom != s.UpdateProxy || s.Proxy != "" || s.PluginProxy != "" {
		t.Fatalf("saved %+v", s)
	}
	if err := Save(Settings{UpdateProxy: "direct", UpdateProxyCustom: Load().UpdateProxyCustom}); err != nil {
		t.Fatal(err)
	}
	if s := Load(); s.UpdateProxy != "direct" || s.UpdateProxyCustom != "socks5://u:p@127.0.0.1:1080" {
		t.Fatalf("direct lost the remembered address: %+v", s)
	}
	if Save(Settings{UpdateProxy: "ftp://x:21"}) == nil {
		t.Fatal("ftp:// taken as a proxy")
	}
}

// Sync and backup's own proxy (yue_chen_0218 on X) stays on this computer
// and is saved, remembered and checked as the update proxy is.
func TestSyncProxyOwn(t *testing.T) {
	from := Settings{Theme: "dark", SyncProxy: "socks5://a:b@there:1080", SyncProxyCustom: "socks5://a:b@there:1080"}
	from.KeepOwn(Settings{SyncProxy: "direct", SyncProxyCustom: "http://c:d@here:8080"})
	if from.SyncProxy != "direct" || from.SyncProxyCustom != "http://c:d@here:8080" || from.Theme != "dark" {
		t.Fatalf("a sync changed this computer's sync proxy: %+v", from)
	}
}

func TestSyncProxySaved(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := Save(Settings{SyncProxy: " socks5://u:p@127.0.0.1:1080 "}); err != nil {
		t.Fatal(err)
	}
	if s := Load(); s.SyncProxy != "socks5://u:p@127.0.0.1:1080" || s.SyncProxyCustom != s.SyncProxy || s.Proxy != "" || s.UpdateProxy != "" {
		t.Fatalf("saved %+v", s)
	}
	if err := Save(Settings{SyncProxy: "direct", SyncProxyCustom: Load().SyncProxyCustom}); err != nil {
		t.Fatal(err)
	}
	if s := Load(); s.SyncProxy != "direct" || s.SyncProxyCustom != "socks5://u:p@127.0.0.1:1080" {
		t.Fatalf("direct lost the remembered address: %+v", s)
	}
	if Save(Settings{SyncProxy: "ftp://x:21"}) == nil {
		t.Fatal("ftp:// taken as a proxy")
	}
	if Save(Settings{SyncProxy: ProxyRef("gone")}) == nil {
		t.Fatal("a saved proxy that isn't there taken")
	}
	if err := Save(Settings{Proxies: []NamedProxy{{ID: "nas", Name: "NAS", URL: "http://10.0.0.9:3128"}}, SyncProxy: ProxyRef("nas"), SyncProxyCustom: Load().SyncProxyCustom}); err != nil {
		t.Fatal(err)
	}
	if s := Load(); s.SyncProxy != ProxyRef("nas") || s.SyncProxyCustom != "socks5://u:p@127.0.0.1:1080" {
		t.Fatalf("a saved proxy by reference: %+v", s)
	}
}
