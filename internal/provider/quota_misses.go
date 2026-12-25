package provider

// Why an account's curve has a stretch with no readings (shangyuan0818 on
// Discord: two hours of a ChatGPT window, eight of a Claude one, missing
// with the refresh at 5 s, and nothing said why). The history keeps
// readings only: one that failed, or one kept from before, adds no point.
// Each such batch is noted here instead, as a stretch of the account's:
// a read that failed, in its own words, or the reading that stood in for
// a new one and when it was read. A stretch with neither is one magpie
// made no reading in at all: not running, asleep, or nothing asked.
//
// Kept in quota-misses.json, by the history's account key, this
// computer's own (the usage sync doesn't carry it): the words of a failed
// read are this computer's to show.

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/lastgood"
)

const (
	// a reading older than this, handed back as a new one, is one kept
	// from before (a Claude account's until Claude Code tells it again)
	quotaMissHeld = 10 * time.Minute
	// the same reason again within this goes on the stretch before
	quotaMissJoin = time.Hour
	// a stretch's end moved this far is written down, a new one with the
	// next write of the history (quotaHistFlushAfter)
	quotaMissSave = 5 * time.Minute
	quotaMissMax  = 400
	quotaMissWhy  = 300 // runes of a failed read's words kept
)

// QuotaMiss is a stretch from From to To an account wasn't read anew:
// every try failed, Why saying how, or the reading read at Held stood.
type QuotaMiss struct {
	From time.Time  `json:"from"`
	To   time.Time  `json:"to"`
	Why  string     `json:"why,omitempty"`
	Held *time.Time `json:"held,omitempty"`
}

// quotaMisses is the file as held in memory, under quotaHistMu: path, its
// stretches by account key, and each account's last end written.
var quotaMisses struct {
	path   string
	m      map[string][]QuotaMiss
	saved  map[string]time.Time
	broken bool // the file didn't parse: kept aside before it is written over
}

func quotaMissesPath() string { return filepath.Join(filepath.Dir(Path()), "quota-misses.json") }

// heldQuotaMisses is the stretches of the file at quotaMissesPath, read
// the first time; called under quotaHistMu.
func heldQuotaMisses() map[string][]QuotaMiss {
	c := &quotaMisses
	if path := quotaMissesPath(); c.path != path || c.m == nil {
		c.path, c.m, c.saved, c.broken = path, map[string][]QuotaMiss{}, map[string]time.Time{}, false
		if b, err := os.ReadFile(path); err == nil && json.Unmarshal(b, &c.m) != nil {
			c.m, c.broken = map[string][]QuotaMiss{}, true
		}
		if c.m == nil {
			c.m = map[string][]QuotaMiss{}
		}
		// a vendor says the same few things again and again: each is kept
		// once, and not once for every stretch it was said in
		whys, room := map[string]string{}, keptTimes{}
		for key, ms := range c.m {
			if n := len(ms); n > 0 {
				c.saved[key] = ms[n-1].To
			}
			for i := range ms {
				why, ok := whys[ms[i].Why]
				if !ok {
					why = ms[i].Why
					whys[why] = why
				}
				ms[i].Why, ms[i].Held = why, room.keep(ms[i].Held, nil)
			}
		}
	}
	return c.m
}

// missOf is what q, handed over at now, says of a stretch with no new
// reading: why its read failed, or when the reading that stood was read;
// ok false for a reading just made.
func missOf(q SubscriptionQuota, now time.Time) (why string, held *time.Time, ok bool) {
	if q.Provider == "" {
		return "", nil, false
	}
	failed := q.ReadError
	if failed == "" {
		failed = q.Error
	}
	switch {
	case failed != "" && !q.ReadDeferred && !readDeferred(failed):
		return clipWhy(failed), nil, true
	case q.AsOf != nil:
		at := q.AsOf.UTC().Truncate(time.Second)
		return "", &at, true
	case q.Error != "":
		return "", nil, false // nothing read, nothing kept: no line to say it of
	case q.ReadAt != nil && now.Sub(*q.ReadAt) > quotaMissHeld:
		at := q.ReadAt.UTC().Truncate(time.Second)
		return "", &at, true
	}
	return "", nil, false
}

