package usage

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

// CodexUsed is the models Codex asked for, the latest first, its own calls
// alone; a model Codex uses for the first time is in it at once, though
// the list is otherwise read again a minute on (codexcat.Fit puts these in
// the first 100 the Codex app reads).
func TestCodexUsed(t *testing.T) {
	pageHome(t)
	now := time.Now()
	Append(Record{Time: now.Add(-40 * 24 * time.Hour), Agent: "codex", Provider: "p", Requested: "p/too-old", Status: 200})
	Append(Record{Time: now.Add(-3 * time.Hour), Agent: "codex", Provider: "p", Requested: "p/a", Status: 200})
	Append(Record{Time: now.Add(-2 * time.Hour), Agent: "codex", Provider: "p", Requested: "p/b", Status: 500})
	Append(Record{Time: now.Add(-90 * time.Minute), Agent: "claude", Provider: "p", Requested: "p/claude-only", Status: 200})
	Append(Record{Time: now.Add(-80 * time.Minute), Agent: "codex", Provider: "p", Requested: "p/keyed", CallerKeyID: "k1", Status: 200})
	Append(Record{Time: now.Add(-time.Hour), Agent: "codex", Provider: "p", Requested: "p/a", Status: 200})
	if got, want := CodexUsed(), []string{"p/a", "p/keyed", "p/b"}; !slices.Equal(got, want) {
		t.Fatalf("CodexUsed %v, want %v", got, want)
	}
	if got := CodexUsedBy("k1"); !slices.Equal(got, []string{"p/keyed"}) {
		t.Errorf("CodexUsedBy(k1) %v", got)
	}
	if got := CodexUsedBy(""); !slices.Equal(got, []string{"p/a", "p/b"}) {
		t.Errorf("CodexUsedBy(\"\") %v", got)
	}
	Append(Record{Time: now.Add(-time.Minute), Agent: "codex", Provider: "p", Requested: "p/new", Status: 200})
	if got := CodexUsed(); !slices.Contains(got, "p/new") {
		t.Errorf("a model used for the first time is not in %v", got)
	}
}

// usedCallsOf is n calls Codex made to model at at.
func usedCallsOf(n int, model string, at time.Time) []Record {
	return slices.Repeat([]Record{{Time: at, Agent: "codex", Provider: "p", Requested: model, Status: 200}}, n)
}

// Every reply Codex gets asks which models it used, for its list's ETag.
// Those that ask at once read the log once, however long that takes: the
// list is kept from the read's end on. Read again a minute later, it
// takes the calls since alone, and the others go by the list as it was
// (#11204).
func TestCodexUsedReadOnce(t *testing.T) {
	pageHome(t)
	reads := countLogReads(t)
	synctest.Test(t, func(t *testing.T) {
		now := time.Now()
		writeCalls(t, append(usedCallsOf(1, "p/b", now.Add(-time.Hour)), usedCallsOf(599, "p/a", now.Add(-time.Minute))...)...)
		want := []string{"p/a", "p/b"}
		hold := make(chan struct{})
		reads.then(func(int) { <-hold })
		const n = 11
		out := make(chan []string, n)
		for i := range n {
			go func() {
				if i%2 == 0 {
					out <- CodexUsed()
				} else {
					out <- CodexUsedBy("")
				}
			}()
		}
		synctest.Wait()
		time.Sleep(3 * usedFresh / 2)
		if got := reads.n(); got != 1 {
			t.Errorf("%d replies at once read the log %d times, want once", n, got)
		}
		close(hold)
		for range n {
			if got := <-out; !slices.Equal(got, want) {
				t.Errorf("CodexUsed %v, want %v", got, want)
			}
		}
		if CodexUsed(); reads.n() != 1 {
			t.Errorf("a read of a minute and a half was done again at its end")
		}

		time.Sleep(usedFresh)
		Append(usedCallsOf(1, "p/b", time.Now())[0])
		hold = make(chan struct{})
		first := make(chan []string, 1)
		go func() { first <- CodexUsed() }()
		synctest.Wait()
		for range n {
			go func() { out <- CodexUsed() }()
		}
		synctest.Wait()
		meanwhile := len(out)
		if meanwhile != n || reads.n() != 2 {
			t.Errorf("while one reads the log again: %d of %d answered, %d reads, want all and 2", meanwhile, n, reads.n())
		}
		for range meanwhile {
			if got := <-out; !slices.Equal(got, want) {
				t.Errorf("meanwhile CodexUsed %v, want the list as it was, %v", got, want)
			}
		}
		close(hold)
		for range n - meanwhile {
			<-out
		}
		if got := <-first; !slices.Equal(got, []string{"p/b", "p/a"}) {
			t.Errorf("read again: CodexUsed %v, want p/b first now", got)
		}
		if got := reads.last(); got != 601-logBlockRows {
			t.Errorf("the read again was given %d calls, want the last block's %d", got, 601-logBlockRows)
		}
	})
}

// A model first used while the log is being read is in the list the next
// call has, and one not used for 30 days leaves it, though the calls
// counted before aren't read again.
func TestCodexUsedKeepsUp(t *testing.T) {
	pageHome(t)
	reads := countLogReads(t)
	synctest.Test(t, func(t *testing.T) {
		now := time.Now()
		writeCalls(t, append(usedCallsOf(1, "p/old", now.Add(-29*24*time.Hour)), usedCallsOf(599, "p/a", now.Add(-time.Minute))...)...)
		reads.then(func(n int) {
			if n == 1 {
				Append(usedCallsOf(1, "p/new", now)[0])
			}
		})
		if got := CodexUsed(); !slices.Equal(got, []string{"p/a", "p/old"}) {
			t.Errorf("CodexUsed %v, want p/a and p/old", got)
		}
		for range 2 {
			if got := CodexUsed(); !slices.Equal(got, []string{"p/new", "p/a", "p/old"}) {
				t.Errorf("a model used during the read: CodexUsed %v, want p/new first", got)
			}
		}
		if reads.n() != 2 || reads.last() != 601-logBlockRows {
			t.Errorf("%d reads, the last given %d calls, want 2 and %d", reads.n(), reads.last(), 601-logBlockRows)
		}
		time.Sleep(2 * 24 * time.Hour)
		if got := CodexUsed(); !slices.Equal(got, []string{"p/new", "p/a"}) {
			t.Errorf("two days on: CodexUsed %v, want p/old gone", got)
		}
		if reads.last() != 601-logBlockRows {
			t.Errorf("two days on the read was given %d calls, want %d", reads.last(), 601-logBlockRows)
		}
	})
}

// A read that panics leaves nobody waiting for it.
func TestCodexUsedAfterAPanic(t *testing.T) {
	pageHome(t)
	reads := countLogReads(t)
	synctest.Test(t, func(t *testing.T) {
		writeCalls(t, usedCallsOf(1, "p/a", time.Now())...)
		reads.then(func(n int) {
			time.Sleep(time.Second)
			if n == 1 {
				panic("the first read")
			}
		})
		out := make(chan []string, 3)
		for range 3 {
			go func() {
				var got []string
				defer func() { recover(); out <- got }()
				got = CodexUsed()
			}()
		}
		answered := 0
		for range 3 {
			if got := <-out; slices.Equal(got, []string{"p/a"}) {
				answered++
			}
		}
		if answered != 2 || reads.n() != 2 {
			t.Errorf("%d of the other 2 answered after %d reads, want both after 2", answered, reads.n())
		}
	})
}
