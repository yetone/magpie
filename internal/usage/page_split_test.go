package usage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
	"unique"

	"github.com/yetone/magpie/internal/sessions"
)

// A page's cells before the last days are kept in page-v1.json: a start
// pairs only the recent chunks for a page of the newest rows, and builds
// the page a pairing of every chunk does. A page of older rows, a
// settled file changed, or no file, pairs them all.
func TestPageSettledFromDisk(t *testing.T) {
	now, settled, paired, restart := pageHistory(t)
	first := QueryPage(All, Filter{}, 0, 1)
	if len(*paired) != 1 || len(first.Rows) != 1 || first.Total != 5 {
		t.Fatalf("first page: pairings %v, %d rows of %d", *paired, len(first.Rows), first.Total)
	}
	all := (*paired)[0]
	if _, err := os.Stat(pageDiskPath()); err != nil {
		t.Fatal(err)
	}
	restart()
	if again := QueryPage(All, Filter{}, 0, 1); (*paired)[len(*paired)-1] >= all || !reflect.DeepEqual(again, first) {
		t.Fatalf("started again, paired %d of %d: %+v, was %+v", (*paired)[len(*paired)-1], all, again, first)
	}
	// the fourth newest is older than cut: none of the recent chunks has it
	restart()
	n := len(*paired)
	deep := QueryPage(All, Filter{}, 3, 1)
	if len(*paired) != n+1 || len(deep.Rows) != 1 || deep.Rows[0].Input != 101 {
		t.Fatalf("a page of older rows: pairings %v, rows %+v", (*paired)[n:], deep.Rows)
	}
	restart()
	os.Remove(pageDiskPath())
	pageSplitting = nil
	if cold := QueryPage(All, Filter{}, 3, 1); !reflect.DeepEqual(cold, deep) {
		t.Fatalf("a page of older rows %+v, cold %+v", deep, cold)
	}
	pageSplitting = func(n int) { *paired = append(*paired, n) }
	restart()
	os.Remove(pageDiskPath())
	QueryPage(All, Filter{}, 0, 1)
	writeCodexCall(t, settled, "b", "sb", `"vscode"`, "resp-b", "m", "low", now.AddDate(0, 0, -20).Add(-time.Hour), 1001, 10)
	restart()
	changed := QueryPage(All, Filter{}, 0, 1)
	if (*paired)[len(*paired)-1] < all {
		t.Fatalf("a settled file changed, paired %d of %d", (*paired)[len(*paired)-1], all)
	}
	restart()
	if again := QueryPage(All, Filter{}, 0, 1); (*paired)[len(*paired)-1] >= all || !reflect.DeepEqual(again, changed) {
		t.Fatalf("started again after the change, paired %d of %d: %+v, was %+v", (*paired)[len(*paired)-1], all, again, changed)
	}
	restart()
	os.Remove(pageDiskPath())
	if cold := QueryPage(All, Filter{}, 0, 1); !reflect.DeepEqual(cold, changed) {
		t.Fatalf("after a settled file changed %+v, cold %+v", changed, cold)
	}
}

// pageHistory writes five Codex calls 40, 20, 10, 5 and 0 days back, each
// with its gateway call, and counts the chunks each page's pairing pairs.
// settled is the 20-day call's file; restart drops what a start doesn't
// have.
func pageHistory(t *testing.T) (now time.Time, settled string, paired *[]int, restart func()) {
	pairAtOnce(t)
	pageHome(t)
	now = holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	for i, days := range []int{40, 20, 10, 5, 0} {
		id := string(rune('a' + i))
		at := now.AddDate(0, 0, -days).Add(-time.Hour)
		path := filepath.Join(sessions.CodexDir(), "sessions", at.Format("2006/01/02"), "rollout-"+at.Format("2006-01-02T15-04-05")+"-"+id+".jsonl")
		writeCodexCall(t, path, id, "s"+id, `"vscode"`, "resp-"+id, "m", "low", at, 100+i, 10)
		if days == 20 {
			settled = path
		}
		Append(Record{Time: at.Add(time.Minute), Agent: "codex", Provider: "openai", Model: "m", Input: 100 + i, Output: 10, Status: 200, ResponseID: "resp-" + id, Session: "s" + id})
	}
	paired = &[]int{}
	pageSplitting = func(n int) { *paired = append(*paired, n) }
	t.Cleanup(func() { pageSplitting = nil })
	restart = func() {
		requestCache.Lock()
		requestCache.parts, requestCache.pageOld, requestCache.pairs, requestCache.pages = nil, nil, nil, map[pageKey]RequestPage{}
		requestCache.Unlock()
	}
	restart()
	t.Cleanup(restart)
	return now, settled, paired, restart
}

