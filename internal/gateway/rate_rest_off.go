package gateway

// A provider set to rest its keys and accounts only once a quota is used
// up (provider.RateRestOff; asterwyx on X: with rests off a week's window
// at 100% didn't rest either, though the switch was turned off for a
// vendor's passing 429s). A refusal the vendor words as out of quota or
// credit rests as it does without the setting. One read as a rate limit
// is told apart here:
//   - a window magpie reads is at 100% for the model, its reset ahead:
//     the quota is used up, whatever the refusal calls itself, and it
//     rests till that reset (spentTill);
//   - the vendor names a wait past farWait: an allowance's reset, not a
//     moment's rate, and it rests as long as it does without the setting;
//   - else, a usage that couldn't be read included: nothing says the
//     quota is used up. It is neither rested nor counted, and the next
//     request asks it again ("rate-off").

import (
	"net/http"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// spentTill is when c, rate limited under a provider that rests only for
// a quota used up, has one again: the last reset of its windows at 100%
// for the model. Zero when none is, or nothing is known: at 98%, which
// full takes for used up, it may well answer the next request. Zero too
// for one that goes on past its windows on credits (full), and for a
// limit that isn't of its windows: a free model's beside paid ones, a
// free pool every key shares.
func (c *candidate) spentTill(sharedPool bool, now time.Time) time.Time {
	if c.p.FreeBesidePaid(c.model) || c.isOpenRouterFree() && sharedPool {
		return time.Time{}
	}
	if a := c.p.Account; a != nil && a.UsageAgent() == "codex" && provider.CodexCredits(a.User) {
		return time.Time{} // as usedUp: its reading may not know its credits
	}
	return c.fullAt(100, now)
}

// spentPooled says the windows spentTill found at 100% count some models
// only: the model is out, not the key or account. A window at 98% of the
// whole account doesn't make it so.
func (c *candidate) spentPooled(now time.Time) bool {
	a, _ := c.allowance()
	return a.Full(c.windowsModel(), 100, now).IsZero() || a.Pooled(c.windowsModel(), 100, now)
}

// passingRate says the wait a rate limit names, if any, is a moment's.
func passingRate(header http.Header, body []byte, now time.Time) bool {
	return max(retryAfter(header, now), resetsNoted(header, now), resetsAt(body, now)) <= farWait
}

// sinkRated sends c, rate limited with quota left, to the back, where the
// order sinks: the setting is its own (Sink), whatever c rests for.
func (c *candidate) sinkRated(header http.Header, body []byte, sharedPool bool, now time.Time) {
	if !c.full(now).IsZero() || c.isOpenRouterFree() && sharedPool {
		return
	}
	// a remote magpie's rest is the model's alone (caa53673, the key's own
	// limit apart): the sink keeps the same scope, or one model's 429
	// would send the remote's other models, never limited, behind the
	// others too
	if remoteModelRest(c, failRate, header) || modelLimitedBy(c, failRate, header, body) || freeRateAlone(c, failRate) || c.limits != scopeKey {
		sink(c.restID(), now)
	} else {
		sink(c.restKey(), now)
	}
}

// rateReread is when each key or account rate limited and not rested had
// its windows asked for again.
var rateReread = struct {
	sync.Mutex
	m map[string]time.Time
}{m: map[string]time.Time{}}

// rereadRated has c's windows read again after a rate limit it doesn't
// rest for: a window that has filled since the last reading rests it at
// the next one. Once a minute at most, as often as one rested a minute at
// a time has them read: every request may be refused here.
func (c *candidate) rereadRated(now time.Time) {
	rateReread.Lock()
	at, ok := rateReread.m[c.rest]
	due := !ok || now.Sub(at) >= fallbackCooldown || now.Before(at)
	if due {
		rateReread.m[c.rest] = now
	}
	rateReread.Unlock()
	if !due {
		return
	}
	if a := c.p.Account; a != nil {
		staleAllowance(a.UsageAgent(), a.User)
	} else {
		staleKeyAllowance(c.p)
	}
}
