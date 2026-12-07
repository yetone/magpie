package memory

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func seedBenchMemories(b *testing.B, n int) *time.Time {
	b.Helper()
	p := filepath.Join(b.TempDir(), "memory.json")
	old, oldNow := Path, now
	Path = func() string { return p }
	at := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	now = func() time.Time { return at }
	b.Cleanup(func() { Path, now = old, oldNow })

	ms := make([]*Memory, n)
	for i := range n {
		ms[i] = &Memory{
			ID:      fmt.Sprintf("mem_%04d", i),
			Text:    fmt.Sprintf("prefer explicit error checks and structured logging in module %d worker %d", i%31, i),
			Kind:    "preference",
			Scope:   "global",
			Status:  Active,
			Origin:  FromAgent,
			Tags:    []string{fmt.Sprintf("tag%d", i%17), "go"},
			Created: at.Add(time.Duration(i) * time.Second),
			Updated: at.Add(time.Duration(i) * time.Second),
		}
	}
	if _, err := Import(ms, nil); err != nil {
		b.Fatal(err)
	}
	// Warm index.json once.
	if _, err := Rank(Query{Text: "structured logging", Limit: 10}); err != nil {
		b.Fatal(err)
	}
	return &at
}

func BenchmarkMemoryRankWarm(b *testing.B) {
	seedBenchMemories(b, 500)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		hits, err := Rank(Query{Text: "structured logging worker 42", Limit: 10})
		if err != nil || len(hits) == 0 {
			b.Fatalf("Rank: len=%d err=%v", len(hits), err)
		}
	}
}

func BenchmarkMemorySearchWarm(b *testing.B) {
	seedBenchMemories(b, 500)
	// First search touches hits within 1m window so repeated searches stay warm.
	if _, err := Search(Query{Text: "structured logging worker 42", Limit: 10}); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		hits, err := Search(Query{Text: "structured logging worker 42", Limit: 10})
		if err != nil || len(hits) == 0 {
			b.Fatalf("Search: len=%d err=%v", len(hits), err)
		}
	}
}

func BenchmarkMemorySearchTouch(b *testing.B) {
	at := seedBenchMemories(b, 500)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		*at = at.Add(2 * time.Minute)
		hits, err := Search(Query{Text: "structured logging worker 42", Limit: 5})
		if err != nil || len(hits) == 0 {
			b.Fatalf("Search: len=%d err=%v", len(hits), err)
		}
	}
}

func BenchmarkMemoryCachedDigest(b *testing.B) {
	seedBenchMemories(b, 500)
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		if _, err := Digest("codex"); err != nil {
			b.Fatal(err)
		}
	}
}
