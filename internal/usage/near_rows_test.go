package usage

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"
)

// nearCuts counts the sessions cut for a page, and the buffers a giant
// was opened whole in.
func nearCuts(t *testing.T) (cuts, whole *int) {
	t.Helper()
	cuts, whole = new(int), new(int)
	nearCutting = func(*rowChunk) { *cuts++ }
	giantLetting = func(int) { *whole++ }
	t.Cleanup(func() { nearCutting, giantLetting = nil, nil })
	return cuts, whole
}

// giantThread is pageHistory with one Codex thread of 90 calls, all but 8
// from before the page's recent days.
func giantThread(t *testing.T) time.Time {
	t.Helper()
	now, _, _, restart := pageHistory(t)
	giantsAre(t, 64)
	var ats []time.Time
	for i := range 82 {
		ats = append(ats, now.AddDate(0, 0, -34).Add(time.Duration(i)*9*time.Hour))
	}
	for i := range 8 {
		ats = append(ats, now.Add(-time.Duration(20-2*i)*time.Hour))
	}
	writeLongCodexThread(t, ats...)
	// the gateway's log is no giant itself: it is written to at every call
	log, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.SplitAfter(log, []byte("\n"))
	if err := os.WriteFile(Path(), bytes.Join(lines[len(lines)-21:], nil), 0o600); err != nil {
		t.Fatal(err)
	}
	ForgetRequests()
	restart()
	return now
}

// A session of a hundred thousand rows was opened whole in each of the six
// passes of a page's pairing, 33 MB, for the few of its rows from the
// page's recent days (#2278). It is cut to them once, and stands cut while
// it is as it was: the polls after the second open none of it, and the page
// stays the one a pairing of every row builds.
func TestPagePollsOpenNoGiant(t *testing.T) {
	now := giantThread(t)
	cuts, whole := nearCuts(t)
	for _, c := range []struct {
		p     Period
		f     Filter
		limit int
	}{{All, Filter{}, 100}, {All, Filter{}, 6}, {All, Filter{Agent: "codex"}, 14}, {All, Filter{Provider: "openai"}, 30}, {Month, Filter{}, 20}} {
		for i := range 6 {
			*cuts, *whole = 0, 0
			page := polled(c.p, c.f, 0, c.limit)
			// the first two cut for the days before the page's, then for its own
			if i > 1 && *cuts != 0 || i > 0 && *whole != 0 {
				t.Errorf("%v %+v, ask %d: %d sessions cut, %d buffers of a whole one", c.p, c.f, i, *cuts, *whole)
			}
			if diff := pageDiff(page, wholePage(t, c.p, c.f, 0, c.limit)); diff != "" {
				t.Fatalf("%v %+v, ask %d: not every row's: %s", c.p, c.f, i, diff)
			}
			if len(page.Rows) < 6 {
				t.Fatalf("%v %+v, ask %d: %d rows", c.p, c.f, i, len(page.Rows))
			}
			Append(recentCall(now, i))
		}
	}
	nears.Lock()
	kept := len(nears.by)
	nears.Unlock()
	if kept == 0 {
		t.Fatal("no session was cut: the test tries nothing")
	}
	if n := dropChunkParts(); n < kept {
		t.Errorf("%d of a chunk's parts dropped when idle, of %d cuts", n, kept)
	}
	if nears.by != nil {
		t.Errorf("%d cuts outlive the idle page", len(nears.by))
	}
}

