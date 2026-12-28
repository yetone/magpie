package gui

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

var busyT0 = time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)

func busyAt(d time.Duration) time.Time { return busyT0.Add(d) }

// busyFeed is what step reads: the requests in flight, the gateway's
// output, and Reduce Motion, with how often each of the last two was read.
type busyFeed struct {
	n       int
	tok     int64
	rated   bool
	reduce  bool
	outs    int
	reduces int
}

func (f *busyFeed) out() (int64, bool) { f.outs++; return f.tok, f.rated }
func (f *busyFeed) red() bool          { f.reduces++; return f.reduce }

func (f *busyFeed) step(st *trayBusyState, at time.Duration) (busyDo, time.Time) {
	return st.step(busyAt(at), f.n, f.out, f.red)
}

// beat runs st's wakes from at, as runTrayBusy would, until it asks for
// none or until is passed, and answers what it did and when.
type busyDid struct {
	at time.Duration
	do busyDo
}

func (f *busyFeed) run(t *testing.T, st *trayBusyState, at, until time.Duration) []busyDid {
	t.Helper()
	var did []busyDid
	for at <= until {
		do, next := f.step(st, at)
		if do.act != busyNone {
			did = append(did, busyDid{at, do})
		}
		if next.IsZero() {
			break
		}
		if !next.After(busyAt(at)) {
			t.Fatalf("at %v: a wake not later than now (%v)", at, next.Sub(busyT0))
		}
		at = next.Sub(busyT0)
	}
	return did
}

func newBusyState() *trayBusyState { return &trayBusyState{frames: 12} }

// While a request is in flight past the debounce, the bird beats: frame
// after frame, round and round, for as long as it is in flight. Idle it
// asks for no wake at all.
func TestTrayBusyBeatsWhileInFlight(t *testing.T) {
	st, f := newBusyState(), &busyFeed{}
	if do, wake := f.step(st, 0); do.act != busyNone || !wake.IsZero() {
		t.Fatalf("idle: %v, wake %v; want nothing and no wake", do, wake)
	}
	f.n = 1
	if do, wake := f.step(st, time.Second); do.act != busyNone || !wake.Equal(busyAt(time.Second+busyShowAfter)) {
		t.Fatalf("in flight: %v, wake %v; want the debounce's wake", do, wake)
	}
	did := f.run(t, st, time.Second+busyShowAfter, time.Second+busyShowAfter+10*time.Second)
	if len(did) < 3*12 {
		t.Fatalf("%d frames in 10s in flight, want at least 3 beats of 12", len(did))
	}
	for i, d := range did {
		if d.do.act != busyFrame || d.do.frame != i%12 {
			t.Fatalf("act %d: %+v, want frame %d", i, d.do, i%12)
		}
	}
	// hours on, still beating
	if do, _ := f.step(st, 3*time.Hour); do.act != busyFrame {
		t.Fatalf("3h in flight: %+v, want a frame", do)
	}
}

// A request over before busyShowAfter never shows, and its wake finds
// nothing to do.
func TestTrayBusyShortRequestNeverShows(t *testing.T) {
	st, f := newBusyState(), &busyFeed{n: 1}
	if do, wake := f.step(st, 0); do.act != busyNone || !wake.Equal(busyAt(busyShowAfter)) {
		t.Fatalf("%+v, wake %v", do, wake)
	}
	f.n = 0
	for _, at := range []time.Duration{busyShowAfter - time.Millisecond, busyShowAfter} {
		if do, wake := f.step(st, at); do.act != busyNone || !wake.IsZero() {
			t.Fatalf("at %v: %+v, wake %v; want nothing", at, do, wake)
		}
	}
	// the next one counts from its own start, not the first's
	f.n = 1
	if _, wake := f.step(st, time.Second); !wake.Equal(busyAt(time.Second + busyShowAfter)) {
		t.Fatalf("wake %v, want the second request's own debounce", wake)
	}
}

