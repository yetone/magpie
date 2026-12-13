package provider

import (
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
)

// MediaCost is what a call to p's media model (one that draws, films,
// speaks or transcribes) cost, made at at and having used use: its price
// by the image, second, character or token at p's catalogs, else at its
// maker's (catalog.MediaPricedBy), at the rate p's key bills at
// (PriceRate, KeyPriceRates) and the rate window's then (tmr11235 on X:
// such calls were counted at no cost). A model p serves free costs
// nothing. False when no price is known, or the call didn't count a part
// its price needs: the call is told unpriced, never costed at 0. A price
// the user set for the model stands, and is one by the token: a call
// that counted none is unpriced, unless the price is nothing.
func (p Provider) MediaCost(s settings.Settings, model string, at time.Time, use catalog.MediaUse) (float64, bool) {
	if pr, ok := userPrice(s, p, model); ok {
		return 0, pr.Input == 0 && pr.Output == 0
	}
	if p.FreeModel(model) {
		return 0, true
	}
	mp, ok := catalog.MediaPricedBy(p.priceCatalogsOf(), model)
	if !ok {
		return 0, false
	}
	cost, ok := mp.Cost(use)
	if !ok {
		return 0, false
	}
	if p.Account == nil && p.Key != "" {
		p = p.atCallRate(keyID(p.Key), "")
	}
	if p.PriceRate > 0 || p.zeroRate {
		cost *= p.PriceRate
	}
	if !at.IsZero() {
		if w := RateAt(p.pricedWindows(s, model), at); w > 0 && w != 1 {
			cost *= w
		}
	}
	return cost, true
}
