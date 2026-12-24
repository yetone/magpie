package usage

import (
	"fmt"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/settings"
)

// passOver waits for the pass under way.
func passOver() {
	repoDays.Lock()
	pass := repoDays.pass
	repoDays.Unlock()
	if pass != nil {
		<-pass.done
	}
}

// restRepoDays waits for the pass under way and lets go of what was read.
func restRepoDays() {
	passOver()
	ForgetOthersRepoUse()
}

// The other computers' calls are summed by repository over the range's
// dates, each computer apart: one with no repository (an older magpie's),
// one refused, one of a repository not named as magpie names them, and one
// whose counted usage was cleared are in none.
func TestOthersUseSummedByRepository(t *testing.T) {
	reportedHome(t)
	restRepoDays()
	t.Cleanup(restRepoDays)
	noon := time.Now().In(sessions.Local())
	noon = time.Date(noon.Year(), noon.Month(), noon.Day(), 12, 0, 0, 0, noon.Location()).AddDate(0, 0, -3)
	date := noon.Format(time.DateOnly)
	call := func(at time.Time, agent, repo string, input int) SharedCall {
		return SharedCall{Record: Record{Time: at, Agent: agent, Session: "s", Provider: "anthropic", Model: "Claude-Opus-5-5", Input: input, Output: 1, Status: 200}, Repo: repo}
	}
	refused, failed := call(noon, "claude", "github.com/acme/app", 1000), call(noon, "claude", "github.com/acme/app", 20)
	refused.Rejected = true
	failed.Status = 529 // the provider's own failure, with what it spent
	const a, b = "aaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbb"
	keep := func(id, name string, at time.Time, calls ...SharedCall) {
		t.Helper()
		if err := KeepShared(SharedDay{Computer: id, Name: name, Day: at.Format(time.DateOnly), Calls: calls}); err != nil {
			t.Fatal(err)
		}
	}
	const app, lib = "github.com/acme/app", "github.com/acme/lib"
	keep(a, "studio", noon,
		call(noon, "claude", app, 100), failed, call(noon, "codex", app, 3),
		call(noon, "claude", lib, 7), call(noon, "claude", "", 1000), refused,
		call(noon, "claude", "/Users/alice/app", 1000), call(noon, "claude", "alice@github.com/acme/app", 1000))
	keep(a, "studio", noon.AddDate(0, 0, -1), call(noon.AddDate(0, 0, -1), "claude", app, 5000))
	keep(b, "laptop", noon, call(noon, "claude", app, 40))

	reads, was := 0, readSharedDay
	readSharedDay = func(p string) (SharedDay, bool) { reads++; return was(p) }
	t.Cleanup(func() { restRepoDays(); readSharedDay = was })
	sums := func(from, to string) (map[string]int, string) {
		t.Helper()
		use, stamp, ok := OthersRepoUse(from, to, time.Minute)
		if !ok {
			t.Fatal("the other computers' days were not read in a minute")
		}
		got := map[string]int{}
		for _, u := range use {
			got[u.Computer[:1]+" "+u.Repo+" "+u.Agent+" "+u.Model] += u.Input
			if !u.Priced || u.Cost <= 0 {
				t.Errorf("%+v has no price", u)
			}
		}
		return got, stamp
	}
	check := func(got, want map[string]int) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("\n got %v\nwant %v", got, want)
		}
	}
	const m = " claude-opus-5-5"
	want := map[string]int{"a " + app + " claude" + m: 120, "a " + app + " codex" + m: 3, "a " + lib + " claude" + m: 7, "b " + app + " claude" + m: 40}
	got, stamp := sums(date, date)
	check(got, want)
	if reads != 2 && reads != 3 { // sharedSources takes files a day or two before
		t.Fatalf("%d reads of the days' files", reads)
	}

	// the same again reads no file, and says nothing changed
	had := reads
	if got, again := sums(date, date); again != stamp || reads != had {
		t.Fatalf("an unchanged range: %d more reads, stamp %q then %q, %v", reads-had, stamp, again, got)
	}
	// every day has the one before too
	all := map[string]int{"a " + app + " claude" + m: 5120, "a " + app + " codex" + m: 3, "a " + lib + " claude" + m: 7, "b " + app + " claude" + m: 40}
	if got, s := sums("", ""); s == stamp {
		t.Fatal("another range has the same stamp")
	} else {
		check(got, all)
	}
	// a day sync brings in anew is read again, that one alone
	had = reads
	keep(b, "laptop", noon, call(noon, "claude", app, 40), call(noon, "claude", lib, 9))
	got, again := sums(date, date)
	want["b "+lib+" claude"+m] = 9
	check(got, want)
	if reads != had+1 || again == stamp {
		t.Fatalf("one day changed: %d reads, stamp %q then %q", reads-had, stamp, again)
	}
	// its computer gone, so are its sums
	for _, k := range SharedKept() {
		if k[0] == 'b' {
			DropShared(b, k[len(b)+1:])
		}
	}
	delete(want, "b "+app+" claude"+m)
	delete(want, "b "+lib+" claude"+m)
	got, _ = sums(date, date)
	check(got, want)
}

