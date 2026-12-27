package usage

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// logBreaks are the ways the log is there and can't be read whole: each
// breaks it and is given back what puts it right, and the file at fault.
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
		p := Path()
		// A Linux before 6.13 stamps a change with its tick, up to 10 ms: a
		// file shut and opened again within one looks untouched, and what
		// couldn't be read of it stands for a while (logFaultNow).
		stamp := func() string {
			info, err := os.Stat(p)
			if err != nil {
				t.Fatal(err)
			}
			return logChangeStamp(info)
		}
		chmod := func(mode os.FileMode) {
			for was := stamp(); ; {
				if err := os.Chmod(p, mode); err != nil {
					t.Fatal(err)
				}
				if now := stamp(); now == "" || now != was {
					return
				}
			}
		}
		chmod(0)
		t.Cleanup(func() { os.Chmod(p, 0o600) })
		return "usage.jsonl", func() { chmod(0o600) }
	}},
	{"an archived part breaks off", func(t *testing.T) (string, func()) {
		_, _, parts := logOnDisk(t)
		if len(parts) != 1 || !strings.HasSuffix(parts[0], ".gz") {
			t.Fatalf("parts %v, want one, gzipped", parts)
		}
		p := filepath.Join(logArchiveDir(Path()), parts[0])
		whole, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		write := func(b []byte) {
			if err := os.WriteFile(p, b, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		write(whole[:len(whole)*2/3])
		return parts[0], func() { write(whole) }
	}},
}

// capSums are the sums a cap is held to: a key's, and a provider's in money
// and in tokens (1M a dollar here).
var capSums = []struct {
	name string
	sum  func(o spendOn, start, reset time.Time) (float64, error)
}{
	{"a key's spend cap", func(o spendOn, start, reset time.Time) (float64, error) {
		return KeySpent(provider.KeyID(o.key), start, reset)
	}},
	{"a provider's budget of money", func(o spendOn, start, reset time.Time) (float64, error) {
		use, err := ProviderUsed(o.provider, start, reset)
		return use.USD, err
	}},
	{"a provider's budget of tokens", func(o spendOn, start, reset time.Time) (float64, error) {
		use, err := ProviderUsed(o.provider, start, reset)
		return float64(use.Tokens(false)) / 1e6, err
	}},
}

// eachCapSum runs test for each of capSums with each of logBreaks, in a
// home whose log has a gzipped part and calls after it: $3 of spendA's in
// the part, $2 after it.
func eachCapSum(t *testing.T, test func(t *testing.T, now time.Time, sum func(o spendOn, start, reset time.Time) (float64, error), broken func() (string, func()))) {
	for _, c := range capSums {
		for _, b := range logBreaks {
			t.Run(c.name+"/"+b.name, func(t *testing.T) {
				capHome(t)
				synctest.Test(t, func(t *testing.T) {
					now := time.Now()
					for range 30 {
						Append(spendB.call(now.Add(-3*time.Minute), 0))
					}
					Append(spendA.call(now.Add(-2*time.Minute), 3))
					rotate(t)
					Append(spendA.call(now.Add(-time.Minute), 2))
					test(t, now, c.sum, func() (string, func()) {
						file, mend := b.do(t)
						forgetLogRead(t)
						return file, mend
					})
				})
			})
		}
	}
}

// capHome is spendHome with another provider priced alike, and a log that
// moves into a part when asked.
func capHome(t *testing.T) {
	t.Helper()
	spendHome(t)
	forgetProviderSpend()
	t.Cleanup(forgetProviderSpend)
	s := settings.Load()
	s.ModelPrices["other/gpt-9"] = s.ModelPrices["relay/gpt-9"]
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	countLogReads(t) // the clock of a log written at the disk's time
	restartLog()
	t.Cleanup(restartLog)
	at, after := logRotateAt, logPackAfter
	// (and gzipped as it does: it is written at the disk's time, long after
	// a bubble's)
	logRotateAt, logPackAfter = 1, -100*365*24*time.Hour
	t.Cleanup(func() { logRotateAt, logPackAfter = at, after })
}

// forgetLogRead drops what was read of the log, in memory and on disk, not
// the sums made of it, and lets those grow old: the next ask reads the log.
func forgetLogRead(t *testing.T) {
	t.Helper()
	restartLog()
	os.Remove(logDiskPath())
	time.Sleep(spendFresh + time.Second)
}

func wantFault(t *testing.T, what string, v float64, err error, file string) {
	t.Helper()
	var f *LogFault
	if !errors.As(err, &f) || filepath.Base(f.File) != file || !strings.Contains(err.Error(), file) || !strings.Contains(err.Error(), "can't be read") || v != 0 {
		t.Errorf("%s: %v, %v; want it unknown, as %s can't be read", what, v, err, file)
	}
}

// While the usage log can't be read, what a cap is held to is the sum last
// read of it whole with the calls sent since, never a smaller one of the
// part that could be read, nor nothing (#11204). One never read is unknown,
// and says which file it is; put right, the log is read again at once.
func TestCapSumWhileTheLogCantBeRead(t *testing.T) {
	eachCapSum(t, func(t *testing.T, now time.Time, sum func(o spendOn, start, reset time.Time) (float64, error), broken func() (string, func())) {
		start := now.Add(-time.Hour)
		want := func(what string, start time.Time, want float64) {
			t.Helper()
			if got, err := sum(spendA, start, time.Time{}); err != nil || got != want {
				t.Errorf("%s: %v, %v; want %v", what, got, err, want)
			}
		}
		want("read whole", start, 5)
		file, mend := broken()
		want("the log broken since", start, 5)
		Append(spendA.call(time.Now(), 4))
		want("a call sent since", start, 9)
		time.Sleep(48 * time.Hour)
		want("two days on", start, 9)

		other := start.Add(-time.Hour)
		v, err := sum(spendA, other, time.Time{})
		wantFault(t, "a start never read", v, err, file)
		v, err = sum(spendB, start, time.Time{})
		wantFault(t, "another never read", v, err, file)

		mend()
		want("put right, the start never read", other, 9)
		want("put right", start, 9)
		if v, err := sum(spendB, start, time.Time{}); err != nil || v != 0 {
			t.Errorf("put right, another: %v, %v; want 0", v, err)
		}
	})
}

// A file held for a moment, as by a backup, is no fault: the log is read
// once more, a moment later.
func TestCapSumReadsTheLogOnceMore(t *testing.T) {
	eachCapSum(t, func(t *testing.T, now time.Time, sum func(o spendOn, start, reset time.Time) (float64, error), broken func() (string, func())) {
		_, mend := broken()
		go func() {
			time.Sleep(logRetryWait / 2)
			mend()
		}()
		if got, err := sum(spendA, now.Add(-time.Hour), time.Time{}); err != nil || got != 5 {
			t.Errorf("%v, %v; want 5", got, err)
		}
	})
}

// A cap's next period begins at nothing, not at the last one's sum. When
// the log can't be read by then, this process's own count from before it
// began is its sum, as long as no one else wrote to the log since.
func TestCapSumOfAPeriodBegunWhileTheLogCantBeRead(t *testing.T) {
	eachCapSum(t, func(t *testing.T, now time.Time, sum func(o spendOn, start, reset time.Time) (float64, error), broken func() (string, func())) {
		day := 24 * time.Hour
		start := now.Add(-time.Hour)
		if got, err := sum(spendA, start, start.Add(day)); err != nil || got != 5 {
			t.Fatalf("today: %v, %v; want 5", got, err)
		}
		file, mend := broken()
		time.Sleep(time.Until(start.Add(day)) + time.Minute)
		next := func() (float64, error) { return sum(spendA, start.Add(day), start.Add(2*day)) }
		if got, err := next(); err != nil || got != 0 {
			t.Errorf("a new day: %v, %v; want 0", got, err)
		}
		Append(spendA.call(time.Now(), 2))
		if got, err := next(); err != nil || got != 2 {
			t.Errorf("a new day's call: %v, %v; want 2", got, err)
		}

		// a call of another magpie's: what the day came to isn't known
		mend()
		line, err := json.Marshal(spendA.call(time.Now(), 7))
		if err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(Path(), os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(append(line, '\n')); err != nil {
			t.Fatal(err)
		}
		f.Close()
		_, mend = broken()
		v, err := next()
		wantFault(t, "a new day another magpie wrote in", v, err, file)
		mend()
		if got, err := next(); err != nil || got != 9 {
			t.Errorf("put right: %v, %v; want 9", got, err)
		}
	})
}

// A last line half written is a call being written now, no fault of the
// log; it counts once it is there. A log not made yet has no call.
func TestCapSumOfALogBeingWritten(t *testing.T) {
	for _, c := range capSums {
		t.Run(c.name, func(t *testing.T) {
			capHome(t)
			synctest.Test(t, func(t *testing.T) {
				now := time.Now()
				start := now.Add(-time.Hour)
				want := func(what string, want float64) {
					t.Helper()
					forgetLogRead(t)
					if got, err := c.sum(spendA, start, time.Time{}); err != nil || got != want {
						t.Errorf("%s: %v, %v; want %v", what, got, err, want)
					}
				}
				want("no log", 0)
				writeCalls(t, spendA.call(now, 3), spendA.call(now, 2))
				b, err := os.ReadFile(Path())
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(Path(), b[:len(b)-20], 0o600); err != nil {
					t.Fatal(err)
				}
				want("the last line half written", 3)
				if err := os.WriteFile(Path(), b, 0o600); err != nil {
					t.Fatal(err)
				}
				want("the last line there", 5)
			})
		})
	}
}

// The log being unreadable is said once, however many requests find it so,
// and once more when it can be read again.
func TestLogFaultIsSaidOnce(t *testing.T) {
	var said bytes.Buffer
	out, flags := log.Writer(), log.Flags()
	log.SetOutput(&said)
	log.SetFlags(0)
	t.Cleanup(func() { log.SetOutput(out); log.SetFlags(flags) })
	for _, b := range logBreaks {
		t.Run(b.name, func(t *testing.T) {
			capHome(t)
			synctest.Test(t, func(t *testing.T) {
				for range 30 {
					Append(spendB.call(time.Now(), 1))
				}
				rotate(t)
				Append(spendB.call(time.Now(), 1))
				said.Reset()
				file, mend := b.do(t)
				forgetLogRead(t)
				for range 20 {
					for _, c := range capSums {
						c.sum(spendA, time.Now().Add(-time.Hour), time.Time{})
					}
					time.Sleep(3 * time.Second)
				}
				mend()
				for _, c := range capSums {
					if _, err := c.sum(spendA, time.Now().Add(-time.Hour), time.Time{}); err != nil {
						t.Error(err)
					}
				}
				lines := strings.Split(strings.TrimSpace(said.String()), "\n")
				if len(lines) != 2 || !strings.Contains(lines[0], file) || !strings.Contains(lines[0], "can't be read") || !strings.Contains(lines[1], "can be read again") {
					t.Errorf("said %q, want the fault once and its end once", lines)
				}
			})
		})
	}
}

// A file of the log is told with the home folder as ~.
func TestLogFaultNamesTheFile(t *testing.T) {
	spendHome(t)
	f := logFaultOf(Path(), &os.PathError{Op: "open", Path: Path(), Err: errors.New("held by another program")})
	want := "the usage log ~" + filepath.FromSlash("/.config/magpie/usage.jsonl") + " can't be read (held by another program)"
	if f.Error() != want {
		t.Errorf("%q, want %q", f, want)
	}
}

// The pages keep the calls read before while the log can't be read, where
// they showed the part of it that could be, or nothing (#11204); it isn't
// read over and over meanwhile, and put right it is read on from there. An
// archived part that breaks off once it was read isn't read again, so calls
// still come, magpie's and those another program writes.
func TestPagesKeepTheLogReadBefore(t *testing.T) {
	for _, b := range logBreaks {
		t.Run(b.name, func(t *testing.T) {
			capHome(t)
			synctest.Test(t, func(t *testing.T) {
				now := time.Now()
				for range 30 {
					Append(spendB.call(now.Add(-3*time.Minute), 0))
				}
				rotate(t)
				Append(spendA.call(now.Add(-time.Minute), 2))
				shown := func(what string, want int) {
					t.Helper()
					n := 0
					Visit(time.Time{}, func(Record) { n++ })
					if n != want {
						t.Errorf("%s: %d calls shown, want %d", what, n, want)
					}
				}
				shown("read whole", 31)
				file, mend := b.do(t)
				shown("the log broken since", 31)
				if _, known := ProviderLastUsed(); known != (LogUnread() == nil) {
					t.Errorf("each provider's last call is told as known: %v, with the log read to %v", known, LogUnread())
				}
				Append(spendA.call(now, 4))
				have, all, unread := 31, 32, "usage.jsonl"
				if file != unread {
					shown("a call magpie sent since", 32)
					line, err := json.Marshal(spendA.call(now, 1))
					if err != nil {
						t.Fatal(err)
					}
					f, err := os.OpenFile(Path(), os.O_APPEND|os.O_WRONLY, 0)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := f.Write(append(line, '\n')); err != nil {
						t.Fatal(err)
					}
					f.Close()
					have, all, unread = 33, 33, ""
				}
				shown("a call sent since", have)
				if f := LogUnread(); (f == nil) != (unread == "") || f != nil && filepath.Base(f.File) != unread {
					t.Errorf("the pages are told %v, want that %q can't be read", f, unread)
				}
				reads := logIndex.reads
				for range 5 {
					shown("asked again", have)
				}
				if n := logIndex.reads - reads; n != 0 {
					t.Errorf("read %d more times for five pages, want none", n)
				}
				time.Sleep(logFaultRest + time.Second)
				shown("a while on", have)
				mend()
				shown("put right", all)
				if f := LogUnread(); f != nil {
					t.Errorf("put right, the pages are told %v", f)
				}
			})
		})
	}
}

// A file another program held for a moment looks the same when it is let
// go: the pages have the log read on a while later all the same.
func TestPagesReadOnFromALogHeldForAMoment(t *testing.T) {
	capHome(t)
	synctest.Test(t, func(t *testing.T) {
		now := time.Now()
		Append(spendA.call(now, 2))
		s := readLogSnapshot()
		logIndex.Lock()
		held := *s
		held.broke, held.again = &LogFault{File: Path(), Err: os.ErrPermission}, time.Now().Add(logFaultRest)
		held.blocks, held.off, held.hash, held.digest = nil, 0, "", nil
		logIndex.snapshot = &held
		logIndex.Unlock()
		n := func() (n int) {
			Visit(time.Time{}, func(Record) { n++ })
			return n
		}
		if got := n(); got != 0 {
			t.Fatalf("%d calls shown at once, want what was read", got)
		}
		time.Sleep(logFaultRest + time.Second)
		if got := n(); got != 1 {
			t.Errorf("%d calls shown a while on, want 1", got)
		}
		if s := readLogSnapshot(); s.broke != nil || !s.complete() {
			t.Errorf("still broken: %v", s.broke)
		}
	})
}

// With nothing read of it since the start, a page has no calls to keep: it
// is told which file couldn't be read, so as not to say there were none.
func TestPagesFirstLookAtALogNotRead(t *testing.T) {
	for _, b := range logBreaks {
		t.Run(b.name, func(t *testing.T) {
			capHome(t)
			synctest.Test(t, func(t *testing.T) {
				now := time.Now()
				for range 30 {
					Append(spendB.call(now.Add(-3*time.Minute), 0))
				}
				rotate(t)
				Append(spendA.call(now.Add(-time.Minute), 2))
				shown := func() (n int) {
					Visit(time.Time{}, func(Record) { n++ })
					return n
				}
				if n, f := shown(), LogUnread(); n != 31 || f != nil {
					t.Fatalf("a log read whole: %d calls, %v", n, f)
				}
				file, mend := b.do(t)
				forgetLogRead(t)
				if n := shown(); n >= 31 {
					t.Fatalf("%d calls shown of a log that can't be read whole", n)
				}
				if f := LogUnread(); f == nil || filepath.Base(f.File) != file {
					t.Errorf("the page is told %v, want that %s can't be read", f, file)
				}
				mend()
				time.Sleep(logFaultRest + time.Second)
				if n, f := shown(), LogUnread(); n != 31 || f != nil {
					t.Errorf("put right: %d calls, %v; want 31 and nothing said", n, f)
				}
			})
		})
	}
}
