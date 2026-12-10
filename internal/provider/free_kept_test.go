package provider

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/filememo"
)

// Which of a provider's models are free is read from its list built once
// and kept across requests with the catalog: the Routing page's groups
// and their savings, and a routing by free models on each request, built
// the provider's whole list again for it. A new list is read at once.
func TestFreeModelsKeptAcrossRequests(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	const chat = "http://127.0.0.1:9/v1"
	if err := Save(Provider{ID: "box", Name: "Box", Key: "k", Chat: chat}); err != nil {
		t.Fatal(err)
	}
	list := func(free int) {
		t.Helper()
		var ms []catalog.Model
		for i := range 300 {
			ms = append(ms, catalog.Model{ID: fmt.Sprintf("M%d", i), Context: 128000, Free: i == free})
		}
		if err := catalog.SaveLive("box", chat, ms); err != nil {
			t.Fatal(err)
		}
	}
	list(0)
	// counted, not measured: TotalAlloc is the whole process's, and in a
	// whole-package run what earlier tests left running allocates in the
	// same window (#9723)
	request := func(f func(Provider)) int64 {
		t.Helper()
		defer Hold()()
		defer filememo.Hold()()
		p, err := Find("box")
		if err != nil {
			t.Fatal(err)
		}
		n := freeBuilt.Load()
		f(*p)
		return freeBuilt.Load() - n
	}
	if n := request(func(p Provider) {
		if !p.FreeModel("m0") || p.FreeModel("M1") || !p.FreeModels()("M0") {
			t.Fatal("M0 alone is free")
		}
	}); n != 1 {
		t.Fatalf("the first request built the free list %d times, want once", n)
	}
	for i := range 5 {
		if n := request(func(p Provider) { p.FreeModel("M1"); p.FreeModels()("M2") }); n != 0 {
			t.Fatalf("request %d after the first built the free list again (%d times)", i+2, n)
		}
	}
	list(1)
	request(func(p Provider) {
		if p.FreeModel("M0") || !p.FreeModel("M1") || !p.FreeModels()("m1") {
			t.Fatal("the list saved since isn't read: M1 alone is free now")
		}
	})
}
