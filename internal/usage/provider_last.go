package usage

import (
	"maps"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

var providerLastCache struct {
	sync.Mutex
	version uint64
	renames string
	m       map[string]time.Time
}

// ProviderLastUsed returns the newest non-rejected gateway call time for each
// provider id (resolved through UsageRenames). Cached per log snapshot version
// and rename table so repeated UI polls do no log scan when unchanged.
func ProviderLastUsed() map[string]time.Time {
	snapshot := readLogSnapshot()
	renames := provider.UsageRenames()
	rk := renames.Key()
	if LogCalls == nil && snapshot.complete() {
		providerLastCache.Lock()
		if providerLastCache.m != nil && providerLastCache.version == snapshot.version && providerLastCache.renames == rk {
			out := maps.Clone(providerLastCache.m)
			providerLastCache.Unlock()
			return out
		}
		providerLastCache.Unlock()
	}
	m := map[string]time.Time{}
	visitBlocks(snapshot.blocks, time.Time{}, func(r Record) {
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
	if LogCalls == nil && snapshot.complete() {
		providerLastCache.Lock()
		providerLastCache.version, providerLastCache.renames, providerLastCache.m = snapshot.version, rk, m
		providerLastCache.Unlock()
	}
	return maps.Clone(m)
}
