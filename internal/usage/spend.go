package usage

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// a key's balance typed by hand is shown less what this counts spent
func init() {
	provider.KeySpent = func(keyID string, start time.Time) (float64, bool) {
		usd, err := KeySpent(keyID, start, time.Time{})
		return usd, err == nil
	}
	provider.KeySpentShared = KeySpentShared
	provider.KeySpends = KeySpends
}

// spendMemo keeps what each API key has spent from a start on, read from
// usage.jsonl once and counted up by Append after: routing asks it on
// every request for a key with a spend cap (provider.SpendCap).
var spendMemo struct {
	spendBook
	// sums by key and start, each read again once it is spendFresh old:
	// prices change, and the log can be cleared or rewritten
	sums map[spendSlot]spendSum
	// calls by key, from one start each (KeySpends)
	calls map[string]spendCalls
}

type spendSlot struct {
	key   string
	start time.Time
}

// next is the slot of the period that begins at reset, false when there is
// none to begin a sum for now: no period comes after this one, or it has
// come. A sum begun before its period does has every call of it that Append
// counts, so it needs no log to be read, as long as no other magpie writes
// to that log too (logOwnSince).
func (s spendSlot) next(reset time.Time) (spendSlot, bool) {
	return spendSlot{s.key, reset.UTC()}, !reset.IsZero() && reset.After(time.Now())
}

type spendSum struct {
	usd float64
	at  time.Time
	// own is a sum begun before its period (spendSlot.next), at being when
	// that begins: used only when the log can't be read
	own bool
}

// spendFresh is how long a key's sum read from the log is kept, counted up
// by Append, before it is read again.
const spendFresh = 5 * time.Minute

// spendCounts reports whether r spends from its key: a call magpie sent
// on it from this computer, not one turned away before it went out nor
// one an agent reported.
func spendCounts(r Record) bool {
	return r.ProviderKeyID != "" && !r.IsRejected() && !r.IsReported() && r.Computer == ""
}

// KeySpent is what the calls magpie sent on the API key keyID (its
// provider.KeyID) from start on cost, in USD at the Usage page's prices,
// under whichever provider sent them. A call with no known price counts
// nothing. reset is when a cap's next period begins, zero for a sum that
// has none.
//
// When the usage log is there but can't be read whole, it is the sum last
// read from start, with the calls Append counted since; an error
// (*LogFault) when there is none: what it spent is unknown, never nothing.
func KeySpent(keyID string, start, reset time.Time) (float64, error) {
	slot := spendSlot{keyID, start.UTC()}
	cost := lateCoster()
	sum := tally(start, func(usd *float64, r Record) {
		if r.ProviderKeyID == keyID && spendCounts(r) && !r.Time.Before(start) {
			c, _ := cost(r)
			*usd += c
		}
	}, asIs)
	keep := func(slot spendSlot, v spendSum) {
		if spendMemo.sums == nil {
			spendMemo.sums = map[spendSlot]spendSum{}
		}
		spendMemo.sums[slot] = v
	}
	return spendAsk[float64]{
		id: keyID, want: slot, forget: forgetSpend,
		hit: func() (float64, bool) {
			v, ok := spendMemo.sums[slot]
			return v.usd, ok && !v.own && isFresh(v.at)
		},
		read: sum,
		keep: func(v float64, at time.Time) {
			dropStale(spendMemo.sums, keyID, func(v spendSum) time.Time { return v.at })
			keep(slot, spendSum{usd: v, at: at})
		},
		last: func() (float64, bool) {
			v, ok := spendMemo.sums[slot]
			return v.usd, ok && (!v.own || logOwnSince(start))
		},
		soon: func() {
			if next, ok := slot.next(reset); ok {
				if _, begun := spendMemo.sums[next]; !begun {
					keep(next, spendSum{at: reset, own: true})
				}
			}
		},
	}.get(&spendMemo.spendBook)
}

// forgetSpend drops what spendMemo keeps.
func forgetSpend() { spendMemo.sums, spendMemo.calls = nil, nil }

// isFresh reports whether a sum read at at is kept still.
func isFresh(at time.Time) bool { return time.Since(at) < spendFresh && !at.After(time.Now()) }

