package usage

import (
	"fmt"
	"maps"
	"os"
	"runtime"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

func TestProviderLastUsed(t *testing.T) {
	t.Setenv("MAGPIE_HOME", t.TempDir())
	t1 := time.Date(2026, 10, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	Append(Record{Time: t1, Provider: "cursor", Model: "m1", Input: 10, Output: 5})
	Append(Record{Time: t2, Provider: "cursor", Model: "m1", Input: 10, Output: 5})
	Append(Record{Time: t3, Provider: "cursor", Model: "m1", Rejected: true})
	Append(Record{Time: t1, Provider: "kiro", Model: "m2", Input: 10, Output: 5})
	Append(Record{Time: t3, Provider: "grok", Model: "m3", HandedOn: true})

	got, ok := ProviderLastUsed()
	if !ok {
		t.Fatal("the log read as unknown")
	}
	if !got["cursor"].Equal(t2) {
		t.Fatalf("cursor last = %v, want %v (rejected call must not count)", got["cursor"], t2)
	}
	if !got["kiro"].Equal(t1) {
		t.Fatalf("kiro last = %v, want %v", got["kiro"], t1)
	}
	if !got["grok"].IsZero() {
		t.Fatalf("grok last = %v, want zero (TriedOnly must not count)", got["grok"])
	}
}

// A usage log that is there but can't be read is unknown, never "no
// calls": the Plugins page would offer every old plugin as unused
// (gandli on X). A log not written yet has no calls, and is known.
func TestProviderLastUsedUnreadLogIsUnknown(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a file's read can't be refused here by its mode")
	}
	pageHome(t)
	if m, ok := ProviderLastUsed(); !ok || len(m) != 0 {
		t.Fatalf("no log yet: %v, %v; want none, known", m, ok)
	}
	now := holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	writeFoldLog(t, now, 50)
	if err := os.Chmod(Path(), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(Path(), 0o600) })
	if m, ok := ProviderLastUsed(); ok {
		t.Fatalf("an unreadable log answered %v as known", m)
	}
}

// The newest call of each provider, walked on from the log's full blocks
// walked before, is the one walked afresh: as calls come in over a
// block's edge, and when the log is written over. The Plugins page asks
// on its 15 s poll, and walking a whole log again for one new call was
// the cost.
func TestProviderLastUsedCountedOnIsAfresh(t *testing.T) {
	pageHome(t)
	now := holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	writeFoldLog(t, now, 3*logBlockRows+100)
	check := func(step string) {
		t.Helper()
		got, ok := ProviderLastUsed()
		want := map[string]time.Time{}
		foldLast(readLogSnapshot().blocks, provider.UsageRenames(), want)
		if !ok || len(got) == 0 || !maps.EqualFunc(got, want, time.Time.Equal) {
			t.Fatalf("%s: walked on %v (%v), afresh %v", step, got, ok, want)
		}
	}
	check("first")
	before := lastFolds
	for i := 0; i < logBlockRows+50; i++ {
		r := foldRecord(now, i)
		r.Time = now.Add(time.Duration(i) * time.Second)
		if i%2 == 0 {
			r.Provider = "late"
		}
		Append(r)
		if i == 0 || i == 600 {
			check(fmt.Sprint("appended ", i+1))
		}
	}
	check("appended a block")
	if lastFolds-before < 2 {
		t.Fatalf("only %d answers walked on from the blocks walked before", lastFolds-before)
	}
	writeFoldLog(t, now, 2*logBlockRows+7)
	check("written over")
}
