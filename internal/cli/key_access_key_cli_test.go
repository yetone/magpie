package cli

import (
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// magpie provider key-access-key gives a Volcengine key its own account's
// AccessKey ID and Secret (HeavenZhi on X), keeps the saved Secret with
// -, and takes them off with off; a flag, a key the provider hasn't or a
// new ID without its Secret is refused without writing anything.
func TestKeyAccessKeyCmd(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("DSH_HOME", "")
	if err := provider.Save(provider.Provider{ID: "volc", Name: "Ark", Key: "k1", KeyName: "Mine", Chat: "https://ark.cn-beijing.volces.com/api/coding/v3",
		Keys: []provider.KeyAccount{{Name: "Team", Key: "k2"}}, AccessKeyID: "AK-1", SecretAccessKey: "SK-1"}); err != nil {
		t.Fatal(err)
	}
	own := func() provider.KeyAccessKey {
		t.Helper()
		p, err := provider.Find("volc")
		if err != nil {
			t.Fatal(err)
		}
		return p.KeyAccessKeys[provider.KeyID("k2")]
	}
	if err := providerCmd([]string{"provider", "key-access-key", "volc", "Team", "AK-2", "SK-2"}); err != nil {
		t.Fatal(err)
	}
	if a := own(); a != (provider.KeyAccessKey{ID: "AK-2", Secret: "SK-2"}) {
		t.Fatalf("set: %+v", a)
	}
	if err := providerCmd([]string{"provider", "key-access-key", "volc", "Team", "AK-2", "-"}); err != nil {
		t.Fatal(err)
	}
	if a := own(); a != (provider.KeyAccessKey{ID: "AK-2", Secret: "SK-2"}) {
		t.Fatalf("- lost the Secret: %+v", a)
	}
	for _, bad := range [][]string{{"--help"}, {"volc", "Team", "--help"}, {"volc", "Team", "AK-3", "--secret=x"}, {"volc", "nokey", "AK-3", "SK-3"},
		{"volc", "Team", "AK-3", "-"}, {"volc", "Team", "AK-3"}, {"volc", "Team", "AK-3", "SK-3", "extra"}} {
		if err := providerCmd(append([]string{"provider", "key-access-key"}, bad...)); err == nil {
			t.Fatalf("%v taken", bad)
		}
	}
	if a := own(); a != (provider.KeyAccessKey{ID: "AK-2", Secret: "SK-2"}) {
		t.Fatalf("a refused value changed it: %+v", a)
	}
	if err := providerCmd([]string{"provider", "key-access-key", "volc", "Team", "off"}); err != nil {
		t.Fatal(err)
	}
	if p, _ := provider.Find("volc"); p.KeyAccessKeys != nil {
		t.Fatalf("off left %+v", p.KeyAccessKeys)
	}
}
