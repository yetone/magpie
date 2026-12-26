package gateway

// A provider's budgets (provider.Budgets, #1410): routing holds a provider
// of API keys at the day's, week's or month's budget set on it as a key is
// held at its spend cap (spendHeld), the whole provider at once.
//
// The rules:
//   - What the provider spent in a budget's period is the Usage page's
//     estimate of this computer's calls to it (usage.ProviderSpent):
//     every key and model of it, at the prices magpie knows.
//   - A request asks the provider only while every budget has something
//     left after what its requests in flight are held at. A provider
//     with a budget spent is left out of the plan (perKeyEvery), so a
//     group goes on to its next member and a model to its fallbacks; with
//     none, the request is answered 429 with which budget and when it
//     renews (cappedError).
//   - As a try begins (budgetTake) it is checked again, and holds what it
//     is expected to cost until the request ends, by when its call is in
//     the usage log: the larger of the provider's mean call in the window
//     and the request's body at its model's input price
//     (budget.HoldPrice). Parallel requests so go past a budget by about
//     one call, as a gateway key's limit does (internal/budget).
//   - While the usage log can't be read, the last sum read of it whole
//     for the period and the calls since are what was spent. With no such
//     sum the provider is held, told so and which file it is, and it is
//     asked again a minute later: what was spent is unknown, never
//     nothing (fail toward not overspending). A key's spend cap is held
//     the same way (spendHeld), and a gateway key's limit
//     (internal/budget).
//   - Images, videos and embeddings are counted, and held at plan time
//     (perKeyBarred), but hold nothing in flight.
//   - A budget of tokens (provider.SpendCap.Tokens) is held the same way,
//     at the tokens the provider's calls used in its period
//     (usage.ProviderUsed: uncached input, output, cache writes, and
//     cache reads when it says so), no price needed. A try holds the
//     provider's mean call in tokens, or with none yet its body's size
//     in tokens (4 bytes a token).
//   - Every caller is held: a gateway key's request, one from this
//     computer with no key (an agent magpie set up with its bare token),
//     a LAN caller's. The budget is the provider's, not a key's.

