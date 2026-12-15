package usage

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// providerLastCache is ProviderLastUsed's last answer, by the log's version
// and rename table, and the newest call of each provider over the log's
// full blocks (a full block is never written again, logSnapshot), so a
// log grown by a call is walked from its last block only: the Plugins
// page asks on its 15 s poll, and an active user's log changes between
// any two polls (lastPrefix).
var providerLastCache struct {
	sync.Mutex
	version uint64
	renames string
	m       map[string]time.Time
	prefix  *lastPrefix
}

// lastPrefix is the newest call of each provider over the log's first n
// blocks, all of them full; blocks[n-1] still being last says the n are
// the same (as viaPrefix's).
type lastPrefix struct {
	n       int
	last    *rowChunk
	renames string
	m       map[string]time.Time
}

// lastFolds counts the answers walked on from a prefix, for the tests.
var lastFolds int

// ProviderLastUsed returns the newest non-rejected gateway call time for each
// provider id (resolved through UsageRenames). False when the log is there
// but couldn't be read whole: unknown, never "no calls", or every plugin
// would read as unused (the Plugins page's 30-day offer, gandli on X). A
// log that isn't there yet has no calls.
func ProviderLastUsed() (map[string]time.Time, bool) {
	snapshot := readLogSnapshot()
	if snapshot.info == nil {
		if _, err := os.Stat(snapshot.path); !errors.Is(err, fs.ErrNotExist) {
			return nil, false
		}
	} else if !snapshot.complete() {
		return nil, false
	}
	renames := provider.UsageRenames()
	rk := renames.Key()
	c := &providerLastCache
	c.Lock()
	defer c.Unlock()
	if LogCalls == nil && c.m != nil && c.version == snapshot.version && c.renames == rk {
		return maps.Clone(c.m), true
	}
	blocks := snapshot.blocks
	cut := max(len(blocks)-1, 0)
	pre := c.prefix
	if pre == nil || pre.renames != rk || pre.n > cut || pre.n > 0 && blocks[pre.n-1] != pre.last {
		pre = &lastPrefix{renames: rk, m: map[string]time.Time{}}
	} else if pre.n > 0 {
		lastFolds++
	}
	if pre.n < cut {
		m := maps.Clone(pre.m)
		foldLast(blocks[pre.n:cut], renames, m)
		pre = &lastPrefix{n: cut, last: blocks[cut-1], renames: rk, m: m}
	}
	m := maps.Clone(pre.m)
	foldLast(blocks[cut:], renames, m)
	if LogCalls == nil {
		c.version, c.renames, c.m, c.prefix = snapshot.version, rk, m, pre
	}
	return maps.Clone(m), true
}

// foldLast keeps in m each provider's newest call in blocks.
func foldLast(blocks []*rowChunk, renames provider.Renames, m map[string]time.Time) {
	visitBlocks(blocks, time.Time{}, func(r Record) {
		if r.IsRejected() || r.IsReported() || r.IsProbe() || r.TriedOnly() || r.Provider == "" {
			return
		}
		pid := renames.Of(r.Provider, r.Time)
		if pid == "" {
			return
		}
		if r.Time.After(m[pid]) {
			m[pid] = r.Time
		}
	})
}
