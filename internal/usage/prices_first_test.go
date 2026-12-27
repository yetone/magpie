package usage

import (
	"bufio"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
)

// rowsMadeBy leaves an index on disk whose rows are of code's making.
func rowsMadeBy(t *testing.T, code string) {
	t.Helper()
	requestDiskSaves.Wait()
	if err := os.MkdirAll(filepath.Dir(requestDiskPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(requestDiskPath())
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := bufio.NewWriter(f)
	if err := writeDiskEntry(w, diskHeader(code, "root", "meta")); err != nil {
		t.Fatal(err)
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
}

func TestRowsOfOtherCode(t *testing.T) {
	pageHome(t)
	says := func(what string, want bool) {
		t.Helper()
		if got := rowsOfOtherCode(); got != want {
			t.Errorf("%s: %v, want %v", what, got, want)
		}
	}
	says("no index", false)
	rowsMadeBy(t, "source of another magpie")
	says("another magpie's", true)
	rowsMadeBy(t, requestDiskBinary())
	says("this magpie's", false)
	rowsMadeBy(t, requestDiskBinary()+"x")
	says("a longer name", true)
	for what, b := range map[string]string{"an empty file": "", "a file cut short": "\xff\xff"} {
		if err := os.WriteFile(requestDiskPath(), []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
		says(what, false)
	}
}

// The first start of a magpie that makes its rows another way makes every
// one of them again. Under the old catalog's name, one price changed had
// them all made a second time behind the page (#2278): the prices are
// asked first, and the history is counted once.
func TestNewRowCodeCountsTheHistoryOnce(t *testing.T) {
	write := asideLedger(t)
	s := asideOn(t)
	asideShows(t, "at first", 2*asideDays, asideDays)
	s.wait()
	s.quit()
	rowsMadeBy(t, "source of another magpie")
	PricesAside(true)

	catalog.Build = "v0.1.2"
	write(2, 3)
	asideShows(t, "the first page", 5*asideDays, 0)
	s.wait()
	if n, m := s.count("ask"), s.count("count"); n != 0 || m != 0 {
		t.Errorf("asked behind the page %d times, counted there %d times", n, m)
	}
	st := asideState()
	if _, holding := st.Asks[heldAsk]; holding || st.Base != catalog.DiskKey() || st.Checked != st.Base {
		t.Errorf("base %s, checked %s, holding %v, want %s", st.Base, st.Checked, holding, catalog.DiskKey())
	}
	asideShows(t, "the next page", 5*asideDays, 0)

	// only a start's first name: once a page is up there is something to
	// show, and the next catalog is asked behind it
	let := s.stopAt("ask")
	write(4, 3)
	asideShows(t, "while it is asked", 5*asideDays, 0)
	let()
	s.wait()
	asideShows(t, "once it is", 7*asideDays, 0)
	s.wait()
	if n := s.count("count"); n != 1 {
		t.Errorf("counted behind the page %d times, want once", n)
	}
}

// The same prices from an update that makes its rows another way keep the
// name the rows have: the settled days on disk are still theirs.
func TestNewRowCodeKeepsTheNameOfTheSamePrices(t *testing.T) {
	asideLedger(t)
	s := asideOn(t)
	asideShows(t, "at first", 2*asideDays, asideDays)
	s.wait()
	base := asideState().Base
	s.quit()
	rowsMadeBy(t, "source of another magpie")
	PricesAside(true)

	catalog.Build = "v0.1.2"
	catalog.Reset()
	asideShows(t, "after the update", 2*asideDays, asideDays)
	s.wait()
	st := asideState()
	if _, holding := st.Asks[heldAsk]; holding || st.Base != base || st.Checked != catalog.DiskKey() {
		t.Errorf("base %s (was %s), checked %s, holding %v", st.Base, base, st.Checked, holding)
	}
	if n := s.count("ask"); n != 0 {
		t.Errorf("asked behind the page %d times", n)
	}
}

// A start whose rows are still good shows them while the prices are asked.
func TestOwnRowsAreShownWhilePricesAreAsked(t *testing.T) {
	write := asideLedger(t)
	s := asideOn(t)
	asideShows(t, "at first", 2*asideDays, asideDays)
	s.wait()
	s.quit()
	rowsMadeBy(t, requestDiskBinary())
	PricesAside(true)

	let := s.stopAt("ask")
	write(2, 3)
	asideShows(t, "while it is asked", 2*asideDays, asideDays)
	let()
	s.wait()
	asideShows(t, "once it is", 5*asideDays, 0)
}

// With prices that can't be read there is nothing to ask first: they are
// asked behind the page until they can, as at any start.
func TestNewRowCodeWithoutPricesAsksLater(t *testing.T) {
	asideLedger(t)
	s := asideOn(t)
	asideShows(t, "at first", 2*asideDays, asideDays)
	s.wait()
	s.quit()
	rowsMadeBy(t, "source of another magpie")
	PricesAside(true)

	was, err := os.ReadFile(catalog.CachePath())
	if err != nil {
		t.Fatal(err)
	}
	catalog.Build = "v0.1.2"
	os.WriteFile(catalog.CachePath(), []byte(`{"openai":{"id":"ope`), 0o600)
	catalog.Reset()
	QueryPage(All, Filter{}, 0, 50)
	s.reach("ask")
	os.WriteFile(catalog.CachePath(), was, 0o600)
	catalog.Reset()
	s.wait()
	asideShows(t, "once they can be read", 2*asideDays, asideDays)
	s.wait()
	if st := asideState(); st.Checked != catalog.DiskKey() {
		t.Errorf("checked %s, want %s", st.Checked, catalog.DiskKey())
	}
}

// What reads the whole history has the count behind the page wait for it:
// beside each other, both held the history at once (#2278).
func TestCountsWaitForAReadOfTheHistory(t *testing.T) {
	write := asideLedger(t)
	s := asideOn(t)
	asideShows(t, "at first", 2*asideDays, asideDays)
	s.wait()

	let := HoldRecounts()
	write(2, 3)
	asideShows(t, "while the history is read", 2*asideDays, asideDays)
	time.Sleep(50 * time.Millisecond) // the ask is due after 1 ms
	if n := s.count("ask"); n != 0 {
		t.Errorf("asked %d times beside the read", n)
	}
	let()
	s.wait()
	asideShows(t, "after it", 5*asideDays, 0)

	// quit in the middle of the read, nothing waits on
	let = HoldRecounts()
	defer let()
	write(4, 3)
	asideShows(t, "while the history is read again", 5*asideDays, 0)
	asked := s.count("ask")
	s.quit()
	if n := s.count("ask"); n != asked {
		t.Error("a quit had the prices asked")
	}
}

// Holds add up, and one let go twice counts once.
func TestRecountHoldsAddUp(t *testing.T) {
	one, two := HoldRecounts(), HoldRecounts()
	h := &heldPrices{stop: make(chan struct{})}
	free := make(chan bool, 1)
	go func() { free <- h.untilFree() }()
	one()
	one()
	recountHolds.Lock()
	n := recountHolds.n
	recountHolds.Unlock()
	if n != 1 {
		t.Errorf("%d holds left, want 1", n)
	}
	select {
	case <-free:
		t.Error("free with a hold left")
	default:
	}
	two()
	select {
	case ok := <-free:
		if !ok {
			t.Error("let go, but nothing did")
		}
	case <-time.After(time.Minute):
		t.Fatal("still waiting with no hold left")
	}

	defer HoldRecounts()()
	close(h.stop)
	if h.untilFree() {
		t.Error("free though it was let go")
	}
}
