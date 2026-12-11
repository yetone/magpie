package provider

import (
	"github.com/yetone/magpie/internal/catalog"
)

// PricedModels are the models a model no list prices can be priced like
// (SetPriceLike): every model its maker sells at a price
// (catalog.MadeModels), each at the price a call would be counted at
// (MakerPrice), sorted by id. One MakerPrice doesn't find, or finds at
// nothing, is left out: picked, it would price nothing.
func PricedModels() []catalog.Model {
	made := catalog.MadeModels(makerPriceCatalogs())
	out := made[:0]
	for _, m := range made {
		pr, ok := MakerPrice(m.ID)
		if !ok || pr.Cost(1e6, 1e6, 0, 0) == 0 {
			continue
		}
		m.Price = &pr
		out = append(out, m)
	}
	return out
}

// LikelyPricedLike is the model of PricedModels that model most likely is
// (catalog.Likeliest): what the Usage page offers to price a relay's
// renamed model like, for the user to confirm (Kelen_Yc on X:
// gemini-4-neon-cc-format, gemini-4-neon). False when none is, or when the
// one found is the model itself.
func LikelyPricedLike(model string) (catalog.Model, bool) {
	known := PricedModels()
	ids := make([]string, len(known))
	for i, m := range known {
		ids[i] = m.ID
	}
	id, ok := catalog.Likeliest(model, ids)
	if !ok || sameModel(id) == sameModel(model) {
		return catalog.Model{}, false
	}
	for _, m := range known {
		if m.ID == id {
			return m, true
		}
	}
	return catalog.Model{}, false
}
