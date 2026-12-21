package gateway

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// Regression test for #10997: concurrent cache misses on the same key under
// the same stamp must coalesce onto a single build (singleflight) instead of
// launching N parallel rebuilds on expiry, and a panicking build must release
// waiting callers without deadlocking.
func TestStampedSingleflight(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	var cache stamped[string, int]
	var builds atomic.Int64
	started := make(chan struct{})
	release := make(chan struct{})

	const n = 24
	var wg sync.WaitGroup
	results := make([]int, n)
	for i := range n {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx] = cache.get("hot", func() int {
				if builds.Add(1) == 1 {
					close(started)
				}
				<-release
				return 42
			})
		}(i)
	}

	<-started
	// Give the remaining goroutines a chance to enter get() and attach to the
	// in-flight build before releasing it.
	time.Sleep(15 * time.Millisecond)
	close(release)
	wg.Wait()

	if got := builds.Load(); got != 1 {
		t.Fatalf("concurrent misses invoked build %d times, want 1", got)
	}
	for i, v := range results {
		if v != 42 {
			t.Fatalf("goroutine %d got %d, want 42", i, v)
		}
	}

	// A panicking build must wake waiting callers and clean up inflight so a
	// subsequent call can succeed.
	panicStarted := make(chan struct{})
	panicRelease := make(chan struct{})
	var panics atomic.Int64
	var pwg sync.WaitGroup
	for range 4 {
		pwg.Add(1)
		go func() {
			defer pwg.Done()
			defer func() {
				if recover() != nil {
					panics.Add(1)
				}
			}()
			cache.get("boom", func() int {
				select {
				case <-panicStarted:
				default:
					close(panicStarted)
				}
				<-panicRelease
				panic("transient boom")
			})
		}()
	}
	<-panicStarted
	time.Sleep(10 * time.Millisecond)
	close(panicRelease)
	pwg.Wait()
	if got := panics.Load(); got != 4 {
		t.Fatalf("panicked callers = %d, want 4", got)
	}
	if v := cache.get("boom", func() int { return 99 }); v != 99 {
		t.Fatalf("post-panic recovery = %d, want 99", v)
	}
}

// Regression test for #10997: scanning Searchers() and autoSearcherReady() over
// a Remote magpie exposing hundreds of models builds its search index once per
// stamp instead of calling p.Available() twice per model (O(N²)).
func TestRemoteSearchScalesLinearlyWithManyModels(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	setHome(t, t.TempDir())

	const total = 400
	models := make([]catalog.Model, total)
	for i := range total {
		ws := searchMagpie
		if i%20 == 0 {
			ws = searchNative
		}
		models[i] = catalog.Model{
			ID:        fmt.Sprintf("upstream/model-%04d", i),
			Name:      fmt.Sprintf("Model %04d", i),
			WebSearch: ws,
		}
	}
	id, err := provider.Add(provider.Provider{
		ID:     "big-remote",
		Name:   "Big Remote",
		Preset: provider.RemoteMagpiePreset,
		Chat:   "127.0.0.1:19999",
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := provider.Find(id)
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive(id, p.Chat, models); err != nil {
		t.Fatal(err)
	}
	provider.Changed()

	before := remoteSearchBuilds.Load()
	choices := Searchers()
	var found *SearcherChoice
	for i := range choices {
		if choices[i].Provider.ID == id {
			found = &choices[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("remote provider %q not returned by Searchers()", id)
	}
	if len(found.Models) != total/20 {
		t.Fatalf("Searchers() native models = %d, want %d", len(found.Models), total/20)
	}
	// Run autoSearcherReady and another Searchers() call under the same stamp.
	_, _, _, _ = autoSearcherReady()
	_ = Searchers()

	if builds := remoteSearchBuilds.Load() - before; builds != 1 {
		t.Fatalf("remoteSearch index built %d times for %d models across Searchers+autoSearcherReady, want 1", builds, total)
	}
}

// Expiry can start a new flight for the same key without changing the
// provider stamp. The first caller still gets its result, but a late
// finish must not replace the refreshed value.
func TestStampedExpiredFlightCannotOverwriteRefresh(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	var cache stamped[string, int]
	started, release := make(chan struct{}), make(chan struct{})
	first := make(chan int, 1)
	go func() {
		first <- cache.get("key", func() int {
			close(started)
			<-release
			return 1
		})
	}()
	<-started
	cache.mu.Lock()
	cache.at = time.Now().Add(-stampedFor)
	cache.mu.Unlock()

	refreshed := cache.get("key", func() int { return 2 })
	close(release)
	if old := <-first; old != 1 || refreshed != 2 {
		t.Fatalf("original and refreshed callers got %d and %d, want 1 and 2", old, refreshed)
	}
	if got := cache.get("key", func() int { return 3 }); got != 2 {
		t.Fatalf("after expired flight returned, cached value = %d, want 2", got)
	}
}
