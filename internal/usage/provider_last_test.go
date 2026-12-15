package usage

import (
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

	got := ProviderLastUsed()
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