// frameGaps are the gaps between frames in did, beat by beat: the first
// frame's gap from the one before it.
func frameGap(did []busyDid, i int) time.Duration { return did[i+1].at - did[i].at }

// The beat follows the replies' tokens a second: slow, medium, fast. The
// rate is measured over a second at least, read as a beat starts.
func TestTrayBusyPaceFollowsTheRate(t *testing.T) {
	for _, c := range []struct {
		perSec float64
		want   busyPace
	}{
		{0, paceSlow}, {10, paceSlow}, {paceMediumRate - 1, paceSlow},
		{paceMediumRate, paceMedium}, {80, paceMedium}, {paceFastRate - 1, paceMedium},
		{paceFastRate, paceFast}, {400, paceFast},
	} {
		if got := paceForRate(c.perSec); got != c.want {
			t.Errorf("paceForRate(%v) = %v, want %v", c.perSec, got, c.want)
		}
	}
	if !(busyPaceFrame[paceSlow] > busyPaceFrame[paceMedium] && busyPaceFrame[paceMedium] > busyPaceFrame[paceFast]) {
		t.Fatalf("paces %v don't quicken slow to fast", busyPaceFrame)
	}
	// through step: one request, its reply rated, writing perSec; each beat's
	// frames are as far apart as its pace
	for _, c := range []struct {
		perSec int64
		want   busyPace
	}{{10, paceSlow}, {60, paceMedium}, {500, paceFast}} {
		st, f := newBusyState(), &busyFeed{n: 1, rated: true}
		f.step(st, 0)
		at := busyShowAfter
		var paces []time.Duration
		for range 5 * 12 {
			f.tok = c.perSec * int64(at) / int64(time.Second)
			do, next := f.step(st, at)
			if do.act != busyFrame {
				t.Fatalf("%d/s at %v: %+v, want a frame", c.perSec, at, do)
			}
			if do.frame == 0 {
				paces = append(paces, next.Sub(busyAt(at)))
			}
			at = next.Sub(busyT0)
		}
		// the first beat is before any rate: by the one request, slow
		if paces[0] != busyPaceFrame[paceSlow] {
			t.Fatalf("%d/s: the first beat's frame %v, want slow's %v (by the request count)", c.perSec, paces[0], busyPaceFrame[paceSlow])
		}
		for i, p := range paces[1:] {
			if p != busyPaceFrame[c.want] {
				t.Fatalf("%d/s: beat %d's frame %v, want %v's %v", c.perSec, i+1, p, c.want, busyPaceFrame[c.want])
			}
		}
	}
}

// The fastest pace is the most: no rate or count, however high, beats
// quicker, and the fast beat is still slower than twice a second, so it
// never strobes.
func TestTrayBusyPaceIsClamped(t *testing.T) {
	if got := paceForRate(1e12); got != paceFast {
		t.Fatalf("paceForRate(1e12) = %v, want fast", got)
	}
	if got := paceForCount(1 << 20); got != paceFast {
		t.Fatalf("paceForCount(1<<20) = %v, want fast", got)
	}
	if len(busyPaceFrame) != int(paceFast)+1 {
		t.Fatalf("%d paces, want none beyond fast", len(busyPaceFrame))
	}
	beat := busyPaceFrame[paceFast] * time.Duration(newBusyState().frames)
	if beat < 500*time.Millisecond {
		t.Fatalf("the fast beat takes %v, want 500ms at least", beat)
	}
	// through step: a flood of tokens and requests, every frame at least
	// the fast pace apart
	st, f := newBusyState(), &busyFeed{n: 5000, rated: true}
	f.step(st, 0)
	at := busyShowAfter
	for range 10 * 12 {
		f.tok += 1 << 40
		_, next := f.step(st, at)
		if d := next.Sub(busyAt(at)); d < busyPaceFrame[paceFast] {
			t.Fatalf("at %v a frame for %v, under the fast pace's %v", at, d, busyPaceFrame[paceFast])
		}
		at = next.Sub(busyT0)
	}
}

