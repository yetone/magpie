package usage

import "time"

// providerSpendMemo keeps what each provider has spent and used from a
// start on, for its budgets (provider.Budgets, #1410: of money and of
// tokens), as spendMemo keeps a key's:
// read from usage.jsonl once, counted up by Append after, read again once
// spendFresh old. A provider has a sum a budget, its day's, week's and
// month's.
var providerSpendMemo useMemo

// modelSpendMemo keeps the same of a provider's model, for the amount a
// group's pause rule waits for (provider.PauseAfter).
var modelSpendMemo useMemo

// useMemo keeps what ids' calls used, each from starts of its own.
type useMemo struct {
	spendBook
	sums map[spendSlot]providerSum
}

type providerSum struct {
	ProviderUse
	at  time.Time
	own bool // begun before its period, as spendSum.own
}

// ProviderUse is what the calls magpie sent a provider from a start on
// cost and used: USD at the Usage page's prices (a call with no known
// price adding none), how many calls, and their tokens as the records
// have them, Input being the uncached input.
type ProviderUse struct {
	USD                                  float64
	Calls                                int
	Input, Output, CacheRead, CacheWrite int64
}

// Tokens is what a budget of tokens counts of u: uncached input, output
// and cache writes, as a gateway key's token limit does, and the cache
// reads when cacheReads.
func (u ProviderUse) Tokens(cacheReads bool) int64 {
	n := u.Input + u.Output + u.CacheWrite
	if cacheReads {
		n += u.CacheRead
	}
	return n
}

// add counts r, which cost c, in u. A try that handed the request on is
// counted for what it used, not as a call (budget.sums.add).
func (u *ProviderUse) add(r Record, c float64) {
	u.USD += c
	if !r.HandedOn {
		u.Calls++
	}
	u.Input += int64(r.Input)
	u.Output += int64(r.Output)
	u.CacheRead += int64(r.CacheRead)
	u.CacheWrite += int64(r.CacheWrite)
}

// providerSpendCounts reports whether r spends from its provider's budget:
// a call magpie sent to it from this computer, not one turned away before
// it went out, one an agent reported, nor a probe's or an MCP tool's
// (whose model requests are rows of their own).
func providerSpendCounts(r Record) bool {
	return r.Provider != "" && !r.IsRejected() && !r.IsReported() && !r.IsProbe() && r.Computer == ""
}

// ProviderSpent is what the calls magpie sent to the provider id from
// start on cost, in USD at the Usage page's prices, every key and model
// of it together, and how many calls that was. A call with no known price
// counts nothing. ok is false when the usage log is there but can't be
// read: what it spent is unknown, never nothing.
func ProviderSpent(id string, start time.Time) (usd float64, calls int, ok bool) {
	u, err := ProviderUsed(id, start, time.Time{})
	return u.USD, u.Calls, err == nil
}

// ProviderUsed is what the calls magpie sent to the provider id from
// start on cost and used, every key and model of it, whoever asked: a
// gateway key's call, one from this computer with no key, a LAN
// caller's. reset and the error are KeySpent's: when the usage log can't be
// read whole, what was last read of it goes on being counted up.
func ProviderUsed(id string, start, reset time.Time) (ProviderUse, error) {
	cost := lateCoster()
	return providerSpendMemo.used(id, start, reset, func(r Record) bool { return r.Provider == id }, func(r Record) float64 {
		c, _ := cost(r)
		return c
	})
}

// ModelUsed is ProviderUsed of one of its models, without what its calls
// cost: nothing asks for that.
func ModelUsed(id, model string, start, reset time.Time) (ProviderUse, error) {
	return modelSpendMemo.used(modelKey(id, model), start, reset, func(r Record) bool { return r.Provider == id && r.Model == model }, unpriced)
}

// modelKey is a provider's model in modelSpendMemo.
func modelKey(id, model string) string { return id + "\x00" + model }

func unpriced(Record) float64 { return 0 }

// used is what the calls of id, which of tells apart, cost and used from
// start on.
func (m *useMemo) used(id string, start, reset time.Time, of func(Record) bool, cost func(Record) float64) (ProviderUse, error) {
	slot := spendSlot{id, start.UTC()}
	sum := tally(start, func(u *ProviderUse, r Record) {
		if of(r) && providerSpendCounts(r) && !r.Time.Before(start) {
			u.add(r, cost(r))
		}
	}, asIs)
	keep := func(slot spendSlot, v providerSum) {
		if m.sums == nil {
			m.sums = map[spendSlot]providerSum{}
		}
		m.sums[slot] = v
	}
	return spendAsk[ProviderUse]{
		id: id, want: slot, forget: func() { m.sums = nil },
		hit: func() (ProviderUse, bool) {
			v, ok := m.sums[slot]
			return v.ProviderUse, ok && !v.own && isFresh(v.at)
		},
		read: sum,
		keep: func(v ProviderUse, at time.Time) {
			dropStale(m.sums, id, func(v providerSum) time.Time { return v.at })
			keep(slot, providerSum{ProviderUse: v, at: at})
		},
		last: func() (ProviderUse, bool) {
			v, ok := m.sums[slot]
			return v.ProviderUse, ok && (!v.own || logOwnSince(start))
		},
		soon: func() {
			if next, ok := slot.next(reset); ok {
				if _, begun := m.sums[next]; !begun {
					keep(next, providerSum{at: reset, own: true})
				}
			}
		},
	}.get(&m.spendBook)
}

// providerSpentNew counts a call Append wrote in the sums of its provider
// and of its model kept.
func providerSpentNew(r Record) {
	if !providerSpendCounts(r) {
		return
	}
	cost := lateCoster()
	providerSpendMemo.wroteCall(r.Provider, r, func(r Record) float64 {
		c, _ := cost(r)
		return c
	})
	modelSpendMemo.wroteCall(modelKey(r.Provider, r.Model), r, unpriced)
}

// wroteCall counts r, a call of id Append wrote, in the sums of id kept.
func (m *useMemo) wroteCall(id string, r Record, cost func(Record) float64) {
	m.Lock()
	defer m.Unlock()
	m.wrote(id)
	for s, v := range m.sums {
		if s.key != id || r.Time.Before(s.start) {
			continue
		}
		v.add(r, cost(r))
		m.sums[s] = v
	}
}
