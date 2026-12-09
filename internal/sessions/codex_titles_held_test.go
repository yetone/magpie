package sessions

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// heldTitleIndex is a session_index.jsonl shaped like a long-time Codex
// user's: n chats, the last recent of them renamed within the month, the
// rest older than the 31 days whose renames are remembered.
func heldTitleIndex(t testing.TB, n, recent int) string {
	path := filepath.Join(t.TempDir(), "session_index.jsonl")
	var b strings.Builder
	old := time.Now().UTC().AddDate(0, 0, -60).Format(time.RFC3339Nano)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for i := range n {
		at := old
		if i >= n-recent {
			at = now
		}
		fmt.Fprintf(&b, "{\"id\":\"019a%04x-6c1e-7d30-9f2e-%012x\",\"thread_name\":\"Fix the flaky test in package %d\",\"updated_at\":%q}\n", i, i, i, at)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func titlesHeap() uint64 {
	runtime.GC()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.HeapAlloc
}

// The renames kept from the last month are sized for what they hold, not
// for every chat the index has ever named. 16,000 chats with 3,000 renamed
// this month: sized for every chat it held 6.9 MB, 3.7 MB as sized now.
func TestCodexTitleEvidenceSizedForTheMonth(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := heldTitleIndex(t, 16_000, 3_000)
	codexTitles.Lock()
	defer codexTitles.Unlock()
	t.Cleanup(func() {
		codexTitles.path, codexTitles.file = "", nil
		codexTitles.names, codexTitles.last, codexTitles.recipients = nil, nil, nil
	})
	codexTitles.path, codexTitles.names, codexTitles.last, codexTitles.recipients = "", nil, nil, nil
	base := titlesHeap()
	if !loadCodexTitles(path) {
		t.Fatal("index not read")
	}
	held := titlesHeap() - base
	if len(codexTitles.last) != 3_000 || len(codexTitles.names) != 16_000 {
		t.Fatalf("read %d names, %d renames", len(codexTitles.names), len(codexTitles.last))
	}
	if held > 5<<20 {
		t.Fatalf("16,000 names and a month's 3,000 renames hold %d bytes", held)
	}
}

func BenchmarkCodexTitlesMonth(b *testing.B) {
	b.Setenv("XDG_CONFIG_HOME", b.TempDir())
	path := heldTitleIndex(b, 16_000, 3_000)
	b.ReportAllocs()
	for b.Loop() {
		codexTitles.Lock()
		codexTitles.path = ""
		loadCodexTitles(path)
		codexTitles.Unlock()
	}
}
