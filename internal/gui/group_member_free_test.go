package gui

import (
	"fmt"
	"runtime"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/filememo"
	"github.com/yetone/magpie/internal/provider"
)

// A group's members say whether their model is free, and the Routing page
// reads that from each provider's list built once, not once for each
// member: twelve members of a provider listing 300 models allocate about
// what one member does, where FreeModel built the list for every one.
func TestGroupMembersFreeReadOnce(t *testing.T) {
	sandboxHome(t)
	const chat = "http://127.0.0.1:9/v1"
	if err := provider.Save(provider.Provider{ID: "box", Name: "Box", Key: "k", Chat: chat}); err != nil {
		t.Fatal(err)
	}
	var ms []catalog.Model
	for i := range 300 {
		ms = append(ms, catalog.Model{ID: fmt.Sprintf("m%d", i), Context: 128000, Free: i == 0})
	}
	if err := catalog.SaveLive("box", chat, ms); err != nil {
		t.Fatal(err)
	}
	members := func(n int) []string {
		var out []string
		for i := range n {
			out = append(out, fmt.Sprintf("box/m%d", i))
		}
		return out
	}
	// the bytes groupsState allocates with the group's members as given,
	// the least of a few builds
	cost := func(n int) uint64 {
		t.Helper()
		if err := provider.SaveGroup(provider.Group{ID: "g", Name: "G", Members: members(n)}); err != nil {
			t.Fatal(err)
		}
		held := func() {
			// as the page's request reads it (api.go)
			defer provider.Hold()()
			defer filememo.Hold()()
			groupsState()
		}
		held() // what is read once and kept across requests
		var least uint64
		for range 5 {
			var a, b runtime.MemStats
			runtime.ReadMemStats(&a)
			held()
			runtime.ReadMemStats(&b)
			if d := b.TotalAlloc - a.TotalAlloc; least == 0 || d < least {
				least = d
			}
		}
		return least
	}

	if err := provider.SaveGroup(provider.Group{ID: "g", Name: "G", Members: members(12)}); err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(groupsState().Groups, func(g groupJSON) bool { return g.ID == "g" })
	if i < 0 {
		t.Fatal("group g not listed")
	}
	info := groupsState().Groups[i].Info
	if len(info) != 12 || !info[0].Ready || !info[0].Free || info[1].Free || info[11].Free {
		t.Fatalf("members' free tags: %+v", info)
	}

	p, err := provider.Find("box")
	if err != nil {
		t.Fatal(err)
	}
	var a, b runtime.MemStats
	runtime.ReadMemStats(&a)
	p.Available()
	runtime.ReadMemStats(&b)
	list := b.TotalAlloc - a.TotalAlloc

	one, twelve := cost(1), cost(12)
	t.Logf("one list %d B; groupsState with 1 member %d B, with 12 %d B", list, one, twelve)
	// FreeModel's list for each of 11 more members was 11 lists more
	if twelve > one+3*list {
		t.Fatalf("12 members allocate %d B against 1 member's %d B: more than three of the provider's lists (%d B each) more", twelve, one, list)
	}
}
