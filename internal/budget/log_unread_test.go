package budget

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// logBreaks are the ways the usage log is there and can't be read whole;
// each is given back what puts it right, and the file at fault.
var logBreaks = []struct {
	name string
	do   func(t *testing.T) (file string, mend func())
}{
	{"usage.jsonl can't be opened", func(t *testing.T) (string, func()) {
		if runtime.GOOS == "windows" {
			t.Skip("a file's mode doesn't keep its owner out on Windows")
		}
		if os.Geteuid() == 0 {
			t.Skip("root reads a file whatever its mode")
		}
		p := usage.Path()
		chmod := func(mode os.FileMode) {
			if err := os.Chmod(p, mode); err != nil {
				t.Fatal(err)
			}
		}
		chmod(0)
		t.Cleanup(func() { os.Chmod(p, 0o600) })
		return "usage.jsonl", func() { chmod(0o600) }
	}},
	{"an archived part isn't readable", func(t *testing.T) (string, func()) {
		name := "usage-000001.jsonl.gz"
		p := partPath(name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("not gzip"), 0o600); err != nil {
			t.Fatal(err)
		}
		return name, func() {
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
		}
	}},
}

// partPath is where the log's archived part name is.
func partPath(name string) string {
	return filepath.Join(filepath.Dir(usage.Path()), "usage-archive", name)
}

// eachKeyCap runs test for a gateway key with a cap of each kind, on the
// whole key and on a model: 1000 tokens, or the $1 they cost at
// $1000 a million, with each of logBreaks. used sends the key's calls.
func eachKeyCap(t *testing.T, test func(t *testing.T, who access.Identity, used func(tokens int), broken func(t *testing.T) (string, func()))) {
	for _, l := range []struct {
		name  string
		limit access.Limit
	}{
		{"tokens", access.Limit{Period: "day", Tokens: 1000}},
		{"cost", access.Limit{Period: "day", Cost: 1}},
		{"tokens of a model", access.Limit{Period: "day", Tokens: 1000, Models: []string{"plan/m1"}}},
		{"cost of a model", access.Limit{Period: "day", Cost: 1, Models: []string{"plan/m1"}}},
	} {
		for _, b := range logBreaks {
			t.Run(l.name+"/"+b.name, func(t *testing.T) {
				who := scopedKey(t, l.limit)
				dear, zero := 1000.0, 0.0
				if err := settings.Save(settings.Settings{ModelPrices: map[string]settings.ModelPrice{
					"plan/m1": {Input: &dear, Output: &zero, CacheRead: &zero, CacheWrite: &zero},
				}}); err != nil {
					t.Fatal(err)
				}
				test(t, who, func(tokens int) {
					Append(usage.Record{Time: time.Now(), Provider: "plan", Model: "m1", Input: tokens, Status: 200, CallerKeyID: who.KeyID})
				}, b.do)
			})
		}
	}
}

// asked is what a request of who's for plan/m1 is told at at, nil when it
// is let in.
func asked(who access.Identity, at time.Time) *Refusal {
	release, refused := Reserve(who, -1, "plan/m1", at)
	if refused == nil {
		release()
	}
	return refused
}

