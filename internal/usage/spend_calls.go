package usage

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// KeySpends is KeySpent and KeySpentShared call by call: each call on the
// key keyID from start on, from this computer and the others synced here,
// with what it cost in USD, oldest first. A typed balance's curve is drawn
// from it (TonyRL on Discord): what was typed less what was spent by each
// hour. ok is false when a synced day that could hold such calls can't be
// read, as KeySpentShared's. Calls that cost nothing are left out.
func KeySpends(keyID string, start time.Time) ([]provider.Spend, bool) {
	local := keySpendsLocal(keyID, start)
	shared, ok := keySpendsShared(keyID, start)
	if !ok {
		return nil, false
	}
	out := make([]provider.Spend, 0, len(local)+len(shared))
	for _, s := range local {
		if !s.At.Before(start) {
			out = append(out, s)
		}
	}
	for _, s := range shared {
		if !s.At.Before(start) {
			out = append(out, s)
		}
	}
	slices.SortStableFunc(out, func(a, b provider.Spend) int { return a.At.Compare(b.At) })
	return out, true
}

// spendCalls is a key's calls read from usage.jsonl from start on, read
// at; Append adds the calls it writes, as it counts up a key's sums.
type spendCalls struct {
	start time.Time
	at    time.Time
	calls []provider.Spend
}

// keySpendsLocal is KeySpends' calls from this computer, kept spendFresh
// and served to any start at or after the one read: the curve asks from a
// start a little later each minute.
func keySpendsLocal(keyID string, start time.Time) []provider.Spend {
	start = start.UTC()
	return spendRead(keyID, func() ([]provider.Spend, bool) {
		s, ok := spendMemo.calls[keyID]
		if !ok || s.start.After(start) || time.Since(s.at) >= spendFresh || s.at.After(time.Now()) {
			return nil, false
		}
		return slices.Clone(s.calls), true
	}, func() []provider.Spend {
		cost := NewCoster()
		var calls []provider.Spend
		Visit(start, func(r Record) {
			if r.ProviderKeyID == keyID && spendCounts(r) && !r.Time.Before(start) {
				if c, _ := cost(r); c != 0 {
					calls = append(calls, provider.Spend{At: r.Time, USD: c})
				}
			}
		})
		return calls
	}, func(calls []provider.Spend, read time.Time) {
		if spendMemo.calls == nil {
			spendMemo.calls = map[string]spendCalls{}
		}
		// one start a key is read from is kept
		spendMemo.calls[keyID] = spendCalls{start: start, at: read, calls: slices.Clone(calls)}
	})
}

// keySpendsShared is KeySpends' calls synced from the other computers,
// read again when a day synced since, or once spendFresh old.
func keySpendsShared(keyID string, start time.Time) ([]provider.Spend, bool) {
	srcs, _ := sharedSources(start)
	var seen strings.Builder
	for _, s := range srcs {
		fmt.Fprintf(&seen, "%s|%d|%d\n", s.path, s.size, s.mod.UnixNano())
	}
	sharedSpendsMemo.Lock()
	if v, ok := sharedSpendsMemo.series[keyID]; ok && v.seen == seen.String() && !v.start.After(start) && time.Since(v.at) < spendFresh && !v.at.After(time.Now()) {
		sharedSpendsMemo.Unlock()
		return v.calls, true
	}
	sharedSpendsMemo.Unlock()
	read := time.Now()
	cost := NewCoster()
	var calls []provider.Spend
	for _, s := range srcs {
		d, ok := readSharedDay(s.path)
		if !ok {
			return nil, false
		}
		for _, c := range d.Calls {
			if c.Time.Before(start) || c.ProviderKeyID != keyID || c.IsRejected() || c.IsReported() {
				continue
			}
			if v, _ := cost(c.Record); v != 0 {
				calls = append(calls, provider.Spend{At: c.Time, USD: v})
			}
		}
	}
	sharedSpendsMemo.Lock()
	if sharedSpendsMemo.series == nil {
		sharedSpendsMemo.series = map[string]sharedSpends{}
	}
	sharedSpendsMemo.series[keyID] = sharedSpends{start: start, at: read, seen: seen.String(), calls: calls}
	sharedSpendsMemo.Unlock()
	return calls, true
}

// sharedSpendsMemo keeps keySpendsShared's calls with the synced days they
// were read from, as sharedSpendMemo keeps its sums.
var sharedSpendsMemo struct {
	sync.Mutex
	series map[string]sharedSpends
}

type sharedSpends struct {
	start, at time.Time
	seen      string
	calls     []provider.Spend
}
