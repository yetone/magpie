package usage

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// rotateHome is a sandbox whose log moves into a part past at bytes, and
// whose parts are gzipped as soon as they are there.
func rotateHome(t *testing.T, at int64) {
	t.Helper()
	extraHome(t)
	settleLogClock(t)
	t.Cleanup(restartLog)
	restartLog()
	oldAt, oldAfter := logRotateAt, logPackAfter
	logRotateAt, logPackAfter = at, 0
	t.Cleanup(func() { logRotateAt, logPackAfter = oldAt, oldAfter })
}

// logOnDisk is what the log takes on disk: usage.jsonl, and it with its
// parts.
func logOnDisk(t *testing.T) (live, all int64, parts []string) {
	t.Helper()
	if info, err := os.Stat(Path()); err == nil {
		live = info.Size()
	}
	all = live
	ents, _ := os.ReadDir(logArchiveDir(Path()))
	for _, e := range ents {
		info, err := e.Info()
		if err != nil {
			t.Fatal(err)
		}
		all += info.Size()
		parts = append(parts, e.Name())
	}
	return live, all, parts
}

// logBytes is the log as its readers read it: the parts, then usage.jsonl.
func logBytes(t *testing.T) []byte {
	t.Helper()
	s, err := statLogStream(Path())
	if err != nil {
		t.Fatal(err)
	}
	f, err := s.open(0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func rotate(t *testing.T) {
	t.Helper()
	if err := RotateLog(); err != nil {
		t.Fatal(err)
	}
}

// A gateway that runs for months doesn't grow usage.jsonl past
// logRotateAt (abcd___1 on Discord: 476 MB). What it moves out is gzipped
// in usage-archive/, and read as the one log it was: the same bytes, the
// same rows, the same backup.
func TestLogRotationBoundsUsageJsonl(t *testing.T) {
	rotateHome(t, 64<<10)
	var wrote []byte
	var cur Cursor
	resets := 0
	for round := range 20 {
		before := int64(0)
		if info, err := os.Stat(Path()); err == nil {
			before = info.Size()
		}
		logLines(t, round*300, 300)
		b, err := os.ReadFile(Path())
		if err != nil {
			t.Fatal(err)
		}
		wrote = append(wrote, b[before:]...)
		cur = VisitFrom(time.Time{}, cur, func() { resets++ }, func(Record) {}, func(Record) {})
		rotate(t)
	}
	live, all, parts := logOnDisk(t)
	if live > logRotateAt+int64(len(wrote))/20 {
		t.Fatalf("usage.jsonl is %d bytes, moved out past %d", live, logRotateAt)
	}
	if len(parts) < 5 {
		t.Fatalf("parts %v", parts)
	}
	for _, p := range parts {
		if !strings.HasSuffix(p, ".jsonl.gz") {
			t.Fatalf("%s left plain: %v", p, parts)
		}
	}
	if all*3 > int64(len(wrote)) {
		t.Fatalf("%d bytes on disk for a log of %d", all, len(wrote))
	}
	if got := logBytes(t); !bytes.Equal(got, wrote) {
		t.Fatalf("the log reads back as %d other bytes, wrote %d", len(got), len(wrote))
	}
	if resets > 1 {
		t.Fatalf("the log was read again from its start %d times: a move into a part is the same log", resets)
	}

	// what the gateway read as the log moved is what a parse of the one
	// file makes, and so is a start from log-v1.bin
	moved := logRead(t, readLogSnapshot())
	loaded := -1
	logDiskLoaded = func(n int) { loaded = n }
	t.Cleanup(func() { logDiskLoaded = nil })
	restartLog()
	kept := logRead(t, readLogSnapshot())
	if loaded <= 0 {
		t.Fatalf("a start after the moves read %d blocks from log-v1.bin", loaded)
	}
	gz, n, err := LogBackup()
	if err != nil {
		t.Fatal(err)
	}
	if want := bytes.Count(wrote, []byte("\n")); n != want {
		t.Fatalf("the backup has %d lines, the log %d", n, want)
	}
	if err := os.RemoveAll(logArchiveDir(Path())); err != nil {
		t.Fatal(err)
	}
	replaceLog(t, wrote)
	os.Remove(logDiskPath())
	restartLog()
	whole := logRead(t, readLogSnapshot())
	for k := range whole {
		if !reflect.DeepEqual(moved[k], whole[k]) {
			t.Errorf("%s as read while the log moved differs from the one file's parse:\n%v\nwant\n%v", k, moved[k], whole[k])
		}
		if !reflect.DeepEqual(kept[k], whole[k]) {
			t.Errorf("%s from log-v1.bin differs from the one file's parse:\n%v\nwant\n%v", k, kept[k], whole[k])
		}
	}
	// and the backup merged into the one file adds nothing
	if added, err := MergeLog(gz); err != nil || added != 0 {
		t.Fatalf("the backup merged into the log it is added %d lines (%v)", added, err)
	}
}

// The Extras' index and the reported calls' ids are the log's, its parts
// too: a restart after a move neither loses an Extra nor writes a reported
// call twice.
func TestLogRotationKeepsExtrasAndReported(t *testing.T) {
	rotateHome(t, 16<<10)
	at := holdClock(t, time.Date(2026, 12, 12, 12, 0, 0, 0, time.Local))
	key := func(id int64) Row {
		return Row{Record: Record{RouteID: id, Time: at.Add(time.Duration(id) * time.Millisecond)}}
	}
	if took, err := IngestReported([]Record{{Time: at, Agent: "cursor", Provider: "cursor", RequestID: "cursor:first"}}); err != nil || !took[0] {
		t.Fatalf("%v %v", took, err)
	}
	for i := range int64(200) {
		AppendWith(Record{RouteID: i, Time: at.Add(time.Duration(i) * time.Millisecond), Agent: "codex", Provider: "openai", Model: "m", Status: 200, Error: strings.Repeat("x", 200)},
			Extra{AskedEffort: []string{"low", "high"}[i%2], RequestType: RequestSync, UpstreamStatus: 200 + int(i)})
		if i%50 == 49 {
			if x := ExtraLookup()(key(i)); x.UpstreamStatus != 200+int(i) {
				t.Fatalf("row %d: %+v", i, x)
			}
			rotate(t)
		}
	}
	if _, _, parts := logOnDisk(t); len(parts) < 3 {
		t.Fatalf("parts %v", parts)
	}
	check := func(when string) {
		t.Helper()
		if x := ExtraLookup()(key(3)); x != (Extra{AskedEffort: "high", RequestType: RequestSync, UpstreamStatus: 203}) {
			t.Fatalf("%s: the first part's Extra is %+v", when, x)
		}
		if x := ExtraLookup()(key(199)); x.UpstreamStatus != 399 {
			t.Fatalf("%s: usage.jsonl's Extra is %+v", when, x)
		}
		took, err := IngestReported([]Record{{Time: at, Agent: "cursor", Provider: "cursor", RequestID: "cursor:first"}, {Time: at, Agent: "cursor", Provider: "cursor", RequestID: "cursor:" + when}})
		if err != nil || took[0] || !took[1] {
			t.Fatalf("%s: a call reported before the moves taken again: %v %v", when, took, err)
		}
	}
	check("running")
	forgetExtras()
	forgetReported()
	check("restarted")
	forgetExtras()
	forgetReported()
	os.Remove(extrasPath())
	check("index-gone")
	if took, err := IngestReported([]Record{{Time: at, Agent: "cursor", Provider: "cursor", RequestID: "cursor:running"}}); err != nil || took[0] {
		t.Fatalf("the call reported while running taken again: %v %v", took, err)
	}
}

// A part that can't be read leaves the log unknown, never shorter: the
// last good read stands, a start with none has no complete log, and a
// backup is refused rather than made of what could be read.
func TestLogPartUnreadableIsUnknown(t *testing.T) {
	rotateHome(t, 16<<10)
	logLines(t, 0, 200)
	rotate(t)
	logLines(t, 200, 20)
	good := logRead(t, readLogSnapshot())
	if n := len(good["rows"].([]string)); n < 150 {
		t.Fatalf("%d rows", n)
	}
	_, _, parts := logOnDisk(t)
	gzPath := filepath.Join(logArchiveDir(Path()), parts[0])
	b, err := os.ReadFile(gzPath)
	if err != nil {
		t.Fatal(err)
	}
	// cut short: its head reads, its lines don't
	if err := os.WriteFile(gzPath, b[:len(b)*2/3], 0o600); err != nil {
		t.Fatal(err)
	}
	logLines(t, 220, 5)
	// the running gateway goes on from its last read, which the part's
	// head stands for
	if got := logRead(t, readLogSnapshot()); !reflect.DeepEqual(got["rows"].([]string)[:len(good["rows"].([]string))], good["rows"]) {
		t.Fatal("a part cut short changed what was read")
	}
	restartLog()
	os.Remove(logDiskPath())
	readLogSnapshot()
	if _, complete := LogVersion(); complete {
		t.Fatal("a log with a part that can't be read reads as complete")
	}
	if _, _, err := LogBackup(); err == nil {
		t.Fatal("a backup was made of a log with a part that can't be read")
	}

	// a part that isn't gzip at all: the parts can't be listed
	os.WriteFile(gzPath, b, 0o600)
	restartLog()
	readLogSnapshot()
	if err := os.WriteFile(filepath.Join(logArchiveDir(Path()), logPartName(9, true)), []byte("not gzip"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := logRead(t, readLogSnapshot()); len(got["rows"].([]string)) < 150 {
		t.Fatalf("a part that isn't gzip emptied the log: %d rows", len(got["rows"].([]string)))
	}
	restartLog()
	readLogSnapshot()
	if _, complete := LogVersion(); complete {
		t.Fatal("a log with a part that isn't gzip reads as complete")
	}
}

// Every step of a move is one rename: a stop between any two leaves a
// log that reads whole.
func TestLogRotationStoppedHalfway(t *testing.T) {
	rotateHome(t, 16<<10)
	logLines(t, 0, 200)
	whole := logRead(t, readLogSnapshot())
	wrote, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}

	// stopped between the move and the new usage.jsonl
	if moved, err := rotateLog(Path()); err != nil || !moved {
		t.Fatalf("%v %v", moved, err)
	}
	if err := os.Remove(Path()); err != nil {
		t.Fatal(err)
	}
	restartLog()
	if got := logRead(t, readLogSnapshot()); !reflect.DeepEqual(got["rows"], whole["rows"]) {
		t.Fatalf("with no usage.jsonl after a move: %d rows, want %d", len(got["rows"].([]string)), len(whole["rows"].([]string)))
	}
	if _, err := os.Stat(Path()); err != nil {
		t.Fatalf("usage.jsonl wasn't made again: %v", err)
	}

	// stopped between the gzipped copy and the plain part's removal
	rotate(t)
	_, _, parts := logOnDisk(t)
	if len(parts) != 1 || !strings.HasSuffix(parts[0], ".gz") {
		t.Fatalf("parts %v", parts)
	}
	if err := os.WriteFile(filepath.Join(logArchiveDir(Path()), logPartName(1, false)), wrote, 0o600); err != nil {
		t.Fatal(err)
	}
	restartLog()
	if got := logBytes(t); !bytes.Equal(got, wrote) {
		t.Fatalf("a plain part and its copy read as %d bytes, want %d", len(got), len(wrote))
	}
	if got := logRead(t, readLogSnapshot()); !reflect.DeepEqual(got["rows"], whole["rows"]) {
		t.Fatal("a plain part beside its copy read twice or not at all")
	}
	rotate(t)
	if _, _, parts := logOnDisk(t); len(parts) != 1 || !strings.HasSuffix(parts[0], ".gz") {
		t.Fatalf("parts after the next pack %v", parts)
	}
	if got := logBytes(t); !bytes.Equal(got, wrote) {
		t.Fatal("the part packed again reads otherwise")
	}
}

// Another magpie (a CLI) that opened usage.jsonl before the move writes
// its call into the part: it is read there, and gzipped with it once the
// part goes unwritten for logPackAfter.
func TestLateWriteToAPartIsKept(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows doesn't rename a file another handle has open: the move waits for the next tick")
	}
	rotateHome(t, 16<<10)
	logPackAfter = time.Hour
	logLines(t, 0, 200)
	readLogSnapshot()
	f, err := os.OpenFile(Path(), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rotate(t)
	_, _, parts := logOnDisk(t)
	if len(parts) != 1 || strings.HasSuffix(parts[0], ".gz") {
		t.Fatalf("parts %v: gzipped before logPackAfter", parts)
	}
	late, _ := json.Marshal(Record{Time: time.Date(2026, 8, 2, 9, 0, 0, 0, time.UTC), Agent: "claude", Provider: "late", Model: "m", Status: 200})
	if _, err := f.Write(append(late, '\n')); err != nil {
		t.Fatal(err)
	}
	f.Close()
	logLines(t, 200, 10)
	hasLate := func(when string) {
		t.Helper()
		n := 0
		Visit(time.Time{}, func(r Record) {
			if r.Provider == "late" {
				n++
			}
		})
		if n != 1 {
			t.Fatalf("%s: the call written into the part was read %d times", when, n)
		}
	}
	hasLate("plain")
	logPackAfter = 0
	rotate(t)
	if _, _, parts := logOnDisk(t); len(parts) != 1 || !strings.HasSuffix(parts[0], ".gz") {
		t.Fatalf("parts %v", parts)
	}
	hasLate("gzipped")
	restartLog()
	hasLate("restarted")
}

// MAGPIE_MEASURE_ROTATE=1 measures a long-running gateway: a log of
// abcd___1's size written in ten-minute ticks, with and without the
// moves, and a start on a log that size from before them.
func TestMeasureLogRotation(t *testing.T) {
	if os.Getenv("MAGPIE_MEASURE_ROTATE") == "" {
		t.Skip("MAGPIE_MEASURE_ROTATE=1 to measure")
	}
	rows := 1_800_000 // ~476 MB
	line := func(i int) []byte {
		at := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC).Add(time.Duration(i) * 7 * time.Second)
		b, _ := json.Marshal(Record{Time: at, Agent: []string{"claude", "codex", "opencode"}[i%3], Provider: fmt.Sprintf("acct-%d", i%7), Model: []string{"claude-opus-4-5", "gpt-5.2-codex", "glm-4.7"}[i%3],
			Host: fmt.Sprintf("api-%d.example.com", i%4), Session: fmt.Sprintf("%08x-%04x", i/40, i%9), Requested: []string{"claude-opus-4-5", "gpt-5.2-codex", "glm-4.7"}[i%3],
			Input: 1000 + i%50000, Output: 200 + i%3000, CacheRead: i % 90000, Millis: int64(800 + i%20000), Status: 200, Endpoint: "/v1/messages"})
		return append(b, '\n')
	}
	write := func(rot bool) (live, all, written int64, took time.Duration) {
		rotateHome(t, 32<<20)
		logPackAfter = 0
		var f *os.File
		var w *bufio.Writer
		open := func() {
			f, _ = os.OpenFile(Path(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			w = bufio.NewWriter(f)
		}
		os.MkdirAll(filepath.Dir(Path()), 0o700)
		open()
		tick := rows / (30 * 24 * 6) // a month of ten-minute ticks
		for i := range rows {
			b := line(i)
			w.Write(b)
			written += int64(len(b))
			if rot && i%tick == tick-1 {
				w.Flush()
				f.Close()
				before := gzBytes(t)
				start := time.Now()
				rotate(t)
				took += time.Since(start)
				written += gzBytes(t) - before // a part gzipped: its copy was written
				open()
			}
		}
		w.Flush()
		f.Close()
		live, all, _ = logOnDisk(t)
		return
	}
	live, all, written, _ := write(false)
	t.Logf("before: usage.jsonl %d bytes, on disk %d, written %d", live, all, written)
	live, all, written, took := write(true)
	t.Logf("after: usage.jsonl %d bytes, on disk %d, written %d, moves and packs took %v", live, all, written, took)

	// an upgrade: one log of that size, from before the moves
	rotateHome(t, 32<<20)
	os.MkdirAll(filepath.Dir(Path()), 0o700)
	f, err := os.Create(Path())
	if err != nil {
		t.Fatal(err)
	}
	w := bufio.NewWriterSize(f, 1<<20)
	for i := range rows {
		w.Write(line(i))
	}
	w.Flush()
	f.Close()
	start := time.Now()
	if _, ok := LogVersion(); !ok {
		t.Fatal("not read whole")
	}
	parse := time.Since(start)
	start = time.Now()
	if _, err := rotateLog(Path()); err != nil {
		t.Fatal(err)
	}
	move := time.Since(start)
	start = time.Now()
	readLogSnapshot()
	reread := time.Since(start)
	start = time.Now()
	if err := packLogParts(Path()); err != nil {
		t.Fatal(err)
	}
	pack := time.Since(start)
	start = time.Now()
	readLogSnapshot()
	packed := time.Since(start)
	live, all, parts := logOnDisk(t)
	t.Logf("upgrade: first parse %v, move %v, read after the move %v, gzip %v, read after the gzip %v; usage.jsonl %d, on disk %d, parts %v", parse, move, reread, pack, packed, live, all, parts)
	gzr := func() int64 {
		g, _ := os.Open(filepath.Join(logArchiveDir(Path()), parts[0]))
		defer g.Close()
		zr, _ := gzip.NewReader(g)
		n, _ := io.Copy(io.Discard, zr)
		return n
	}
	start = time.Now()
	n := gzr()
	t.Logf("reading the %d-byte part back: %v", n, time.Since(start))
}

func gzBytes(t *testing.T) int64 {
	t.Helper()
	_, _, parts := logOnDisk(t)
	var n int64
	for _, p := range parts {
		if info, err := os.Stat(filepath.Join(logArchiveDir(Path()), p)); err == nil && strings.HasSuffix(p, ".gz") {
			n += info.Size()
		}
	}
	return n
}
