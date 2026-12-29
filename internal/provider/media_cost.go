package provider

import (
	"strings"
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
func (p *Provider) MediaCost(s *settings.Settings, model string, at time.Time, use catalog.MediaUse) (float64, bool) {
	if pr, ok := userPrice(s, p, model); ok {
		return 0, pr.Input == 0 && pr.Output == 0
	}
	if p.FreeModel(model) {
		return 0, true
	}
	mp, ok := p.mediaPriced(model)
	if !ok {
		return 0, false
	}
	cost, ok := mp.Cost(use)
	if !ok {
		return 0, false
	}
	cost *= p.mediaRate(s, model, at)
	if !(cost >= 0 && cost <= mediaCostMost) {
		return 0, false
	}
	return cost, true
}

// mediaPriced is the price of p's media model: at p's catalogs, else its
// maker's (catalog.MediaPricedBy). A WorkBuddy plan's video models are the
// maker's under ids of WorkBuddy's own (workBuddyFilms).
func (p *Provider) mediaPriced(model string) (catalog.MediaPrice, bool) {
	if mp, ok := catalog.MediaPricedBy(p.priceCatalogsOf(), model); ok {
		return mp, true
	}
	if m, ok := workBuddyFilms[strings.ToLower(p.OwnModelID(model))]; ok && p.OnWorkBuddy() {
		return catalog.MediaPricedBy([]string{m.maker}, m.model)
	}
	return catalog.MediaPrice{}, false
}

// workBuddyFilms are the makers' own models WorkBuddy's plans make videos
// with, by the id WorkBuddy's config lists each under: models.dev has no
// WorkBuddy catalog, and lists neither id anywhere (chen on Discord:
// kling-video-v3's videos were counted at no cost). As a plan's chat
// models, each is priced at what its maker's API asks.
var workBuddyFilms = map[string]struct{ maker, model string }{
	"kling-video-v3":   {"klingai", "kling-3.0"},
	"minimax-video-h3": {"minimax", "MiniMax-H3"},
}

// OnWorkBuddy is whether p is a WorkBuddy account, either build's, the
// built-in's or its plugin's.
func (p *Provider) OnWorkBuddy() bool {
	if p.Account == nil {
		return false
	}
	id := p.PluginProvider()
	if id == "" {
		id = p.Account.Agent
	}
	return id == "workbuddy" || id == WorkBuddyAIID
}

// mediaCostMost is the most one request for an image, a video or speech is
// believed to have cost, in USD. What it used is partly the reply's word
// (a transcription's seconds), and a cost that is no number, or that a sum
// of two isn't, can't be written on the Usage page at all.
const mediaCostMost = 1e6

// mediaRate is what a media model's catalog price is billed at on p at at:
// the rate p's key bills at (PriceRate, KeyPriceRates), times the rate
// window's then.
func (p *Provider) mediaRate(s *settings.Settings, model string, at time.Time) float64 {
	if p.Account == nil && p.Key != "" {
		rated := p.atCallRate(keyID(p.Key), "")
		p = &rated
	}
	rate := 1.0
	if p.PriceRate > 0 || p.zeroRate {
		rate = p.PriceRate
	}
	if !at.IsZero() {
		if w := RateAt(p.pricedWindows(s, model), at); w > 0 {
			rate *= w
		}
	}
	return rate
}

// UnitPrice is what a model that makes images or videos, or serves speech,
// transcriptions, embeddings or rerank, costs by the one thing it is
// chiefly billed for, which is what Cheapest first compares: two are
// compared by it only when their By is the same.
type UnitPrice struct {
	// By is that thing: a part of the call as the catalog prices it
	// ("image.output:image", "text.input:character"), or "" for a price by
	// the token of text in and out, as a chat model's.
	By string
	// Price is a unit's price: of an image, a second, a million characters
	// or tokens; In and Out a million tokens' when By is "".
	Price, In, Out float64
	// Free: the provider or the user says it costs nothing there.
	Free bool
}

// UnitPriceAt is p's model's UnitPrice for a request made at at, at the
// rate p's key bills at: free where the provider or the user says so
// (FreeSaid), else the price the user typed, else the catalog's by the
// image, second or character (catalog.MediaPricedBy), else by the token.
// A price of 0 that is only a catalog's says nothing: models.dev lists many
// of these models at 0 for want of a price. False when no price is known.
func (p *Provider) UnitPriceAt(s *settings.Settings, model string, at time.Time) (UnitPrice, bool) {
	if p.FreeSaid(s, model) {
		return UnitPrice{Free: true}, true
	}
	if _, own := userPrice(s, p, model); !own {
		if mp, ok := p.mediaPriced(model); ok {
			by, price, ok := mp.Chief()
			price *= p.mediaRate(s, model, at)
			switch {
			case !ok || price <= 0:
				return UnitPrice{}, false
			case by == catalog.MediaPart("text", "input", catalog.UnitToken):
				return UnitPrice{In: price}, true
			}
			return UnitPrice{By: by, Price: price}, true
		}
	}
	pr, ok := p.PriceAtFree(s, model, at, func(string) bool { return false })
	if pr = pr.In(at); !ok || pr.Input+pr.Output <= 0 {
		return UnitPrice{}, false
	}
	return UnitPrice{In: pr.Input, Out: pr.Output}, true
}

// FreeSaid is FreeModel without a catalog's price of 0, which for a model
// that makes images or videos, or serves speech, transcriptions, embeddings
// or rerank, is as often a price models.dev lacks: the provider calls the
// model free, or the user does (CountFree, a price of 0 typed for it, a rate
// of 0 typed for the key).
func (p *Provider) FreeSaid(s *settings.Settings, model string) bool {
	if p.CountFree || p.keptFree()[strings.ToLower(model)] {
		return true
	}
	if pr, ok := userPrice(s, p, model); ok {
		return pr.Input == 0 && pr.Output == 0
	}
	if p.Account == nil && p.Key != "" {
		rated := p.atCallRate(keyID(p.Key), "")
		p = &rated
	}
	return p.zeroRate
}
