package usage

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func extraHome(t *testing.T) {
	t.Helper()
	pageHome(t)
	forgetReported()
	t.Cleanup(forgetReported)
	forgetExtras()
	t.Cleanup(forgetExtras)
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		if heldLog.f != nil {
			heldLog.f.Close()
			heldLog.f = nil
		}
	})
}

// forgetExtras is a restart, as far as the Extras' index goes.
func forgetExtras() {
	extras.Lock()
	extras.m, extras.path, extras.mark = nil, "", logMark{}
	extras.efforts, extras.effort = nil, nil
	extras.via, extras.vias, extras.viaIdx, extras.viaSnap = nil, nil, nil, nil
	extras.savedOff, extras.savedAt, extras.loaded = 0, time.Time{}, false
	extras.Unlock()
}

// What a line tells beside its Record (#6060) is kept out of the files
// the request cache and the log's blocks are keyed by, so writing it
// re-keys neither: every user would read every call shard again on
// upgrade (v0.1.4970, reverted in v0.1.4971). The request cache's key is
// the one TestRowSourceKeyMovesOnPurpose holds; the log's is held by no
// value, since main moves it on purpose as a cheap re-read, so what is
// checked is that none of the Extras' files is in either key's files.
func TestExtrasLeaveTheCacheKeysAlone(t *testing.T) {
	if got := requestDiskBinary(); got != rowSourceKey {
		t.Fatalf("the request cache is keyed anew: %q, was %q", got, rowSourceKey)
	}
	for _, src := range []fs.FS{rowSource, logSource} {
		for _, f := range []string{"extra.go", "appended.go", "spend.go", "reported.go"} {
			if _, err := fs.Stat(src, f); err == nil {
				t.Errorf("%s is in a cache key's files", f)
			}
		}
	}
}

// A row with something to tell has it on its line after the Record's
// fields, and the Usage API reads it back by the row; a row with nothing
// is written as Append writes it, byte for byte, and a line from before
// reads as it did.
func TestAppendWithTellsItOnTheLine(t *testing.T) {
	extraHome(t)
	at := holdClock(t, time.Date(2026, 12, 12, 12, 0, 0, 0, time.Local))
	plain := Record{RouteID: 7, Agent: "codex", Provider: "openai", Model: "m", Input: 3, Output: 1, Status: 200}
	Append(plain)
	AppendWith(plain, Extra{})
	told := Record{RouteID: 8, Time: at.Add(time.Second), Agent: "codex", Provider: "openai", Model: "m", Effort: "high", Status: 200}
	x := Extra{UsageUnknown: true, AskedEffort: "xhigh", UpstreamStatus: 200, RequestType: RequestStream}
	AppendWith(told, x)
	// an advisor's row shares its call's time and route, and tells nothing
	AppendWith(Record{RouteID: 8, Time: at.Add(time.Second), Kind: "advisor", Agent: "codex", Provider: "openai", Model: "a", Input: 9, Status: 200}, Extra{})

	b, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSuffix(b, []byte("\n")), []byte("\n"))
	if len(lines) != 4 {
		t.Fatalf("%d lines:\n%s", len(lines), b)
	}
	if !bytes.Equal(lines[0], lines[1]) {
		t.Fatalf("nothing to tell, written otherwise than Append writes it:\n%s\n%s", lines[0], lines[1])
	}
	for _, k := range []string{"usage_unknown", "asked_effort", "upstream_status", "request_type"} {
		if bytes.Contains(lines[0], []byte(k)) || bytes.Contains(lines[3], []byte(k)) {
			t.Fatalf("%s on a line with nothing to tell: %s", k, b)
		}
	}
	want := `,"usage_unknown":true,"asked_effort":"xhigh","upstream_status":200,"request_type":"stream"}`
	if !bytes.HasSuffix(lines[2], []byte(want)) {
		t.Fatalf("the line doesn't end with what it tells:\n%s", lines[2])
	}
	var r Record
	if err := json.Unmarshal(lines[2], &r); err != nil || r.Effort != "high" || r.RouteID != 8 {
		t.Fatalf("the line read as a Record: %+v, %v", r, err)
	}

	rows, _, _ := Ledger(Today, Filter{})
	look := ExtraLookup()
	got := map[string]Extra{}
	for _, row := range rows {
		got[row.Kind+"/"+row.Model+"/"+strings.Repeat("·", int(row.RouteID))] = look(row)
	}
	if len(rows) != 4 {
		t.Fatalf("%d rows: %+v", len(rows), rows)
	}
	if g := got["/m/"+strings.Repeat("·", 8)]; g != x {
		t.Fatalf("the row tells %+v, want %+v (all: %+v)", g, x, got)
	}
	for k, g := range got {
		if k != "/m/"+strings.Repeat("·", 8) && !g.IsZero() {
			t.Fatalf("%s tells %+v", k, g)
		}
	}
	// another computer's row, or a session file's, is never this log's
	for _, row := range rows {
		if row.RouteID == 8 && row.Kind == "" {
			row.Computer = "mac"
			if !look(row).IsZero() {
				t.Fatal("another computer's row read this log's Extra")
			}
			row.Computer, row.Source = "", "log"
			if !look(row).IsZero() {
				t.Fatal("a session file's row read this log's Extra")
			}
		}
	}
}