import (
	"fmt"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// budgetUnreadRetry is when a provider or a key held as its spend can't be
// read is asked again.
const budgetUnreadRetry = time.Minute

// budgetWindow is a provider's budget's window: its period, its start,
// and whether the budget is of tokens.
type budgetWindow struct {
	id, period string
	start      int64
	tokens     bool
}

// budgetFlight is what requests in flight hold of each budget's window,
// in USD, or in tokens for a budget of tokens, and how many there are; gen counts each provider's releases,
// for a take that read the log while one let go to read it again.
var budgetFlight = struct {
	sync.Mutex
	held map[budgetWindow]float64
	n    map[budgetWindow]int
	gen  map[string]uint64
}{held: map[budgetWindow]float64{}, n: map[budgetWindow]int{}, gen: map[string]uint64{}}

// budgetRead is one budget of a provider and what was spent in it.
type budgetRead struct {
	b            provider.SpendCap
	start, reset time.Time
	use          usage.ProviderUse
	err          error // why what was spent can't be told
}

func (r budgetRead) window(id string) budgetWindow {
	return budgetWindow{id, r.b.Period, r.start.Unix(), r.b.IsTokens()}
}

// used is what the budget counts of what was spent: USD, or tokens.
func (r budgetRead) used() float64 {
	if r.b.IsTokens() {
		return float64(r.use.Tokens(r.b.CacheReads))
	}
	return r.use.USD
}

// limit is the budget's amount in what used counts.
func (r budgetRead) limit() float64 {
	if r.b.IsTokens() {
		return float64(r.b.Tokens)
	}
	return r.b.USD
}

// perCall is the mean call in what used counts, 0 with none yet.
func (r budgetRead) perCall() float64 {
	if r.use.Calls == 0 {
		return 0
	}
	return r.used() / float64(r.use.Calls)
}

// budgetReads is each of p's budgets at now with what p spent in it.
func budgetReads(p provider.Provider, now time.Time) []budgetRead {
	bs := p.BudgetsOn()
	out := make([]budgetRead, 0, len(bs))
	for _, b := range bs {
		start, reset := b.Window(now)
		use, err := usage.ProviderUsed(p.ID, start, reset)
		out = append(out, budgetRead{b: b, start: start, reset: reset, use: use, err: err})
	}
	return out
}

// budgetHoldOf is how p is held by reads, flight being what is in flight
// in each window: of the budgets unread or spent, the one that renews
// last, as the provider is held until then; nil when none is. Called
// with budgetFlight held.
func budgetHoldOf(p provider.Provider, reads []budgetRead, now time.Time) *capHold {
	var out *capHold
	for _, r := range reads {
		flight := budgetFlight.held[r.window(p.ID)]
		if r.err == nil && r.used()+flight < r.limit() {
			continue
		}
		back := r.reset
		unread := ""
		if r.err != nil {
			back, unread = now.Add(budgetUnreadRetry), r.err.Error()
		}
		if out != nil && !back.After(out.back) {
			continue
		}
		sp := &spendHold{usd: r.b.USD, spent: r.use.USD, period: r.b.Period, since: r.start, budget: true, flight: flight, unread: unread}
		if r.b.CNY != nil {
			sp.amount, sp.cur, sp.rate = *r.b.CNY, "cny", r.b.Rate
		}
		if r.b.IsTokens() {
			sp.usd, sp.spent, sp.flight = 0, 0, 0
			sp.tokens, sp.tokensUsed, sp.tokensFlight, sp.cacheReads = r.b.Tokens, int64(r.used()), int64(flight), r.b.CacheReads
		}
		out = &capHold{cap: 100, used: 100 * (r.used() + flight) / r.limit(), back: back, spend: sp}
	}
	return out
}

// budgetHeld is how p is held at a budget set on it at now, its requests
// in flight counted, nil when it has none or none is spent.
func budgetHeld(p *provider.Provider, now time.Time) *capHold {
	if len(p.BudgetsOn()) == 0 {
		return nil
	}
	reads := budgetReads(*p, now)
	budgetFlight.Lock()
	defer budgetFlight.Unlock()
	return budgetHoldOf(*p, reads, now)
}

// budgetTake lets a try of model on p go, holding what it is expected to
// cost in each of p's budgets' windows until release, or says how p is
// held. body is the request's size in bytes.
func budgetTake(p provider.Provider, model string, body int64, now time.Time) (release func(), held *capHold) {
	if len(p.BudgetsOn()) == 0 {
		return func() {}, nil
	}
	// the body at the input price of the model, looked up before the
	// lock: it reads the settings and the providers' lists
	tokens := max(body, 0) / 4
	est := float64(tokens) * budget.HoldPrice(p.ID+"/"+model, tokens, now)
	for try := 0; ; try++ {
		budgetFlight.Lock()
		gen := budgetFlight.gen[p.ID]
		budgetFlight.Unlock()
		// the log is read outside the lock, which other providers' tries
		// take too; a try that let go meanwhile has its call in the log
		// now, and maybe not in what was read: read again
		reads := budgetReads(p, now)
		budgetFlight.Lock()
		if budgetFlight.gen[p.ID] != gen && try < 3 {
			budgetFlight.Unlock()
			continue
		}
		if h := budgetHoldOf(p, reads, now); h != nil {
			budgetFlight.Unlock()
			return nil, h
		}
		// what the try holds of a budget of money: the larger of its body
		// at its model's price and the mean call; of tokens: the mean
		// call, or with none yet its body, counting cache reads or not
		cost := est
		for _, r := range reads {
			if !r.b.IsTokens() {
				cost = max(cost, r.perCall())
			}
		}
		holds := make([]float64, len(reads))
		var ws []budgetWindow
		for i, r := range reads {
			holds[i] = cost
			if r.b.IsTokens() {
				holds[i] = r.perCall()
				if r.use.Calls == 0 || r.b.CacheReads {
					holds[i] = max(holds[i], float64(tokens))
				}
			}
			w := r.window(p.ID)
			budgetFlight.held[w] += holds[i]
			budgetFlight.n[w]++
			ws = append(ws, w)
		}
		budgetFlight.Unlock()
		id := p.ID // not p, which the func would take to the heap at every try
		var once sync.Once
		return func() {
			once.Do(func() {
				budgetFlight.Lock()
				defer budgetFlight.Unlock()
				for i, w := range ws {
					budgetFlight.held[w] -= holds[i]
					if budgetFlight.n[w]--; budgetFlight.n[w] <= 0 {
						delete(budgetFlight.n, w)
						delete(budgetFlight.held, w)
					}
				}
				budgetFlight.gen[id]++
			})
		}, nil
	}
}

// budgetName is a budget's period as its name says it.
func budgetName(period string) string {
	switch period {
	case provider.SpendWeek:
		return "weekly"
	case provider.SpendMonth:
		return "monthly"
	}
	return "daily"
}

// budgetReason is what holds a provider at a budget, as heldReasons tells
// it.
func budgetReason(w Weighed) string {
	if w.BudgetTokens > 0 {
		return tokenBudgetReason(w)
	}
	capText := usd(w.SpendCap)
	spentText, flightText := usd(w.Spent), usd(w.SpendFlight)
	if w.SpendCur == "cny" {
		capText = moneyIn(w.SpendAmount, "cny")
		if w.SpendRate > 0 {
			spentText, flightText = moneyIn(w.Spent*w.SpendRate, "cny"), moneyIn(w.SpendFlight*w.SpendRate, "cny")
		}
	}
	if w.SpendUnread != "" {
		return fmt.Sprintf("%s's %s budget of %s can't be checked, as %s, so the provider is held rather than spend past it", w.Name, budgetName(w.SpendPeriod), capText, w.SpendUnread)
	}
	s := fmt.Sprintf("%s has spent %s of the %s %s budget set on it", w.Name, spentText, capText, budgetName(w.SpendPeriod))
	if w.SpendFlight > 0 {
		s += fmt.Sprintf(", with requests under way held at %s more", flightText)
	}
	return s + ", as magpie's usage estimates this computer's calls to it"
}

// tokenBudgetReason is budgetReason of a budget of tokens.
func tokenBudgetReason(w Weighed) string {
	capText := provider.TokensText(w.BudgetTokens) + " tokens"
	if w.SpendUnread != "" {
		return fmt.Sprintf("%s's %s budget of %s can't be checked, as %s, so the provider is held rather than use past it", w.Name, budgetName(w.SpendPeriod), capText, w.SpendUnread)
	}
	s := fmt.Sprintf("%s has used %s of the %s %s budget set on it", w.Name, provider.TokensText(w.TokensUsed), capText, budgetName(w.SpendPeriod))
	if w.TokensFlight > 0 {
		s += fmt.Sprintf(", with requests under way held at %s more", provider.TokensText(w.TokensFlight))
	}
	counted := "uncached input, output and cache writes"
	if w.BudgetCacheReads {
		counted = "uncached input, output, cache writes and cache reads"
	}
	return s + ", counting its calls' " + counted + " in magpie's usage"
}

// budgetAdvice is how to go on past a provider's budget.
const budgetAdvice = "raise or lift the provider's budget in magpie (Providers → the provider → Budget, or magpie provider budget), or add a fallback"

// budgetOnly says whether every one of ws held is held at its provider's
// budget.
func budgetOnly(ws []Weighed) bool {
	n := 0
	for _, w := range ws {
		if w.Capped == 0 {
			continue
		}
		if !w.Budget {
			return false
		}
		n++
	}
	return n > 0
}

// orUnread is what a refusal that says every one of ws spent its budget or
// spend cap adds when one of them is held as its spend can't be read.
func orUnread(ws []Weighed) string {
	for _, w := range ws {
		if w.Capped > 0 && w.SpendUnread != "" {
			return ", or has one that can't be checked right now"
		}
	}
	return ""
}

// spendUnreadOnly says whether every one of ws held at a budget or a
// key's spend cap is held as its spend can't be read.
func spendUnreadOnly(ws []Weighed) bool {
	for _, w := range ws {
		if w.Capped > 0 && (w.Budget || w.SpendCap > 0) && w.SpendUnread == "" {
			return false
		}
	}
	return true
}
