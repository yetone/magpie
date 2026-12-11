package cli

import (
	"testing"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
)

// magpie provider off <id> --for 1h (KaCli Core H on Discord) switches a
// provider off for that long, then on by itself; off with no --for, or
// on, keeps no time; --for on on, or a time that doesn't read, is
// refused and changes nothing.
func TestProviderCmdOffFor(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("DSH_HOME", "")
	t.Cleanup(agent.SyncCatalogSettled)
	if err := provider.Save(provider.Provider{ID: "relay", Name: "Relay", Chat: "http://127.0.0.1:1/v1", Key: "sk-a"}); err != nil {
		t.Fatal(err)
	}
	state := func() (bool, *time.Time) {
		t.Helper()
		p, err := provider.Find("relay")
		if err != nil {
			t.Fatal(err)
		}
		return p.Off, p.OffUntilAt()
	}
	for _, bad := range [][]string{
		{"provider", "on", "relay", "--for", "1h"},
		{"provider", "off", "relay", "--for", "soon"},
		{"provider", "off", "relay", "--for"},
		{"provider", "off", "relay", "1h"},
		{"provider", "off"},
	} {
		if err := providerCmd(bad); err == nil {
			t.Fatalf("%v taken", bad)
		}
	}
	if off, _ := state(); off {
		t.Fatal("a refused command switched it off")
	}
	before := time.Now()
	if err := providerCmd([]string{"provider", "off", "relay", "--for", "1d"}); err != nil {
		t.Fatal(err)
	}
	off, at := state()
	if want := before.Add(24 * time.Hour).Truncate(time.Second); !off || at == nil || at.Before(want) || at.After(time.Now().Add(24*time.Hour)) {
		t.Fatalf("a day: off %v until %v", off, at)
	}
	if err := providerCmd([]string{"provider", "off", "relay", "--for=2h"}); err != nil {
		t.Fatal(err)
	}
	if _, at := state(); at == nil || at.After(time.Now().Add(2*time.Hour)) {
		t.Fatalf("two hours: until %v", at)
	}
	if err := providerCmd([]string{"provider", "off", "relay"}); err != nil {
		t.Fatal(err)
	}
	if off, at := state(); !off || at != nil {
		t.Fatalf("until switched on: off %v until %v", off, at)
	}
	if err := providerCmd([]string{"provider", "on", "relay"}); err != nil {
		t.Fatal(err)
	}
	if off, at := state(); off || at != nil {
		t.Fatalf("on: off %v until %v", off, at)
	}
}
