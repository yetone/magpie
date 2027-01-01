package provider

import (
	"fmt"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/testenv"
)

// TestPicksOfKeysAsSaved: a provider of keys without PickedFrom is served
// its picks as they are, the same slice, whatever its vendor lists.
func TestPicksOfKeysAsSaved(t *testing.T) {
	var avail []catalog.Model
	var picks []string
	for i := range 40 {
		id := fmt.Sprintf("m-%02d", i)
		avail = append(avail, catalog.Model{ID: id, Released: fmt.Sprintf("2026-%02d-01", i%12+1)})
		if i%2 == 0 {
			picks = append(picks, id)
		}
	}
	p := Provider{ID: "relay", Models: picks}
	got := p.PicksOf(avail)
	if !slices.Equal(got, picks) || &got[0] != &picks[0] {
		t.Fatalf("PicksOf = %v, want the saved picks themselves", got)
	}
}

// TestPicksOfKeysMadeOnce: the look at a provider of keys' picks, on every
// poll of the Providers page, allocates nothing; it built a set of its
// picks first, before finding it had no use for one.
func TestPicksOfKeysMadeOnce(t *testing.T) {
	if raceOn {
		t.Skip("allocations are counted without -race")
	}
	var avail []catalog.Model
	var picks []string
	for i := range 40 {
		id := fmt.Sprintf("m-%02d", i)
		avail = append(avail, catalog.Model{ID: id})
		picks = append(picks, id)
	}
	p := Provider{ID: "relay", Models: picks}
	if n := testenv.AllocsPerRun(50, func() { _ = p.PicksOf(avail) }); n != 0 {
		t.Fatalf("PicksOf of a provider of keys: %v allocations, want none", n)
	}
}
