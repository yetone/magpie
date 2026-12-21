package catalog

import (
	"sync"
	"testing"
	"time"
)

// Regression test for #10997: once the catalog is loaded, loadGen() must take
// its lock-free fast path without blocking on loadMu, and concurrent readers
// alongside Reset() must be race-free.
func TestLoadGenFastPathDoesNotContendOnLoadMu(t *testing.T) {
	writeCatalog(t, `{"openai":{"models":{"gpt-6.1-sol":{"id":"gpt-6.1-sol","name":"GPT-6.1 Sol","cost":{"input":1,"output":2}}}}}`)

	// Warm the loaded catalog.
	all, gen1 := loadGen()
	if len(all) == 0 {
		t.Fatal("catalog failed to load")
	}
	// Warm ProviderShared too.
	if ms := ProviderShared("openai"); len(ms) == 0 {
		t.Fatal("ProviderShared returned empty")
	}

	// Hold loadMu exclusively and verify loadGen() and ProviderShared() both
	// return immediately without contending on loadMu.
	loadMu.Lock()
	done := make(chan struct{})
	var gotGen int
	var gotModels int
	go func() {
		defer close(done)
		m, g := loadGen()
		gotGen = g
		gotModels = len(m["openai"].Models) + len(ProviderShared("openai"))
	}()
	select {
	case <-done:
		loadMu.Unlock()
	case <-time.After(2 * time.Second):
		loadMu.Unlock()
		t.Fatal("loadGen/ProviderShared blocked on loadMu after catalog was already loaded")
	}
	if gotGen != gen1 || gotModels == 0 {
		t.Fatalf("fast path returned gen=%d (want %d), models=%d", gotGen, gen1, gotModels)
	}

	// Concurrent reads + Reset under -race.
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 50 {
				_, _ = loadGen()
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
