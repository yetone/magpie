package usage

import (
	"crypto/sha256"
	"embed"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/sessions"
)

// A started magpie reads the session files' chunks from the file the last
// one wrote, and reads again only the session files that changed since; a
// file of other prices, or a bad one, is read past. Every page is the one
// the ledger gives.
func TestRequestChunksFromDisk(t *testing.T) {
	pageHome(t)
	now := holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	least := requestDiskLeast
	requestDiskLeast = 2
	t.Cleanup(func() { requestDiskLeast = least })
	dir := filepath.Join(sessions.CodexDir(), "sessions", "2026", "09", "30")
	writeCodexIdentity(t, "main-a", "native-main", "vscode")
	rollout := func(i int) string {
		return filepath.Join(dir, fmt.Sprintf("rollout-2026-09-30T10-00-0%d-s%d.jsonl", i, i))
	}
	writeCodexCall(t, rollout(0), "main-a", "native-main", `"vscode"`, "resp-0", "m", "low", now.Add(-time.Minute), 60, 6)
	for i := 1; i < 5; i++ {
		at := now.Add(-time.Duration(i) * time.Hour)
		if i%2 == 0 {
			at = at.UTC() // a row's zone is kept as it was read
		}
		writeCodexCall(t, rollout(i), fmt.Sprintf("s%d", i), fmt.Sprintf("native-%d", i), `"cli"`, fmt.Sprintf("resp-%d", i), "m", "high", at, 10*i, i)
	}
	Append(Record{Time: now.Add(-time.Minute), Agent: "codex", Provider: "openai", Model: "m", Input: 60, Output: 6, Status: 200, ResponseID: "resp-0"})

	forget := func() {
		requestDiskSaves.Wait()
		requestCache.Lock()
		requestCache.chunks = map[string]*rowChunk{}
		requestCache.pages, requestCache.parts, requestCache.pairs, requestCache.heats = nil, nil, nil, nil
		requestCache.key = ""
		requestCache.Unlock()
		sessions.Reset()
	}
	var reads atomic.Int32
	page := func() RequestPage {
		t.Helper()
		reads.Store(0)
		got := queryPage(All, Filter{}, 0, 100, func(s sessions.CallSource) []sessions.Call {
			reads.Add(1)
			return sessions.ReadCallSource(s)
		})
		equalPage(t, got, pageFromLedger(All, Filter{}, 0, 100, LedgerOf(All, Filter{})))
		return got
	}
	first := page()
	// the identity's rollout is a session file too
	all := reads.Load()
	if first.Total != 5 || all != 6 {
		t.Fatalf("first page: %d rows from %d reads, want 5 from 6", first.Total, all)
	}
	requestDiskSaves.Wait()
	if _, err := os.Stat(requestDiskPath()); err != nil {
		t.Fatalf("no file of the chunks: %v", err)
	}

	forget()
	equalPage(t, page(), first)
	if n := reads.Load(); n != 0 {
		t.Fatalf("a start read %d session files, want 0", n)
	}

	// a file written over to the same size is read again for its mtime
	writeCodexCall(t, rollout(1), "s1", "native-1", `"cli"`, "resp-1", "m", "high", now.Add(-time.Hour), 11, 1)
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(rollout(1), later, later); err != nil {
		t.Fatal(err)
	}
	forget()
	if p := page(); p.Sum.Input != first.Sum.Input+1 || reads.Load() != 1 {
		t.Fatalf("a changed file: %d input from %d reads, want %d from 1", p.Sum.Input, reads.Load(), first.Sum.Input+1)
	}

	// other prices: the file is of the old ones, and every file is read
	requestDiskSaves.Wait()
	os.WriteFile(catalog.CachePath(), []byte(`{"openai":{"id":"openai","models":{"m":{"id":"m","cost":{"input":20,"output":80,"cache_read":5,"cache_write":25}}}}}`), 0600)
	catalog.Reset()
	forget()
	if p := page(); reads.Load() != all || p.Sum.Cost == first.Sum.Cost {
		t.Fatalf("new prices: %d reads, cost %v (was %v), want %d reads at the new prices", reads.Load(), p.Sum.Cost, first.Sum.Cost, all)
	}

	// a file cut short stands for the entries before the cut
	requestDiskSaves.Wait()
	b, err := os.ReadFile(requestDiskPath())
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(requestDiskPath(), b[:len(b)-3], 0600)
	forget()
	if page(); reads.Load() == 0 || reads.Load() == all {
		t.Fatalf("a cut file: %d reads, want the cut entry's and fewer than %d", reads.Load(), all)
	}
	os.WriteFile(requestDiskPath(), []byte("garbage"), 0600)
	forget()
	if page(); reads.Load() != all {
		t.Fatalf("a bad file: %d reads, want %d", reads.Load(), all)
	}
}