func clipWhy(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > quotaMissWhy {
		s = string(r[:quotaMissWhy]) + "…"
	}
	return s
}

// noteQuotaMisses notes, for each of qs that isn't a reading just made,
// the stretch it says; called under quotaHistMu by noteQuotaHistory.
func noteQuotaMisses(qs []SubscriptionQuota, now time.Time) {
	var m map[string][]QuotaMiss
	save := false
	now = now.UTC().Truncate(time.Second)
	for _, q := range qs {
		why, held, ok := missOf(q, now)
		if !ok {
			continue
		}
		if m == nil {
			m = heldQuotaMisses()
		}
		key := quotaHistKey(q.Provider, q.User)
		ms := m[key]
		if n := len(ms); n > 0 && ms[n-1].Why == why && sameMissAt(ms[n-1].Held, held) && !now.Before(ms[n-1].To) && now.Sub(ms[n-1].To) <= quotaMissJoin {
			ms[n-1].To = now
			if now.Sub(quotaMisses.saved[key]) >= quotaMissSave {
				save = true
			}
			continue
		}
		if n := len(ms); n > 0 && now.Before(ms[n-1].To) {
			continue // not after what is kept
		}
		m[key] = append(ms, QuotaMiss{From: now, To: now, Why: why, Held: held})
		save = true
	}
	if !save {
		return
	}
	// written with the history, within quotaHistFlushAfter: WithQuotaMisses
	// reads these in memory meanwhile
	if quotaHistFlushAfter > 0 {
		quotaHistLater(quotaHistPath()).misses = true
		return
	}
	writeQuotaMisses(now)
}

func sameMissAt(a, b *time.Time) bool {
	return a == nil && b == nil || a != nil && b != nil && a.Equal(*b)
}

// writeQuotaMisses prunes what is past quotaHistKept and writes the file.
func writeQuotaMisses(now time.Time) {
	c := &quotaMisses
	cut := now.Add(-quotaHistKept)
	for key, ms := range c.m {
		i := 0
		for i < len(ms) && ms[i].To.Before(cut) {
			i++
		}
		ms = ms[i:]
		if len(ms) > quotaMissMax {
			ms = ms[len(ms)-quotaMissMax:]
		}
		if len(ms) == 0 {
			delete(c.m, key)
		} else {
			c.m[key] = slices.Clip(ms)
		}
	}
	b, err := json.Marshal(c.m)
	if err != nil {
		return
	}
	if c.broken {
		if lastgood.KeepUnparsed(c.path, lastgood.Into[map[string][]QuotaMiss]) != nil {
			return
		}
		c.broken = false
	}
	_ = os.MkdirAll(filepath.Dir(c.path), 0o700)
	if writeFileAtomic(c.path, b) != nil {
		return
	}
	for key, ms := range c.m {
		c.saved[key] = ms[len(ms)-1].To
	}
}

// WithQuotaMisses gives each of hs, this computer's histories, its
// account's stretches with no new reading that end at since or later.
func WithQuotaMisses(hs []QuotaHistory, since time.Time) []QuotaHistory {
	quotaHistMu.Lock()
	m := heldQuotaMisses()
	got := make(map[string][]QuotaMiss, len(hs))
	for _, key := range slices.Sorted(maps.Keys(m)) {
		for _, x := range m[key] {
			if !x.To.Before(since) {
				got[key] = append(got[key], x)
			}
		}
	}
	quotaHistMu.Unlock()
	for i, h := range hs {
		hs[i].Misses = got[quotaHistKey(h.Provider, h.User)]
	}
	return hs
}
