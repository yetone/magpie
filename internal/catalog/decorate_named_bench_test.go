package catalog

import (
	"fmt"
	"testing"
)

// relayLists are a relay's live list of n models, named by their ids
// alone, half of them under another spelling than the catalog's, and the
// catalog's models it is decorated from.
func relayLists(n int) (live, known []Model) {
	for i := range n {
		id := fmt.Sprintf("vendor/model-%d", i)
		if i%2 == 1 {
			id = fmt.Sprintf("model-%d-260828", i)
		}
		live = append(live, Model{ID: id, Name: id})
		yes := true
		known = append(known, Model{ID: fmt.Sprintf("model-%d", i), Name: fmt.Sprintf("Model %d", i), Released: "2026-10-01",
			Efforts: []string{"low", "medium", "high"}, ImageInput: &yes, Images: true, InputModalities: []string{"text", "image"}, Context: 200_000, Output: 64_000})
	}
	return live, known
}

// A provider's live list decorated and named, as Provider.listed does on
// every Available.
func BenchmarkDecorateNamed(b *testing.B) {
	live, known := relayLists(400)
	b.ReportAllocs()
	for b.Loop() {
		NamedOwned(Decorate(live, known))
	}
}