// The Usage page names this computer's zone as time.Local and the warm-up
// names none: one page, which the warm-up's pairing built for the page.
func TestLocalZoneIsTheWarmUpsPage(t *testing.T) {
	_, _, paired, _ := pageHistory(t)
	warm := QueryPage(All, Filter{}, 0, 50)
	if len(*paired) != 1 {
		t.Fatalf("the warm-up paired %v", *paired)
	}
	if page := QueryPage(All, Filter{Zone: time.Local}, 0, 50); len(*paired) != 1 || !reflect.DeepEqual(page, warm) {
		t.Fatalf("the page in time.Local paired %v: %+v, the warm-up's %+v", *paired, page, warm)
	}
}

// A page read from near the end of page-v1.json is moved first: pages
// written after it don't drop it, and the next start reads it again.
func TestPageReadAgainStaysOnDisk(t *testing.T) {
	_, _, paired, restart := pageHistory(t)
	QueryPage(All, Filter{}, 0, 1)
	all := (*paired)[0]
	for i := range pageDiskPages - 1 {
		if err := pageDiskWrite(fmt.Sprint("other", i), time.Time{}, time.Time{}, &chunkPart{}); err != nil {
			t.Fatal(err)
		}
	}
	restart()
	if QueryPage(All, Filter{}, 0, 1); (*paired)[len(*paired)-1] >= all {
		t.Fatalf("the last page in the file, paired %d of %d", (*paired)[len(*paired)-1], all)
	}
	if err := pageDiskWrite("one more", time.Time{}, time.Time{}, &chunkPart{}); err != nil {
		t.Fatal(err)
	}
	restart()
	if QueryPage(All, Filter{}, 0, 1); (*paired)[len(*paired)-1] >= all {
		t.Fatalf("read again, then another page written: paired %d of %d", (*paired)[len(*paired)-1], all)
	}
}

// A page whose settled days are kept prices none of the gateway's blocks
// before them: a start held every block of the history priced, ~53 MB of
// its heap, for a page that reads the last days' rows only (#2278). A page
// of older rows prices them, and is what a cold build shows.
func TestKeptPageLeavesSettledBlocksUnpriced(t *testing.T) {
	pageHome(t)
	now := holdClock(t, time.Date(2026, 9, 30, 12, 0, 0, 0, time.Local))
	for i := range logBlockRows {
		Append(Record{Time: now.AddDate(0, 0, -30).Add(time.Duration(i) * time.Second), Agent: "claude-code", Provider: "anthropic", Model: "x", Input: 1, Status: 200})
	}
	for i, days := range []int{10, 1, 0} {
		Append(Record{Time: now.AddDate(0, 0, -days).Add(-time.Hour), Agent: "codex", Provider: "openai", Model: "m", Input: 100 + i, Output: 10, Status: 200})
	}
	priced := 0
	blockPricing = func() { priced++ }
	t.Cleanup(func() { blockPricing = nil })
	restart := func() {
		releasePriced()
		requestCache.Lock()
		requestCache.parts, requestCache.pageOld, requestCache.pairs, requestCache.pages = nil, nil, nil, map[pageKey]RequestPage{}
		requestCache.Unlock()
		priced = 0
	}
	restart()
	t.Cleanup(restart)
	first := QueryPage(All, Filter{}, 0, 1)
	if priced != 2 || first.Total != logBlockRows+3 {
		t.Fatalf("first page: %d blocks priced, %d rows", priced, first.Total)
	}
	restart()
	if again := QueryPage(All, Filter{}, 0, 1); priced != 1 || !reflect.DeepEqual(again, first) {
		t.Fatalf("started again, %d blocks priced: %+v, was %+v", priced, again, first)
	}
	restart()
	deep := QueryPage(All, Filter{}, 3, 1)
	if priced != 2 || len(deep.Rows) != 1 || deep.Rows[0].Agent != "claude-code" {
		t.Fatalf("a page of older rows: %d blocks priced, rows %+v", priced, deep.Rows)
	}
	restart()
	os.Remove(pageDiskPath())
	if cold := QueryPage(All, Filter{}, 3, 1); !reflect.DeepEqual(cold, deep) {
		t.Fatalf("a page of older rows %+v, cold %+v", deep, cold)
	}
}

