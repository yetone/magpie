package agent

import (
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// The pickers read the agent's list as kept (provider.ShownFor), without
// a copy of their own: buildVia and buildModels only read it, and a copy
// of the whole catalog for each agent each minute was ~8 MB of what
// sixteen window polls allocated. What they read is CatalogFor's list.
func TestCatalogShownReadsTheKeptList(t *testing.T) {
	syncHome(t)
	piOfferedFixture(t)
	defer provider.Hold()()
	for _, agent := range []string{"pi", "claude", "codex"} {
		base, a := catalogShown(agent)
		_, b := catalogShown(agent)
		if base != agent || len(a) == 0 {
			t.Fatalf("%s: catalogShown gave %q and %d entries", agent, base, len(a))
		}
		if &a[0] != &b[0] {
			t.Errorf("%s: each read got a copy of its own", agent)
		}
		want, _ := provider.CatalogFor(agent)
		if !slices.EqualFunc(a, want, func(x, y provider.Entry) bool { return x.ID == y.ID && x.Name == y.Name && x.Context == y.Context }) {
			t.Errorf("%s: read %v, CatalogFor gives %v", agent, entryIDsOf(a), entryIDsOf(want))
		}
		// a list a picker appends to is its own
		if cap(a) != len(a) {
			t.Errorf("%s: the kept list has room past its end (%d of %d)", agent, len(a), cap(a))
		}
	}
	// a generation's list is narrowed in a copy, the kept list left whole
	_, whole := catalogShown("pi")
	n := len(whole)
	was := genActive.Load()
	defer genActive.Store(was)
	genActive.Store(&genRun{tok: "t1", models: []string{whole[0].ID}})
	if _, g := catalogShown("pi" + genListMark + "t1"); len(g) != 1 || g[0].ID != whole[0].ID {
		t.Errorf("a generation's list: %v", entryIDsOf(g))
	}
	if _, again := catalogShown("pi"); len(again) != n || again[0].ID != whole[0].ID {
		t.Errorf("the kept list changed under a generation's: %v", entryIDsOf(again))
	}
}

func entryIDsOf(es []provider.Entry) []string {
	out := make([]string, len(es))
	for i, e := range es {
		out[i] = e.ID
	}
	return out
}