// nearRows leaves what it is given as it was, and gives a giant's rows
// from heatReach before the page's: their own strings, in the giant's
// order, under a serial of their own, the same for as long as the giant
// is the same.
func TestNearRowsAreTheGiantsOwn(t *testing.T) {
	giantsAre(t, 100)
	t.Cleanup(func() { dropNears() })
	dropNears()
	at := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC) // packedSession's
	giant, small, lazy := packedSession(t, "giant", 9000), packedSession(t, "small", 99), packedSession(t, "lazy", 300)
	for i := range 3000 {
		giant.codexActors.set(9000, 3*i, fmt.Sprint("thread-", i%11))
	}
	giant.serial, small.serial, lazy.serial = nextChunkSerial(), nextChunkSerial(), nextChunkSerial()
	lazy.lazy = &blockPricer{}
	cuts, _ := nearCuts(t)
	from := at.Add(8000*time.Minute + heatReach)
	sets := [3][]*rowChunk{{small, giant}, {giant, lazy}, {small}}
	given := [3][]*rowChunk{slices.Clone(sets[0]), slices.Clone(sets[1]), slices.Clone(sets[2])}
	near := nearRows(from, sets)
	for k := range sets {
		if !slices.Equal(sets[k], given[k]) {
			t.Fatalf("set %d was written to", k)
		}
	}
	if len(near[0]) != 2 || near[0][0] != small || len(near[1]) != 2 || near[1][1] != lazy || !slices.Equal(near[2], sets[2]) {
		t.Fatalf("not the sets with the giant alone cut: %v", near)
	}
	cut := near[0][1]
	if cut == giant || near[1][0] != cut || *cuts != 1 {
		t.Fatalf("the giant was cut %d times, to %d rows", *cuts, cut.Count)
	}
	if cut.serial == 0 || cut.serial == giant.serial || len(cut.Archive) == 0 {
		t.Errorf("the cut's serial is %d, the giant's %d; %d bytes packed", cut.serial, giant.serial, len(cut.Archive))
	}
	if cut.Source != giant.Source || !cut.Latest.Equal(giant.Latest) {
		t.Errorf("the cut is of %v until %v, the giant of %v until %v", cut.Source, cut.Latest, giant.Source, giant.Latest)
	}
	whole, part := giant.unpack(), cut.unpack()
	if len(part.Rows) != 1000 || cut.Count != 1000 {
		t.Fatalf("%d rows cut (Count %d), want the last 1000", len(part.Rows), cut.Count)
	}
	for i := range part.Rows {
		if a, b := part.row(i), whole.row(8000+i); a != b || part.Rows[i].Order != whole.Rows[8000+i].Order || cut.codexActors.at(i) != giant.codexActors.at(8000+i) {
			t.Fatalf("row %d is %+v, the giant's %+v", i, a, b)
		}
	}
	if again := nearRows(from, sets); again[0][1] != cut || *cuts != 1 {
		t.Errorf("cut again (%d times) while the giant is the same", *cuts)
	}

	// written to since: cut again
	grown := *giant
	grown.serial = nextChunkSerial()
	if again := nearRows(from, [3][]*rowChunk{{&grown}}); again[0][0] == cut || *cuts != 2 {
		t.Errorf("the giant written to since is still its old cut (%d cuts)", *cuts)
	}
	// near for the most part: read as it is, and not looked through again
	early := at.Add(4000*time.Minute + heatReach)
	for range 2 {
		if again := nearRows(early, sets); again[0][1] != giant || *cuts != 3 {
			t.Errorf("a giant with 5000 of its 9000 rows near: %d rows, %d cuts", again[0][1].Count, *cuts)
		}
	}
	// and the buffer it is opened in at every ask stays for the next
	filled, larger := &rowBuffer{rows: make([]packedRow, 0, 18000)}, &rowBuffer{rows: make([]packedRow, 0, 18001)}
	keptRows[0].Store(filled)
	keptRows[1].Store(larger)
	t.Cleanup(releaseRows)
	letGiantRows()
	if keptRows[0].Load() != filled || keptRows[1].Load() != nil {
		t.Errorf("of a buffer of twice its rows and one of more, kept %v and %v", keptRows[0].Load() != nil, keptRows[1].Load() != nil)
	}
	letGiantRows() // nothing paired since
	if keptRows[0].Load() != nil {
		t.Error("a giant's buffer is kept with no session paired")
	}
	// none of it near: left out, and not looked through again
	for range 2 {
		if again := nearRows(at.Add(9000*time.Minute+heatReach), sets); len(again[0]) != 1 || again[0][0] != small || len(again[1]) != 1 || *cuts != 4 {
			t.Errorf("a giant with nothing near: %d and %d chunks, %d cuts", len(again[0]), len(again[1]), *cuts)
		}
	}
	// a cut goes nearKept asks after its last use
	for range nearKept - 3 {
		nearRows(from, sets)
	}
	if n := *cuts; n != 5 { // the giant again after the grown one, under one key
		t.Errorf("%d cuts, want 5", n)
	}
	nearRows(early, sets)
	if *cuts != 5 {
		t.Errorf("a cut used %d asks ago is gone", nearKept)
	}
	for range nearKept + 1 {
		nearRows(from, sets)
	}
	nears.Lock()
	kept := len(nears.by)
	nears.Unlock()
	if kept != 1 {
		t.Errorf("%d cuts kept, one of them in use", kept)
	}
}

