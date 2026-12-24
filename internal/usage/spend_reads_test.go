package usage

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// logReads counts the reads of the usage log.
type logReads struct {
	mu    sync.Mutex
	calls []int // by read, how many calls it was given
	// after runs when the nth read has the log's calls, before its reader
	// answers anyone: a test holds it there, or has another call written
	after func(n int)
}

func countLogReads(t *testing.T) *logReads {
	t.Helper()
	// a read has its scratch let go by one timer, made by the first; made in
	// a bubble, it ends the test binary once a test outside one reads
	lingerScratch()
	reads := &logReads{}
	visit, sum, clock := visitLog, visitSum, logIndexNow
	t.Cleanup(func() { visitLog, visitSum, logIndexNow = visit, sum, clock })
	// the log is written at the disk's time and read at a bubble's: its
	// last change is always long ago
	logIndexNow = func() time.Time { return time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC) }
	count := func(read func(count func(func(Record)) func(Record))) {
		given := 0
		read(func(fn func(Record)) func(Record) {
			return func(r Record) { given++; fn(r) }
		})
		reads.mu.Lock()
		reads.calls = append(reads.calls, given)
		n, after := len(reads.calls), reads.after
		reads.mu.Unlock()
		if after != nil {
			after(n)
		}
	}
	visitLog = func(since time.Time, cur Cursor, reset func(), settled, tail func(Record)) (next Cursor) {
		count(func(c func(func(Record)) func(Record)) { next = visit(since, cur, reset, c(settled), c(tail)) })
		return next
	}
	visitSum = func(since time.Time, cur Cursor, reset func(), settled, tail func(Record)) (next Cursor, err error) {
		count(func(c func(func(Record)) func(Record)) { next, err = sum(since, cur, reset, c(settled), c(tail)) })
		return next, err
	}
	return reads
}

func (r *logReads) n() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.calls)
}

// last is how many calls the last read was given.
func (r *logReads) last() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.calls) == 0 {
		return -1
	}
	return r.calls[len(r.calls)-1]
}

func (r *logReads) then(after func(n int)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.after = after
}