// A page of rows older than cut keeps its cells and pairs only the chunks
// reaching back as far as its rows, which the cells' days say: the newest
// page after a few days away paired every chunk of the history, and a page
// 40 days back paired 7, 30 and 120 days of chunks one after another. It
// is the page a pairing of every chunk builds.
func TestOlderPageReachesBackForItsRows(t *testing.T) {
	_, _, paired, restart := pageHistory(t)
	QueryPage(All, Filter{}, 0, 1)
	all := (*paired)[0]
	var reached []int
	pageReaching = func(n int) { reached = append(reached, n) }
	t.Cleanup(func() { pageReaching = nil })
	for _, c := range []struct {
		offset int
		input  int
	}{{3, 101}, {4, 100}} {
		restart()
		reached = nil
		page := QueryPage(All, Filter{}, c.offset, 1)
		if len(reached) != 1 || len(page.Rows) != 1 || page.Rows[0].Input != c.input {
			t.Fatalf("offset %d: reached %v (all %d), rows %+v", c.offset, reached, all, page.Rows)
		}
		// the 20-day call's: its chunk and those after; the 40-day call's
		// is the oldest chunk, so every chunk
		if c.offset == 3 && reached[0] >= all || reached[0] > all {
			t.Fatalf("offset %d: the reach paired %d of %d chunks", c.offset, reached[0], all)
		}
		restart()
		os.Remove(pageDiskPath())
		pageSplitting, pageReaching = nil, nil
		if cold := QueryPage(All, Filter{}, c.offset, 1); !reflect.DeepEqual(cold, page) {
			t.Fatalf("offset %d: reached back %+v, cold %+v", c.offset, page, cold)
		}
		pageSplitting = func(n int) { *paired = append(*paired, n) }
		pageReaching = func(n int) { reached = append(reached, n) }
		restart()
		QueryPage(All, Filter{}, 0, 1) // the settled cells on disk again
	}
}

// A search with no row before cut is answered from the kept cells and the
// recent chunks: their cells say no older row is kept, where it reached
// back 7, 30 and 120 days and then paired every chunk, for none (xuanwo on
// X: searching the Requests page was very slow). It is the page a pairing
// of every chunk builds.
func TestSearchOfNothingOlderReachesNoFurther(t *testing.T) {
	now, _, paired, restart := pageHistory(t)
	Append(Record{Time: now.Add(-time.Minute), Agent: "opencode", Provider: "openai", Model: "fresh-model", Input: 7, Output: 1, Status: 200})
	QueryPage(All, Filter{}, 0, 1)
	all := (*paired)[0]
	var reached []int
	pageReaching = func(n int) { reached = append(reached, n) }
	t.Cleanup(func() { pageReaching = nil })
	for _, q := range []string{"nomatch-zzz", "fresh-model"} {
		f := Filter{Query: q}
		restart()
		QueryPage(All, f, 0, 100) // its cells counted and kept
		restart()
		reached, *paired = nil, nil
		page := QueryPage(All, f, 0, 100)
		if len(reached) != 0 || len(*paired) != 1 || (*paired)[0] >= all {
			t.Fatalf("%q: reached %v, paired %v of %d chunks", q, reached, *paired, all)
		}
		if want := map[string]int{"nomatch-zzz": 0, "fresh-model": 1}[q]; len(page.Rows) != want || page.Total != want {
			t.Fatalf("%q: %d rows of %d, want %d", q, len(page.Rows), page.Total, want)
		}
		restart()
		os.Remove(pageDiskPath())
		pageSplitting, pageReaching = nil, nil
		if cold := QueryPage(All, f, 0, 100); !reflect.DeepEqual(cold, page) {
			t.Fatalf("%q: from the kept cells %+v, cold %+v", q, page, cold)
		}
		pageSplitting = func(n int) { *paired = append(*paired, n) }
		pageReaching = func(n int) { reached = append(reached, n) }
		restart()
		QueryPage(All, Filter{}, 0, 1)
	}
}

