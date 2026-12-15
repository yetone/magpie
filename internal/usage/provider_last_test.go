package usage

import (
	"os"
	"runtime"
	"testing"
	"time"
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
