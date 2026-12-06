package gui

import (
	"os"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// GokoShiki on Discord (v0.1.5793): a group following its smallest
// member, with its 128K member switched off and 256K the smallest one on.
// The gateway told agents 256K, and the group's editor said 128K: it
// counted every member, the switched-off one too. A group's windows are
// now the gateway's own (provider.MemberWindows over the members it
// routes to), which the editor reads for a group inside another, and the
// smallest of them is what the group is told.
func TestGroupWindowsAreTheMembersTheGatewayCounts(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if err := provider.Save(provider.Provider{ID: "p", Name: "P", Key: "k", Chat: "http://127.0.0.1:1/v1",
		Models: []string{"small", "mid", "big", "gone"}}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("p", "http://127.0.0.1:1/v1", []catalog.Model{
		{ID: "small", Context: 128000},
		{ID: "mid", Context: 256000},
		{ID: "big", Context: 1000000},
		{ID: "gone", Context: 64000},
	}); err != nil {
		t.Fatal(err)
	}
	// 128K switched off in the group; a 64K model turned off for every
	// group (Models › Off)
	if err := provider.SaveGroup(provider.Group{ID: "g", Name: "G", Members: []string{"p/small", "p/mid", "p/big", "p/gone"},
		Off: []string{"p/small"}, Context: provider.ContextSmallest}); err != nil {
		t.Fatal(err)
	}
	if err := provider.DisableModels("p/gone"); err != nil {
		t.Fatal(err)
	}
	// a group with g inside it, following its smallest too
	if err := provider.SaveGroup(provider.Group{ID: "outer", Name: "Outer", Members: []string{"group/g", "p/big"}, Context: provider.ContextSmallest}); err != nil {
		t.Fatal(err)
	}

	told := map[string]int{}
	for _, e := range provider.Served() {
		if e.Group != "" {
			told[e.Group] = e.Context
		}
	}
	if told["g"] != 256000 || told["outer"] != 256000 {
		t.Fatalf("the gateway tells agents %v, want 256000 for g and outer", told)
	}
	var g, outer groupJSON
	for _, x := range groupsState().Groups {
		switch x.ID {
		case "g":
			g = x
		case "outer":
			outer = x
		}
	}
	if want := []int{256000, 1000000}; !slices.Equal(g.Windows, want) {
		t.Errorf("g's windows are %v, want %v: neither the member switched off nor the model turned off", g.Windows, want)
	}
	if want := []int{256000, 1000000}; !slices.Equal(outer.Windows, want) {
		t.Errorf("outer's windows are %v, want %v: every model it reaches through g", outer.Windows, want)
	}
	for _, x := range []groupJSON{g, outer} {
		if len(x.Windows) == 0 || x.Windows[0] != told[x.ID] {
			t.Errorf("%s: its smallest window %v is not the %d the gateway tells agents", x.ID, x.Windows, told[x.ID])
		}
	}
}