// page-v1.json is scanned for where its pages are once for each file this
// process didn't write: a new filter or search read the whole file into
// structs to look for its page, and again to write its own beside the
// rest (yyhhyyyyyy on X: the Requests page's skeleton stayed for seconds).
// What is read is what was written, and a file written the old way reads.
func TestPageDiskScannedOnce(t *testing.T) {
	pageHome(t)
	scans := 0
	pageDiskScanning = func() { scans++ }
	t.Cleanup(func() { pageDiskScanning = nil })
	cut := time.Date(2026, 9, 28, 0, 0, 0, 0, time.Local)
	partOf := func(i int) *chunkPart {
		p := &chunkPart{kept: i, first: cut.AddDate(0, 0, -i)}
		for j := range i + 1 {
			none := unique.Make("")
			p.cells = append(p.cells, pageCell{provider: unique.Make("openai"), agent: none, model: unique.Make(fmt.Sprint("m", j)), kind: none, callerID: none, callerName: none, account: none, computer: none, bits: cellKeep | cellCharted, bucket: int32(20000 + j), n: j + 1, d: Totals{Input: j}})
		}
		return p
	}
	for i := range pageDiskPages + 2 {
		if err := pageDiskWrite(fmt.Sprint("page", i), cut, time.Time{}, partOf(i)); err != nil {
			t.Fatal(err)
		}
	}
	for i := range pageDiskPages + 2 {
		part, at, found := pageDiskRead(fmt.Sprint("page", i))
		if i < 2 {
			if found {
				t.Fatalf("page%d was dropped, read at %d", i, at)
			}
			continue
		}
		if !found || at != pageDiskPages+1-i || part.kept != i || len(part.cells) != i+1 || part.cells[i].n != i+1 || part.cells[i].model.Value() != fmt.Sprint("m", i) {
			t.Fatalf("page%d: found %v at %d, %+v", i, found, at, part)
		}
	}
	if scans != 0 {
		t.Fatalf("the file this process wrote was scanned %d times", scans)
	}
	// as the old code read it, and wrote it
	b, err := os.ReadFile(pageDiskPath())
	if err != nil {
		t.Fatal(err)
	}
	var old []pageDiskEntry
	if err := json.Unmarshal(b, &old); err != nil || len(old) != pageDiskPages || old[0].Key != fmt.Sprint("page", pageDiskPages+1) {
		t.Fatalf("read the old way: %v, %d pages", err, len(old))
	}
	old = old[1:]
	written, _ := json.MarshalIndent(old, "", " ")
	if err := os.WriteFile(pageDiskPath(), written, 0o600); err != nil {
		t.Fatal(err)
	}
	part, at, found := pageDiskRead("page3")
	if !found || at != len(old)-2 || part.kept != 3 || scans != 1 {
		t.Fatalf("a file written elsewhere: found %v at %d, %d scans", found, at, scans)
	}
	if _, _, found := pageDiskRead(fmt.Sprint("page", pageDiskPages+1)); found || scans != 1 {
		t.Fatalf("a page the file no longer has found %v, %d scans", found, scans)
	}
	if err := pageDiskWrite("page2", cut, time.Time{}, partOf(2)); err != nil {
		t.Fatal(err)
	}
	if part, at, found := pageDiskRead("page2"); !found || at != 0 || part.kept != 2 || scans != 1 {
		t.Fatalf("written again: page2 found %v at %d, %d scans", found, at, scans)
	}
	if part, at, found := pageDiskRead("page4"); !found || at != len(old)-2 || part.kept != 4 || scans != 1 {
		t.Fatalf("written after: page4 found %v at %d, %d scans", found, at, scans)
	}
	// a file that doesn't parse holds no page, and a write after keeps only
	// its own
	os.WriteFile(pageDiskPath(), []byte(`[{"key":"page5"`), 0o600)
	if _, _, found := pageDiskRead("page5"); found {
		t.Fatal("a broken file read")
	}
	if err := pageDiskWrite("page6", cut, time.Time{}, partOf(6)); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(pageDiskPath()); json.Unmarshal(b, &old) != nil || len(old) != 1 {
		t.Fatalf("written over a broken file: %s", b)
	}
}
