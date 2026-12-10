package provider

import (
	"fmt"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// A decision provider beside chat models, none picked, offers its
// decision models (decideModels), so the decider list builds none of its
// chat list: the Routing page asks for the deciders twice a load, and
// each built every such provider's whole list decorated for nothing.
func TestDecidersBuildNoChatList(t *testing.T) {
	isolate(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	const chat = "http://127.0.0.1:9/v1"
	p := Provider{ID: "gw", Name: "GW", Key: "k", Chat: chat, Decide: chat}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	var ms []catalog.Model
	for i := range 300 {
		ms = append(ms, catalog.Model{ID: fmt.Sprintf("vendor/model-%d", i), Context: 128000})
	}
	ms = append(ms, catalog.Model{ID: JevLatest})
	if err := catalog.SaveLive("gw", chat, ms); err != nil {
		t.Fatal(err)
	}
	ds := OfferedDeciders(nil)
	if len(ds) == 0 {
		t.Fatal("no decider offered")
	}
	for _, d := range ds {
		if d.Provider == nil || d.Provider.ID != "gw" || !p.DecidesModel(d.Model) {
			t.Fatalf("offered %+v, not a decision model of gw", d)
		}
	}
	least := func(f func()) uint64 {
		f()
		var l uint64
		for range 5 {
			var a, b runtime.MemStats
			runtime.ReadMemStats(&a)
			f()
			runtime.ReadMemStats(&b)
			if d := b.TotalAlloc - a.TotalAlloc; l == 0 || d < l {
				l = d
			}
		}
		return l
	}
	// as a request reads them (the GUI's api.go)
	defer Hold()()
	list := least(func() { p.Available() })
	got := least(func() { OfferedDeciders(nil) })
	t.Logf("one chat list %d B; the deciders %d B", list, got)
	if got > list/2 {
		t.Fatalf("the deciders allocate %d B, a chat list of 300 is %d B: the list is built for nothing", got, list)
	}
}
