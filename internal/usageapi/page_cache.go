package usageapi

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

// usagePageSummaryTTL is how long the page's summary may stand while the
// log is being written: its calls, costs, sessions and chart are at most
// this far behind usage.jsonl. Nothing else is: a change to settings (a
// clear among them), providers, prices, the catalog or the day is in the
// key (usage.SummaryStateKey), so it shows on the next read.
const usagePageSummaryTTL = 2 * time.Second

// pageStandRatio: a summary that took longer to work out than the TTL
// stands this many times as long as it took. An open page polls every 5s,
// and an All-time summary of a long history takes ~20s: each one was out
// of date as it was made, the next poll worked out another, and the page
// held a core for as long as it was open. Standing 3x its own cost, it
// holds at most a quarter of one, and is no further behind than its
// cost already made it.
const pageStandRatio = 3

// standFor is how long an answer that took took to work out stands.
func standFor(took time.Duration) time.Duration {
	return max(usagePageSummaryTTL, pageStandRatio*took)
}

// usagePageSummaryEntries bounds the cache: past it, it starts again.
const usagePageSummaryEntries = 64

type usagePageSummaryKey struct {
	root   string
	period usage.Period
	zone   *time.Location
	direct bool
	// state is usage.SummaryStateKey at the read
	state string
}

type usagePageSummaryEntry struct {
	value usage.Summary
	until time.Time
	// stamp is usage.SourcesStamp as the summary began to be worked out,
	// when stamped: past until, the summary still stands while the stamp
	// is the same, up to held
	stamp   uint64
	stamped bool
	held    time.Time
	// quick: worked out within quickPage, so a read that finds a source
	// changed has the session folders listed once for the stamp and the
	// summary together
	quick bool
}

// quickPage is the most a summary took for the next to be worked out from
// the listing its stamp was taken of. The listing is every reader's while
// it is held (sessions.OneListing), so one is not held for the length of a
// long history's cold summary.
const quickPage = 2 * time.Second

// oneListing is sessions.OneListing. A var for the tests.
var oneListing = sessions.OneListing

// pageHoldFor is how long a summary whose sources haven't changed stands
// at most, past its own time (standFor). An open Usage page on Today
// summed the day's calls again at every 5s poll, ~0.8s of CPU each on a
// test Mac's history, with nothing written since; it now keeps the one it
// has while every file it was read from is as it was. Whatever moves the
// summary without a source changing, which none is known to, shows within
// this. A minute summed a Month or All-time page again each minute: ~5s of
// CPU each on a test Mac's history, 15% of a core while the page stood
// open with nothing written. Ten minutes, as the group savings' reading
// (savedRebuild), for what a stamp can't see.
const pageHoldFor = 10 * time.Minute

type usagePageSummaryFlight struct {
	done  chan struct{}
	value usage.Summary
	ok    bool
}

type usagePageSummaryCache struct {
	sync.Mutex
	entries map[usagePageSummaryKey]usagePageSummaryEntry
	flights map[usagePageSummaryKey]*usagePageSummaryFlight
}

var pageSummaries usagePageSummaryCache

// heatmapCache keeps recent heatmaps by filter while the log is actively
// appended to (#10229): concurrent polls for /api/usage/heatmap coalesce
// into one build and stand for usagePageSummaryTTL, matching pageSummaries.
type heatmapCacheKey struct {
	root   string
	filter usage.Filter
	state  string
}

type heatmapEntry struct {
	value usage.Heatmap
	until time.Time
}

type heatmapFlight struct {
	done  chan struct{}
	value usage.Heatmap
	ok    bool
}

type heatmapCache struct {
	sync.Mutex
	entries map[heatmapCacheKey]heatmapEntry
	flights map[heatmapCacheKey]*heatmapFlight
}

var heatmaps heatmapCache

// summarizePage, heatmapOf and summaryState are usage's, apart for the cache's tests.
var (
	summarizePage    = usage.SummarizeTopIn
	summarizePageAll = usage.SummarizeAllTopIn
	heatmapOf        = usage.HeatmapOfContext
	summaryState     = usage.SummaryStateKey
	pageSources      = usage.SourcesStamp
)

// HeatmapContext returns the last 53 weeks' daily heatmap for f, coalescing
// concurrent callers and reusing recent answers for usagePageSummaryTTL while
// usage.jsonl is being written (#10229). Changes to settings, prices, clears,
// providers, catalog or the calendar day move SummaryStateKey immediately.
func HeatmapContext(ctx context.Context, f usage.Filter) (usage.Heatmap, error) {
	f.Day = ""
	if f.Zone == nil {
		f.Zone = usage.Zone("")
	}
	key := heatmapCacheKey{root: usage.Path(), filter: f, state: summaryState(f.Zone)}
	h, err := heatmaps.get(ctx, key, func(ctx context.Context) (usage.Heatmap, error) {
		return heatmapOf(ctx, f)
	})
	if err != nil {
		return usage.Heatmap{}, err
	}
	h.Days = slices.Clone(h.Days)
	return h, nil
}

