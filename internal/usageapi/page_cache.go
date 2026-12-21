package usageapi

import (
	"context"
	"slices"
	"sync"
	"time"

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
}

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
func (c *usagePageSummaryCache) get(key usagePageSummaryKey, work func() usage.Summary) (value usage.Summary) {
	for {
		now := time.Now()
		c.Lock()
		if entry, ok := c.entries[key]; ok {
			if now.Before(entry.until) {
				c.Unlock()
				return entry.value
			}
			delete(c.entries, key)
		}
		if flight := c.flights[key]; flight != nil {
			c.Unlock()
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
		began := time.Now()
		value = work()
		panicked = false

		now = time.Now()
		c.Lock()
		flight.value, flight.ok = value, true
		if c.entries == nil || len(c.entries) >= usagePageSummaryEntries {
			c.entries = map[usagePageSummaryKey]usagePageSummaryEntry{}
		}
		c.entries[key] = usagePageSummaryEntry{value: value, until: now.Add(standFor(now.Sub(began)))}
		if c.flights[key] == flight {
			delete(c.flights, key)
		}
		close(flight.done)
		c.Unlock()
		return value
	}
}