// Before any reply in flight has a known rate (none written yet, or a
// model with none learned), the pace is by the requests in flight: one
// slow, two or three medium, four or more fast.
func TestTrayBusyPaceFallsBackToTheCount(t *testing.T) {
	for _, c := range []struct {
		n    int
		want busyPace
	}{{1, paceSlow}, {2, paceMedium}, {3, paceMedium}, {4, paceFast}, {40, paceFast}} {
		if got := paceForCount(c.n); got != c.want {
			t.Errorf("paceForCount(%d) = %v, want %v", c.n, got, c.want)
		}
		// tokens that move but aren't rated count for nothing
		st, f := newBusyState(), &busyFeed{n: c.n}
		f.step(st, 0)
		at := busyShowAfter
		for i := range 4 * 12 {
			f.tok = int64(at) // a billion a second, if it counted
			_, next := f.step(st, at)
			if i%12 == 0 {
				if d := next.Sub(busyAt(at)); d != busyPaceFrame[c.want] {
					t.Fatalf("%d in flight, not rated: beat %d's frame %v, want %v's %v", c.n, i/12, d, c.want, busyPaceFrame[c.want])
				}
			}
			at = next.Sub(busyT0)
		}
	}
	// rated once a reply writes: from the count's pace to the rate's
	st, f := newBusyState(), &busyFeed{n: 4}
	f.step(st, 0)
	at := busyShowAfter
	var last time.Duration
	for range 6 * 12 {
		if at > 2*time.Second {
			f.rated = true // a reply's first tokens: 1 a second from here
			f.tok = int64((at - 2*time.Second) / time.Second)
		}
		do, next := f.step(st, at)
		if do.frame == 0 {
			last = next.Sub(busyAt(at))
		}
		at = next.Sub(busyT0)
	}
	if last != busyPaceFrame[paceSlow] {
		t.Fatalf("4 in flight writing 1 token a second: frame %v, want slow's %v", last, busyPaceFrame[paceSlow])
	}
	// the output is read as a beat starts only
	if f.outs > 6+1 {
		t.Fatalf("output read %d times in 6 beats", f.outs)
	}
}

// The bird beats on busySettle after the last request ends, so a gap
// between an agent's steps doesn't stop it; then it finishes its beat on
// the still bird's pose, goes still, and asks for no wake.
func TestTrayBusyLingersThenFinishesTheBeat(t *testing.T) {
	st, f := newBusyState(), &busyFeed{n: 1}
	f.step(st, 0)
	f.run(t, st, busyShowAfter, 10*time.Second)
	// ended at 10s: beating on through the settle
	f.n = 0
	end := 10 * time.Second
	did := f.run(t, st, end, end+time.Minute)
	if len(did) == 0 || did[len(did)-1].do.act != busyStill {
		t.Fatalf("after the last request: %+v, want frames then still", did)
	}
	frames := did[:len(did)-1]
	for _, d := range frames {
		if d.do.act != busyFrame {
			t.Fatalf("%+v before still, want frames only", d)
		}
	}
	still := did[len(did)-1]
	if still.at < end+busySettle {
		t.Fatalf("still at %v, before the settle's end %v", still.at, end+busySettle)
	}
	if still.at > end+busySettle+12*busyPaceFrame[paceSlow] {
		t.Fatalf("still at %v, more than a beat after the settle", still.at)
	}
	if last := frames[len(frames)-1].do.frame; last != 11 {
		t.Fatalf("the last frame before still is %d, want the beat's last (11)", last)
	}
	if do, wake := f.step(st, still.at+time.Hour); do.act != busyNone || !wake.IsZero() {
		t.Fatalf("idle after: %+v, wake %v", do, wake)
	}

	// in flight again inside the settle: the beat goes on, no still
	st, f = newBusyState(), &busyFeed{n: 1}
	f.step(st, 0)
	f.run(t, st, busyShowAfter, 5*time.Second)
	f.n = 0
	did = f.run(t, st, 5*time.Second, 5*time.Second+busySettle-200*time.Millisecond)
	f.n = 1
	did = append(did, f.run(t, st, 5*time.Second+busySettle-100*time.Millisecond, 20*time.Second)...)
	for _, d := range did {
		if d.do.act != busyFrame {
			t.Fatalf("a gap shorter than the settle: %+v, want frames only", d)
		}
	}
}