// The file is of the code that makes a call's rows, not of the binary: an
// upgrade that changed none of that code reads it as the last run left
// it. The name is of the source files rowSource holds, as they are here,
// and of the call shards' version; log-v1.bin's is of logSource's.
func TestRequestDiskNamesItsSource(t *testing.T) {
	for _, c := range []struct {
		src  embed.FS
		salt string
		key  string
	}{{rowSource, sessions.CallCacheVersion(), requestDiskBinary()}, {logSource, "log", logDiskBinary()}} {
		names, err := fs.Glob(c.src, "*.go")
		if err != nil {
			t.Fatal(err)
		}
		h := sha256.New()
		io.WriteString(h, c.salt)
		for _, name := range names {
			b, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(h, "\x00%s\x00%d\x00", name, len(b))
			h.Write(b)
		}
		if want := fmt.Sprintf("source %x", h.Sum(nil)); c.key != want || len(names) < 10 {
			t.Fatalf("named %q, want %q of %d source files", c.key, want, len(names))
		}
	}
	if requestDiskBinary() == logDiskBinary() {
		t.Fatal("the log's file and the session files' are named alike")
	}
}

// Chunks of many rows made since the last write have the file written
// once a run, though they are of few files: long sessions that ended
// since were made again at every start. Once, as a session at work is
// made again for each call.
func TestRequestDiskRowsWrittenOnce(t *testing.T) {
	pageHome(t)
	now := holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	least, rows := requestDiskLeast, requestDiskLeastRows
	requestDiskLeast, requestDiskLeastRows = 100, 3
	requestCache.Lock()
	requestCache.savedRows = false
	requestCache.Unlock()
	t.Cleanup(func() {
		requestDiskLeast, requestDiskLeastRows = least, rows
		requestCache.Lock()
		requestCache.savedRows = false
		requestCache.Unlock()
	})
	dir := filepath.Join(sessions.CodexDir(), "sessions", "2026", "09", "30")
	rollout := func(i int) string {
		return filepath.Join(dir, fmt.Sprintf("rollout-2026-09-30T10-00-0%d-s%d.jsonl", i, i))
	}
	write := func(i, input int) {
		writeCodexCall(t, rollout(i), fmt.Sprintf("s%d", i), fmt.Sprintf("native-%d", i), `"cli"`, fmt.Sprintf("resp-%d", i), "m", "high", now.Add(-time.Duration(i+1)*time.Hour), input, i)
	}
	for i := range 5 {
		write(i, 10)
	}
	page := func() RequestPage {
		t.Helper()
		got := queryPage(All, Filter{}, 0, 100, sessions.ReadCallSource)
		requestDiskSaves.Wait()
		return got
	}
	if p := page(); p.Total != 5 {
		t.Fatalf("first page: %d rows, want 5", p.Total)
	}
	saved, err := os.ReadFile(requestDiskPath())
	if err != nil {
		t.Fatalf("5 rows of 5 files made, and no file of them: %v", err)
	}
	later := time.Now().Add(time.Minute)
	for i := range 4 {
		write(i, 20)
		os.Chtimes(rollout(i), later, later)
	}
	if p := page(); p.Sum.Input != 20*4+10 {
		t.Fatalf("second page: %d input, want %d", p.Sum.Input, 20*4+10)
	}
	if b, _ := os.ReadFile(requestDiskPath()); string(b) != string(saved) {
		t.Fatalf("the file was written again for 4 rows")
	}
}

