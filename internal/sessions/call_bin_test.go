package sessions

import (
	"bytes"
	"encoding/binary"
	"encoding/gob"
	"hash/crc32"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// TestCallBinStructFieldCounts guards against adding an exported field to any
// binary-cached struct without updating call_bin.go.
func TestCallBinStructFieldCounts(t *testing.T) {
	exported := func(typ reflect.Type) int {
		n := 0
		for i := range typ.NumField() {
			if typ.Field(i).IsExported() {
				n++
			}
		}
		return n
	}
	want := map[reflect.Type]int{
		reflect.TypeFor[callFrame]():          5,
		reflect.TypeFor[callDiskState]():      31,
		reflect.TypeFor[callPatch]():          4,
		reflect.TypeFor[Call]():               26,
		reflect.TypeFor[Tokens]():             5,
		reflect.TypeFor[callRevisions]():      6,
		reflect.TypeFor[claudeWindowEntry]():  2,
		reflect.TypeFor[claudeContribution](): 10,
		reflect.TypeFor[claudeUsageVersion](): 3,
		reflect.TypeFor[claudeToolCall]():     2,
		reflect.TypeFor[claudeToolUsage]():    5,
		reflect.TypeFor[claudeToolVersion]():  2,
		reflect.TypeFor[cxRun]():              22,
		reflect.TypeFor[cxContext]():          5,
		reflect.TypeFor[cxOpen]():             5,
		reflect.TypeFor[cxCallTiming]():       3,
		reflect.TypeFor[codexUsageState]():    19,
		reflect.TypeFor[codexContribution]():  15,
		reflect.TypeFor[codexInterval]():      7,
		reflect.TypeFor[codexCounterBase]():   7,
		reflect.TypeFor[cxUsage]():            6,
		reflect.TypeFor[cxCheckpoint]():       2,
		reflect.TypeFor[codexWindowHead]():    5,
		reflect.TypeFor[packEntry]():          3,
	}
	for typ, exp := range want {
		if got := exported(typ); got != exp {
			t.Errorf("%s exported field count = %d, want %d (update call_bin.go and this test)", typ.Name(), got, exp)
		}
	}
}

func sampleCodexUsageState() *codexUsageState {
	tz := time.FixedZone("", 5*3600+1800) // +05:30; compare against gob round-trip below
	t1 := time.Date(2026, 6, 1, 12, 30, 45, 123456789, time.UTC)
	t2 := time.Date(2026, 6, 1, 20, 31, 0, 999, tz)
	u1 := cxUsage{Input: 100, Cached: 40, CacheWrite: 10, Output: 50, Reasoning: 20, Known: 31}
	u2 := cxUsage{Input: 200, Cached: 80, CacheWrite: 15, Output: 90, Reasoning: 30, Known: 15}
	u3 := cxUsage{Input: 5, Output: 7, Known: 3}
	u4 := cxUsage{Input: 300, Output: 120, Known: 31}
	c1 := codexContribution{
		ResponseID: "resp-1", Session: "s1", ThreadID: "th1", Turn: "turn1", Model: "gpt-5",
		ThreadIDConflict: true, Epoch: 2, At: t1, Updated: t2,
		Usage: u1, Total: &u2, CountTotal: &u3, CountEpoch: 3, ExpectedCount: &u4, Compaction: true,
	}
	return &codexUsageState{
		Pending: 2,
		Entries: []codexContribution{c1, {Session: "s1", At: t1}},
		Intervals: map[codexInterval][]int{
			{Session: "s1", Epoch: 2, TotalInput: 200, TotalOutput: 90, Input: 100, Output: 50, Valid: true}: {0, 1},
		},
		Responses:   map[string]int{"resp-1": 0},
		High:        &u2,
		HighAt:      t1,
		Epoch:       2,
		Session:     "s1",
		Turn:        "turn1",
		Models:      map[string]string{"turn1": "gpt-5"},
		Conflicts:   1,
		Compactions: map[string]codexContribution{"resp-1": c1},
		CounterBases: []codexCounterBase{
			{Session: "s1", Epoch: 1, At: t1, PreviousAt: t2, Base: u1, Start: u3, Confirmed: true},
		},
		SnapshotAt:     t2,
		SnapshotThread: "th-snap",
		SnapshotTotal:  &u4,
		SnapshotOffset: &u3,
		Copied:         map[cxCheckpoint]bool{{Total: u2, Last: u1}: true},
		CopiedTurns:    map[string]bool{"turn0": true, "turnX": false},
	}
}

func TestCallBinRoundTripAndCorruption(t *testing.T) {
	tz := time.FixedZone("", -5*3600)
	tUTC := time.Date(2026, 5, 2, 3, 4, 5, 678900000, time.UTC)
	tTZ := time.Date(2026, 5, 2, 3, 4, 5, 111, tz)
	credits := 1.25

	frame := callFrame{
		State: callDiskState{
			ContentHash: "abc", Size: 1024, Mod: 999999, Off: 512, Head: "def", HeadSize: 64,
			Path: "/tmp/a.jsonl", Agent: "codex", Parser: 7, At: 10, End: 20, AsstEnd: 18,
			Session: "s1", Requested: "gpt-5", LastUser: tUTC, LastAsst: tTZ,
			Dsh:  []byte(`{"k":"v"}`),
			PiOn: true, PiHeader: true, PiCwd: "/pi", PiSince: tUTC, PiProvider: "p", PiModel: "m", PiStepTimes: true,
			GrokOn: true, GrokSince: tTZ, GrokModel: "gm", GrokAsked: "ga",
			BuddyOn: true, BuddyLast: "bl", BuddyModelsStamp: "bs",
		},
		Strings: []string{"", "codex", "gpt-5", "high"},
		Patches: []callPatch{
			{
				Index: 0,
				Call: Call{
					Time:       tUTC,
					Tokens:     Tokens{Input: 10, Output: 20, CacheRead: 5, CacheWrite: 3, CacheWrite1h: 2},
					Reasoning:  7,
					Credits:    &credits,
					TTFT:       120,
					Compaction: true,
					Millis:     500,
					Compact:    50,
					From:       100,
					To:         200,
				},
				Text:  [13]uint32{1, 0, 2, 3, 0, 0, 0, 0, 0, 0, 0, 0, 1},
				Began: tTZ,
			},
			{
				Index: 1,
				Call: Call{
					ResponseID: "r2", Time: tTZ, Agent: "claude", Session: "s2", ThreadID: "t2",
					Model: "m2", Requested: "req2", Effort: "low", RequestID: "rid",
					Upstream: "up", AccountID: "acc", UserID: "usr",
					Error: "rate_limit", ErrorText: "slow down", Cwd: "/work", File: "/f", Msg: "msg2",
				},
			},
		},
		More:  true,
		Calls: 42,
	}

	rawFrame, ok := appendCallFrameBin(nil, &frame)
	if !ok {
		t.Fatal("appendCallFrameBin failed")
	}
	var gotFrame callFrame
	// Seed non-empty stale slices to verify reuse resets fields cleanly.
	gotFrame.Strings = make([]string, 8)
	gotFrame.Patches = []callPatch{{Index: 99, Call: Call{Error: "stale"}}}
	if err := decodeFrame(rawFrame, &gotFrame); err != nil {
		t.Fatalf("decodeFrame(bin): %v", err)
	}
	var wantFrame callFrame
	var gobFrame bytes.Buffer
	if err := gob.NewEncoder(&gobFrame).Encode(frame); err != nil {
		t.Fatal(err)
	}
	if err := gob.NewDecoder(&gobFrame).Decode(&wantFrame); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotFrame, wantFrame) {
		t.Fatalf("callFrame mismatch vs gob:\n got %+v\nwant %+v", gotFrame, wantFrame)
	}
	// Truncation and padding must fail cleanly.
	for cut := range len(rawFrame) {
		var bad callFrame
		if decodeFrame(rawFrame[:cut], &bad) == nil {
			t.Fatalf("truncated callFrame at %d decoded", cut)
		}
	}
	var padded callFrame
	if decodeFrame(append(bytes.Clone(rawFrame), 0), &padded) == nil {
		t.Fatal("padded callFrame decoded")
	}
	// Huge forged slice length must fail without panicking or OOMing.
	var forged []byte
	forged = append(forged, binMagicCallFrame...)
	forged = append(forged, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)
	forged = binary.AppendUvarint(forged, 1<<40)
	var badForged callFrame
	if decodeFrame(forged, &badForged) == nil {
		t.Fatal("forged callFrame decoded")
	}

	// callRevisions round-trip (both Claude window and Codex cxRun).
	uv := claudeUsageVersion{At: tUTC, Model: "claude-opus-4", Tokens: Tokens{Input: 1, Output: 2, CacheRead: 3, CacheWrite: 4, CacheWrite1h: 5}}
	rev := callRevisions{
		Off: 2048, ContentHash: "deadbeef", CompactMs: 77, CXVersion: codexWindowVersion,
		Window: []claudeWindowEntry{
			{Key: "k1", M: &claudeContribution{
				Request: "req1", Usage: &uv, Updated: tTZ, Previous: []claudeUsageVersion{uv},
				ReplyDay: "2026-05-02", Replied: true,
				Tools: claudeTools{
					{"t1", claudeToolUsage{At: tUTC, Updated: tTZ, Name: "bash", Skill: "s", Previous: []claudeToolVersion{{Name: "old", Skill: "os"}}}},
				},
				Call: 3, Began: tUTC, Blocks: claudeBlockIDs{"b1", "b2"},
			}},
			{Key: "k-nil", M: nil},
		},
		CX: &cxRun{
			Meta: true, Session: "s1", ThreadID: "th1", Cwd: "/c", Model: "gpt-5", Effort: "high",
			Turn: "t1", Upstream: "u", AccountID: "a", UserID: "usr",
			Usage:    sampleCodexUsageState(),
			Contexts: map[string]cxContext{"ctx": {Model: "m", Effort: "e", Cwd: "/d", Upstream: "up", LastIn: tUTC}},
			Turns:    map[string]cxOpen{"t1": {N: 2, First: 1, Duration: 300, FirstToken: 40, Complete: true}},
			LastIn:   tUTC, LastCall: tTZ, Answering: true, AskedAt: tUTC, Answered: tTZ,
			AskedTurn: "t1", LastEnd: 4096,
			Timings:   []cxCallTiming{{Input: tUTC, Previous: -1, End: tTZ}},
			LastIndex: 9,
		},
	}
	rawRev, ok := appendCallRevisionsBin(nil, &rev)
	if !ok {
		t.Fatal("appendCallRevisionsBin failed")
	}
	var gotRev callRevisions
	if err := decodeCallRevisionsBin(rawRev, &gotRev); err != nil {
		t.Fatalf("decodeCallRevisionsBin: %v", err)
	}
	var wantRev callRevisions
	var gobRev bytes.Buffer
	if err := gob.NewEncoder(&gobRev).Encode(rev); err != nil {
		t.Fatal(err)
	}
	if err := gob.NewDecoder(&gobRev).Decode(&wantRev); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotRev, wantRev) {
		t.Fatalf("callRevisions mismatch vs gob:\n got %+v\nwant %+v", gotRev, wantRev)
	}
	if decodeCallRevisionsBin(rawRev[:len(rawRev)-1], &gotRev) == nil {
		t.Fatal("truncated callRevisions decoded")
	}

	// codexWindow binary & legacy gob fallback.
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", dir)
	srcPath := filepath.Join(dir, "rollout.jsonl")
	winPath := codexWindowPath(srcPath)
	if err := os.MkdirAll(filepath.Dir(winPath), 0o700); err != nil {
		t.Fatal(err)
	}
	head := codexWindowHead{Version: codexWindowVersion, Parser: parseVersions["codex"], Size: 500, Off: 400, ContentHash: "0123456789abcdef"}
	ws := sampleCodexUsageState()
	rawWin, ok := appendCodexWindowBin(nil, head, ws)
	if !ok {
		t.Fatal("appendCodexWindowBin failed")
	}
	if err := os.WriteFile(winPath, rawWin, 0o600); err != nil {
		t.Fatal(err)
	}
	gh, rd, done, ok := codexWindowHeadOf(srcPath)
	if !ok {
		t.Fatal("codexWindowHeadOf(bin) failed")
	}
	var gws codexUsageState
	if !rd.decodeBody(&gws) {
		done()
		t.Fatal("decodeBody(bin) failed")
	}
	done()
	if !reflect.DeepEqual(gh, head) {
		t.Fatal("codexWindow binary head round-trip mismatch")
	}
	// Legacy gob codexWindow file still reads cleanly.
	var gobWin bytes.Buffer
	enc := gob.NewEncoder(&gobWin)
	if err := enc.Encode(head); err != nil {
		t.Fatal(err)
	}
	if err := enc.Encode(ws); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(winPath, gobWin.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	gh2, rd2, done2, ok := codexWindowHeadOf(srcPath)
	if !ok {
		t.Fatal("codexWindowHeadOf(gob) failed")
	}
	var gws2 codexUsageState
	if !rd2.decodeBody(&gws2) {
		done2()
		t.Fatal("decodeBody(gob) failed")
	}
	done2()
	if !reflect.DeepEqual(gh2, head) || !reflect.DeepEqual(&gws, &gws2) {
		t.Fatal("codexWindow binary vs legacy gob mismatch")
	}

	// packIndex binary & legacy gob fallback.
	entries := []packEntry{{Path: "/a", Off: 8, N: 16}, {Path: "/b", Off: 24, N: 32}}
	rawPack := appendPackIndexBin(nil, entries)
	gotPack, ok := decodePackIndexBin(rawPack)
	if !ok || !reflect.DeepEqual(gotPack, entries) {
		t.Fatalf("decodePackIndexBin: ok=%v got=%+v want=%+v", ok, gotPack, entries)
	}
	if _, ok := decodePackIndexBin(rawPack[:len(rawPack)-1]); ok {
		t.Fatal("truncated packIndex decoded")
	}
	// Legacy gob pack file still reads cleanly via readPackIndex.
	packFile := filepath.Join(dir, "legacy.pack")
	var pf bytes.Buffer
	pf.WriteString(packMagic)
	pf.Write(make([]byte, 48)) // payload covering offsets [8, 56)
	var gobIdx bytes.Buffer
	if err := gob.NewEncoder(&gobIdx).Encode(entries); err != nil {
		t.Fatal(err)
	}
	var tail [8]byte
	binary.LittleEndian.PutUint32(tail[:4], uint32(gobIdx.Len()))
	binary.LittleEndian.PutUint32(tail[4:], crc32.ChecksumIEEE(gobIdx.Bytes()))
	pf.Write(gobIdx.Bytes())
	pf.Write(tail[:])
	pf.WriteString(packMagic)
	if err := os.WriteFile(packFile, pf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := readPackIndex(packFile); !reflect.DeepEqual(got, entries) {
		t.Fatalf("readPackIndex(legacy gob) = %+v, want %+v", got, entries)
	}
}
