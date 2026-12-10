package provider

import (
	"fmt"
	"path/filepath"
	"runtime"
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
	request := func(f func(Provider)) uint64 {
		t.Helper()
		defer Hold()()
		defer filememo.Hold()()
		p, err := Find("box")
		if err != nil {
			t.Fatal(err)
		}
		var a, b runtime.MemStats
		runtime.ReadMemStats(&a)
		f(*p)
		runtime.ReadMemStats(&b)
		return b.TotalAlloc - a.TotalAlloc
	}
	request(func(p Provider) {
		if !p.FreeModel("m0") || p.FreeModel("M1") || !p.FreeModels()("M0") {
			t.Fatal("M0 alone is free")
		}
	})
	var built uint64
	request(func(p Provider) {
		var a, b runtime.MemStats
		runtime.ReadMemStats(&a)
		p.Available()
		runtime.ReadMemStats(&b)
		built = b.TotalAlloc - a.TotalAlloc
	})
	least := uint64(0)
	for range 5 {
		if d := request(func(p Provider) { p.FreeModel("M1"); p.FreeModels()("M2") }); least == 0 || d < least {
			least = d
		}
	}
	t.Logf("a list built %d B; a request's free looks after the first %d B", built, least)
	if least > built/4 {
		t.Fatalf("a request's free looks allocate %d B, the list is built again (%d B)", least, built)
	}
	list(1)
	request(func(p Provider) {
		if p.FreeModel("M0") || !p.FreeModel("M1") || !p.FreeModels()("m1") {
			t.Fatal("the list saved since isn't read: M1 alone is free now")
		}
	})
}
