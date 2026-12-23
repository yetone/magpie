package sessions

import (
	"fmt"
	"reflect"
	"runtime"
	"testing"
	"time"
)

// TestMergedOrderIsMergeExternals: the Sessions page reads its rows from
// the list and the gateway's sessions by MergedOrder, which is
// MergeExternal's order: newest first, a native before an external of the
// same moment, and a list not newest first sorted before. Its external are
// the gateway's sessions native doesn't hold (usage.GatewayBeside), so a
// native's id isn't among them, and none is nameless.
func TestMergedOrderIsMergeExternals(t *testing.T) {
	at := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	native := []Session{
		{Agent: "claude", ID: "c1", Last: at.Add(5 * time.Minute), Copies: []string{"c1-copy"}},
		{Agent: "codex", ID: "x1", Last: at.Add(3 * time.Minute)},
		{Agent: "claude", ID: "c2", Last: at.Add(3 * time.Minute)},
		{Agent: "pi", ID: "p1", Last: at},
	}
	external := []ExternalSession{
		{Agent: "opencode", ID: "g-old", Last: at.Add(-time.Hour)},
		{Agent: "opencode", ID: "g-tie", Last: at.Add(3 * time.Minute)},
		{Agent: "opencode", ID: "g-new", Last: at.Add(time.Hour)},
		{Agent: "opencode", ID: "g-tie2", Last: at.Add(3 * time.Minute)},
	}
	unsorted := []Session{native[2], native[0], native[3], native[1]}
	for _, in := range [][]Session{native, unsorted, nil} {
		for _, ext := range [][]ExternalSession{external, nil} {
			want := MergeExternal(in, ext)
			got := orderedRows(in, ext, All)
			if !reflect.DeepEqual(mergedIDs(got), mergedIDs(want)) || len(got) != len(want) {
				t.Fatalf("merged\n got %v\nwant %v", mergedIDs(got), mergedIDs(want))
			}
			for i := range want {
				if !reflect.DeepEqual(got[i], want[i]) {
					t.Fatalf("row %d\n got %+v\nwant %+v", i, got[i], want[i])
				}
			}
			for n := range len(want) {
				if got := orderedRows(in, ext, n); !reflect.DeepEqual(mergedIDs(got), mergedIDs(want[:n])) {
					t.Fatalf("the first %d\n got %v\nwant %v", n, mergedIDs(got), mergedIDs(want[:n]))
				}
			}
		}
	}
	if fmt.Sprint(mergedIDs(unsorted)) != "[claude:c2 claude:c1 pi:p1 codex:x1]" {
		t.Fatalf("the caller's list was sorted in place: %v", mergedIDs(unsorted))
	}
}

// orderedRows are the first n sessions MergedOrder gives, each made as the
// page's rows are, in the room of the one before.
func orderedRows(native []Session, external []ExternalSession, n int) []Session {
	names := desktopExternalTitles(external)
	var out []Session
	for _, k := range MergedOrder(native, len(external), func(i int) time.Time { return external[i].Last }, n) {
		if k < 0 {
			out = append(out, ExternalRow(external[^k], names, []Model{}))
		} else {
			out = append(out, native[k])
		}
	}
	return out
}

// TestMergedOrderCopiesNoSession: a poll's merge was a copy of every
// session, then a row of every gateway session, ~22 MB of each poll over
// ~15k sessions while one of them grew.
func TestMergedOrderCopiesNoSession(t *testing.T) {
	native := make([]Session, 5000)
	at := time.Now()
	for i := range native {
		native[i] = Session{Agent: "claude", ID: fmt.Sprint("s", i), Last: at.Add(-time.Duration(i) * time.Second)}
	}
	const external = 15000
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	order := MergedOrder(native, external, func(i int) time.Time { return at.Add(-time.Duration(i) * time.Second) }, All)
	runtime.ReadMemStats(&after)
	if len(order) != min(All, len(native)+external) || order[0] != 0 || order[1] != ^int32(0) || order[2] != 1 {
		t.Fatalf("%d sessions from %v, want natives first of each pair", len(order), order[:3])
	}
	if got, most := after.TotalAlloc-before.TotalAlloc, uint64(len(order)*4+32<<10); got > most {
		t.Fatalf("the order of %d sessions allocated %d bytes, want at most %d", len(order), got, most)
	}
}

func mergedIDs(list []Session) []string {
	var out []string
	for _, s := range list {
		out = append(out, s.Agent+":"+s.ID)
	}
	return out
}
