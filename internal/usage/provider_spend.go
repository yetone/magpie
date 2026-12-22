package usage

import (
	"errors"
	"io/fs"
	"os"
	"sync"
	"time"
)

// providerSpendMemo keeps what each provider has spent and used from a
// start on, for its budgets (provider.Budgets, #1410: of money and of
// tokens), as spendMemo keeps a key's:
// read from usage.jsonl once, counted up by Append after, read again once
// spendFresh old. A provider has a sum a budget, its day's, week's and
// month's.
var providerSpendMemo struct {
	sync.Mutex
	path    string
	sums    map[spendSlot]providerSum
	reading map[string]int
	dirty   map[string]bool
}

type providerSum struct {
	ProviderUse
	at time.Time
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
	u, ok := ProviderUsed(id, start)
	return u.USD, u.Calls, ok
}

// ProviderUsed is what the calls magpie sent to the provider id from
// start on cost and used, every key and model of it, whoever asked: a
// gateway key's call, one from this computer with no key, a LAN
// caller's. ok is false when the usage log is there but can't be read.
func ProviderUsed(id string, start time.Time) (ProviderUse, bool) {
	path := Path()
	slot := spendSlot{id, start.UTC()}
	for try := 0; ; try++ {
		m := &providerSpendMemo
		m.Lock()
		if m.path != path {
			m.path, m.sums = path, nil
		}
		if v, ok := m.sums[slot]; ok && time.Since(v.at) < spendFresh && !v.at.After(time.Now()) {
			m.Unlock()
			return v.ProviderUse, true
		}
		if m.reading == nil {
			m.reading, m.dirty = map[string]int{}, map[string]bool{}
		}
		m.reading[id]++
		if m.reading[id] == 1 {
			delete(m.dirty, id)
		}
		m.Unlock()
		read := time.Now()
		v, readOK := readProviderSpent(path, id, start)
		m.Lock()
		dirty := m.dirty[id]
		if m.reading[id]--; m.reading[id] == 0 {
			delete(m.reading, id)
		}
		if !readOK {
			m.Unlock()
			return ProviderUse{}, false
		}
		// a read Append wrote a call of the provider into meanwhile may
		// count it or not: read again, and past three such reads go by
		// what was read
		if !dirty || try >= 2 {
			if !dirty && m.path == path {
				if m.sums == nil {
					m.sums = map[spendSlot]providerSum{}
				}
				// the provider's sums of starts no budget counts from now
				// (yesterday's, last week's) are let go as they go stale
				for s, old := range m.sums {
					if s.key == id && time.Since(old.at) >= spendFresh {
						delete(m.sums, s)
					}
				}
				m.sums[slot] = providerSum{v, read}
			}
			m.Unlock()
			return v, true
		}
		m.Unlock()
	}
}

// readProviderSpent reads ProviderSpent's sum from the log at path. A log
// that isn't there is one with nothing spent; one there that can't be
// opened is not ok: the ledger's reader keeps what it read before, or
// nothing, and either would let a budget through on a guess.
func readProviderSpent(path, id string, start time.Time) (ProviderUse, bool) {
	f, err := os.Open(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return ProviderUse{}, false
	}
	if f != nil {
		f.Close()
	}
	cost := NewCoster()
	var u ProviderUse
	Visit(start, func(r Record) {
		if r.Provider == id && providerSpendCounts(r) && !r.Time.Before(start) {
			c, _ := cost(r)
			u.add(r, c)
		}
	})
	return u, true
}

// providerSpentNew counts a call Append wrote in the sums of its provider
// kept.
func providerSpentNew(r Record) {
	if !providerSpendCounts(r) {
		return
	}
	m := &providerSpendMemo
	m.Lock()
	defer m.Unlock()
	if m.reading[r.Provider] > 0 {
		m.dirty[r.Provider] = true
	}
	var cost func(Record) (float64, bool)
	for s, v := range m.sums {
		if s.key != r.Provider || r.Time.Before(s.start) {
			continue
		}
		if cost == nil {
			cost = NewCoster()
		}
		c, _ := cost(r)
		v.add(r, c)
		m.sums[s] = v
	}
}
