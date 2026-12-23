package usage

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// partBreaks are the ways an archived part at p is broken for good.
var partBreaks = []struct {
	name string
	do   func(t *testing.T, p string)
}{
	{"it breaks off", func(t *testing.T, p string) {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b[:len(b)*2/3], 0o600); err != nil {
			t.Fatal(err)
		}
	}},
	{"its head is no part's", func(t *testing.T, p string) {
		if err := os.WriteFile(p, []byte("not gzip"), 0o600); err != nil {
			t.Fatal(err)
		}
	}},
	{"it can't be opened", func(t *testing.T, p string) {
		if runtime.GOOS == "windows" {
			t.Skip("a file's mode doesn't keep its owner out on Windows")
		}
		if os.Geteuid() == 0 {
			t.Skip("root reads a file whatever its mode")
		}
		if err := os.Chmod(p, 0); err != nil {
			t.Fatal(err)
		}
	}},
}

// partHome is a log of two parts and usage.jsonl: $100 of spendA's calls
// ten days ago in the first, last written then; $3 two hours ago in the
// second; $2 an hour ago in usage.jsonl.
func partHome(t *testing.T) (now, old time.Time, part func(n int) string) {
	t.Helper()
	now = time.Now()
	old = now.Add(-10 * 24 * time.Hour)
	part = func(n int) string { return logPartPath(Path(), logPartName(n, true)) }
	for range 30 {
		Append(spendB.call(old, 0))
	}
	Append(spendA.call(old, 100))
	rotate(t)
	writtenAt(t, part(1), old)
	Append(spendA.call(now.Add(-2*time.Hour), 3))
	rotate(t)
	Append(spendA.call(now.Add(-time.Hour), 2))
	if _, _, parts := logOnDisk(t); len(parts) != 2 {
		t.Fatalf("parts %v, want two", parts)
	}
	return now, old, part
}

// writtenAt has p last written at at.
func writtenAt(t *testing.T, p string, at time.Time) {
	t.Helper()
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
}

// An archived part broken for good, last written before a cap's period
// began, has no call of it: the cap is held to the calls of the parts after
// it and of usage.jsonl, those made since included. One whose period began
// before that may count some of it, and is unknown, as one in all is.
func TestCapSumPastAnOldBrokenPart(t *testing.T) {
	for _, c := range capSums {
		for _, b := range partBreaks {
			t.Run(c.name+"/"+b.name, func(t *testing.T) {
				capHome(t)
				synctest.Test(t, func(t *testing.T) {
					now, old, part := partHome(t)
					b.do(t, part(1))
					writtenAt(t, part(1), old)
					forgetLogRead(t)
					want := func(what string, start time.Time, want float64) {
						t.Helper()
						if got, err := c.sum(spendA, start, time.Time{}); err != nil || got != want {
							t.Errorf("%s: %v, %v; want %v", what, got, err, want)
						}
					}
					day := now.Add(-12 * time.Hour)
					want("today", day, 5)
					want("a period begun after the last part", now.Add(-90*time.Minute), 2)
					want("a period begun just after the broken part", old.Add(2*logSinceSlack), 5)
					Append(spendA.call(time.Now(), 4))
					want("today, a call later", day, 9)
					time.Sleep(spendFresh + time.Second)
					want("today, read again", day, 9)
					for what, start := range map[string]time.Time{
						"a period the part may have calls of": old.Add(-time.Hour),
						"one begun as it was written":         old.Add(logSinceSlack / 2),
						"in all, counted from the epoch":      time.Unix(0, 0),
						"in all":                              {},
					} {
						v, err := c.sum(spendA, start, time.Time{})
						wantFault(t, what, v, err, filepath.Base(part(1)))
					}

					// moved out of usage-archive, the rest is read without it
					if err := os.Remove(part(1)); err != nil {
						t.Fatal(err)
					}
					want("moved out, in all", time.Unix(0, 0), 9)
				})
			})
		}
	}
}

// With a second part broken, that one is what a period it may have calls of
// is unknown for; one begun since goes on.
func TestCapSumPastTwoBrokenParts(t *testing.T) {
	for _, c := range capSums {
		t.Run(c.name, func(t *testing.T) {
			capHome(t)
			synctest.Test(t, func(t *testing.T) {
				now, old, part := partHome(t)
				for n, at := range map[int]time.Time{1: old, 2: now.Add(-100 * time.Minute)} {
					partBreaks[0].do(t, part(n))
					writtenAt(t, part(n), at)
				}
				forgetLogRead(t)
				for range 2 {
					v, err := c.sum(spendA, now.Add(-12*time.Hour), time.Time{})
					wantFault(t, "a period of the second part", v, err, filepath.Base(part(2)))
					v, err = c.sum(spendA, old.Add(-time.Hour), time.Time{})
					file := filepath.Base(part(2)) // whichever of them is met first
					if err != nil && strings.Contains(err.Error(), filepath.Base(part(1))) {
						file = filepath.Base(part(1))
					}
					wantFault(t, "a period of both", v, err, file)
					if got, err := c.sum(spendA, now.Add(-90*time.Minute), time.Time{}); err != nil || got != 2 {
						t.Errorf("a period begun after both: %v, %v; want 2", got, err)
					}
				}
			})
		})
	}
}

// The log past a broken part is read once for the periods that need it, and
// then only what was written since; one written over is read again.
func TestLogSinceIsReadOn(t *testing.T) {
	capHome(t)
	synctest.Test(t, func(t *testing.T) {
		now, old, part := partHome(t)
		partBreaks[0].do(t, part(1))
		writtenAt(t, part(1), old)
		for range logBlockRows {
			Append(spendA.call(now, 1))
		}
		forgetLogRead(t)
		read := func(start time.Time) *logSnapshot {
			t.Helper()
			s, f := wholeLog(true, start)
			if f != nil {
				t.Fatal(f)
			}
			return s
		}
		sum := func(s *logSnapshot) (n int) {
			visitBlocks(s.blocks, old.Add(time.Hour), func(r Record) { n += r.Input / 1e6 })
			return n
		}
		first := read(now.Add(-12 * time.Hour))
		if got := sum(first); got != logBlockRows+5 {
			t.Fatalf("$%d, want $%d", got, logBlockRows+5)
		}
		if read(now.Add(-time.Hour)) != first || read(now.Add(-12*time.Hour)) != first {
			t.Error("read again for another period, nothing written since")
		}
		Append(spendA.call(now, 7))
		more := read(now.Add(-12 * time.Hour))
		if got := sum(more); got != logBlockRows+12 {
			t.Errorf("a call later: $%d, want $%d", got, logBlockRows+12)
		}
		if more.blocks[0] != first.blocks[0] {
			t.Error("its full block was read again for a call written after it")
		}
		if got := sum(first); got != logBlockRows+5 {
			t.Errorf("what was read before now comes to $%d", got)
		}

		// usage.jsonl written over in place, longer than it was
		f, err := os.Create(Path())
		if err != nil {
			t.Fatal(err)
		}
		enc := json.NewEncoder(f)
		for range 2 * logBlockRows {
			if err := enc.Encode(spendA.call(now, 2)); err != nil {
				t.Fatal(err)
			}
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
		if got := sum(read(now.Add(-12 * time.Hour))); got != 4*logBlockRows+3 {
			t.Errorf("written over: $%d, want $%d", got, 4*logBlockRows+3)
		}
	})
}