// With Reduce Motion the bird takes the held pose and never beats: no
// frame, and no wake while requests are in flight. Turned on mid-beat, the
// held pose comes as the next beat would start; turned off, it beats
// again.
func TestTrayBusyReduceMotionHoldsStill(t *testing.T) {
	st, f := newBusyState(), &busyFeed{n: 1, reduce: true}
	f.step(st, 0)
	if do, wake := f.step(st, busyShowAfter); do.act != busyHeld || !wake.IsZero() {
		t.Fatalf("%+v, wake %v; want the held pose and no wake", do, wake)
	}
	if do, wake := f.step(st, time.Hour); do.act != busyNone || !wake.IsZero() {
		t.Fatalf("an hour on: %+v, wake %v; want nothing", do, wake)
	}
	f.n = 0
	if do, wake := f.step(st, 2*time.Hour); do.act != busyNone || !wake.Equal(busyAt(2*time.Hour+busySettle)) {
		t.Fatalf("ended: %+v, wake %v; want the settle's wake", do, wake)
	}
	if do, wake := f.step(st, 2*time.Hour+busySettle); do.act != busyStill || !wake.IsZero() {
		t.Fatalf("settled: %+v, wake %v; want still", do, wake)
	}

	// turned on mid-beat: the beat's frames end, then held
	st, f = newBusyState(), &busyFeed{n: 1}
	f.step(st, 0)
	at := busyShowAfter
	for i := range 5 {
		do, next := f.step(st, at)
		if do.act != busyFrame || do.frame != i {
			t.Fatalf("%+v, want frame %d", do, i)
		}
		at = next.Sub(busyT0)
	}
	f.reduce = true
	reads := f.reduces
	did := f.run(t, st, at, at+time.Minute)
	if f.reduces-reads != 1 {
		t.Fatalf("Reduce Motion read %d times in the rest of a beat, want once, as the next starts", f.reduces-reads)
	}
	if len(did) != 12-5+1 || did[len(did)-1].do.act != busyHeld {
		t.Fatalf("turned on mid-beat: %+v, want frames 5 to 11, then held", did)
	}
	// turned off: beating again from the next look
	f.reduce = false
	if do, _ := f.step(st, at+2*time.Minute); do.act != busyFrame || do.frame != 0 {
		t.Fatalf("turned off: %+v, want the beat from frame 0", do)
	}
}

// With a second screen, where each image set costs AppKit another drawing
// (huipeng on Discord), a beat shows every other frame for twice as long: as
// long a beat, from the still bird's pose, half the images. The screens are
// read as a beat starts.
func TestTrayBusySkipsFramesOnMoreScreens(t *testing.T) {
	for _, c := range []struct {
		n    int
		pace busyPace
	}{{1, paceSlow}, {2, paceMedium}, {paceFastCount, paceFast}} {
		screens, reads := 1, 0
		st := newBusyState()
		st.screens = func() int { reads++; return screens }
		f := &busyFeed{n: c.n}
		f.step(st, 0)
		each := busyPaceFrame[c.pace]
		beat := 12 * each
		start := busyShowAfter

		// one screen: every frame
		did := f.run(t, st, start, start+beat-time.Millisecond)
		if len(did) != 12 || reads != 1 {
			t.Fatalf("%d in flight, one screen: %d frames, the screens read %d times; want 12 and once", c.n, len(did), reads)
		}
		// a second one plugged in: from the next beat, every other frame
		screens = 2
		start += beat
		did = f.run(t, st, start, start+2*beat-time.Millisecond)
		if len(did) != 12 || reads != 3 {
			t.Fatalf("%d in flight, two screens: %d frames in two beats, the screens read %d times; want 12 and 3", c.n, len(did), reads)
		}
		for i, d := range did {
			if want := i * 2 % 12; d.do.act != busyFrame || d.do.frame != want || d.at != start+time.Duration(i)*2*each {
				t.Fatalf("%d in flight, two screens, act %d: %+v, want frame %d at %v", c.n, i, d, want, start+time.Duration(i)*2*each)
			}
		}
		// the last request ends: the beat still finishes on the still bird
		f.n = 0
		start += 2 * beat
		did = f.run(t, st, start, start+busySettle+2*beat)
		if n := len(did); n < 7 || did[n-1].do.act != busyStill || did[n-2].do.frame != 10 {
			t.Fatalf("%d in flight, ended: %+v, want whole beats, then still", c.n, did)
		}
	}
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
	busy   chan int
	reduce bool
	armed  chan time.Duration // each timer runTrayBusy asks for
	fire   chan time.Time     // the timer's channel (one at a time)
	stops  chan struct{}      // each timer cancelled
	acts   chan busyDo
	reads  chan struct{} // each look at the requests in flight
	away   atomic.Bool   // nobody can see the menu bar
	asked  atomic.Int32  // the times that was asked
}