// KeySpentShared is what the other computers' calls synced here (usage-others)
// cost on the key keyID from start on, in USD at the Usage page's prices. It
// is what a balance typed by hand counts besides KeySpent (#8491): a computer
// with no local usage still deducts the calls another made on the same key.
// A day that could hold calls since start but cannot be read makes ok false;
// it is unknown spend, never a day with none. Calls an app reported or that
// were turned away are no more this key's spend than they are in KeySpent.
func KeySpentShared(keyID string, start time.Time) (float64, bool) {
	srcs, _ := sharedSources(start)
	// the days as they are now: a memo of the same days, unchanged, read
	// less than spendFresh ago is the sum still (/api/providers and the
	// Usage page's cards ask it on every poll)
	var seen strings.Builder
	for _, s := range srcs {
		fmt.Fprintf(&seen, "%s|%d|%d\n", s.path, s.size, s.mod.UnixNano())
	}
	slot, days := spendSlot{keyID, start.UTC()}, seen.String()
	type want struct {
		spendSlot
		seen string
	}
	usd, err := spendAsk[float64]{
		id: keyID, want: want{slot, days}, forget: func() { sharedSpendMemo.sums = nil },
		hit: func() (float64, bool) {
			v, ok := sharedSpendMemo.sums[slot]
			return v.usd, ok && v.seen == days && isFresh(v.at)
		},
		read: func() (float64, error) {
			cost := NewCoster()
			var spent float64
			for _, s := range srcs {
				d, ok := readSharedDay(s.path)
				if !ok {
					return 0, errSharedDay
				}
				for _, c := range d.Calls {
					if c.Time.Before(start) || c.ProviderKeyID != keyID || c.IsRejected() || c.IsReported() {
						continue
					}
					v, _ := cost(c.Record)
					spent += v
				}
			}
			return spent, nil
		},
		keep: func(v float64, at time.Time) {
			if sharedSpendMemo.sums == nil {
				sharedSpendMemo.sums = map[spendSlot]sharedSpendSum{}
			}
			dropStale(sharedSpendMemo.sums, keyID, func(v sharedSpendSum) time.Time { return v.at })
			sharedSpendMemo.sums[slot] = sharedSpendSum{usd: v, at: at, seen: days}
		},
	}.get(&sharedSpendMemo.spendBook)
	return usd, err == nil
}

// errSharedDay is a synced day that is there and can't be read.
var errSharedDay = errors.New("usage: a synced day can't be read")

// sharedSpendMemo keeps KeySpentShared's sums with the synced days they
// were read from (path, size, time written): a day synced since, or
// dropped, reads them again. A day that couldn't be read is never kept.
var sharedSpendMemo struct {
	spendBook
	sums map[spendSlot]sharedSpendSum
}

type sharedSpendSum struct {
	usd  float64
	at   time.Time
	seen string
}

// readSharedDay is readShared; a var for a test to count the reads
var readSharedDay = readShared

// lateCoster is NewCoster made at the first call priced: an answer kept
// needs none, nor a read that finds no call to price.
func lateCoster() func(Record) (float64, bool) {
	var cost func(Record) (float64, bool)
	return func(r Record) (float64, bool) {
		if cost == nil {
			cost = NewCoster()
		}
		return cost(r)
	}
}

// spentWriting tells what keeps sums of r's key, provider and model that Append is
// about to write r: one read from the log from now until spentNew may have
// it already, and counting it there again would have it twice.
func spentWriting(r Record) {
	if providerSpendCounts(r) {
		providerSpendMemo.writing(r.Provider)
		modelSpendMemo.writing(modelKey(r.Provider, r.Model))
	}
	if spendCounts(r) {
		spendMemo.writing(r.ProviderKeyID)
	}
}

// spentNew counts a call Append wrote in the sums of its key kept.
func spentNew(r Record) {
	// the last of Append's steps, once its line is written: a reader
	// waiting for the next row is woken (Appended)
	defer appended()
	// and in its provider's and its model's, for budgets and pauses
	providerSpentNew(r)
	if !spendCounts(r) {
		return
	}
	spendMemo.Lock()
	defer spendMemo.Unlock()
	spendMemo.wrote(r.ProviderKeyID)
	cost := lateCoster()
	for s, v := range spendMemo.sums {
		if s.key != r.ProviderKeyID || r.Time.Before(s.start) {
			continue
		}
		c, _ := cost(r)
		v.usd += c
		spendMemo.sums[s] = v
	}
	if k, ok := spendMemo.calls[r.ProviderKeyID]; ok && !r.Time.Before(k.start) {
		if c, _ := cost(r); c != 0 {
			k.calls = append(k.calls, provider.Spend{At: r.Time, USD: c})
			spendMemo.calls[r.ProviderKeyID] = k
		}
	}
}
