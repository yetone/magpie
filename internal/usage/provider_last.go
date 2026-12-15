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

var providerLastCache struct {
	sync.Mutex
	version uint64
	renames string
	m       map[string]time.Time
}

// ProviderLastUsed returns the newest non-rejected gateway call time for each
// provider id (resolved through UsageRenames). Cached per log snapshot version
// and rename table so repeated UI polls do no log scan when unchanged. False
// when the log is there but couldn't be read whole: unknown, never "no
// calls", or every plugin would read as unused on the Plugins page's
// 30-day offer (gandli on X). A log that isn't there yet has no calls.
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
	if LogCalls == nil {
		providerLastCache.Lock()
		if providerLastCache.m != nil && providerLastCache.version == snapshot.version && providerLastCache.renames == rk {
			out := maps.Clone(providerLastCache.m)
			providerLastCache.Unlock()
			return out, true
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
	if LogCalls == nil {
		providerLastCache.Lock()
		providerLastCache.version, providerLastCache.renames, providerLastCache.m = snapshot.version, rk, m
		providerLastCache.Unlock()
	}
	return maps.Clone(m), true
}