// While the usage log can't be read, a gateway key's cap is held to what
// was last read of it whole and the calls since: under it the key goes on,
// at it the key is refused as one that used it up (#11204).
func TestKeyCapWhileTheLogCantBeRead(t *testing.T) {
	eachKeyCap(t, func(t *testing.T, who access.Identity, used func(int), broken func(*testing.T) (string, func())) {
		used(400)
		if r := asked(who, time.Now()); r != nil {
			t.Fatal("under its cap:", r)
		}
		_, mend := broken(t)
		if r := asked(who, time.Now()); r != nil {
			t.Fatal("under its cap, the log broken since:", r)
		}
		used(400)
		if r := asked(who, time.Now()); r != nil {
			t.Fatal("800 of 1000 used, the log broken:", r)
		}
		used(400)
		if r := asked(who, time.Now()); r == nil || !r.Spent || r.Unread != "" || strings.Contains(r.Error(), "can't") {
			t.Fatalf("1200 of 1000 used, the log broken: %+v", r)
		}
		if st := All(access.Key{ID: who.KeyID, Limit: who.Limit, More: who.More}, time.Now()); len(st) != 1 || st[0].Unread != "" || !st[0].Spent {
			t.Errorf("its status %+v, want it used up", st)
		}
		mend()
		Forget() // a restart
		if r := asked(who, time.Now()); r == nil || !r.Spent {
			t.Fatalf("1200 of 1000 used, the log put right: %+v", r)
		}
	})
}

// One with no such sum, magpie having started with the log as it is, is
// refused, told that the log can't be read, not that the key used anything
// up; its owner's status has which file it is. It is asked again in a
// minute, and let in once the log is put right. A key with no cap goes on.
func TestKeyCapWithTheLogUnreadableFromTheStart(t *testing.T) {
	eachKeyCap(t, func(t *testing.T, who access.Identity, used func(int), broken func(*testing.T) (string, func())) {
		used(400)
		file, mend := broken(t)
		now := time.Now()
		r := asked(who, now)
		if r == nil || r.Spent || !strings.Contains(r.Error(), "can't check") || !strings.Contains(r.Error(), "can't be read") || strings.Contains(r.Error(), "has used") {
			t.Fatalf("a cap that can't be checked: %+v", r)
		}
		// the key's holder may be someone else: not where the log is
		if dir := filepath.Dir(usage.Path()); strings.Contains(r.Error(), file) || strings.Contains(r.Error(), "magpie/") || strings.Contains(r.Error(), dir) {
			t.Errorf("its holder is told where the log is: %s", r.Error())
		}
		if n := r.RetryAfter(now); n != 60 {
			t.Errorf("told to try again in %d s, want 60", n)
		}
		if left := time.Until(r.ResetAt()); left < 50*time.Second || left > 70*time.Second {
			t.Errorf("reset in %s, want a minute", left)
		}
		if st := All(access.Key{ID: who.KeyID, Limit: who.Limit, More: who.More}, now); len(st) != 1 || !strings.Contains(st[0].Unread, file) || st[0].Spent ||
			st[0].UnreadFile == nil || filepath.Base(st[0].UnreadFile.File) != file || st[0].UnreadFile.Why == "" || st[0].UnreadFile.Archived != (file != "usage.jsonl") {
			t.Errorf("its status %+v, want one that can't be checked", st)
		}
		free := access.Identity{KeyID: "free", KeyName: "Free"}
		if r := asked(free, now); r != nil {
			t.Error("a key with no cap:", r)
		}
		if len(who.Limit.Models) > 0 {
			release, r := Reserve(who, -1, "plan/m2", now)
			if r != nil {
				t.Fatal("a model its cap isn't of:", r)
			}
			release()
			if sp := Spent(who, now); len(sp) != 1 || !strings.Contains(sp[0].Why, "can't check") {
				t.Errorf("held out of a group %+v, want m1's cap that can't be checked", sp)
			}
		}
		mend()
		if r := asked(who, time.Now()); r != nil {
			t.Fatal("put right, 400 of 1000 used:", r)
		}
		used(700)
		if r := asked(who, time.Now()); r == nil || !r.Spent {
			t.Fatalf("1100 of 1000 used: %+v", r)
		}
	})
}

