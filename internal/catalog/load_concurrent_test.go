package catalog

import (
	"sync"
	"testing"
	"time"
)

// Regression test for #10997: once the catalog is loaded, load() must take
// its lock-free fast path without blocking on loadMu, and concurrent readers
// alongside Reset() must be race-free.
func TestLoadFastPathDoesNotContendOnLoadMu(t *testing.T) {
	writeCatalog(t, `{"openai":{"models":{"gpt-6.1-sol":{"id":"gpt-6.1-sol","name":"GPT-6.1 Sol","cost":{"input":1,"output":2}}}}}`)

	// Warm the loaded catalog.
	first := load()
	if len(first.mdev) == 0 {
		t.Fatal("catalog failed to load")
	}
	// Warm ProviderShared too.
	if ms := ProviderShared("openai"); len(ms) == 0 {
		t.Fatal("ProviderShared returned empty")
	}

	// Hold loadMu exclusively and verify load() and ProviderShared() both
	// return immediately without contending on loadMu.
	loadMu.Lock()
	done := make(chan struct{})
	var got *loadedCatalog
	var gotModels int
	go func() {
		defer close(done)
		got = load()
		gotModels = got.mdev["openai"].Models.len() + len(ProviderShared("openai"))
	}()
	select {
	case <-done:
		loadMu.Unlock()
	case <-time.After(2 * time.Second):
		loadMu.Unlock()
		t.Fatal("load/ProviderShared blocked on loadMu after catalog was already loaded")
	}
	if got != first || gotModels == 0 {
		t.Fatalf("fast path gave another catalog: %v, models=%d", got != first, gotModels)
	}

	// Concurrent reads + Reset under -race.
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 50 {
				_ = load()
				_ = ProviderShared("openai")
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for range 5 {
			Reset()
			time.Sleep(time.Millisecond)
		}
	}()
	wg.Wait()
}
