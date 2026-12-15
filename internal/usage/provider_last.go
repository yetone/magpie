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

// lastCache is one newest-call answer (ProviderLastUsed's, ServerLastUsed's)
// by the log's version and rename table, and the newest call of each name
// over the lane's full blocks (a full block is never written again,
// logSnapshot), so a log grown by a call is walked from its last block
// only: the Plugins page asks on its 15 s poll, and an active user's log
// changes between any two polls (lastPrefix).
type lastCache struct {
	sync.Mutex
	version uint64
	renames string
	m       map[string]time.Time
	prefix  *lastPrefix
	// lane is the blocks the answer is walked over, fold what it keeps
	// of them
	lane func(*logSnapshot) []*rowChunk
	fold func([]*rowChunk, provider.Renames, map[string]time.Time)
}

var (
	providerLastCache = lastCache{lane: func(s *logSnapshot) []*rowChunk { return s.blocks }, fold: foldLast}
	serverLastCache   = lastCache{lane: func(s *logSnapshot) []*rowChunk { return s.probes }, fold: foldServerLast}
)

// lastPrefix is the newest call of each name over a lane's first n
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
	return providerLastCache.of()
}

// ServerLastUsed returns the newest call of each MCP server's tools that
// passed through magpie (the router's, run_code's; SourceMCP rows, by the
// server's name when called), as ProviderLastUsed does providers': false
// when the log is there but couldn't be read whole. A server an agent
// runs from its own entry is called with no word to magpie, so it has no
// calls here, which is not zero (MCPActivity).
func ServerLastUsed() (map[string]time.Time, bool) {
	return serverLastCache.of()
}

func (c *lastCache) of() (map[string]time.Time, bool) {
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
	c.Lock()
	defer c.Unlock()
	if LogCalls == nil && c.m != nil && c.version == snapshot.version && c.renames == rk {
		return maps.Clone(c.m), true
	}
	blocks := c.lane(snapshot)
	cut := max(len(blocks)-1, 0)
	pre := c.prefix
	if pre == nil || pre.renames != rk || pre.n > cut || pre.n > 0 && blocks[pre.n-1] != pre.last {
		pre = &lastPrefix{renames: rk, m: map[string]time.Time{}}
	} else if pre.n > 0 {
		lastFolds++
	}
	if pre.n < cut {
		m := maps.Clone(pre.m)
		c.fold(blocks[pre.n:cut], renames, m)
		pre = &lastPrefix{n: cut, last: blocks[cut-1], renames: rk, m: m}
	}
	m := maps.Clone(pre.m)
	c.fold(blocks[cut:], renames, m)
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

// foldServerLast keeps in m each MCP server's newest call in the probes'
// lane, a failed one too: it was used.
func foldServerLast(blocks []*rowChunk, _ provider.Renames, m map[string]time.Time) {
	eachProbe(blocks, time.Time{}, func(r Record, _ int64) {
		if r.Source != SourceMCP || r.Host == "" {
			return
		}
		if r.Time.After(m[r.Host]) {
			m[r.Host] = r.Time
		}
	})
}
