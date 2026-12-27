package usage

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"testing"
	"time"
	"unsafe"

	"github.com/yetone/magpie/internal/sessions"
)

// giantsAre makes a session of n rows a giant for the test.
func giantsAre(t *testing.T, n int) {
	t.Helper()
	was := giantRows
	giantRows = n
	t.Cleanup(func() { giantRows = was })
}

func giantsNow() (b *rowBuffer, holds int) {
	giants.Lock()
	defer giants.Unlock()
	return giants.b, giants.holds
}

// packedSession is a session of n rows, archived as a real one is.
func packedSession(t *testing.T, name string, n int) *rowChunk {
	t.Helper()
	at := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	c := &rowChunk{}
	c.Source.Agent, c.Source.Key, c.Source.Path = "codex", "k", "/s/"+name
	for i := range n {
		c.add(Row{Record: Record{Time: at.Add(time.Duration(i) * time.Minute), Agent: "codex", Model: name + fmt.Sprint(i%7), Input: i}}, name+"-msg", int64(i), false)
	}
	p := c.pack()
	if len(p.Archive) == 0 || p.Count != n {
		t.Fatalf("%s: %d bytes of archive, %d rows", name, len(p.Archive), p.Count)
	}
	return p
}

// A session of a hundred thousand rows is 33 MB opened, and a first
// start's passes over the history opened the same few at once, each in a
// buffer grown to them (#2278): one is open at a time, in one buffer, kept
// while a pass goes on and let go after it.
func TestGiantsShareOneBuffer(t *testing.T) {
	giantsAre(t, 100)
	small, a, b := packedSession(t, "small", 99), packedSession(t, "a", 100), packedSession(t, "b", 300)
	var rows chunkRows
	defer rows.release()
	open := func(c *rowChunk) {
		t.Helper()
		openedIn(&rows, c, func(open *rowChunk) {
			if giants.TryLock() {
				giants.Unlock()
				t.Errorf("%s: another giant could be opened beside it", c.Source.Path)
			}
			want := c.unpack()
			if !reflect.DeepEqual(open.Rows, want.Rows) || !reflect.DeepEqual(open.Strings, want.Strings) {
				t.Errorf("%s: %d rows read, not those kept", c.Source.Path, len(open.Rows))
			}
		})
	}

	open(a)
	if kept, _ := giantsNow(); kept != nil {
		t.Error("the buffer stayed though no pass goes on")
	}
	let, letOther := holdGiants(), holdGiants()
	open(a)
	kept, _ := giantsNow()
	if kept == nil {
		t.Fatal("the buffer went in the middle of a pass")
	}
	for _, s := range kept.strs[:cap(kept.strs)] {
		if s != "" {
			t.Fatalf("the buffer holds on to %q", s)
		}
	}
	if kept.open.Rows != nil {
		t.Error("the buffer holds on to the last one opened")
	}
	open(b)
	open(a)
	if again, _ := giantsNow(); again != kept {
		t.Error("another buffer was made")
	}
	if rows.b != nil {
		t.Error("a giant was opened in the pass's own buffer")
	}
	let()
	if kept, holds := giantsNow(); kept == nil || holds != 1 {
		t.Errorf("the buffer went with another pass going on: %d holds", holds)
	}
	letOther()
	if kept, holds := giantsNow(); kept != nil || holds != 0 {
		t.Errorf("the buffer stayed after the last pass: %d holds", holds)
	}

	// any other goes in the pass's own, beside a giant
	giants.Lock()
	openedIn(&rows, small, func(open *rowChunk) {
		if len(open.Rows) != 99 {
			t.Errorf("%d rows, want 99", len(open.Rows))
		}
	})
	giants.Unlock()
	if rows.b == nil {
		t.Error("a small session wasn't opened in the pass's own buffer")
	}
}

