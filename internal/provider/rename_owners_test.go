package provider

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

// Owners is every provider Own may say a call is of, whenever it was: a
// block of the usage log is passed over by it, so one it left out would
// have its calls counted in no window.
func TestOwnersAreEveryProviderOwnMaySay(t *testing.T) {
	start := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	ids := []string{"a", "b", "c", "d", "e", "f"}
	for seed := range uint64(300) {
		rnd := rand.New(rand.NewPCG(seed, 1))
		pick := func() string { return ids[rnd.IntN(len(ids))] }
		when := func() time.Time { return start.Add(time.Duration(rnd.IntN(30*24)) * time.Hour) }
		var ps []Provider
		for _, id := range ids[:2+rnd.IntN(3)] {
			p := Provider{ID: id}
			for range rnd.IntN(3) {
				p.Was = append(p.Was, pick())
			}
			for range rnd.IntN(3) {
				p.Gave = append(p.Gave, Gave{ID: pick(), Until: when()})
			}
			ps = append(ps, p)
		}
		var gone []Deleted
		for range rnd.IntN(3) {
			gone = append(gone, Deleted{ID: pick(), At: when(), Was: []string{pick()}})
		}
		r := renamesOf(ps, gone)
		for _, id := range append(ids, "never-renamed") {
			owners, said := r.Owners(id), map[string]bool{}
			for h := range 31 * 24 {
				own := r.Own(id, start.Add(time.Duration(h)*time.Hour))
				said[own] = true
				if !slices.Contains(owners, own) {
					t.Fatalf("seed %d: Own says %q for a call of %q, Owners only %q", seed, own, id, owners)
				}
			}
			if len(owners) > 3*len(ids) || len(said) == 0 {
				t.Fatalf("seed %d: %q", seed, owners)
			}
		}
	}
}
