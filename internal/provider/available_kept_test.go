package provider

import (
	"fmt"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/filememo"
)

// Each provider's whole list is built once a minute for every look kept
// with the catalog: its entries, the providers each model is listed by,
// which models are free and AutoVision's pick each built it again for
// itself. What they share is what each built before, and a list saved
// since is read at once.
func TestAvailableKeptForEveryLook(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	const chat = "http://127.0.0.1:9/v1"
	// one address, two keys: two providers, two lists
	for _, p := range []Provider{{ID: "box", Name: "Box", Key: "k1", Chat: chat}, {ID: "crate", Name: "Crate", Key: "k2", Chat: chat}} {
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
	}
	list := func(id string, n, free int) {
		t.Helper()
		var ms []catalog.Model
		for i := range n {
			ms = append(ms, catalog.Model{ID: fmt.Sprintf("%s-%d", id, i), Context: 128000, Free: i == free})
		}
		if err := catalog.SaveLive(id, chat, ms); err != nil {
			t.Fatal(err)
		}
	}
	list("box", 300, 0)
	list("crate", 5, 1)
	never := func(string, string) bool { return false }
	// counted, not measured, as TestFreeModelsKeptAcrossRequests counts
	request := func(f func([]Provider)) int64 {
		t.Helper()
		defer Hold()()
		defer filememo.Hold()()
		n := availableBuilt.Load()
		f(All())
		return availableBuilt.Load() - n
	}
	look := func(ps []Provider) {
		entriesOf((*Provider).On, never)
		listedBy()
		for _, p := range ps {
			p.keptFree()
			p.KeptExposed()
		}
	}
	if n := request(look); n != 2 {
		t.Errorf("the first look built %d lists, want one a provider (2)", n)
	}
	for i := range 3 {
		if n := request(look); n != 0 {
			t.Errorf("look %d after the first built %d lists again", i+2, n)
		}
	}
	request(func(ps []Provider) {
		for _, p := range ps {
			if got, want := p.keptAvailable(), p.Available(); !reflect.DeepEqual(got, want) {
				t.Errorf("%s: kept list of %d differs from its list of %d", p.ID, len(got), len(want))
			}
			if got, want := p.KeptExposed(), p.Exposed(); !reflect.DeepEqual(got, want) {
				t.Errorf("%s: kept exposed %d differs from exposed %d", p.ID, len(got), len(want))
			}
		}
	})
	list("crate", 7, 6)
	request(func(ps []Provider) {
		for _, p := range ps {
			if p.ID != "crate" {
				continue
			}
			if n := len(p.keptAvailable()); n != 7 {
				t.Errorf("the list saved since isn't read: %d models, want 7", n)
			}
			if !p.FreeModel("crate-6") || p.FreeModel("crate-1") {
				t.Error("the list saved since isn't read: crate-6 alone is free now")
			}
		}
	})
	// outside a request each look builds, as before
	if n := request(func([]Provider) {}); n != 0 {
		t.Fatalf("an empty look built %d", n)
	}
	n := availableBuilt.Load()
	for _, p := range All() {
		p.keptAvailable()
	}
	if availableBuilt.Load() == n {
		t.Error("a look outside a request took a kept list")
	}
}
