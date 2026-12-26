package budget

import (
	"strings"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// unknownInputPrice is what a request is held at, in USD per million
// input tokens, when neither its model's price nor the price of any model
// the providers serve is known: the highest standard input price of the
// frontier models models.dev lists (gpt-5.4-pro's and gpt-5.5-pro's $30,
// 2026-12). Such a request is held, not refused: a hold only keeps the
// requests beside it within the cap.
const unknownInputPrice = 30.0

// holdPrice is what a token of a request for model is held at against a
// key's cost cap before the window has a price of its own (#8933): the
// input price of the model the request reaches, at the tier tokens of
// input bill at, and the highest of them where it may reach several (a
// routing group's members, a bare name's ids at its provider).
//
// A model whose price isn't known, a name nothing here resolves (the
// gateway may still route it: a stand-in, an agent's own name for a
// model), and a request that names none (the chat page's and web_fetch's
// reads) are held at the highest price of any model the providers serve,
// and at unknownInputPrice when none of them has one. A lookup that
// fails is never a free call: a bare name held $0 and let a burst of
// concurrent calls through a cap.
func holdPrice(model string, tokens int64, now time.Time) float64 {
	s := settings.Load()
	if p, ok := reachedPrice(s, model, tokens, now); ok {
		return p
	}
	most, found := 0.0, false
	for _, pr := range provider.ServedPricesAt(now) {
		most, found = max(most, inputAt(pr, tokens, now)), true
	}
	if found {
		return most
	}
	return unknownInputPrice / 1e6
}

// reachedPrice is holdPrice for a model whose price it can tell: ok is
// false when model is empty, nothing resolves it, or a model it may reach
// has no known price.
func reachedPrice(s settings.Settings, model string, tokens int64, now time.Time) (float64, bool) {
	// Claude Code's 1M mark is the model (a longer input's tier is
	// tokens'), and so is a model asked at an effort of its own, "m:high"
	// (a Claude Code tier, the gateway's askedAt)
	ref := strings.TrimSuffix(strings.TrimSpace(model), "[1m]")
	if m, e := provider.MemberEffort(ref); e != "" && !strings.Contains(e, "+") {
		ref = m
	}
	if ref == "" {
		return 0, false
	}
	// a bare name of a group found, as the gateway asks it first
	if g, ok := provider.GroupFor(ref); ok {
		ref = g
	}
	// a found group there is no group of now goes to one provider's model
	if sid, ok := provider.AutoStandIn(ref); ok {
		ref = sid
	}
	if gid, ok := provider.GroupIDOf(ref); ok {
		// whichever member answers: the dearest
		_, ms, ok := provider.FindGroup(provider.GroupPrefix + gid)
		if !ok || len(ms) == 0 {
			return 0, false
		}
		most := 0.0
		for _, m := range ms {
			p, ok := modelPrice(s, m.Provider.ID, []string{m.Model}, tokens, now)
			if !ok {
				return 0, false
			}
			most = max(most, p)
		}
		return most, true
	}
	p, m, found := provider.Resolve(ref)
	// "<provider>/<model>" priced by the id the request goes on by, as the
	// usage log prices it
	if pid, as, ok := strings.Cut(ref, "/"); ok && pid != "" && as != "" {
		if found && p.ID == pid {
			as = m
		}
		if pr, ok := modelPrice(s, pid, []string{as}, tokens, now); ok {
			return pr, true
		}
	}
	// a bare name, or one of a provider's that isn't priced so: the model
	// it resolves to, by each id its provider has for it
	if !found {
		return 0, false
	}
	var ids []string
	for _, id := range p.CountedAs(m).IDs {
		ids = append(ids, strings.TrimPrefix(id, p.ID+"/"))
	}
	return modelPrice(s, p.ID, ids, tokens, now)
}

// modelPrice is the highest input price per token of provider pid's model
// by any of its ids that has a price; ok is false when none has.
func modelPrice(s settings.Settings, pid string, ids []string, tokens int64, now time.Time) (float64, bool) {
	most, found := 0.0, false
	for _, id := range ids {
		if pr, ok := provider.EffectivePriceAt(&s, pid, id, now); ok {
			most, found = max(most, inputAt(pr, tokens, now)), true
		}
	}
	return most, found
}

// inputAt is pr's input price per token for a call of tokens input tokens
// made at now: at its peak hours' rate (Price.In) and at the tier that
// size bills at (Price.At).
func inputAt(pr catalog.Price, tokens int64, now time.Time) float64 {
	return pr.In(now).At(int(min(tokens, 1<<31-1))).Input / 1e6
}

// HoldPrice is holdPrice for the gateway's other holds: what a token of
// a request for model is held at in USD, a provider's budget's in-flight
// requests among them (gateway's budgetTake, #1410).
func HoldPrice(model string, tokens int64, now time.Time) float64 {
	return holdPrice(model, tokens, now)
}
