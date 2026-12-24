package catalog

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// useShipped has the copy magpie ships with read as the one Sync fetched.
func useShipped(b testing.TB) {
	b.Helper()
	dir := b.TempDir()
	b.Setenv("XDG_CACHE_HOME", dir)
	b.Setenv("XDG_CONFIG_HOME", b.TempDir())
	if err := os.MkdirAll(filepath.Join(dir, "magpie"), 0o755); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(CachePath(), bundledForTest(b), 0o644); err != nil {
		b.Fatal(err)
	}
	Reset()
	b.Cleanup(Reset)
	if ContextOf("gpt-6.2-astra") == 0 || len(Provider("openai")) == 0 {
		b.Fatal("no catalog")
	}
}

var benchLookups = []struct {
	name string
	ask  func()
}{
	{"ContextOf", func() { ContextOf("gpt-6.2-astra") }},
	{"ContextOfRelayed", func() { ContextOf("[A] openai/gpt-6.2-astra-high") }},
	{"ContextOfUnknown", func() { ContextOf("no-such-model-1") }},
	{"EffortsOf", func() { EffortsOf("claude-opus-5") }},
	{"PricedBy", func() { PricedBy([]string{"openai"}, "gpt-6.2-astra") }},
	{"MakerPriced", func() { MakerPriced(nil, "claude-opus-5") }},
	{"NameOf", func() { NameOf("claude-opus-5") }},
	{"Describe", func() { Describe("claude-opus-5", "") }},
	{"NamedOwned", func() {
		NamedOwned([]Model{{ID: "gpt-6.2-astra"}, {ID: "claude-opus-5"}, {ID: "claude-haiku-4-5"}, {ID: "no-such-model-1"}})
	}},
	{"ProviderShared", func() { ProviderShared("openai") }},
}

func BenchmarkLookup(b *testing.B) {
	useShipped(b)
	for _, l := range benchLookups {
		b.Run(l.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				l.ask()
			}
		})
	}
}

func BenchmarkLookupParallel(b *testing.B) {
	useShipped(b)
	for _, l := range benchLookups {
		b.Run(l.name, func(b *testing.B) {
			b.ReportAllocs()
			b.RunParallel(func(pb *testing.PB) {
				for pb.Next() {
					l.ask()
				}
			})
		})
	}
}

// BenchmarkLoad reads the shipped catalog, and says what it holds: loaded,
// and once let go for idleness after everything was asked of it.
func BenchmarkLoad(b *testing.B) {
	useShipped(b)
	loadKept.off = false
	b.Cleanup(func() { loadKept.off = true })
	b.ReportAllocs()
	for b.Loop() {
		Reset()
		ContextOf("gpt-6.2-astra")
	}
	b.StopTimer()
	heap := func() float64 {
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return float64(m.HeapAlloc)
	}
	Reset()
	none := heap()
	ContextOf("gpt-6.2-astra")
	b.ReportMetric(heap()-none, "loaded-B")
	for _, ask := range lookups() {
		ask()
	}
	b.ReportMetric(heap()-none, "asked-B")
	loadKept.last.Store(time.Now().Add(-2 * loadIdle).UnixNano())
	if !dropIdleLoad() {
		b.Fatal("not let go")
	}
	b.ReportMetric(heap()-none, "idle-B")
}