func newFakeTrayBusy() *fakeTrayBusy {
	f := &fakeTrayBusy{now: make(chan time.Time, 1), busy: make(chan int, 1), armed: make(chan time.Duration, 8),
		stops: make(chan struct{}, 4096), acts: make(chan busyDo, 8), reads: make(chan struct{}, 4096)}
	f.now <- busyT0
	f.busy <- 0
	return f
}

func (f *fakeTrayBusy) set(d time.Duration, n int) {
	<-f.now
	f.now <- busyAt(d)
	<-f.busy
	f.busy <- n
}

func (f *fakeTrayBusy) env() busyEnv {
	peek := func() time.Time { v := <-f.now; f.now <- v; return v }
	return busyEnv{
		frames: 12,
		now:    peek,
		timer: func(d time.Duration) (<-chan time.Time, func()) {
			f.fire = make(chan time.Time, 1)
			f.armed <- d
			return f.fire, func() { f.stops <- struct{}{} }
		},
		n:      func() int { v := <-f.busy; f.busy <- v; f.reads <- struct{}{}; return v },
		out:    func() (int64, bool) { return 0, false },
		reduce: func() bool { return f.reduce },
		away:   func() bool { f.asked.Add(1); return f.away.Load() },
		act:    func(d busyDo) { f.acts <- d },
	}
}

