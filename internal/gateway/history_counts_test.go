package gateway

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// countsRig is a history folder with .gz days, and a cache folder, of the
// test's own.
type countsRig struct {
	t    *testing.T
	dir  string
	when time.Time
}

func newCountsRig(t *testing.T) countsRig {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	r := countsRig{t, HistoryDir(), time.Now().Add(-time.Hour).Truncate(time.Second)}
	if err := os.MkdirAll(r.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	r.run()
	t.Cleanup(r.run)
	return r
}

// run is another run of magpie: nothing counted in memory.
func (r countsRig) run() {
	history.mu.Lock()
	history.counts = nil
	history.mu.Unlock()
}

// dayBytes is a .gz of n routes, not compressed: of one size for any n lines
// of one length.
func dayBytes(t *testing.T, n int) []byte {
	t.Helper()
	var buf bytes.Buffer
	z, _ := gzip.NewWriterLevel(&buf, gzip.NoCompression)
	for i := range n {
		b, _ := json.Marshal(Route{ID: int64(i + 1), Model: "m", Time: time.Unix(1_700_000_000, 0)})
		z.Write(append(b, '\n'))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// write is day's .gz, last written at when.
func (r countsRig) write(day string, b []byte, when time.Time) {
	r.t.Helper()
	path := filepath.Join(r.dir, day+".jsonl.gz")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		r.t.Fatal(err)
	}
	if err := os.Chtimes(path, when, when); err != nil {
		r.t.Fatal(err)
	}
}

// wants looks with no day asked, as the Routing page does.
func (r countsRig) wants(what string, want ...HistoryDay) {
	r.t.Helper()
	got, _, _ := History("")
	if len(got) != len(want) {
		r.t.Fatalf("%s: days %+v, want %+v", what, got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			r.t.Fatalf("%s: days %+v, want %+v", what, got, want)
		}
	}
}

// A day over is counted once, not by every run: each start unzipped the
// whole history to count its lines, 0.95 s of 77 MB. The days are blanked
// behind its back, so a run that read one again would count none.
func TestHistoryCountsKeptBetweenRuns(t *testing.T) {
	r := newCountsRig(t)
	a, b := dayBytes(t, 3), dayBytes(t, 5)
	r.write("2026-12-01", a, r.when)
	r.write("2026-12-02", b, r.when)
	r.wants("first run", HistoryDay{"2026-12-02", 5}, HistoryDay{"2026-12-01", 3})
	r.write("2026-12-01", make([]byte, len(a)), r.when)
	r.write("2026-12-02", make([]byte, len(b)), r.when)
	r.run()
	r.wants("second run", HistoryDay{"2026-12-02", 5}, HistoryDay{"2026-12-01", 3})

	// a day over since is counted, and the others still aren't read
	r.write("2026-12-03", dayBytes(t, 2), r.when)
	r.run()
	r.wants("a new day", HistoryDay{"2026-12-03", 2}, HistoryDay{"2026-12-02", 5}, HistoryDay{"2026-12-01", 3})
	r.run()
	r.wants("the run after", HistoryDay{"2026-12-03", 2}, HistoryDay{"2026-12-02", 5}, HistoryDay{"2026-12-01", 3})

	// asked for, a day is read whatever was kept of it
	r.write("2026-12-03", dayBytes(t, 4), r.when.Add(time.Minute))
	r.run()
	if days, rs, cut := History("2026-12-03"); len(days) != 3 || days[0].Requests != 4 || len(rs) != 4 || cut {
		t.Fatalf("asked: days %+v, %d routes, cut %v", days, len(rs), cut)
	}
}

// A day written anew (a route done late) is counted again, of the same size
// too, in this run and the next.
func TestHistoryCountsOfADayWrittenAnew(t *testing.T) {
	r := newCountsRig(t)
	three := dayBytes(t, 3)
	r.write("2026-12-01", three, r.when)
	r.wants("first run", HistoryDay{"2026-12-01", 3})
	r.write("2026-12-01", dayBytes(t, 4), r.when)
	r.wants("another size", HistoryDay{"2026-12-01", 4})
	r.run()
	r.wants("another size, kept", HistoryDay{"2026-12-01", 4})

	// two of its three routes as one, in as many bytes
	b, _ := gzip.NewReader(bytes.NewReader(three))
	var lines bytes.Buffer
	lines.ReadFrom(b)
	joined := lines.Bytes()
	joined[bytes.IndexByte(joined, '\n')] = ' '
	var two bytes.Buffer
	z, _ := gzip.NewWriterLevel(&two, gzip.NoCompression)
	z.Write(joined)
	z.Close()
	r.write("2026-12-01", three, r.when)
	r.wants("three again", HistoryDay{"2026-12-01", 3})
	size := func() int64 {
		fi, err := os.Stat(filepath.Join(r.dir, "2026-12-01.jsonl.gz"))
		if err != nil {
			t.Fatal(err)
		}
		return fi.Size()
	}
	old := size()
	r.write("2026-12-01", two.Bytes(), r.when.Add(time.Minute))
	if size() != old {
		t.Fatalf("%d bytes, want %d: the size alone tells it", size(), old)
	}
	r.run()
	r.wants("the same size", HistoryDay{"2026-12-01", 2})
}

// A day that couldn't be read to its end isn't kept as counted: its count
// would stand short for good.
func TestHistoryCountsNotKeptOfAFailedRead(t *testing.T) {
	r := newCountsRig(t)
	whole := dayBytes(t, 3)
	bad := bytes.Clone(whole)
	bad[len(bad)-6] ^= 0xff // its checksum
	r.write("2026-12-01", bad, r.when)
	r.write("2026-12-02", whole, r.when)
	History("")
	r.write("2026-12-01", dayBytes(t, 3), r.when)
	b, err := os.ReadFile(historyCountsPath())
	if err != nil {
		t.Fatal(err)
	}
	var doc historyCounts
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if c, ok := doc.Days["2026-12-01.jsonl.gz"]; ok || len(doc.Days) != 1 {
		t.Fatalf("kept %+v of a day not read to its end (%+v)", c, doc.Days)
	}
	r.run()
	r.wants("read whole", HistoryDay{"2026-12-02", 3}, HistoryDay{"2026-12-01", 3})
}

// Counts of another history folder, or that can't be read, aren't taken.
func TestHistoryCountsOfAnotherFolder(t *testing.T) {
	r := newCountsRig(t)
	three := dayBytes(t, 3)
	r.write("2026-12-01", three, r.when)
	r.wants("first run", HistoryDay{"2026-12-01", 3})

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	other := r
	other.dir = HistoryDir()
	if other.dir == r.dir {
		t.Fatal("the same folder")
	}
	os.MkdirAll(other.dir, 0o700)
	other.write("2026-12-01", make([]byte, len(three)), r.when)
	other.run()
	if days, _, _ := History(""); len(days) != 0 {
		t.Fatalf("days %+v of a folder with none that can be read", days)
	}

	if err := os.WriteFile(historyCountsPath(), []byte(`{"dir":`), 0o600); err != nil {
		t.Fatal(err)
	}
	other.write("2026-12-01", three, r.when)
	other.run()
	other.wants("counts cut short", HistoryDay{"2026-12-01", 3})
}
