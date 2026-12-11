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
		codexTitles.names, codexTitles.last, codexTitles.recipients = titleNames{}, nil, nil
	})
	codexTitles.path, codexTitles.names, codexTitles.last, codexTitles.recipients = "", titleNames{}, nil, nil
	base := titlesHeap()
	if !loadCodexTitles(path) {
		t.Fatal("index not read")
	}
	held := titlesHeap() - base
	if len(codexTitles.last) != 3_000 || codexTitles.names.len() != 16_000 {
		t.Fatalf("read %d names, %d renames", codexTitles.names.len(), len(codexTitles.last))
	}
	if held > 5<<20 {
		t.Fatalf("16,000 names and a month's 3,000 renames hold %d bytes", held)
	}
}

// A long-time user's names are held packed: 16,000 chats, each a UUID
// and a name, were two small strings a chat in a map, for the GC to go
// through on every cycle.
func TestCodexTitleNamesHeldPacked(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	path := heldTitleIndex(t, 16_000, 0)
	codexTitles.Lock()
	defer codexTitles.Unlock()
	t.Cleanup(func() {
		codexTitles.path, codexTitles.file = "", nil
		codexTitles.names, codexTitles.last, codexTitles.recipients = titleNames{}, nil, nil
	})
	codexTitles.path, codexTitles.names, codexTitles.last, codexTitles.recipients = "", titleNames{}, nil, nil
	base := titlesHeap()
	if !loadCodexTitles(path) {
		t.Fatal("index not read")
	}
	held := titlesHeap() - base
	t.Logf("16,000 names held in %d bytes", held)
	if codexTitles.names.len() != 16_000 {
		t.Fatalf("read %d names", codexTitles.names.len())
	}
	if got := codexTitles.names.get(fmt.Sprintf("019a%04x-6c1e-7d30-9f2e-%012x", 15_999, 15_999)); got != "Fix the flaky test in package 15999" {
		t.Fatalf("the last chat's name read %q", got)
	}
	if held > 2<<20 {
		t.Fatalf("16,000 names hold %d bytes", held)
	}
}

// An id that isn't a lower-case UUID is a name's own key, never another
// id's: an upper-case spelling of a UUID is another chat, as it was in a
// map of strings. A rename is read, and a name given out before it stays.
func TestCodexTitleNamesKeys(t *testing.T) {
	var n titleNames
	const id = "019a0001-6c1e-7d30-9f2e-000000000001"
	n.put(id, "first")
	given := n.get(id)
	n.put(strings.ToUpper(id), "upper")
	n.put("thread-7", "odd")
	n.put("019a0001-6c1e-7d30-9f2e-00000000000g", "not hex")
	n.put(id, "renamed")
	for k, want := range map[string]string{
		id: "renamed", strings.ToUpper(id): "upper", "thread-7": "odd",
		"019a0001-6c1e-7d30-9f2e-00000000000g": "not hex",
		"019a0001-6c1e-7d30-9f2e-000000000002": "", "": "",
		"019a0001x6c1e-7d30-9f2e-000000000001": "",
	} {
		if got := n.get(k); got != want {
			t.Errorf("%q: %q, want %q", k, got, want)
		}
	}
	if given != "first" {
		t.Errorf("a name given out became %q", given)
	}
	if n.len() != 4 {
		t.Errorf("%d names", n.len())
	}
}

func BenchmarkCodexTitleOf(b *testing.B) {
	b.Setenv("XDG_CONFIG_HOME", b.TempDir())
	path := heldTitleIndex(b, 16_000, 0)
	codexTitles.Lock()
	codexTitles.path = ""
	loadCodexTitles(path)
	codexTitles.Unlock()
	ids := make([]string, 16_000)
	for i := range ids {
		ids[i] = fmt.Sprintf("019a%04x-6c1e-7d30-9f2e-%012x", i, i)
	}
	b.ReportAllocs()
	for b.Loop() {
		codexTitles.Lock()
		for _, id := range ids {
			_ = codexTitles.names.get(id)
		}
		codexTitles.Unlock()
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