// The digests that name the settled days open every giant once: in the
// shared buffer, whichever it is, and to the digest its rows always had.
func TestGiantsAreHashedInOneBuffer(t *testing.T) {
	pageHome(t)
	const n = 5000
	set := make([]*rowChunk, 8)
	for i := range set {
		set[i] = packedSession(t, fmt.Sprintf("s%02d", i), n)
		set[i].serial = 1<<61 | uint64(i)
	}
	cut := time.Date(2026, 9, 28, 0, 0, 0, 0, time.UTC)
	key := func() string {
		// as a start that has no digests on disk
		os.Remove(filepath.Join(filepath.Dir(requestDiskPath()), "heat-digests.bin"))
		sourceDigests.Lock()
		sourceDigests.by, sourceDigests.last, sourceDigests.made = nil, nil, nil
		sourceDigestsDisk.path, sourceDigestsDisk.kept, sourceDigestsDisk.mapped = "", nil, nil
		hashed := sourceDigestsHashed
		sourceDigests.Unlock()
		k, ok := heatSettledKey(heatDiskRef{root: "r", meta: "m"}, cut, time.Time{}, Filter{}, nil, [3][]*rowChunk{set}, heatSum{})
		if !ok {
			t.Fatal("not named")
		}
		sourceDigests.Lock()
		defer sourceDigests.Unlock()
		if n := sourceDigestsHashed - hashed; n != len(set) {
			t.Fatalf("%d sessions hashed, want %d", n, len(set))
		}
		return k
	}
	whole := key()

	giantsAre(t, n)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	got := key()
	runtime.ReadMemStats(&after)
	if got != whole {
		t.Errorf("named %s in the shared buffer, %s in its own", got, whole)
	}
	if kept, holds := giantsNow(); kept != nil || holds != 0 {
		t.Errorf("the buffer stayed: %d holds", holds)
	}
	if raceOn {
		return
	}
	// one buffer's rows and block, not eight times them
	one := uint64(n * int(unsafe.Sizeof(packedRow{})))
	if made := after.TotalAlloc - before.TotalAlloc; made > 4*one {
		t.Errorf("%d bytes made for %d sessions of %d bytes of rows", made, len(set), one)
	}
}

// A digest opens a giant in the shared buffer and none in the pass's.
func TestGiantDigestUsesTheSharedBuffer(t *testing.T) {
	pageHome(t)
	c := packedSession(t, "one", 200)
	c.serial = 1<<61 | 1<<20
	giantsAre(t, 200)
	var rows chunkRows
	defer rows.release()
	if sum := sourceDigest(c, &rows, sourceDigestsPath()); sum == [sha256.Size]byte{} {
		t.Error("no digest")
	}
	if rows.b != nil {
		t.Error("a giant was opened in the pass's own buffer")
	}
}

// A first build that opens its sessions in the shared buffer shows what
// one that gives each its own does, and has let the buffer go before its
// first span is paired: held through them all, it was 37 MB of a first
// start's most live heap (#2278).
func TestFirstBuildOpensGiantsInOneBuffer(t *testing.T) {
	yesterday, _ := advanceHistory(t)
	writeLongCodexThread(t, yesterday.AddDate(0, 0, -40), yesterday.AddDate(0, 0, -20), yesterday.AddDate(0, 0, -12), yesterday.AddDate(0, 0, -1))
	at := yesterday.AddDate(0, 0, -15)
	path := filepath.Join(sessions.CodexDir(), "sessions", at.Format("2006/01/02"), "rollout-"+at.Format("2006-01-02T15-04-05")+"-y.jsonl")
	writeCodexCall(t, path, "y", "sy", `"vscode"`, "resp-y", "m", "high", at, 300, 30)
	restart := func() {
		requestCache.Lock()
		requestCache.parts, requestCache.pageOld, requestCache.heatParts, requestCache.heatOld, requestCache.heats, requestCache.pairs, requestCache.pages = nil, nil, nil, nil, nil, nil, map[pageKey]RequestPage{}
		requestCache.Unlock()
		codexEffort.Lock()
		codexEffort.periods = map[Period]*effortEntry{}
		codexEffort.Unlock()
		codexEffortBuilding.Lock()
		effortOlds = map[Period]*effortOld{}
		codexEffortBuilding.Unlock()
		for _, path := range []string{pageDiskPath(), heatDiskPath(), effortDiskPath(), dayFileDir()} {
			os.RemoveAll(path)
		}
	}
	t.Cleanup(restart)
	type built struct {
		page   RequestPage
		heat   Heatmap
		effort map[string][]sessions.ModelEffort
	}
	spans := 0
	build := func() (b built) {
		restart()
		spans = 0
		b.page = QueryPage(All, Filter{}, 0, 50)
		b.heat = HeatmapOf(Filter{})
		b.effort = CodexModelEffort(All)
		return b
	}
	span := coldSpan
	coldSpan = 4
	t.Cleanup(func() { coldSpan = span; coldSpanning = nil })
	coldSpanning = func(int) {
		spans++
		if kept, holds := giantsNow(); kept != nil || holds != 0 {
			t.Errorf("a span is paired with the giants' buffer held: %d holds", holds)
		}
	}
	whole := build()
	giantsAre(t, 1)
	got := build()
	if spans < 2 {
		t.Fatalf("%d spans", spans)
	}
	equalPage(t, got.page, whole.page)
	if !reflect.DeepEqual(got.heat, whole.heat) {
		t.Error("another heatmap")
	}
	if !reflect.DeepEqual(got.effort, whole.effort) {
		t.Error("other efforts")
	}
	if kept, holds := giantsNow(); kept != nil || holds != 0 {
		t.Errorf("the buffer stayed after the build: %d holds", holds)
	}
}

