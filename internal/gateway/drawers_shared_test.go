package gateway

import (
	"fmt"
	"path/filepath"
	"runtime"
	"testing"
	"unsafe"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
)

// A provider's image models from its fetched list are read as read and
// copied once, into the list Drawers gives: they were copied out of the
// list one by one, and then again, growing each copy as it went, for
// every provider on each load of the Routing page and Providers poll.
func TestDrawersCopyTheListOnce(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	const n = 100
	var ms []catalog.Model
	for i := range n {
		ms = append(ms, catalog.Model{ID: fmt.Sprintf("vendor/image-%d", i), Draws: true})
	}
	ms = append(ms, catalog.Model{ID: "vendor/chat"})
	if err := catalog.SaveLive("relay", "http://127.0.0.1:9/v1", ms); err != nil {
		t.Fatal(err)
	}
	p := provider.Provider{ID: "relay", Key: "k", Chat: "http://127.0.0.1:9/v1"}
	got := Drawers(p)
	if len(got) != n || got[0].ID != "vendor/image-0" || got[0].Provider != "relay" {
		t.Fatalf("drawers %d, first %+v", len(got), got[0])
	}
	got[0].Name = "changed"
	if again := catalog.LiveDrawersShared("relay"); again[0].Name != "" || again[0].Provider != "" {
		t.Fatalf("Drawers' list wrote into the one read: %+v", again[0])
	}
	// the budget is checked off -race: there Drawers allocates 64 KiB more
	// on every call (138768 B against the plain run's 73232), past two
	// lists' 126400, as a second copy of the list would in the plain run
	if raceOn {
		return
	}
	least := uint64(0)
	for range 5 {
		func() {
			defer provider.Hold()()
			defer filememo.Hold()()
			var a, b runtime.MemStats
			runtime.ReadMemStats(&a)
			Drawers(p)
			runtime.ReadMemStats(&b)
			if d := b.TotalAlloc - a.TotalAlloc; least == 0 || d < least {
				least = d
			}
		}()
	}
	list := uint64(n * unsafe.Sizeof(catalog.Model{}))
	t.Logf("Drawers %d B; a list of %d image models is %d B", least, n, list)
	if least > 2*list {
		t.Fatalf("Drawers allocates %d B, more than two lists of its %d image models (%d B each)", least, n, list)
	}
}
