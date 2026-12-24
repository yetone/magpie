package gateway

// The amount a group's pause rule waits for (provider.PauseAfter,
// IsaacInJoy on X): a model is out of the group once it has used that many
// tokens since the rule's hours began that day.
//
// The rules, those of a provider's budget of tokens (provider_budget.go)
// where the two are alike:
//   - What was used is every call magpie sent that provider's model from
//     this computer (usage.ModelUsed), whichever group or agent asked, or
//     the model on its own: uncached input, output, cache writes, and
//     cache reads when the rule says so.
//   - Requests under way count at the model's mean call since the hours
//     began, or with none yet, or cache reads counted, at the size of
//     their bodies (4 bytes a token) when that is more. Every request that
//     asks the model is under way, whether its group has such a rule or
//     not (amountFlight).
//   - It is looked at as the request is routed (provider.PausedOut), and
//     again as a try of the model begins (amountTake), when the tries ahead
//     of it count: parallel requests go past the amount by about one call.
//   - While the usage log can't be read, the sum last read of it whole and
//     the calls since are what was used. With none, the model is held and
//     asked again a minute later: unknown is never nothing.
//   - Images, videos and embeddings are counted, and held as they are
//     routed, but hold nothing under way.

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// amountFlight is what is under way to each model: how many requests, and
// the size of their bodies in tokens.
var amountFlight = struct {
	sync.Mutex
	of map[provider.ModelRef]modelFlight
}{of: map[provider.ModelRef]modelFlight{}}

type modelFlight struct {
	n      int
	tokens int64
}

// amountStart counts a request of tokens to the model m under way, and
// returns what was ahead of it for each of the models counted.
func amountStart(m provider.ModelRef, tokens int64, counted []provider.ModelRef) []modelFlight {
	amountFlight.Lock()
	defer amountFlight.Unlock()
	ahead := flightOf(counted)
	f := amountFlight.of[m]
	amountFlight.of[m] = modelFlight{f.n + 1, f.tokens + tokens}
	return ahead
}

// amountEnd is a request amountStart counted over.
func amountEnd(m provider.ModelRef, tokens int64) {
	amountFlight.Lock()
	defer amountFlight.Unlock()
	f := amountFlight.of[m]
	if f.n <= 1 {
		delete(amountFlight.of, m)
		return
	}
	amountFlight.of[m] = modelFlight{f.n - 1, f.tokens - tokens}
}

// flightOf is what is under way to each of the models. Called with
// amountFlight held.
func flightOf(models []provider.ModelRef) []modelFlight {
	out := make([]modelFlight, len(models))
	for i, m := range models {
		out[i] = amountFlight.of[m]
	}
	return out
}

// amountUsed tells what of a pause's amount is gone now, every request
// under way counted (provider.AmountJudge).
func amountUsed(a provider.PauseAmount) provider.AmountUse {
	amountFlight.Lock()
	flight := flightOf(a.Models)
	amountFlight.Unlock()
	return amountUse(a, flight)
}

// amountUse is what of a is gone with flight under way, one for each of its
// models. What is under way is looked up before the log is read: a request
// that ends in between is in both, and counts twice rather than not at all.
func amountUse(a provider.PauseAmount, flight []modelFlight) (out provider.AmountUse) {
	for i, m := range a.Models {
		use, err := usage.ModelUsed(m.Provider, m.Model, a.Start, a.Next)
		if err != nil {
			return provider.AmountUse{Unread: err.Error()}
		}
		used, f := use.Tokens(a.CacheReads), flight[i]
		out.Used += used
		held := int64(0)
		if use.Calls > 0 {
			held = used / int64(use.Calls) * int64(f.n)
		}
		if use.Calls == 0 || a.CacheReads {
			held = max(held, f.tokens)
		}
		out.Flight += held
	}
	return out
}

// amountTake lets a try of c go, under way until release, or says which
// pause holds its model by its amount now. body is the request's size in
// bytes.
func amountTake(c candidate, body int64, now time.Time) (release func(), held *provider.Paused) {
	m, tokens := provider.ModelRef{Provider: c.p.ID, Model: c.model}, max(body, 0)/4
	var counted []provider.ModelRef
	for _, a := range c.amounts {
		counted = append(counted, a.Models...)
	}
	ahead := amountStart(m, tokens, counted)
	var once sync.Once
	release = func() { once.Do(func() { amountEnd(m, tokens) }) }
	for _, a := range c.amounts {
		mine := ahead[:len(a.Models)]
		ahead = ahead[len(a.Models):]
		if !now.Before(a.End) {
			continue // its hours ended while the request waited
		}
		if u := amountUse(a, mine); u.Spent(a.PauseAfter) {
			release()
			p := a.Held(u, now)
			return nil, &p
		}
	}
	return release, nil
}

