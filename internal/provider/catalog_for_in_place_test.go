package provider

import (
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"
	"unsafe"
)

// An agent's lists are made from one copy of the catalog: what it is shown
// is kept in that copy's place. Appended to a list of its own, grown from
// nothing, it was about twice the catalog more for each agent on every
// poll of the Providers and Agents pages.
func TestCatalogForCopiesOnce(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	defer func(d, k time.Duration) { heldFor, keptFor = d, k }(heldFor, keptFor)
	heldFor, keptFor = time.Minute, time.Minute
	var models []string
	for i := range 400 {
		models = append(models, "m"+strconv.Itoa(i))
	}
	if err := Save(Provider{ID: "relay", Name: "Relay", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: models}); err != nil {
		t.Fatal(err)
	}
	if err := SetHiddenModels("claude", []string{"relay/m7"}); err != nil {
		t.Fatal(err)
	}
	defer Hold()()
	shown, hidden := catalogFor("claude")
	if len(shown) < 399 || len(hidden) != 1 || hidden[0].ID != "relay/m7" {
		t.Fatalf("claude's lists: %d shown, hidden %v", len(shown), hidden)
	}
	for _, e := range shown {
		if e.ID == "relay/m7" {
			t.Fatal("a hidden model is shown")
		}
	}
	list := uint64(len(Catalog())) * uint64(unsafe.Sizeof(Entry{}))
	var all uint64
	const runs = 10
	for range runs {
		var m0, m1 runtime.MemStats
		runtime.ReadMemStats(&m0)
		catalogFor("claude")
		runtime.ReadMemStats(&m1)
		all += m1.TotalAlloc - m0.TotalAlloc
	}
	t.Logf("a catalog of %d B: %d B allocated an agent", list, all/runs)
	if per := all / runs; per > list*3/2 {
		t.Fatalf("an agent's lists of a %d B catalog allocated %d B: the catalog is copied more than once", list, per)
	}
}
