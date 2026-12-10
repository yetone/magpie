package provider

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// A provider's models are built from its fetched list as read, not a copy
// of it (catalog.LiveShared): building them, as every agent's list and
// dsh's round do, names and fills in the models in a list of its own and
// leaves the one read as it was.
func TestListedLeavesFetchedListAlone(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	if err := catalog.SaveLive("relay", "http://x", []catalog.Model{
		{ID: "gpt-4o"}, {ID: "img", Draws: true}, {ID: "plain-model"},
	}); err != nil {
		t.Fatal(err)
	}
	p := Provider{ID: "relay", Chat: "http://x"}
	for range 2 {
		ms := p.listed()
		if len(ms) != 2 {
			t.Fatalf("listed = %+v, want the two chat models", ms)
		}
		for i := range ms {
			ms[i].Name, ms[i].Context = "changed", 1
		}
	}
	shared, _, _ := catalog.LiveShared("relay")
	for _, m := range shared {
		if m.Name != "" || m.Context != 0 {
			t.Fatalf("building the models wrote into the fetched list: %+v", m)
		}
	}
}

// BenchmarkListedFetched builds the models of a provider with a fetched
// list of 300, outside a request's hold, as dsh's round and each agent's
// list build every provider's.
func BenchmarkListedFetched(b *testing.B) {
	isolate(b)
	home := b.TempDir()
	b.Setenv("HOME", home)
	b.Setenv("USERPROFILE", home)
	b.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	b.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	var ms []catalog.Model
	for i := range 300 {
		ms = append(ms, catalog.Model{ID: fmt.Sprintf("vendor/model-%d", i), Context: 128000})
	}
	if err := catalog.SaveLive("relay", "http://x", ms); err != nil {
		b.Fatal(err)
	}
	p := Provider{ID: "relay", Chat: "http://x"}
	p.listed()
	b.ReportAllocs()
	for b.Loop() {
		p.listed()
	}
}