// pausedRefusal is the answer to a request for asked when pause rules hold
// every model it could go to: 503 for hours, agents and folders, and as a
// budget's 429 with how long until the first is back (0 for a 503) where
// one is held by its amount. keyed is a caller with a gateway key, told that the
// usage log can't be read and not where it is.
func pausedRefusal(asked string, paused []provider.Paused, keyed bool, now time.Time) (status int, msg string, back time.Duration) {
	status, msg = 503, pausedError(asked, pausedToldTo(keyed, paused), now)
	for _, p := range paused {
		if p.After == nil {
			continue
		}
		if wait := p.After.Until.Sub(now); status != 429 || wait < back {
			status, back = 429, wait
		}
	}
	return status, msg, back
}

// pausedToldTo is toldTo of what pause rules hold.
func pausedToldTo(keyed bool, paused []provider.Paused) []provider.Paused {
	if !keyed || !slices.ContainsFunc(paused, func(p provider.Paused) bool { return p.After != nil && p.After.Unread != "" }) {
		return paused
	}
	paused = slices.Clone(paused)
	for i, p := range paused {
		if p.After != nil && p.After.Unread != "" {
			a := *p.After
			a.Unread = usage.LogUnreadable
			paused[i].After = &a
		}
	}
	return paused
}

// pausedRecord is the call's record of pausedRefusal.
func pausedRecord(paused []provider.Paused) string {
	for _, p := range paused {
		if p.After == nil {
			continue
		}
		if p.After.Unread != "" {
			return "every model paused, one by an amount that can't be checked"
		}
		return "every model paused, " + p.Member + " with its amount of tokens used up"
	}
	return "every model paused"
}

// amountReason is what holds p's model by its rule's amount, "" when none
// does.
func amountReason(p provider.Paused, now time.Time) string {
	a := p.After
	if a == nil {
		return ""
	}
	if a.Unread != "" {
		return fmt.Sprintf("what it used can't be checked, as %s, so it is held rather than use past it, until %s", a.Unread, heldClock(a.Until, now))
	}
	s := provider.TokensText(a.Used) + " used"
	if a.Flight > 0 {
		s += fmt.Sprintf(", with requests under way held at %s more", provider.TokensText(a.Flight))
	}
	return s + ", until " + heldClock(a.Until, now)
}

// amountCounted says what the amounts of paused count, "" with none.
func amountCounted(paused []provider.Paused) string {
	some, reads := false, true
	for _, p := range paused {
		if p.After != nil && p.After.Unread == "" {
			some, reads = true, reads && p.After.CacheReads
		}
	}
	switch {
	case !some:
		return ""
	case reads:
		return ". An amount counts the model's uncached input, output, cache writes and cache reads in magpie's usage"
	}
	return ". An amount counts the model's uncached input, output and cache writes in magpie's usage"
}

// pausedError tells an agent that every model of the group it asked for
// is paused now, by which rules and when.
func pausedError(asked string, paused []provider.Paused, now time.Time) string {
	var bits []string
	for _, p := range paused {
		bits = append(bits, pausedBy(p, now))
	}
	return fmt.Sprintf("every model of %s is paused now by its rules: %s; change the rules on Magpie's Routing page, or ask again when they end%s", asked, strings.Join(bits, ", "), amountCounted(paused))
}

// pausedLast is pausedError where the others of the group are out for
// reasons of their own, and p, the last left to ask, by its amount.
func pausedLast(asked string, p provider.Paused, keyed bool, now time.Time) string {
	ps := pausedToldTo(keyed, []provider.Paused{p})
	return fmt.Sprintf("no model of %s is left to ask, the last is paused now by a rule: %s; change the rule on Magpie's Routing page, or ask again when it ends%s", asked, pausedBy(ps[0], now), amountCounted(ps))
}

// pausedBy names a model paused, by which rule, when, and why now.
func pausedBy(p provider.Paused, now time.Time) string {
	by := fmt.Sprintf("rule %d", p.Rule)
	if p.Group != "" {
		by = fmt.Sprintf("rule %d of %s", p.Rule, p.Group)
	}
	when := strings.Join(p.When, " · ")
	if why := amountReason(p, now); why != "" {
		when += ": " + why
	}
	return fmt.Sprintf("%s (%s: %s)", p.Member, by, when)
}
