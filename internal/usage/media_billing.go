package usage

import "github.com/yetone/magpie/internal/catalog"

// A call to a model that draws, films, speaks or transcribes is priced by
// what it made or heard, which the gateway costs as it records the call
// (Record.OwnCost, provider.MediaCost). One it couldn't cost, its model's
// price unknown or a part of it not counted, and that counted no tokens
// either, cost something all the same: it is told unpriced, never summed
// at 0 (tmr11235 on X: transcriptions and images were counted at no
// cost). The request index's rows are priced through it, so it is one of
// rowSource's files.

// mediaOperations are the gateway's media calls, as Record.Operation
// names them: images and videos, transcriptions and translations, speech.
var mediaOperations = map[string]bool{"generate_content": true, "transcriptions": true, "translations": true, "speech": true}

// billable is whether r is a call to price or to tell unpriced: one that
// counted tokens, said what it cost, or made or heard media that a
// vendor answered.
func (r Record) billable() bool {
	return r.Input+r.Output > 0 || r.OwnCost != nil || mediaOperations[r.Operation] && r.Status > 0 && r.Status < 400 && !r.IsRejected()
}

// pricedBy is whether r has a cost at price: its own, or its tokens' at
// a price known.
func (r Record) pricedBy(price *catalog.Price) bool {
	return r.OwnCost != nil || price != nil && r.Input+r.Output > 0
}

// costBy is r's cost at price, when pricedBy.
func (r Record) costBy(price *catalog.Price) float64 {
	if r.OwnCost != nil {
		return *r.OwnCost
	}
	return r.CostAt(*price)
}
