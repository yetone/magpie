package gui

import (
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

var busyT0 = time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)

func busyAt(d time.Duration) time.Time { return busyT0.Add(d) }

// stepWant is one step of trayBusyState and what it should answer.
type stepWant struct {
	at     time.Duration
	busy   bool
	reduce bool
	act    busyAct
	wake   time.Duration // -1: no wake asked for
}

func runSteps(t *testing.T, st *trayBusyState, steps []stepWant) {
	t.Helper()
	for i, w := range steps {
		act, wake := st.step(busyAt(w.at), w.busy, w.reduce)
		want := time.Time{}
		if w.wake >= 0 {
			want = busyAt(w.wake)
		}
		if act != w.act || !wake.Equal(want) {
			t.Fatalf("step %d (at %v, busy %v): got %v, wake %v; want %v, wake %v", i, w.at, w.busy, act, wake, w.act, want)
		}
	}
}

// Idle, a request in flight past the debounce, a flap into the held pose,
// and still again once nothing has been in flight for the settle.
func TestTrayBusyIdleActiveIdle(t *testing.T) {
	var st trayBusyState
	runSteps(t, &st, []stepWant{
		{at: 0, busy: false, act: busyNone, wake: -1},
		{at: time.Second, busy: true, act: busyNone, wake: time.Second + busyShowAfter},
		{at: time.Second + busyShowAfter, busy: true, act: busyFlap, wake: -1},
		// hours in flight: nothing more to do, and no wake
		{at: 3 * time.Hour, busy: true, act: busyNone, wake: -1},
		{at: 4 * time.Hour, busy: false, act: busyNone, wake: 4*time.Hour + busySettle},
		{at: 4*time.Hour + busySettle, busy: false, act: busyStill, wake: -1},
		{at: 5 * time.Hour, busy: false, act: busyNone, wake: -1},
	})
}

// A request over before busyShowAfter never shows, and its wake finds
// nothing to do.
func TestTrayBusyShortRequestNeverShows(t *testing.T) {
	var st trayBusyState
	runSteps(t, &st, []stepWant{
		{at: 0, busy: true, act: busyNone, wake: busyShowAfter},
		{at: busyShowAfter - time.Millisecond, busy: false, act: busyNone, wake: -1},
		{at: busyShowAfter, busy: false, act: busyNone, wake: -1},
		// the next one counts from its own start, not the first's
		{at: time.Second, busy: true, act: busyNone, wake: time.Second + busyShowAfter},
	})
}

// A gap between an agent's requests shorter than busySettle keeps the
// held pose: no blink, and no second flap.
func TestTrayBusySettleKeepsThePose(t *testing.T) {
	var st trayBusyState
	runSteps(t, &st, []stepWant{
		{at: 0, busy: true, act: busyNone, wake: busyShowAfter},
		{at: busyShowAfter, busy: true, act: busyFlap, wake: -1},
		{at: time.Minute, busy: false, act: busyNone, wake: time.Minute + busySettle},
		{at: time.Minute + busySettle - time.Millisecond, busy: true, act: busyNone, wake: -1},
		// the stale wake: in flight again, nothing to do
		{at: time.Minute + busySettle, busy: true, act: busyNone, wake: -1},
		// the settle counts from the last end
		{at: 2 * time.Minute, busy: false, act: busyNone, wake: 2*time.Minute + busySettle},
		{at: 2*time.Minute + busySettle, busy: false, act: busyStill, wake: -1},
	})
}

// Activity soon after the bird went still takes the held pose without a
// flap; after busyFlapRest it flaps again.
func TestTrayBusyFlapsOnlyAfterRest(t *testing.T) {
	var st trayBusyState
	still := busyShowAfter + busySettle
	runSteps(t, &st, []stepWant{
		{at: 0, busy: true, act: busyNone, wake: busyShowAfter},
		{at: busyShowAfter, busy: true, act: busyFlap, wake: -1},
		{at: busyShowAfter, busy: false, act: busyNone, wake: still},
		{at: still, busy: false, act: busyStill, wake: -1},
		{at: still + 5*time.Second, busy: true, act: busyNone, wake: still + 5*time.Second + busyShowAfter},
		{at: still + 5*time.Second + busyShowAfter, busy: true, act: busyActive, wake: -1},
		{at: still + 6*time.Second, busy: false, act: busyNone, wake: still + 6*time.Second + busySettle},
		{at: still + 6*time.Second + busySettle, busy: false, act: busyStill, wake: -1},
		{at: still + 6*time.Second + busySettle + busyFlapRest, busy: true, act: busyNone, wake: still + 6*time.Second + busySettle + busyFlapRest + busyShowAfter},
		{at: still + 6*time.Second + busySettle + busyFlapRest + busyShowAfter, busy: true, act: busyFlap, wake: -1},
	})
}

// With Reduce Motion the bird takes the held pose and never flaps.
func TestTrayBusyReduceMotionHoldsStill(t *testing.T) {
	var st trayBusyState
	runSteps(t, &st, []stepWant{
		{at: 0, busy: true, reduce: true, act: busyNone, wake: busyShowAfter},
		{at: busyShowAfter, busy: true, reduce: true, act: busyActive, wake: -1},
		{at: time.Second, busy: false, reduce: true, act: busyNone, wake: time.Second + busySettle},
		{at: time.Second + busySettle, busy: false, reduce: true, act: busyStill, wake: -1},
	})
}

