package provider

import (
	"context"
	"testing"

	"github.com/yetone/magpie/internal/netproxy"
	"github.com/yetone/magpie/internal/settings"
)

// A model's proxy is read as the user wrote it, saved from the editor's
// Save with the model's other settings, wins over the provider's, its
// accounts' and keys' own, and moves with the provider when it is
// renamed.
func TestModelProxyChoice(t *testing.T) {
	for in, want := range map[string]string{
		"": "", " provider ": "", "Default": "", "direct": "direct", "OFF": "direct", "none": "direct",
		"global": ModelProxyGlobal, "settings": ModelProxyGlobal, "http://10.0.0.1:8080": "http://10.0.0.1:8080",
	} {
		if got, err := CleanModelProxy(in); err != nil || got != want {
			t.Fatalf("%q: %q %v, want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"ftp://x", "@nobody"} {
		if _, err := CleanModelProxy(bad); err == nil {
			t.Fatalf("%q was taken", bad)
		}
	}

	prefsHome(t)
	pa, err := Find("a")
	if err != nil {
		t.Fatal(err)
	}
	pa.Proxy = "http://10.0.0.2:1"
	pa.AccountProxies = map[string]string{keyID(pa.Key): "http://10.0.0.3:1"}
	if err := Save(*pa); err != nil {
		t.Fatal(err)
	}
	pa, _ = Find("a")
	base := pa.ProxyChoice()
	if base != "http://10.0.0.3:1" {
		t.Fatalf("the key's own proxy: %q", base)
	}
	if got := pa.ProxyChoiceFor("sol"); got != base {
		t.Fatalf("no model proxy: %q, want the provider's %q", got, base)
	}
	direct, global := "direct", "global"
	if err := SetModelPrefs("a", map[string]ModelPref{"sol": {Proxy: &direct}}); err != nil {
		t.Fatal(err)
	}
	if got := pa.ProxyChoiceFor("sol"); got != "direct" {
		t.Fatalf("direct: %q", got)
	}
	if got := netproxy.Choice(pa.Via(WithModel(context.Background(), "a", "sol"))); got != "direct" {
		t.Fatalf("Via: %q", got)
	}
	if got := netproxy.Choice(pa.Via(context.Background())); got != base {
		t.Fatalf("no model named: %q, want %q", got, base)
	}
	if err := SetModelPrefs("a", map[string]ModelPref{"sol": {Proxy: &global}}); err != nil {
		t.Fatal(err)
	}
	if got := pa.ProxyChoiceFor("sol"); got != "" {
		t.Fatalf("global: %q", got)
	}
	if pb, _ := Find("b"); pb.ProxyChoiceFor("sol") != pb.ProxyChoice() {
		t.Fatal("b's sol took a's proxy")
	}
	bad := "ftp://x"
	if err := SetModelPrefs("a", map[string]ModelPref{"sol": {Proxy: &bad}}); err == nil {
		t.Fatal("an ftp:// proxy was saved")
	}

	if err := Rename("a", "a2"); err != nil {
		t.Fatal(err)
	}
	if s := settings.Load(); s.ModelProxies["a2/sol"] != ModelProxyGlobal || s.ModelProxies["a/sol"] != "" {
		t.Fatalf("after the rename: %v", s.ModelProxies)
	}
	own := ""
	if err := SetModelPrefs("a2", map[string]ModelPref{"sol": {Proxy: &own}}); err != nil {
		t.Fatal(err)
	}
	if s := settings.Load(); len(s.ModelProxies) != 0 {
		t.Fatalf("given back: %v", s.ModelProxies)
	}
}