// A new day starts at nothing though the log can't be read, by this
// process's own count from before it began; not when another magpie wrote
// to the log since.
func TestKeyCapOfADayBegunWhileTheLogCantBeRead(t *testing.T) {
	eachKeyCap(t, func(t *testing.T, who access.Identity, used func(int), broken func(*testing.T) (string, func())) {
		used(1200)
		if r := asked(who, time.Now()); r == nil || !r.Spent {
			t.Fatalf("1200 of 1000 used: %+v", r)
		}
		_, reset := access.Window("day", time.Now())
		tomorrow := reset.Add(time.Minute)
		// a part last written in the new day, which may have a call of it
		// (TestKeyCapPastAnOldBrokenPart has one that can't)
		brokenThen := func() (string, func()) {
			file, mend := broken(t)
			if file != "usage.jsonl" {
				if err := os.Chtimes(partPath(file), tomorrow, tomorrow); err != nil {
					t.Fatal(err)
				}
			}
			return file, mend
		}
		file, mend := brokenThen()
		if r := asked(who, tomorrow); r != nil {
			t.Fatal("a new day:", r)
		}
		mend()
		f, err := os.OpenFile(usage.Path(), os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString("{}\n"); err != nil {
			t.Fatal(err)
		}
		f.Close()
		brokenThen()
		if r := asked(who, tomorrow); r == nil || r.Spent || !strings.Contains(r.Unread, file) {
			t.Fatalf("a new day another magpie wrote in: %+v", r)
		}
	})
}

// An archived part broken for good, last written before the day began, has
// no call of it: a daily cap is held to the rest of the log, after a
// restart too. A limit in all, that began before, can't be checked.
func TestKeyCapPastAnOldBrokenPart(t *testing.T) {
	eachKeyCap(t, func(t *testing.T, who access.Identity, used func(int), broken func(*testing.T) (string, func())) {
		used(400)
		file, _ := broken(t)
		if file == "usage.jsonl" {
			t.Skip("it has today's calls")
		}
		old := time.Now().Add(-3 * 24 * time.Hour)
		p := partPath(file)
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
		held := func() []Status {
			return All(access.Key{ID: who.KeyID, Limit: who.Limit, More: who.More}, time.Now())
		}
		Forget()
		if r := asked(who, time.Now()); r != nil {
			t.Fatal("400 of 1000 used:", r)
		}
		if st := held(); len(st) != 1 || st[0].Unread != "" || st[0].UnreadFile != nil || st[0].Spent || st[0].Tokens != 400 {
			t.Errorf("its status %+v, want 400 used", st)
		}
		used(700)
		for _, when := range []string{"since", "after a restart"} {
			if r := asked(who, time.Now()); r == nil || !r.Spent || r.Unread != "" {
				t.Fatalf("%s: 1100 of 1000 used: %+v", when, r)
			}
			if st := held(); len(st) != 1 || st[0].Unread != "" || !st[0].Spent || st[0].Tokens != 1100 {
				t.Errorf("%s: its status %+v, want 1100 used", when, st)
			}
			Forget()
		}

		// written to since the day began, it may have a call of it
		if err := os.Chtimes(p, time.Now(), time.Now()); err != nil {
			t.Fatal(err)
		}
		if r := asked(who, time.Now()); r == nil || r.Spent || !strings.Contains(r.Unread, file) {
			t.Fatalf("a part of today: %+v", r)
		}
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
		if r := asked(who, time.Now()); r == nil || !r.Spent {
			t.Fatalf("put back: %+v", r)
		}

		// in all: from before the part was written, or from the first call on
		for name, since := range map[string]time.Time{"since before the part": old.Add(-time.Hour), "with no start of its own": {}} {
			l := *who.Limit
			l.Period, l.Since = "total", since
			all := who
			all.Limit = &l
			if r := asked(all, time.Now()); r == nil || r.Spent || !strings.Contains(r.Unread, file) {
				t.Errorf("in all, %s: %+v", name, r)
			}
		}
		l := *who.Limit
		l.Period, l.Since = "total", old.Add(time.Hour)
		who.Limit = &l
		if r := asked(who, time.Now()); r == nil || !r.Spent {
			t.Errorf("in all, since after the part: %+v", r)
		}
	})
}
