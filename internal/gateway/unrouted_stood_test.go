package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// stoodStillFor makes the first firing of a request's unknown or most
// timer come stall late, as it does after the computer slept or the
// process was given no CPU: nothing runs then, the timer included. The
// channel it answers is closed once that firing has run.
func stoodStillFor(t *testing.T, stall time.Duration) <-chan struct{} {
	t.Helper()
	was := unroutedAfter
	t.Cleanup(func() { unroutedAfter = was })
	var once sync.Once
	ran := make(chan struct{})
	unroutedAfter = func(d time.Duration, f func()) *time.Timer {
		return was(d, func() {
			first := false
			once.Do(func() {
				first = true
				time.Sleep(stall)
			})
			f()
			if first {
				close(ran)
			}
		})
	}
	return ran
}

// stoodStillStall is longer than unroutedLate and than the limits these
// tests set (notCutOffLimit), so a hold that counted it is past them.
const stoodStillStall = 3 * time.Second

// connor_yang on Discord (Windows): held 1m12s before routing, 0.3s of
// it in known waits, its 30s timer fired 42s late: magpie stood still,
// the computer asleep or the app given no CPU, and was answered 504 for
// time it never ran in. Time magpie stood still is not counted toward
// unroutedUnknown: the request is routed once what held it lets go.
func TestUnroutedStoodStillNotCountedUnknown(t *testing.T) {
	unroutedLimits(t, 20*time.Millisecond, time.Hour)
	unknownLimit(t, notCutOffLimit)
	ran := stoodStillFor(t, stoodStillStall)
	s, _ := slowEyed(t, 0)
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	sticks.Lock()
	var once sync.Once
	unlock := func() { once.Do(sticks.Unlock) }
	t.Cleanup(unlock)

	got := posted(srv, strings.NewReader(unroutedHi))
	select {
	case <-ran:
	case r := <-got:
		unlock()
		t.Fatalf("answered %d %q %v before its timer fired", r.code, r.body, r.err)
	case <-time.After(20 * time.Second):
		unlock()
		t.Fatal("the unknown limit's timer never fired")
	}
	unlock()
	r := <-got
	if r.err != nil || r.code != http.StatusOK {
		t.Fatalf("a request held while magpie stood still was answered %d %q %v", r.code, r.body, r.err)
	}
}

// The same for unroutedMost: a request in a known wait that counts
// toward it (an image's description) while magpie stood still is
// routed once the wait ends.
func TestUnroutedStoodStillNotCountedMost(t *testing.T) {
	unroutedLimits(t, 20*time.Millisecond, notCutOffLimit)
	ran := stoodStillFor(t, stoodStillStall)
	s, _ := slowEyed(t, 0)
	release := heldSight(t, s)
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)

	got := posted(srv, strings.NewReader(pastedImage))
	select {
	case <-ran:
	case r := <-got:
		t.Fatalf("answered %d %q %v before its timer fired", r.code, r.body, r.err)
	case <-time.After(20 * time.Second):
		t.Fatal("unroutedMost's timer never fired")
	}
	release("a picture")
	select {
	case r := <-got:
		if r.err != nil || r.code != http.StatusOK {
			t.Fatalf("a request held while magpie stood still was answered %d %q %v", r.code, r.body, r.err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the request was never answered once its description came")
	}
}

// A request still held once the time magpie stood still is left out is
// answered 504 as before, and its report says how long magpie stood
// still, so a reader tells a sleeping computer from magpie's own hold.
func TestUnroutedReportSaysStoodStill(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	unroutedLimits(t, 20*time.Millisecond, time.Hour)
	unknownLimit(t, notCutOffLimit)
	stoodStillFor(t, stoodStillStall)
	s, _ := slowEyed(t, 0)
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	sticks.Lock()
	var once sync.Once
	unlock := func() { once.Do(sticks.Unlock) }
	t.Cleanup(unlock)

	got := posted(srv, strings.NewReader(unroutedHi))
	var r unroutedReply
	select {
	case r = <-got:
	case <-time.After(30 * time.Second):
		unlock()
		t.Fatal("a request held in no known wait after magpie stood still was never answered")
	}
	unlock()
	if r.code != http.StatusGatewayTimeout {
		t.Fatalf("held request answered %d %q %v", r.code, r.body, r.err)
	}
	heldSaved(t, s)
	var name string
	for _, rt := range routesOf(s, "probe/text") {
		if rt.Held != "" {
			name = rt.Held
		}
	}
	text, err := HeldReport(name)
	if err != nil {
		t.Fatal(err)
	}
	line := ""
	for l := range strings.Lines(text) {
		if strings.HasPrefix(l, "stood still: ") {
			line = strings.TrimSpace(l)
		}
	}
	if line == "" || strings.HasSuffix(line, "none") {
		t.Fatalf("the report doesn't say magpie stood still (%q):\n%.1500s", line, text)
	}
	d, err := time.ParseDuration(strings.Fields(strings.TrimPrefix(line, "stood still: "))[0])
	if err != nil || d < stoodStillStall-unroutedStep(unroutedUnknown) || d > stoodStillStall+time.Second {
		t.Fatalf("the report says magpie stood still %q, for a stall of %s", line, stoodStillStall)
	}
}