// writeCalls makes a usage log of the calls.
func writeCalls(t *testing.T, calls ...Record) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(Path())
	if err != nil {
		t.Fatal(err)
	}
	enc := json.NewEncoder(f)
	for _, r := range calls {
		if err := enc.Encode(r); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// spendOn is a key of its own on a provider of its own.
type spendOn struct{ provider, key string }

var spendA, spendB = spendOn{"relay", "sk-a"}, spendOn{"other", "sk-b"}

// call is a call that cost usd.
func (o spendOn) call(at time.Time, usd int) Record {
	return Record{Time: at, Agent: "codex", Provider: o.provider, Model: "gpt-9", ProviderKeyID: provider.KeyID(o.key), Input: usd * 1e6, Status: 200}
}

// spendReaders are the sums and lists read from the log for a cap, a
// budget and a typed balance.
var spendReaders = []struct {
	name string
	usd  func(o spendOn, start time.Time) float64
	kept func() int // the answers held
}{
	{"KeySpent", func(o spendOn, start time.Time) float64 { return keyUSD(provider.KeyID(o.key), start) },
		func() int { return len(spendMemo.sums) }},
	{"KeySpends", func(o spendOn, start time.Time) float64 {
		calls, _ := KeySpends(provider.KeyID(o.key), start)
		usd := 0.0
		for _, c := range calls {
			usd += c.USD
		}
		return usd
	}, nil},
	{"ProviderUsed", func(o spendOn, start time.Time) float64 {
		use, _ := ProviderUsed(o.provider, start, time.Time{})
		return use.USD
	}, func() int { return len(providerSpendMemo.sums) }},
	{"ModelUsed", func(o spendOn, start time.Time) float64 {
		use, _ := ModelUsed(o.provider, "gpt-9", start, time.Time{})
		return float64(use.Input) / 1e6
	}, func() int { return len(modelSpendMemo.sums) }},
}

func spendBubble(t *testing.T, test func(t *testing.T, usd func(spendOn, time.Time) float64, kept func() int, reads *logReads)) {
	for _, r := range spendReaders {
		t.Run(r.name, func(t *testing.T) {
			spendHome(t)
			forgetProviderSpend()
			t.Cleanup(forgetProviderSpend)
			s := settings.Load()
			s.ModelPrices["other/gpt-9"] = s.ModelPrices["relay/gpt-9"]
			if err := settings.Save(s); err != nil {
				t.Fatal(err)
			}
			reads := countLogReads(t)
			synctest.Test(t, func(t *testing.T) { test(t, r.usd, r.kept, reads) })
		})
	}
}

// Requests that ask at once what a key or a provider spent, with nothing
// kept, read the log once for it; another's is read alongside. A call
// written meanwhile is counted once for each of them, and reading it
// takes the log's last block, not every call again (#9343, #11204).
func TestSpendColdReaders(t *testing.T) {
	spendBubble(t, func(t *testing.T, usd func(spendOn, time.Time) float64, _ func() int, reads *logReads) {
		now := time.Now()
		start := now.Add(-time.Hour)
		calls := []Record{spendB.call(now.Add(-2*time.Minute), 2)}
		for range 599 {
			calls = append(calls, spendA.call(now.Add(-time.Minute), 1))
		}
		writeCalls(t, calls...)
		release := make(chan struct{})
		reads.then(func(int) { <-release })
		const n = 6
		a, b := make(chan float64, n), make(chan float64, 1)
		for range n {
			go func() { a <- usd(spendA, start) }()
		}
		go func() { b <- usd(spendB, start) }()
		synctest.Wait()
		if got := reads.n(); got != 2 {
			t.Errorf("%d cold requests for one and 1 for another read the log %d times, want 2", n, got)
		}
		Append(spendA.call(now, 3))
		close(release)
		for range n {
			if got := <-a; got != 602 {
				t.Errorf("spent %v, want 602 with the call written meanwhile", got)
			}
		}
		if got := <-b; got != 2 {
			t.Errorf("the other spent %v, want 2", got)
		}
		if got := reads.n(); got != 3 {
			t.Errorf("%d reads after the call written meanwhile, want 3", got)
		}
		if got := reads.last(); got != 601-logBlockRows {
			t.Errorf("the read again was given %d calls, want the last block's %d", got, 601-logBlockRows)
		}
		if got := usd(spendA, start); got != 602 || reads.n() != 3 {
			t.Errorf("asked again: spent %v after %d reads, want 602 after 3", got, reads.n())
		}
	})
}

// A key in constant use, a call of it written during each read: those who
// ask together have the third read's answer together, which has every call
// written before they asked, and it isn't kept.
func TestSpendReadsWhileCallsKeepComing(t *testing.T) {
	spendBubble(t, func(t *testing.T, usd func(spendOn, time.Time) float64, _ func() int, reads *logReads) {
		now := time.Now()
		start := now.Add(-time.Hour)
		writeCalls(t, spendA.call(now.Add(-time.Minute), 10))
		release := make(chan struct{})
		reads.then(func(int) {
			<-release
			Append(spendA.call(now, 1))
		})
		const n = 6
		a := make(chan float64, n)
		for range n {
			go func() { a <- usd(spendA, start) }()
		}
		synctest.Wait()
		close(release)
		for range n {
			if got := <-a; got != 12 {
				t.Errorf("spent %v, want 12: the third read's", got)
			}
		}
		if got := reads.n(); got != 3 {
			t.Errorf("%d requests at once read the log %d times, want 3", n, got)
		}
		reads.then(nil)
		for range 2 {
			if got := usd(spendA, start); got != 13 || reads.n() != 4 {
				t.Errorf("once the calls stop: spent %v after %d reads, want 13 after 4", got, reads.n())
			}
		}
	})
}

// A request that asks while a read is under way, after a call was written
// that this read missed, isn't given that read's answer: a cap reached by
// the call holds it. The third read is the last for those who waited from
// the start, and one who came during it reads for itself.
func TestSpendAskedAfterACallAReadMissed(t *testing.T) {
	spendBubble(t, func(t *testing.T, usd func(spendOn, time.Time) float64, _ func() int, reads *logReads) {
		now := time.Now()
		start := now.Add(-time.Hour)
		writeCalls(t, spendA.call(now.Add(-time.Minute), 10))
		third, release := make(chan struct{}), make(chan struct{})
		reads.then(func(n int) {
			switch {
			case n < 3:
				Append(spendA.call(now, 1))
			case n == 3:
				close(third)
				<-release
			}
		})
		early, late := make(chan float64, 1), make(chan float64, 1)
		go func() { early <- usd(spendA, start) }()
		<-third
		Append(spendA.call(now, 5))
		go func() { late <- usd(spendA, start) }()
		synctest.Wait()
		close(release)
		if got := <-early; got != 12 {
			t.Errorf("asked before the call: spent %v, want 12", got)
		}
		if got := <-late; got != 17 {
			t.Errorf("asked after the call: spent %v, want 17 with it", got)
		}
	})
}

// A read that ends while Append is at a call, whose line is in the log and
// which no sum has yet, isn't kept: the call was in it and was added once
// more, and a cap held requests that many dollars early for five minutes.
func TestSpendReadWhileACallIsWritten(t *testing.T) {
	spendBubble(t, func(t *testing.T, usd func(spendOn, time.Time) float64, _ func() int, reads *logReads) {
		now := time.Now()
		start := now.Add(-time.Hour)
		r := spendA.call(now, 1)
		// Append's steps, one at a time
		observeLedger(r)
		writeCalls(t, spendA.call(now.Add(-time.Minute), 10), r)
		if got := usd(spendA, start); got != 11 {
			t.Errorf("with the line written: spent %v, want 11", got)
		}
		spentNew(r)
		if got := usd(spendA, start); got != 11 {
			t.Errorf("with the call counted: spent %v, want 11 still", got)
		}
		n := reads.n()
		if got := usd(spendA, start); got != 11 || reads.n() != n {
			t.Errorf("asked again: spent %v after %d more reads, want 11 kept", got, reads.n()-n)
		}
	})
}

// The same whatever the order: with calls written and what was spent asked
// at once, from a cold memo again and again, no answer lacks a call
// written before it was asked, nor has one twice.
func TestSpendNeverBehindTheLog(t *testing.T) {
	for _, r := range spendReaders {
		t.Run(r.name, func(t *testing.T) {
			spendHome(t)
			forgetProviderSpend()
			t.Cleanup(forgetProviderSpend)
			now := time.Now()
			writeCalls(t)
			var begun, written atomic.Int64
			for round := range 20 {
				start := now.Add(-time.Hour - time.Duration(round)*time.Second) // nothing kept from it
				var wg sync.WaitGroup
				for range 3 {
					wg.Go(func() {
						for range 3 {
							begun.Add(1)
							Append(spendA.call(now, 1))
							written.Add(1)
						}
					})
				}
				for range 6 {
					wg.Go(func() {
						for range 3 {
							least := written.Load()
							got := r.usd(spendA, start)
							if most := begun.Load(); got < float64(least) || got > float64(most) {
								t.Errorf("spent %v with %d calls of $1 written before and %d begun by the answer", got, least, most)
							}
						}
					})
				}
				wg.Wait()
			}
			if len(spendMemo.writes)+len(providerSpendMemo.writes)+len(modelSpendMemo.writes) != 0 {
				t.Errorf("calls still being written after the last: %v %v %v", spendMemo.writes, providerSpendMemo.writes, modelSpendMemo.writes)
			}
		})
	}
}

// A key's cap, its typed balance and a grant that expires count from
// starts of their own: the sum of one doesn't push out another's, and one
// no longer asked is let go.
func TestSpendStartsKeptTogether(t *testing.T) {
	spendBubble(t, func(t *testing.T, usd func(spendOn, time.Time) float64, kept func() int, reads *logReads) {
		if kept == nil {
			return // KeySpends keeps one list a key, read from its earliest start
		}
		now := time.Now()
		day, week := now.Add(-24*time.Hour), now.Add(-7*24*time.Hour)
		writeCalls(t, spendA.call(now.Add(-48*time.Hour), 5), spendA.call(now.Add(-time.Hour), 1))
		ask := func() {
			t.Helper()
			for range 3 {
				if d, w := usd(spendA, day), usd(spendA, week); d != 1 || w != 6 {
					t.Fatalf("spent %v in a day and %v in a week, want 1 and 6", d, w)
				}
			}
		}
		if ask(); reads.n() != 2 {
			t.Errorf("two starts asked in turn read the log %d times, want once each", reads.n())
		}
		time.Sleep(spendFresh)
		if ask(); reads.n() != 4 || kept() != 2 {
			t.Errorf("%d reads and %d sums kept once those got old, want 4 and 2", reads.n(), kept())
		}
		time.Sleep(sumKept)
		if usd(spendA, week); kept() != 1 {
			t.Errorf("%d sums kept, want the one asked still", kept())
		}
	})
}

// The same of what other computers spent, read from their synced days.
func TestSharedSpendStartsKeptTogether(t *testing.T) {
	spendHome(t)
	now := time.Now()
	if err := KeepShared(SharedDay{Computer: "a1b2c3d4", Name: "A", Day: now.Format(time.DateOnly), Calls: []SharedCall{
		{Record: spendA.call(now, 4)},
	}}); err != nil {
		t.Fatal(err)
	}
	reads, was := 0, readSharedDay
	t.Cleanup(func() { readSharedDay = was })
	readSharedDay = func(path string) (SharedDay, bool) { reads++; return was(path) }
	for range 3 {
		for _, start := range []time.Time{now.Add(-time.Hour), now.Add(-2 * time.Hour)} {
			if usd, ok := KeySpentShared(provider.KeyID(spendA.key), start); !ok || usd != 4 {
				t.Fatalf("spent %v (%v) elsewhere, want 4", usd, ok)
			}
		}
	}
	if reads != 2 {
		t.Errorf("two starts asked in turn read the synced day %d times, want once each", reads)
	}
}

// A log that can't be read is unknown for all who waited for that read,
// which is never kept; a reader that panicked leaves nobody waiting.
func TestSpendAskThatFails(t *testing.T) {
	reportedHome(t)
	const n = 4
	type answer struct {
		v  int
		ok bool
	}
	run := func(t *testing.T, read func(n int32) (int, error)) (answers []answer, reads int32) {
		var book spendBook
		var begun atomic.Int32
		var kept *int
		ask := spendAsk[int]{
			id: "a", want: "a's", forget: func() { kept = nil },
			hit: func() (int, bool) {
				if kept == nil {
					return 0, false
				}
				return *kept, true
			},
			read: func() (int, error) { return read(begun.Add(1)) },
			keep: func(v int, _ time.Time) { kept = &v },
		}
		out := make(chan answer, n)
		for range n {
			go func() {
				got := answer{-1, false}
				defer func() { recover(); out <- got }()
				v, err := ask.get(&book)
				got = answer{v, err == nil}
			}()
		}
		for range n {
			answers = append(answers, <-out)
		}
		if len(book.loads) != 0 {
			t.Errorf("reads left under way: %v", book.loads)
		}
		slices.SortFunc(answers, func(a, b answer) int { return a.v - b.v })
		return answers, begun.Load()
	}
	synctest.Test(t, func(t *testing.T) {
		got, reads := run(t, func(int32) (int, error) { time.Sleep(time.Second); return 0, errors.New("unreadable") })
		if want := []answer{{}, {}, {}, {}}; !slices.Equal(got, want) || reads != 1 {
			t.Errorf("unreadable: answers %v after %d reads, want %v after 1", got, reads, want)
		}
		got, reads = run(t, func(n int32) (int, error) {
			time.Sleep(time.Second)
			if n == 1 {
				panic("the first read")
			}
			return 7, nil
		})
		if want := []answer{{-1, false}, {7, true}, {7, true}, {7, true}}; !slices.Equal(got, want) || reads != 2 {
			t.Errorf("a panic: answers %v after %d reads, want %v after 2", got, reads, want)
		}
	})
}
