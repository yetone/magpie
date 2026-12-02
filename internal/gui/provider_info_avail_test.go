package gui

import (
	"fmt"
	"slices"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// A provider's row on the Providers page reads the vendor's list once:
// it was read four times (the picks, what is exposed twice, the newest
// of each family), each built whole with its names and levels, for each
// provider on every poll. What the row says is the same.
func TestProviderInfoReadsTheListOnce(t *testing.T) {
	models := make([]catalog.Model, 0, 2001)
	for i := range 2000 {
		models = append(models, catalog.Model{
			ID:   fmt.Sprintf("m-%d", i),
			Name: fmt.Sprintf("M %d", i),
		})
	}
	models = append(models, catalog.Model{ID: "x", Name: "X"})

	reads := 0
	p := provider.Provider{
		ID:     "test",
		Name:   "Test",
		Models: []string{"m-3", "m-1", "gone"},
	}
	p = provider.AccountModelsForTest(p, func() []catalog.Model {
		reads++
		return models
	})
	want := p.Listing()
	reads = 0

	got := providerInfo(p, nil)

	if reads != 1 {
		t.Fatalf("the vendor's list read %d times, want once", reads)
	}
	if !slices.Equal(got.Chosen, p.PicksOf(want.Available)) {
		t.Fatalf("chosen %v, picks %v", got.Chosen, p.PicksOf(want.Available))
	}
	if got.Exposed != len(want.Exposed) || got.Models[0].ID != "gone" {
		t.Fatalf("exposed %d of %d, first %+v", got.Exposed, len(want.Exposed), got.Models[0])
	}
}
