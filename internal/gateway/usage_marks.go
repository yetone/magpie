package gateway

import (
	"net/http"

	"github.com/yetone/magpie/internal/provider"
)

// Two marks in a reply's usage say how to read its counts:
//
//   - magpie_estimated (Usage.Estimated): this much of them is a guess,
//     told to the client for its context meter. The vendor's own count
//     comes later, as a step's magpie_deferred.
//   - magpie_cache_unknown (Usage.cacheUnknown): the vendor counts no
//     cache, so a zero is not a miss.
//
// A plugin sets them and magpie books by them; a reply magpie translates
// tells its client neither. Another magpie books too: one this magpie is
// a Remote magpie provider of, whose request a routing group here may send
// on to such a plugin. Told the counts without the marks, it booked a
// Cursor tool step's estimate as a prompt none of which was cached, and
// the real count beside it when it came (Anotiaww on X). So another
// magpie, and nobody else, is told them, in whichever API it asked in
// (toldTo).
//
// Nor is it told magpie's own estimate, the prompt message_start counts
// for a client that reads it there alone (start_usage.go): the magpie its
// client talks to makes one of its own for such a client, and books none.
//
// The marks take counts out of the ledger, so not every provider's are
// believed: a relay that marked its whole reply as estimated would cost
// nothing in the user's own Usage. Only a plugin's are, which magpie runs
// itself, and those of a provider added as a Remote magpie (takesMarks);
// any other's counts are booked whole (saidBy). magpie_deferred only adds
// to what a reply cost, and is read from all.

// takesMarks is whether the marks in p's replies are believed. A variable
// for the tests whose plugin is a plain provider.
var takesMarks = func(p provider.Provider) bool { return p.IsPlugin() || p.IsRemoteMagpie() }

// saidBy is u as a reply of p's counted it: without its marks, unless p's
// are believed.
func (u Usage) saidBy(p provider.Provider) Usage {
	if !takesMarks(p) {
		u.Estimated, u.cacheUnknown = nil, false
	}
	return u
}

// toldTo notes on q who its reply is for: r's client, and whether that is
// another magpie, which is told the marks when p's are believed.
func (q *Request) toldTo(r *http.Request, p provider.Provider) {
	q.startAlone = readsStartAlone(r)
	q.marked = magpieAsks(r) && takesMarks(p)
}