// A day that is still being read is not waited for past the wait, and
// nothing is said of the rest: a part would read as the whole. One already
// read is answered from while what prices it is read again behind.
func TestOthersUseNotWaitedForLong(t *testing.T) {
	reportedHome(t)
	restRepoDays()
	at := time.Now().Add(-time.Minute)
	d := SharedDay{Computer: "aaaaaaaaaaaaaaaa", Day: at.Format(time.DateOnly), Calls: []SharedCall{{Record: Record{Time: at, Agent: "claude", Model: "m", Input: 5, Status: 200}, Repo: "github.com/acme/app"}}}
	if err := KeepShared(d); err != nil {
		t.Fatal(err)
	}
	was, hold, started := readSharedDay, make(chan struct{}), make(chan struct{}, 4)
	readSharedDay = func(p string) (SharedDay, bool) {
		started <- struct{}{}
		<-hold
		return was(p)
	}
	open := false
	t.Cleanup(func() {
		if !open {
			close(hold)
		}
		restRepoDays()
		readSharedDay = was
	})
	if use, stamp, ok := OthersRepoUse("", "", time.Millisecond); ok || use != nil || stamp == "" {
		t.Fatalf("a day not read yet: %v %q %v", use, stamp, ok)
	}
	<-started
	close(hold)
	open = true
	use, stamp, ok := OthersRepoUse("", "", time.Minute)
	if !ok || len(use) != 1 || use[0].Input != 5 {
		t.Fatalf("after the read: %+v %v", use, ok)
	}

	// a price set by hand: the sums shown are the old ones, then the new
	hold = make(chan struct{})
	open = false
	for len(started) > 0 {
		<-started
	}
	cfg := settings.Load()
	cfg.ModelPrices = map[string]settings.ModelPrice{"*/m": {Input: new(2.0)}}
	if err := settings.Save(cfg); err != nil {
		t.Fatal(err)
	}
	use, same, ok := OthersRepoUse("", "", 0)
	if !ok || len(use) != 1 || same != stamp {
		t.Fatalf("while read again: %+v, stamp %q then %q, %v", use, stamp, same, ok)
	}
	<-started
	close(hold)
	open = true
	passOver()
	_, now, ok := OthersRepoUse("", "", 0)
	if !ok || now == stamp {
		t.Fatalf("read again at another price, the stamp is still %q (%v)", now, ok)
	}

	// what prices them takes long itself, as after a start: it isn't
	// waited for either, and what was read is shown
	passOver()
	by, holdBy := repoDaysBy, make(chan struct{})
	repoDaysBy = func() string { <-holdBy; return by() }
	use, same, ok = OthersRepoUse("", "", time.Millisecond)
	if !ok || len(use) != 1 || same != now {
		t.Errorf("while the prices are read: %+v, stamp %q then %q, %v", use, now, same, ok)
	}
	ForgetOthersRepoUse()
	if use, _, ok := OthersRepoUse("", "", time.Millisecond); ok || use != nil {
		t.Errorf("nothing read yet, and the prices neither: %v %v", use, ok)
	}
	close(holdBy)
	if use, _, ok := OthersRepoUse("", "", time.Minute); !ok || len(use) != 1 {
		t.Errorf("after the prices were read: %+v %v", use, ok)
	}
	passOver()
	repoDaysBy = by
}
