package usage

import (
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// What a group's pause with an amount asks on every request, with a log of
// 400,000 calls: the sum kept, a call Append wrote counted in it, and the
// first ask of a day, which reads the log since the hours began, or all of
// it when they began before its first call.
func BenchmarkModelUsed(b *testing.B) {
	settleLogClock(b)
	testenv.SetHome(b, b.TempDir())
	b.Setenv("XDG_CONFIG_HOME", b.TempDir())
	b.Setenv("XDG_CACHE_HOME", b.TempDir())
	historyLog(b, 400000)
	now := time.Now()
	start, reset := now.Add(-9*time.Hour), now.Add(15*time.Hour)
	ask := func(b *testing.B) {
		if _, err := ModelUsed("relay", "big", start, reset); err != nil {
			b.Fatal(err)
		}
	}
	ask(b)
	b.Run("kept", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			ask(b)
		}
	})
	b.Run("after-a-call", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			Append(Record{Agent: "codex", Provider: "relay", Model: "big", Input: 1, Status: 200})
			ask(b)
		}
	})
	b.Run("append-alone", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			Append(Record{Agent: "codex", Provider: "relay", Model: "big", Input: 1, Status: 200})
		}
	})
	first := func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			forgetProviderSpend()
			ask(b)
		}
	}
	b.Run("first", first)
	start = now.AddDate(0, 0, -100)
	b.Run("first-whole-log", first)
}