// A session still at work is made again for each call, and is one file
// however often: ten of them had the whole file written again, 116 MB of
// 24.7k session files, every 45 seconds the Requests page was open.
func TestRequestDiskCountsAFileOnce(t *testing.T) {
	pageHome(t)
	now := holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	least, rows := requestDiskLeast, requestDiskLeastRows
	requestDiskLeast, requestDiskLeastRows = 3, 8
	requestCache.Lock()
	requestCache.savedRows = false
	requestCache.Unlock()
	t.Cleanup(func() {
		requestDiskLeast, requestDiskLeastRows = least, rows
		requestCache.Lock()
		requestCache.savedRows = false
		requestCache.Unlock()
	})
	dir := filepath.Join(sessions.CodexDir(), "sessions", "2026", "09", "30")
	at := time.Now()
	write := func(i, input int) {
		t.Helper()
		path := filepath.Join(dir, fmt.Sprintf("rollout-2026-09-30T10-00-0%d-s%d.jsonl", i, i))
		writeCodexCall(t, path, fmt.Sprintf("s%d", i), fmt.Sprintf("native-%d", i), `"cli"`, fmt.Sprintf("resp-%d", i), "m", "high", now.Add(-time.Duration(i+1)*time.Hour), input, i)
		at = at.Add(time.Minute)
		os.Chtimes(path, at, at)
	}
	// read asks for the page, and says whether the file was written for it
	read := func(input int) bool {
		t.Helper()
		before, _ := os.Stat(requestDiskPath())
		// Windows reads which file it is when asked, not at Stat: ask now,
		// or the file written over it answers for both
		os.SameFile(before, before)
		if p := queryPage(All, Filter{}, 0, 100, sessions.ReadCallSource); p.Sum.Input != input {
			t.Fatalf("%d input, want %d", p.Sum.Input, input)
		}
		requestDiskSaves.Wait()
		after, err := os.Stat(requestDiskPath())
		return err == nil && (before == nil || !os.SameFile(before, after))
	}
	for i := range 3 {
		write(i, 10)
	}
	if !read(30) {
		t.Fatal("3 files made, and no file of them written")
	}
	// two sessions at work, each made again ten times: 20 chunks and as
	// many rows, of 2 files
	for n := range 10 {
		write(0, 20+n)
		write(1, 20+n)
		if read(2*(20+n) + 10) {
			t.Fatalf("written again for two files made %d times", n+1)
		}
	}
	write(2, 30)
	if !read(2*29 + 30) {
		t.Fatal("a third file made since the last write, and the file not written")
	}
	write(0, 40)
	write(1, 40)
	if read(40 + 40 + 30) {
		t.Fatal("written for two files: those before the last write were counted again")
	}
}

// The rows that have the file written once a run are those of the files'
// last chunks, each file's once.
func TestRequestDiskRowsOfAFileOnce(t *testing.T) {
	pageHome(t)
	rows := requestDiskLeastRows
	requestDiskLeastRows = 8
	t.Cleanup(func() { requestDiskLeastRows = rows })
	var idx requestIndex
	made := func(built madeChunks) bool {
		idx.Lock()
		defer idx.Unlock()
		idx.noteBuilt(requestBlocks{built: built})
		return idx.savedRows
	}
	for range 3 {
		if made(madeChunks{"a": 5, "b": 2}) {
			t.Fatal("written for 7 rows of two files")
		}
	}
	if !made(madeChunks{"a": 6}) {
		t.Fatal("not written for 8 rows of two files")
	}
}

// madeChunks holds no more paths than have the file written: a first
// read of the history makes every session file's chunk.
func TestMadeChunksBounded(t *testing.T) {
	var m madeChunks
	for i := range 3 * requestDiskLeast {
		m.add(fmt.Sprint(i), 1)
	}
	m.add("0", 5) // made again: its rows are the last chunk's
	if len(m) != requestDiskLeast || m.rows() != requestDiskLeast+4 {
		t.Fatalf("%d files of %d rows, want %d of %d", len(m), m.rows(), requestDiskLeast, requestDiskLeast+4)
	}
}

// TestPageHomeWaitsForItsSaves: a page's last read can start a write of
// its chunks that is still under way when the test returns. The write
// reads HOME when it runs, so pageHome waits for it before t.Setenv gives
// HOME back: else it lands in the HOME outside the test, or in the test's
// TempDir as that is removed ("directory not empty", #4390).
func TestPageHomeWaitsForItsSaves(t *testing.T) {
	outer := requestDiskPath()
	before, _ := os.Stat(outer)
	t.Run("a save under way", func(t *testing.T) {
		pageHome(t)
		savingDisk = func() { time.Sleep(200 * time.Millisecond) }
		var idx requestIndex
		idx.Lock()
		idx.save(nil)
		idx.Unlock()
	})
	requestDiskSaves.Wait()
	savingDisk = nil
	after, err := os.Stat(outer)
	if err == nil && (before == nil || !after.ModTime().Equal(before.ModTime())) {
		t.Fatalf("a save under way when its test ended wrote %s, outside the test's HOME", outer)
	}
}