// A giant is opened once for all the spans that cut it, each of its rows is
// folded once, and each span is given of it what within would have: its
// rows, strings and actors. What no later span reads is let go.
func TestGiantPartsAreWhatWithinGives(t *testing.T) {
	at := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	const n = 9000 // over a week of minutes, more than two blocks
	giant := &rowChunk{}
	giant.Source.Agent, giant.Source.Key, giant.Source.Path = "codex", "k", "/s/giant"
	for i := range n {
		r := Row{Record: Record{Time: at.Add(time.Duration(i) * time.Minute), Agent: "codex", Model: "m" + fmt.Sprint(i%7), Input: i, Output: 1, Status: 200}}
		r.RequestID = fmt.Sprintf("req-%0128d", i)
		if i%5 == 0 {
			r.Time = r.Time.In(time.FixedZone("CST", 8*3600))
		}
		giant.add(r, fmt.Sprint("msg-", i), int64(i), false)
	}
	giant = giant.pack()
	for i := range n / 3 {
		giant.codexActors.set(n, 3*i, fmt.Sprint("thread-", i%11))
	}
	whole, small := packedSession(t, "whole", 200), packedSession(t, "small", 99)
	giantsAre(t, 200)
	var spans []spanOf
	for from := at.AddDate(0, 0, -4); from.Before(at.AddDate(0, 0, 12)); from = from.AddDate(0, 0, 2) {
		to := from.AddDate(0, 0, 2)
		spans = append(spans, spanOf{from: from, to: to, lo: from.Add(-heatReach), hi: to.Add(heatReach)})
	}
	sets := [3][]*rowChunk{{giant, small}, {giant, whole}}
	parts := giantParts(spans, sets, func(*rowChunk) time.Time { return at })
	if len(parts) != 1 || parts[giant] == nil {
		t.Fatalf("%d sessions cut, want the giant alone", len(parts))
	}
	cut := parts[giant]
	kept := func() (blocks, size int) {
		for _, b := range slices.Concat(cut.rows, cut.texts) {
			if b.data != nil {
				blocks++
			}
			size += len(b.data)
		}
		return blocks, size
	}
	all, size := kept()
	if len(cut.rows) != 3 || len(cut.texts) < 3 || all != len(cut.rows)+len(cut.texts) {
		t.Errorf("%d blocks of rows and %d of strings, %d of them kept", len(cut.rows), len(cut.texts), all)
	}
	if rows := len(rowBytes(giant.unpack().Rows)); size > rows/8 {
		t.Errorf("%d bytes kept for %d of rows", size, rows)
	}
	got := 0
	var scratch foldScratch
	for i, s := range spans {
		part := cut.open(i, &scratch)
		var want *rowChunk
		if s.cuts(giant, at) {
			want = giant.within(s.lo, s.hi)
		}
		if !reflect.DeepEqual(part, want) {
			t.Fatalf("span %d: not what within gives: %v, want %v", i, part != nil, want != nil)
		}
		if part != nil {
			got++
		}
		// the rows from the next span's first on are still to be read
		next := n
		if i+1 < len(spans) && spans[i+1].cuts(giant, at) {
			next = max(0, int(spans[i+1].lo.Sub(at)/time.Minute))
		}
		for k, b := range cut.rows {
			if read := min((k+1)*foldRows, n) <= next; read != (b.data == nil) {
				t.Errorf("after span %d, whose next starts at row %d: block %d of rows kept: %v", i, next, k, b.data != nil)
			}
		}
	}
	if got < 4 {
		t.Errorf("%d spans have a part of it", got)
	}
	if left, _ := kept(); left != 0 {
		t.Errorf("%d of %d blocks kept after the last span", left, all)
	}

	// a span whose first row is the last of a block, and whose last is the
	// next one's first
	edge := []spanOf{{from: at, to: at, lo: at.Add((foldRows - 1) * time.Minute), hi: at.Add((foldRows + 1) * time.Minute)}}
	cut = giantParts(edge, sets, func(*rowChunk) time.Time { return at })[giant]
	want := giant.within(edge[0].lo, edge[0].hi)
	if part := cut.open(0, &scratch); len(want.unpack().Rows) != 2 || !reflect.DeepEqual(part, want) {
		t.Errorf("a span over a block's end: not what within gives")
	}
}