// The index of the Extras is kept across a restart, and read again from
// the start when the log is another file, or other bytes where it stopped.
func TestExtrasIndexSurvivesARestart(t *testing.T) {
	extraHome(t)
	at := holdClock(t, time.Date(2026, 12, 12, 12, 0, 0, 0, time.Local))
	key := func(id int64) Row {
		return Row{Record: Record{RouteID: id, Time: at.Add(time.Duration(id) * time.Millisecond)}}
	}
	for i := range int64(20) {
		AppendWith(Record{RouteID: i, Time: at.Add(time.Duration(i) * time.Millisecond), Agent: "codex", Provider: "openai", Model: "m", Status: 200, Error: strings.Repeat("x", 64<<10)},
			Extra{AskedEffort: []string{"low", "high"}[i%2], RequestType: RequestSync, UpstreamStatus: 200 + int(i)})
	}
	if x := ExtraLookup()(key(3)); x != (Extra{AskedEffort: "high", RequestType: RequestSync, UpstreamStatus: 203}) {
		t.Fatalf("before a restart: %+v", x)
	}
	if _, err := os.Stat(extrasPath()); err != nil {
		t.Fatalf("1 MiB of log read and no index kept: %v", err)
	}
	// a restart reads the index, not the log: the log's lines read again
	// would tell what they say, the index what it says
	extras.Lock()
	extras.m[extraKey(key(4).Time, 4, "", "")] = packExtra(Extra{AskedEffort: "kept"})
	extras.savedAt = time.Time{}
	extras.savedOff = 0
	st, err := statLogStream(Path())
	if err != nil {
		t.Fatal(err)
	}
	saveExtras(Path(), st)
	extras.Unlock()
	forgetExtras()
	if x := ExtraLookup()(key(4)); x.AskedEffort != "kept" {
		t.Fatalf("the log was read again after a restart: %+v", x)
	}
	if x := ExtraLookup()(key(5)); x != (Extra{AskedEffort: "high", RequestType: RequestSync, UpstreamStatus: 205}) {
		t.Fatalf("after a restart: %+v", x)
	}

	// the same length, other bytes: read again
	forgetExtras()
	b, _ := os.ReadFile(Path())
	b = bytes.Replace(b, []byte(`"asked_effort":"high"`), []byte(`"asked_effort":"HIGH"`), -1)
	replaceLog(t, b)
	if x := ExtraLookup()(key(5)); x.AskedEffort != "HIGH" {
		t.Fatalf("a log with other bytes read through the old index: %+v", x)
	}
	// a shorter one: read again
	forgetExtras()
	replaceLog(t, b[:bytes.IndexByte(b, '\n')+1])
	if x := ExtraLookup()(key(5)); !x.IsZero() {
		t.Fatalf("a row no longer in the log: %+v", x)
	}
	if x := ExtraLookup()(key(0)); x.AskedEffort != "low" {
		t.Fatalf("the shorter log's row: %+v", x)
	}
}

// replaceLog puts b in the log's place, as another program would.
func replaceLog(t *testing.T, b []byte) {
	t.Helper()
	mu.Lock()
	if heldLog.f != nil {
		heldLog.f.Close()
		heldLog.f = nil
	}
	mu.Unlock()
	f := filepath.Join(filepath.Dir(Path()), "replacement.jsonl")
	if err := os.WriteFile(f, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		os.Remove(Path())
	}
	if err := os.Rename(f, Path()); err != nil {
		t.Fatal(err)
	}
}

func TestExtraViaIDPersistsAcrossRestart(t *testing.T) {
	extraHome(t)
	at := holdClock(t, time.Date(2026, 12, 20, 6, 0, 0, 0, time.Local))
	key := func(id int64) Row {
		return Row{Record: Record{RouteID: id, Time: at.Add(time.Duration(id) * time.Millisecond)}}
	}
	for i := range int64(20) {
		AppendWith(Record{RouteID: i, Time: at.Add(time.Duration(i) * time.Millisecond), Agent: "codex", Via: "100.64.0.9", Provider: "openai", Model: "m", Status: 200, Error: strings.Repeat("x", 64<<10)},
			Extra{ViaID: "0123456789abcdef", RequestType: RequestStream})
	}
	if x := ExtraLookup()(key(7)); x != (Extra{ViaID: "0123456789abcdef", RequestType: RequestStream}) {
		t.Fatalf("before restart: %+v", x)
	}
	rec7 := key(7).Record
	if got := loadViaIDs().get(&rec7); got != "0123456789abcdef" {
		t.Fatalf("viaSnap before restart: %q", got)
	}
	forgetExtras()
	if got := loadViaIDs().get(&rec7); got != "0123456789abcdef" {
		t.Fatalf("viaSnap after restart: %q", got)
	}
	if x := ExtraLookup()(key(7)); x != (Extra{ViaID: "0123456789abcdef", RequestType: RequestStream}) {
		t.Fatalf("after restart: %+v", x)
	}
}
