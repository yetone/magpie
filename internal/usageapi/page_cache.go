package usageapi

import (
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

// usagePageSummaryEntries bounds the cache: past it, it starts again.
const usagePageSummaryEntries = 64

type usagePageSummaryKey struct {
	root   string
	period usage.Period
	zone   *time.Location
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

// summarizePage and summaryState are usage's, apart for the cache's tests.
var (
	summarizePage = usage.SummarizeTopIn
	summaryState  = usage.SummaryStateKey
)

// pageSummary is the Usage page's summary of this log and period in the
// reader's zone (#8494). With the log written several times a second
// (~300k calls a day), its version moved on every read, and the page, the
// tray panel and their polls each folded the period again: readers that
// come together share one summary, and it stands for two seconds.
func pageSummary(p usage.Period, zone *time.Location) usage.Summary {
	key := usagePageSummaryKey{root: usage.Path(), period: p, zone: zone, state: summaryState(zone)}
	return usage.CloneSummary(pageSummaries.get(key, func() usage.Summary {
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
		value = work()
		panicked = false

		now = time.Now()
		c.Lock()
		flight.value, flight.ok = value, true
		if c.entries == nil || len(c.entries) >= usagePageSummaryEntries {
			c.entries = map[usagePageSummaryKey]usagePageSummaryEntry{}
		}
		c.entries[key] = usagePageSummaryEntry{value: value, until: now.Add(usagePageSummaryTTL)}
		if c.flights[key] == flight {
			delete(c.flights, key)
		}
		close(flight.done)
		c.Unlock()
		return value
	}
}