// idle waits out the driver's start with nothing in flight: its first look and
// two pokes' looks have each read that. A poke is taken before its look, so
// setting the next count on the poke alone raced that look: it read the new
// one, and armed a timer nobody expected (#11076).
func (f *fakeTrayBusy) idle(t *testing.T, poke chan<- struct{}) {
	t.Helper()
	poke <- struct{}{}
	poke <- struct{}{} // the looks before this one are done, acts and timers too
	for range 3 {
		busyRecv(t, "a look while idle", f.reads)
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
// only while a step waits on one (the debounce, each frame of the beat),
// none idle, and puts a beating bird back still when stopped.
func TestRunTrayBusyFollowsEdges(t *testing.T) {
	f := newFakeTrayBusy()
	// a cap-0 poke: each send returns once runTrayBusy took it, so what it
	// did before it is done; settle pokes twice, the second a barrier for
	// the first
	poke, stop, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	settle := func() { poke <- struct{}{}; poke <- struct{}{} }
	go func() { defer close(done); runTrayBusy(f.env(), poke, stop) }()

	// idle at start: no act, no timer
	f.idle(t, poke)
	busyNothing(t, "act while idle", f.acts)
	busyNothing(t, "timer while idle", f.armed)

	f.set(time.Second, 1)
	poke <- struct{}{}
	if d := busyRecv(t, "the debounce timer", f.armed); d != busyShowAfter {
		t.Fatalf("debounce timer %v, want %v", d, busyShowAfter)
	}
	// the beat: a frame, and a timer for the next, each wake
	at := time.Second + busyShowAfter
	for i := range 14 {
		f.set(at, 1)
		f.fire <- busyAt(at)
		if d := busyRecv(t, "a frame", f.acts); d.act != busyFrame || d.frame != i%12 {
			t.Fatalf("act %+v, want frame %d", d, i%12)
		}
		d := busyRecv(t, "the next frame's timer", f.armed)
		if d != busyPaceFrame[paceSlow] {
			t.Fatalf("frame timer %v, want slow's %v", d, busyPaceFrame[paceSlow])
		}
		at += d
	}
	// an edge between two frames: no frame early, the same frame's wake
	f.set(at-time.Millisecond, 2)
	settle()
	busyNothing(t, "act on an edge between frames", f.acts)
	for range 2 {
		if d := busyRecv(t, "the frame's timer again", f.armed); d != time.Millisecond {
			t.Fatalf("timer %v after an edge, want the rest of the frame's 1ms", d)
		}
	}

	// stopped mid-beat (Settings turned it off): still again, no timer left
	close(stop)
	busyRecv(t, "the driver's end", done)
	if a := busyRecv(t, "an act", f.acts); a.act != busyStill {
		t.Fatalf("act on stop %+v, want still", a)
	}
	busyNothing(t, "timer after stop", f.armed)
}

// While nobody can see the menu bar (the screen locked, the display asleep)
// the bird stops as if the requests had ended, however many are in flight,
// and looks again every busyAwayEvery; seen again, it beats. Nobody is asked
// with nothing in flight, nor more often than that with something.
func TestRunTrayBusyStillWhileAway(t *testing.T) {
	f := newFakeTrayBusy()
	poke, stop, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() { defer close(done); runTrayBusy(f.env(), poke, stop) }()
	defer func() { close(stop); <-done }()

	f.idle(t, poke)
	if n := f.asked.Load(); n != 0 {
		t.Fatalf("asked %d times whether anybody is there with nothing in flight, want none", n)
	}
	at := time.Second
	f.set(at, 1)
	poke <- struct{}{}
	// next fires the timer armed and says what the bird did, if anything
	next := func() (did busyDo) {
		at += busyRecv(t, "a timer", f.armed)
		f.set(at, 1)
		f.fire <- busyAt(at)
		// its look arms last: what it did is there to read. Poked before
		// that, the driver had the wake and the poke both ready, and taking
		// the poke first let go of the timer that had fired (#11722)
		busyRecv(t, "the wake's timer", f.armed)
		select {
		case did = <-f.acts:
		default:
		}
		poke <- struct{}{} // an edge arms again, for the next
		return did
	}
	for i := range 5 {
		if did := next(); did.act != busyFrame || did.frame != i {
			t.Fatalf("beating: %+v, want frame %d", did, i)
		}
	}

	f.away.Store(true)
	left := at
	for did := next(); did.act != busyStill; did = next() {
		if did.act != busyFrame && did.act != busyNone || at > left+busyAwayEvery+busySettle+2*12*busyPaceFrame[paceSlow] {
			t.Fatalf("%v after the screen was locked: %+v, want the beat to end", at-left, did)
		}
	}
	// still, with a request in flight for ten minutes
	still, asked := at, f.asked.Load()
	for at < still+10*time.Minute {
		if did := next(); did.act != busyNone {
			t.Fatalf("away: %+v, want nothing", did)
		}
	}
	if n := int(f.asked.Load() - asked); n < 100 || n > int((at-still)/busyAwayEvery)+1 {
		t.Fatalf("asked %d times in %v, want every %v", n, at-still, busyAwayEvery)
	}

	f.away.Store(false)
	back := at
	did := next()
	for ; did.act == busyNone; did = next() {
		if at > back+busyAwayEvery+busyShowAfter {
			t.Fatalf("still %v after the screen was unlocked, want the beat", at-back)
		}
	}
	if did.act != busyFrame || did.frame != 0 {
		t.Fatalf("back: %+v, want the beat from frame 0", did)
	}
}