func (c *heatmapCache) get(ctx context.Context, key heatmapCacheKey, work func(context.Context) (usage.Heatmap, error)) (usage.Heatmap, error) {
	for {
		now := time.Now()
		c.Lock()
		if entry, ok := c.entries[key]; ok {
			if now.Before(entry.until) {
				c.Unlock()
				return entry.value, nil
			}
			delete(c.entries, key)
		}
		if flight := c.flights[key]; flight != nil {
			c.Unlock()
			select {
			case <-flight.done:
				if flight.ok {
					return flight.value, nil
				}
				if err := ctx.Err(); err != nil {
					return usage.Heatmap{}, err
				}
				continue
			case <-ctx.Done():
				return usage.Heatmap{}, ctx.Err()
			}
		}
		if err := ctx.Err(); err != nil {
			c.Unlock()
			return usage.Heatmap{}, err
		}
		if c.flights == nil {
			c.flights = map[heatmapCacheKey]*heatmapFlight{}
		}
		flight := &heatmapFlight{done: make(chan struct{})}
		c.flights[key] = flight
		c.Unlock()

		began := time.Now()
		value, err, ok := func() (v usage.Heatmap, err error, ok bool) {
			defer func() {
				if ok {
					return
				}
				c.Lock()
				if c.flights[key] == flight {
					delete(c.flights, key)
				}
				close(flight.done)
				c.Unlock()
			}()
			v, err = work(ctx)
			if err != nil {
				return usage.Heatmap{}, err, false
			}
			return v, nil, true
		}()
		if !ok {
			return usage.Heatmap{}, err
		}

		now = time.Now()
		c.Lock()
		flight.value, flight.ok = value, true
		if c.entries == nil || len(c.entries) >= usagePageSummaryEntries {
			c.entries = map[heatmapCacheKey]heatmapEntry{}
		}
		c.entries[key] = heatmapEntry{value: value, until: now.Add(standFor(now.Sub(began)))}
		if c.flights[key] == flight {
			delete(c.flights, key)
		}
		close(flight.done)
		c.Unlock()
		return value, nil
	}
}

// pageSummary is the Usage page's summary of this log and period in the
// reader's zone (#8494). With the log written several times a second
// (~300k calls a day), its version moved on every read, and the page, the
// tray panel and their polls each folded the period again: readers that
// come together share one summary, and it stands for two seconds, or three
// times what it took to work out (standFor).
func pageSummary(p usage.Period, zone *time.Location) usage.Summary {
	return pageSummaryWith(p, zone, false)
}

func pageSummaryWith(p usage.Period, zone *time.Location, direct bool) usage.Summary {
	key := usagePageSummaryKey{root: usage.Path(), period: p, zone: zone, direct: direct, state: summaryState(zone)}
	return usage.CloneSummary(pageSummaries.get(key, func() usage.Summary {
		if direct {
			return summarizePageAll(p, PageSessions, zone)
		}
		return summarizePage(p, PageSessions, zone)
	}))
}

// get is the value for key: a kept one still in time, the one a reader
// already working it out gets, or work's. work runs under no lock.
//
// An open page with an agent at work finds a source changed at every poll.
// It listed the session folders three times for it: for the stamp that
// said so, for the same stamp taken again before the work, and for the
// work. Now the one stamp and the one listing serve all three.
func (c *usagePageSummaryCache) get(key usagePageSummaryKey, work func() usage.Summary) (value usage.Summary) {
	var stamp uint64
	var stamped, asked bool // the stamp of this read, once asked for
	listed := func() {}
	defer func() { listed() }()
	for {
		now := time.Now()
		c.Lock()
		if entry, ok := c.entries[key]; ok {
			if now.Before(entry.until) {
				c.Unlock()
				return entry.value
			}
			if entry.stamped && now.Before(entry.held) && c.flights[key] == nil && !asked {
				// the sources are stamped under no lock: it lists files
				c.Unlock()
				if entry.quick {
					listed = oneListing()
				}
				stamp, stamped = pageSources(key.period, key.zone)
				asked = true
				c.Lock()
				cur, still := c.entries[key]
				if stamped && still && cur.stamped && cur.stamp == stamp && cur.held.Equal(entry.held) {
					// as it was: asked again after the TTL, not at every read
					cur.until = time.Now().Add(usagePageSummaryTTL)
					if cur.until.After(cur.held) {
						cur.until = cur.held
					}
					c.entries[key] = cur
					c.Unlock()
					return cur.value
				}
				if still && cur.held.Equal(entry.held) {
					delete(c.entries, key)
				}
				c.Unlock()
				continue
			}
			delete(c.entries, key)
		}
		if flight := c.flights[key]; flight != nil {
			c.Unlock()
			listed() // the reader working it out has its own
			<-flight.done
			if flight.ok {
				return flight.value
			}
			continue // the one working it out panicked: try again
		}
		if c.flights == nil {
			c.flights = map[usagePageSummaryKey]*usagePageSummaryFlight{}
		}
		flight := &usagePageSummaryFlight{done: make(chan struct{})}
		c.flights[key] = flight
		c.Unlock()

		panicked := true
		defer func() {
			if !panicked {
				return
			}
			c.Lock()
			if c.flights[key] == flight {
				delete(c.flights, key)
			}
			close(flight.done)
			c.Unlock()
		}()
		// stamped before the work: what is written while it runs moves
		// the stamp the next read takes
		if !asked {
			stamp, stamped = pageSources(key.period, key.zone)
		}
		began := time.Now()
		value = work()
		panicked = false

		now = time.Now()
		c.Lock()
		flight.value, flight.ok = value, true
		if c.entries == nil || len(c.entries) >= usagePageSummaryEntries {
			c.entries = map[usagePageSummaryKey]usagePageSummaryEntry{}
		}
		took := now.Sub(began)
		stand := standFor(took)
		c.entries[key] = usagePageSummaryEntry{value: value, until: now.Add(stand),
			stamp: stamp, stamped: stamped, held: now.Add(max(stand, pageHoldFor)), quick: took <= quickPage}
		if c.flights[key] == flight {
			delete(c.flights, key)
		}
		close(flight.done)
		c.Unlock()
		return value
	}
}
