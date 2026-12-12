package usage

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// a key's balance typed by hand is shown less what this counts spent
func init() {
	provider.KeySpent = KeySpent
	provider.KeySpentShared = KeySpentShared
	provider.KeySpends = KeySpends
}

// spendMemo keeps what each API key has spent from a start on, read from
// usage.jsonl once and counted up by Append after: routing asks it on
// every request for a key with a spend cap (provider.SpendCap).
var spendMemo struct {
	sync.Mutex
	path string
	// sums by key and start, each read again once it is spendFresh old:
	// prices change, and the log can be cleared or rewritten
	sums map[spendSlot]spendSum
	// calls by key, from one start each (KeySpends)
	calls map[string]spendCalls
	// reading counts the reads of a key under way, dirty a call Append
	// wrote for one meanwhile: such a read may have missed it or have it
	// already, so it is not kept
	reading map[string]int
	dirty   map[string]bool
}

type spendSlot struct {
	key   string
	start time.Time
}

type spendSum struct {
	usd float64
	at  time.Time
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
// nothing.
func KeySpent(keyID string, start time.Time) float64 {
	slot := spendSlot{keyID, start.UTC()}
	return spendRead(keyID, func() (float64, bool) {
		v, ok := spendMemo.sums[slot]
		return v.usd, ok && time.Since(v.at) < spendFresh && !v.at.After(time.Now())
	}, func() float64 {
		return readSpent(keyID, start)
	}, func(v float64, read time.Time) {
		if spendMemo.sums == nil {
			spendMemo.sums = map[spendSlot]spendSum{}
		}
		// a key's cap counts from one start: one it counted from
		// before (yesterday, a cap since changed) is let go
		for s := range spendMemo.sums {
			if s.key == keyID {
				delete(spendMemo.sums, s)
			}
		}
		spendMemo.sums[slot] = spendSum{v, read}
	})
}

// spendRead is what KeySpent and KeySpends kept of keyID in spendMemo
// (hit, false when there is none fresh), else what read reads from
// usage.jsonl, kept by keep when Append wrote no call of the key
// meanwhile. hit and keep run under spendMemo's lock.
func spendRead[T any](keyID string, hit func() (T, bool), read func() T, keep func(T, time.Time)) T {
	path := Path()
	for try := 0; ; try++ {
		spendMemo.Lock()
		if spendMemo.path != path {
			spendMemo.path, spendMemo.sums, spendMemo.calls = path, nil, nil
		}
		if v, ok := hit(); ok {
			spendMemo.Unlock()
			return v
		}
		if spendMemo.reading == nil {
			spendMemo.reading, spendMemo.dirty = map[string]int{}, map[string]bool{}
		}
		spendMemo.reading[keyID]++
		if spendMemo.reading[keyID] == 1 {
			delete(spendMemo.dirty, keyID)
		}
		spendMemo.Unlock()
		at := time.Now()
		v := read()
		spendMemo.Lock()
		dirty := spendMemo.dirty[keyID]
		if spendMemo.reading[keyID]--; spendMemo.reading[keyID] == 0 {
			delete(spendMemo.reading, keyID)
		}
		// a read Append wrote a call of the key into meanwhile may count it
		// or not: read again, and past three such reads go by what was read
		if !dirty || try >= 2 {
			if !dirty && spendMemo.path == path {
				keep(v, at)
			}
			spendMemo.Unlock()
			return v
		}
		spendMemo.Unlock()
	}
}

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
	slot := spendSlot{keyID, start.UTC()}
	sharedSpendMemo.Lock()
	if v, ok := sharedSpendMemo.sums[slot]; ok && v.seen == seen.String() && time.Since(v.at) < spendFresh && !v.at.After(time.Now()) {
		sharedSpendMemo.Unlock()
		return v.usd, true
	}
	sharedSpendMemo.Unlock()
	read := time.Now()
	cost := NewCoster()
	var spent float64
	for _, s := range srcs {
		d, ok := readSharedDay(s.path)
		if !ok {
			return 0, false
		}
		for _, c := range d.Calls {
			if c.Time.Before(start) || c.ProviderKeyID != keyID || c.IsRejected() || c.IsReported() {
				continue
			}
			v, _ := cost(c.Record)
			spent += v
		}
	}
	sharedSpendMemo.Lock()
	if sharedSpendMemo.sums == nil {
		sharedSpendMemo.sums = map[spendSlot]sharedSpendSum{}
	}
	// one start a key counts from is kept: an earlier one (typed again,
	// refilled) is let go
	for s := range sharedSpendMemo.sums {
		if s.key == keyID {
			delete(sharedSpendMemo.sums, s)
		}
	}
	sharedSpendMemo.sums[slot] = sharedSpendSum{usd: spent, at: read, seen: seen.String()}
	sharedSpendMemo.Unlock()
	return spent, true
}

// sharedSpendMemo keeps KeySpentShared's sums with the synced days they
// were read from (path, size, time written): a day synced since, or
// dropped, reads them again. A day that couldn't be read is never kept.
var sharedSpendMemo struct {
	sync.Mutex
	sums map[spendSlot]sharedSpendSum
}

type sharedSpendSum struct {
	usd  float64
	at   time.Time
	seen string
}

// readSharedDay is readShared; a var for a test to count the reads
var readSharedDay = readShared

func readSpent(keyID string, start time.Time) float64 {
	cost := NewCoster()
	var spent float64
	Visit(start, func(r Record) {
		if r.ProviderKeyID == keyID && spendCounts(r) && !r.Time.Before(start) {
			c, _ := cost(r)
			spent += c
		}
	})
	return spent
}

// spentNew counts a call Append wrote in the sums of its key kept.
func spentNew(r Record) {
	// the last of Append's steps, once its line is written: a reader
	// waiting for the next row is woken (Appended)
	defer appended()
	// and in its provider's, for its budgets
	providerSpentNew(r)
	if !spendCounts(r) {
		return
	}
	spendMemo.Lock()
	defer spendMemo.Unlock()
	if spendMemo.reading[r.ProviderKeyID] > 0 {
		spendMemo.dirty[r.ProviderKeyID] = true
	}
	var cost func(Record) (float64, bool)
	for s, v := range spendMemo.sums {
		if s.key != r.ProviderKeyID || r.Time.Before(s.start) {
			continue
		}
		if cost == nil {
			cost = NewCoster()
		}
		c, _ := cost(r)
		v.usd += c
		spendMemo.sums[s] = v
	}
	if k, ok := spendMemo.calls[r.ProviderKeyID]; ok && !r.Time.Before(k.start) {
		if cost == nil {
			cost = NewCoster()
		}
		if c, _ := cost(r); c != 0 {
			k.calls = append(k.calls, provider.Spend{At: r.Time, USD: c})
			spendMemo.calls[r.ProviderKeyID] = k
		}
	}
}
