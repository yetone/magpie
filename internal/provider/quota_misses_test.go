package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// TestQuotaMissesSayWhy: a batch with no new reading of an account is
// noted as a stretch of it, with why: a read that failed in its own
// words, a stand-in for one with when it was read, a reading handed back
// long after it was made; one just made notes nothing, and a read put off
// on purpose with nothing kept has no line to say it of. The stretches go
// to the Usage page with the account's history (shangyuan0818 on
// Discord: hours missing from a curve, and nothing said why), and are on
// disk for the next start.
func TestQuotaMissesSayWhy(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t0 := time.Date(2026, 12, 15, 8, 0, 0, 0, time.UTC)
	at := func(m int) time.Time { return t0.Add(time.Duration(m) * time.Minute) }
	r5, rw := t0.Add(3*time.Hour), t0.Add(4*24*time.Hour)

	noteQuotaHistory([]SubscriptionQuota{histCard("A@x.com", 10, r5, 40, rw)}, at(0))
	for m := 1; m <= 3; m++ {
		bad := histCard("A@x.com", 10, r5, 40, rw)
		bad.Windows, bad.Error = nil, "usage read: 429 Too Many Requests"
		noteQuotaHistory([]SubscriptionQuota{bad}, at(m))
	}
	read := at(0)
	stand := histCard("A@x.com", 10, r5, 40, rw)
	stand.AsOf, stand.ReadAt, stand.ReadError = &read, &read, "dial tcp: i/o timeout"
	noteQuotaHistory([]SubscriptionQuota{stand}, at(5))
	held := histCard("A@x.com", 10, r5, 40, rw)
	held.ReadAt = &read
	noteQuotaHistory([]SubscriptionQuota{held}, at(30))
	noteQuotaHistory([]SubscriptionQuota{held}, at(31))
	deferred := histCard("A@x.com", 10, r5, 40, rw)
	deferred.AsOf, deferred.ReadDeferred = &read, true
	noteQuotaHistory([]SubscriptionQuota{deferred}, at(32))
	fresh := histCard("A@x.com", 11, r5, 40, rw)
	now := at(40)
	fresh.ReadAt = &now
	noteQuotaHistory([]SubscriptionQuota{fresh}, now)
	unread := SubscriptionQuota{Provider: "claude", User: "b@x.com", Error: errClaudeSaved.Error()}
	noteQuotaHistory([]SubscriptionQuota{unread}, at(41))

	hs := WithQuotaMisses(QuotaHistories(t0.Add(-time.Hour), "", ""), t0.Add(-time.Hour))
	if len(hs) != 1 {
		t.Fatalf("one account's history: %+v", hs)
	}
	got := hs[0].Misses
	want := []QuotaMiss{
		{From: at(1), To: at(3), Why: "usage read: 429 Too Many Requests"},
		{From: at(5), To: at(5), Why: "dial tcp: i/o timeout"},
		{From: at(30), To: at(32), Held: &read},
	}
	if len(got) != len(want) {
		t.Fatalf("misses = %+v, want %+v", got, want)
	}
	for i := range want {
		g, w := got[i], want[i]
		if !g.From.Equal(w.From) || !g.To.Equal(w.To) || g.Why != w.Why || !sameMissAt(g.Held, w.Held) {
			t.Fatalf("miss %d = %+v, want %+v", i, g, w)
		}
	}
	// on disk, for the next start: each new stretch is written at once
	b, err := os.ReadFile(quotaMissesPath())
	if err != nil {
		t.Fatal(err)
	}
	var file map[string][]QuotaMiss
	if err := json.Unmarshal(b, &file); err != nil || len(file[quotaHistKey("codex", "a@x.com")]) != 3 {
		t.Fatalf("file = %s (%v)", b, err)
	}
	if _, ok := file[quotaHistKey("claude", "b@x.com")]; ok {
		t.Fatalf("a read put off with nothing kept is no stretch: %s", b)
	}
	// a long failing stretch is written as it grows, not each minute
	for m := 50; m <= 70; m++ {
		bad := histCard("A@x.com", 10, r5, 40, rw)
		bad.Windows, bad.Error = nil, "401"
		noteQuotaHistory([]SubscriptionQuota{bad}, at(m))
	}
	b, _ = os.ReadFile(quotaMissesPath())
	file = nil
	json.Unmarshal(b, &file)
	ms := file[quotaHistKey("codex", "a@x.com")]
	if last := ms[len(ms)-1]; last.Why != "401" || !last.From.Equal(at(50)) || last.To.Before(at(65)) {
		t.Fatalf("the stretch on disk should reach within %s of its end: %+v", quotaMissSave, last)
	}
}

// TestQuotaMissesFileUnreadable: a misses file that doesn't parse is
// kept aside, not written over as if there were nothing in it.
func TestQuotaMissesFileUnreadable(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	os.MkdirAll(filepath.Dir(quotaMissesPath()), 0o700)
	if err := os.WriteFile(quotaMissesPath(), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2026, 12, 15, 8, 0, 0, 0, time.UTC)
	bad := SubscriptionQuota{Provider: "codex", User: "a@x.com", Error: "401"}
	noteQuotaHistory([]SubscriptionQuota{bad}, t0)
	entries, _ := os.ReadDir(filepath.Dir(quotaMissesPath()))
	kept := false
	for _, e := range entries {
		if e.Name() != "quota-misses.json" && len(e.Name()) > len("quota-misses.json") && e.Name()[:len("quota-misses.json")] == "quota-misses.json" {
			kept = true
		}
	}
	if !kept {
		names := []string{}
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("the unreadable file should be kept aside: %v", names)
	}
}
