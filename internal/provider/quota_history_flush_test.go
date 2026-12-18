package provider

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// quotaHistWindow holds quota-history.json's write-behind at d for one test
// (a test binary's is 0, written at once), and writes what waits as it
// ends, so no flush outlives it.
func quotaHistWindow(t *testing.T, d time.Duration) {
	t.Helper()
	old := quotaHistFlushAfter
	quotaHistFlushAfter = d
	t.Cleanup(func() {
		FlushQuotaHistory()
		quotaHistFlushAfter = old
	})
}

// fileWrites counts the times path is written over, from its stat each
// time it is looked at: an atomic write is a new file.
type fileWrites struct {
	path string
	last os.FileInfo
	n    int
}

func (f *fileWrites) look() int {
	fi, err := os.Stat(f.path)
	if err != nil {
		return f.n
	}
	if f.last == nil || !os.SameFile(f.last, fi) || !f.last.ModTime().Equal(fi.ModTime()) || f.last.Size() != fi.Size() {
		f.n++
	}
	f.last = fi
	return f.n
}

// abcd___1 on Discord: a `magpie serve` wrote 303 GB in 17 days, its
// 4.2 MB quota-history.json written whole, fsynced, about three times a
// minute, once for every batch of readings. Two hours of readings a
// minute apart, of three accounts and one whose read fails, write the
// history and quota-misses.json not at all within the window, while
// QuotaHistories, the misses and QuotaHistoryData read them in memory;
// the flush writes each once, as they were held.
func TestQuotaHistoryWrittenOncePerWindow(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	quotaHistWindow(t, time.Hour)
	t0 := time.Now().UTC().Truncate(time.Minute).Add(-3 * time.Hour)
	r5, rw := t0.Add(5*time.Hour), t0.Add(4*24*time.Hour)
	hist := &fileWrites{path: quotaHistPath()}
	misses := &fileWrites{path: quotaMissesPath()}
	for m := 0; m <= 120; m++ {
		qs := []SubscriptionQuota{
			histCard("a@x.com", float64(m%90), r5, 40+float64(m)/10, rw),
			histCard("b@x.com", float64(m%60), r5, 20, rw),
			histCard("c@x.com", float64(m%30), r5, 10, rw),
			{Provider: "codex", Name: "Codex", User: "d@x.com", ReadError: "dial tcp: i/o timeout"},
		}
		noteQuotaHistory(qs, t0.Add(time.Duration(m)*time.Minute))
		hist.look()
		misses.look()
	}
	if hist.n != 0 || misses.n != 0 {
		t.Fatalf("121 batches of readings wrote quota-history.json %d times and quota-misses.json %d times within the window", hist.n, misses.n)
	}

	held := QuotaHistories(t0.Add(-time.Hour), "", "")
	if p := lineOf(t, held, "a@x.com", "5 hours"); len(p) < 20 {
		t.Fatalf("a's 5 hours points read in memory = %d", len(p))
	}
	quotaHistMu.Lock()
	dm := len(heldQuotaMisses()[quotaHistKey("codex", "d@x.com")])
	quotaHistMu.Unlock()
	if dm != 1 {
		t.Fatalf("d's stretches with no reading, in memory = %d", dm)
	}
	var data quotaHist
	if err := json.Unmarshal(QuotaHistoryData(), &data); err != nil || len(data) != 3 {
		t.Fatalf("QuotaHistoryData before the write = %d accounts, %v", len(data), err)
	}

	FlushQuotaHistory()
	if hist.look() != 1 || misses.look() != 1 {
		t.Fatalf("the flush wrote quota-history.json %d times and quota-misses.json %d times", hist.n, misses.n)
	}
	FlushQuotaHistory() // nothing waits
	if hist.look() != 1 || misses.look() != 1 {
		t.Fatalf("a flush with nothing waiting wrote again: %d, %d", hist.n, misses.n)
	}
	// what the file holds is what was read in memory
	quotaHistMu.Lock()
	quotaHistOwn = quotaHistMine{} // read the file itself
	quotaHistMu.Unlock()
	file := QuotaHistories(t0.Add(-time.Hour), "", "")
	a, _ := json.Marshal(held)
	b, _ := json.Marshal(file)
	if string(a) != string(b) {
		t.Fatalf("the file after the flush differs from the history read before it:\n%s\n%s", a, b)
	}
	var m map[string][]QuotaMiss
	if raw, err := os.ReadFile(quotaMissesPath()); err != nil || json.Unmarshal(raw, &m) != nil || len(m[quotaHistKey("codex", "d@x.com")]) != 1 {
		t.Fatalf("quota-misses.json = %v, %v", m, err)
	}
}

// A reading noted is written once the window passes, with no flush asked.
func TestQuotaHistoryWrittenAfterWindow(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	quotaHistWindow(t, 20*time.Millisecond)
	t0 := time.Now().UTC().Truncate(time.Minute)
	noteQuotaHistory([]SubscriptionQuota{histCard("a@x.com", 10, t0.Add(time.Hour), 40, t0.Add(48*time.Hour))}, t0)
	// waits for the file, not for a time: the bar is only how long a
	// broken flush is waited for
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if _, err := os.Stat(quotaHistPath()); err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatal("quota-history.json not written after its window")
		}
	}
	quotaHistMu.Lock()
	w := waitingQuotaHist(quotaHistPath())
	quotaHistMu.Unlock()
	if w != nil {
		t.Fatal("the history still waits after it was written")
	}
}

// A file another process wrote while this one's readings waited (a CLI
// command beside the app) keeps its accounts: the readings are merged
// into it, not written over it.
func TestQuotaHistoryWaitingMergedIntoAnothersWrite(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	quotaHistWindow(t, time.Hour)
	t0 := time.Now().UTC().Truncate(time.Minute).Add(-time.Hour)
	r5, rw := t0.Add(5*time.Hour), t0.Add(4*24*time.Hour)
	noteQuotaHistory([]SubscriptionQuota{histCard("a@x.com", 10, r5, 40, rw)}, t0)
	noteQuotaHistory([]SubscriptionQuota{histCard("a@x.com", 20, r5, 40, rw)}, t0.Add(10*time.Minute))

	path := quotaHistPath()
	b, _ := json.Marshal(quotaHist{quotaHistKey("codex", "b@x.com"): {"5 hours": {{At: t0.Add(5 * time.Minute), Left: 50}}}})
	os.MkdirAll(filepath.Dir(path), 0o700)
	other := filepath.Join(filepath.Dir(path), "other.json")
	if err := os.WriteFile(other, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(other, path); err != nil {
		t.Fatal(err)
	}
	FlushQuotaHistory()

	quotaHistMu.Lock()
	quotaHistOwn = quotaHistMine{}
	quotaHistMu.Unlock()
	hs := QuotaHistories(t0.Add(-time.Hour), "", "")
	if p := lineOf(t, hs, "a@x.com", "5 hours"); len(p) != 2 {
		t.Fatalf("a's points = %+v", p)
	}
	if p := lineOf(t, hs, "b@x.com", "5 hours"); len(p) != 1 {
		t.Fatalf("b's points, written by another process = %+v", p)
	}
}