// Settings' choice: on by default on the Mac, off when turned off, and
// never on a tray with no held pose drawn.
func TestTrayBusyOn(t *testing.T) {
	for _, c := range []struct {
		goos string
		off  bool
		want bool
	}{
		{"darwin", false, true},
		{"darwin", true, false},
		{"windows", false, false},
		{"linux", false, false},
	} {
		if got := trayBusyOn(c.goos, settings.Settings{TrayNoActivity: c.off}); got != c.want {
			t.Errorf("trayBusyOn(%s, TrayNoActivity %v) = %v, want %v", c.goos, c.off, got, c.want)
		}
	}
}

// fakeTrayBusy is runTrayBusy's world, with a clock the test moves and timers
// it fires.
type fakeTrayBusy struct {
	now    chan time.Time // the clock, held in a 1-buffer
	busy   chan bool
	reduce bool
	armed  chan time.Duration // each timer runTrayBusy asks for
	fire   chan time.Time     // the timer's channel (one at a time)
	stops  chan struct{}      // each timer cancelled
	acts   chan busyAct
}

func newFakeTrayBusy() *fakeTrayBusy {
	f := &fakeTrayBusy{now: make(chan time.Time, 1), busy: make(chan bool, 1), armed: make(chan time.Duration, 8),
		stops: make(chan struct{}, 64), acts: make(chan busyAct, 8)}
	f.now <- busyT0
	f.busy <- false
	return f
}

func (f *fakeTrayBusy) set(d time.Duration, busy bool) {
	<-f.now
	f.now <- busyAt(d)
	<-f.busy
	f.busy <- busy
}

func (f *fakeTrayBusy) env() busyEnv {
	peek := func() time.Time { v := <-f.now; f.now <- v; return v }
	return busyEnv{
		now: peek,
		timer: func(d time.Duration) (<-chan time.Time, func()) {
			f.fire = make(chan time.Time, 1)
			f.armed <- d
			return f.fire, func() { f.stops <- struct{}{} }
		},
		busy:   func() bool { v := <-f.busy; f.busy <- v; return v },
		reduce: func() bool { return f.reduce },
		act:    func(a busyAct) { f.acts <- a },
	}
}

func busyRecv[T any](t *testing.T, what string, c <-chan T) T {
	t.Helper()
	select {
	case v := <-c:
		return v
	case <-time.After(20 * time.Second):
		t.Fatalf("no %s", what)
	}
	var zero T
	return zero
}

// busyNothing checks nothing arrived on c: runTrayBusy is waiting, so anything it
// would have sent was sent before the call it answered returned.
func busyNothing[T any](t *testing.T, what string, c <-chan T) {
	t.Helper()
	select {
	case v := <-c:
		t.Fatalf("unexpected %s: %v", what, v)
	default:
	}
}

// The driver steps on each edge and each wake it asked for, arms a timer
// only while a step waits on one, and puts a held bird back when stopped.
func TestRunTrayBusyFollowsEdges(t *testing.T) {
	f := newFakeTrayBusy()
	// a cap-0 poke: each send returns once runTrayBusy took it, so what it
	// did before it is done; settle pokes twice, the second a barrier for
	// the first
	poke, stop, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	settle := func() { poke <- struct{}{}; poke <- struct{}{} }
	go func() { defer close(done); runTrayBusy(f.env(), poke, stop) }()

	// idle at start: no act, no timer
	poke <- struct{}{} // the start's look is done once this is taken
	busyNothing(t, "act while idle", f.acts)
	busyNothing(t, "timer while idle", f.armed)

	f.set(time.Second, true)
	poke <- struct{}{}
	if d := busyRecv(t, "the debounce timer", f.armed); d != busyShowAfter {
		t.Fatalf("debounce timer %v, want %v", d, busyShowAfter)
	}
	f.set(time.Second+busyShowAfter, true)
	f.fire <- busyAt(time.Second + busyShowAfter)
	if a := busyRecv(t, "an act", f.acts); a != busyFlap {
		t.Fatalf("act %v, want flap", a)
	}
	settle() // in flight still: nothing, and no timer
	busyNothing(t, "act while held", f.acts)
	busyNothing(t, "timer while held", f.armed)

	f.set(time.Hour, false)
	poke <- struct{}{}
	if d := busyRecv(t, "the settle timer", f.armed); d != busySettle {
		t.Fatalf("settle timer %v, want %v", d, busySettle)
	}
	f.set(time.Hour+busySettle, false)
	f.fire <- busyAt(time.Hour + busySettle)
	if a := busyRecv(t, "an act", f.acts); a != busyStill {
		t.Fatalf("act %v, want still", a)
	}
	settle()
	busyNothing(t, "act once still", f.acts)
	busyNothing(t, "timer once still", f.armed)

	// held when stopped (Settings turned it off): still again
	f.set(2*time.Hour, true)
	f.reduce = true
	poke <- struct{}{}
	busyRecv(t, "the debounce timer", f.armed)
	f.set(2*time.Hour+busyShowAfter, true)
	f.fire <- busyAt(2*time.Hour + busyShowAfter)
	if a := busyRecv(t, "an act", f.acts); a != busyActive {
		t.Fatalf("act %v, want the held pose under Reduce Motion", a)
	}
	close(stop)
	busyRecv(t, "the driver's end", done)
	if a := busyRecv(t, "an act", f.acts); a != busyStill {
		t.Fatalf("act on stop %v, want still", a)
	}
}
