package sessions

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// BenchmarkRelistedListing is the Requests page listing its sources again
// and again while a long Codex session (longSessionCalls calls) has a call
// kept from a file it was in before. held-MB is what the listing leaves
// held on the heap.
func BenchmarkRelistedListing(b *testing.B) {
	d := setupCalls(b)
	const sid = "0190aaaa-1111-7222-8333-444455556666"
	path := filepath.Join(d.codex, "sessions", "rollout-2026-09-20T10-00-00-"+sid+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(longRollout(0, longSessionCalls), "\n")+"\n"), 0o644); err != nil {
		b.Fatal(err)
	}
	old := time.Now().Add(-24 * time.Hour)
	_ = os.Chtimes(path, old, old)
	other := Call{Time: time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC), Agent: "codex", Session: sid, Model: "m", Tokens: Tokens{Input: 7, Output: 1}}
	if _, err := keepCallNumbers([]Call{other}, ""); err != nil {
		b.Fatal(err)
	}
	heap := func() uint64 {
		var m runtime.MemStats
		runtime.GC()
		runtime.GC()
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	base := heap()
	srcs := CallSources()
	held := heap()
	runtime.KeepAlive(srcs)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		CallSources()
	}
	b.ReportMetric(float64(held-base)/(1<<20), "held-MB")
}