// A buffer a giant was opened in goes with the page that opened it, and
// the others stay for the next.
func TestPageLetsGiantBuffersGo(t *testing.T) {
	pageHistory(t)
	giantsAre(t, 1000)
	was := scratchLinger
	scratchLinger = time.Hour
	t.Cleanup(func() { scratchLinger = was; releaseRows() })
	releaseRows()
	letGiantRows() // forgets what the test before this one paired
	big, small := &rowBuffer{rows: make([]packedRow, 0, 1000)}, &rowBuffer{rows: make([]packedRow, 0, 999)}
	for i, b := range []*rowBuffer{big, small, big} {
		keptRows[i].Store(b)
	}
	keptRows[3].Store(&rowBuffer{rows: make([]packedRow, 0, 5000)})
	polled(All, Filter{}, 0, 10)
	stays := false
	for i := range keptRows {
		b := keptRows[i].Load()
		stays = stays || b == small
		if b != nil && cap(b.rows) >= giantRows {
			t.Errorf("a buffer of %d rows is kept past the page", cap(b.rows))
		}
	}
	if !stays {
		t.Error("the small buffer went too")
	}
}

// A session's cut is found again among others of its name or its computer,
// all are cut in the one buffer, and each ask is a use of what is kept.
func TestNearCutsOfAlikeSessions(t *testing.T) {
	giantsAre(t, 100)
	dropNears()
	t.Cleanup(func() { dropNears() })
	derivedKept.off = false
	derivedKept.armed.Store(true) // so that no check is left to come
	derivedKept.last.Store(0)
	t.Cleanup(func() { derivedKept.off = true; derivedKept.armed.Store(false) })
	var set []*rowChunk
	for _, of := range [][2]string{{"one", "here"}, {"one", "there"}, {"two", "here"}} {
		c := packedSession(t, of[0], 900)
		c.Computer, c.serial = of[1], nextChunkSerial()
		set = append(set, c)
	}
	cuts := 0
	nearCutting = func(*rowChunk) {
		cuts++
		giants.Lock()
		defer giants.Unlock()
		if giants.holds == 0 {
			t.Error("the buffer goes after each session")
		}
	}
	t.Cleanup(func() { nearCutting = nil })
	from := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC).Add(800*time.Minute + heatReach)
	for range 3 {
		for i, c := range nearRows(from, [3][]*rowChunk{set})[0] {
			if c.Count != 100 || c.Source != set[i].Source || c.Computer != set[i].Computer {
				t.Errorf("session %d is cut to %d rows of %v on %s", i, c.Count, c.Source, c.Computer)
			}
		}
	}
	if cuts != 3 {
		t.Errorf("three sessions cut %d times in three asks", cuts)
	}
	if derivedKept.last.Load() == 0 {
		t.Error("an ask is no use of the cuts: they go under an open page")
	}
}

// A giant is opened in the buffer a pass before left with the room for it,
// not in a second one beside it, and that buffer goes back.
func TestGiantTakesTheKeptBuffer(t *testing.T) {
	giantsAre(t, 100)
	releaseRows()
	t.Cleanup(releaseRows)
	c := packedSession(t, "one", 900)
	small, roomy := &rowBuffer{rows: make([]packedRow, 0, 899)}, &rowBuffer{rows: make([]packedRow, 0, 900)}
	keptRows[0].Store(small)
	keptRows[3].Store(roomy)
	rows := lentRows()
	defer rows.release()
	open := func(want *rowBuffer) {
		t.Helper()
		openedIn(&rows, c, func(open *rowChunk) {
			if len(open.Rows) != 900 {
				t.Errorf("%d rows, want 900", len(open.Rows))
			}
			if want != nil && giants.b != want || want == nil && (giants.b == small || giants.b == roomy) {
				t.Error("a giant opened in another buffer than it should")
			}
		})
	}
	kept := func() (n int, has bool) {
		for i := range keptRows {
			if b := keptRows[i].Load(); b != nil {
				n, has = n+1, has || b == roomy
			}
		}
		return n, has
	}
	let := holdGiants()
	open(roomy)
	if n, has := kept(); n != 1 || has || giants.b != roomy {
		t.Error("the pass doesn't hold the buffer it took")
	}
	open(roomy)
	let()
	if n, has := kept(); n != 2 || !has || giants.b != nil {
		t.Error("the buffer isn't back after the pass")
	}
	open(roomy) // outside a pass
	if n, has := kept(); n != 2 || !has || giants.b != nil {
		t.Error("the buffer isn't back after one opening")
	}
	releaseRows()
	keptRows[0].Store(small)
	open(nil) // none has the room: a new one, which goes
	if n, _ := kept(); n != 1 || giants.b != nil {
		t.Error("a giant's own buffer is kept")
	}
}
