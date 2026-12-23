package plugin

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/yetone/magpie/internal/filememo"
)

// heldLooks counts the looks at the plugins, and holds each while hold is
// set: held has a value for each look that got there.
type heldLooks struct {
	n    atomic.Int64
	hold atomic.Pointer[chan struct{}]
	held chan struct{}
}

func countGatewayLooks(t *testing.T) *heldLooks {
	t.Helper()
	l := &heldLooks{held: make(chan struct{}, 100)}
	old := beforeGatewayLook
	beforeGatewayLook = func() {
		l.n.Add(1)
		if c := l.hold.Load(); c != nil {
			l.held <- struct{}{}
			<-*c
		}
	}
	t.Cleanup(func() { beforeGatewayLook = old })
	return l
}

// holdNext has the looks from now on wait for the func it gives.
func (l *heldLooks) holdNext() (letGo func()) {
	c := make(chan struct{})
	l.hold.Store(&c)
	return sync.OnceFunc(func() { l.hold.Store(nil); close(c) })
}

// noHurry has a look last an hour, and be gone by for one more while the
// next is made: a slow machine doesn't decide who looks.
func noHurry(t *testing.T) {
	t.Helper()
	f, l := lookFor, lookLate
	lookFor, lookLate = time.Hour, time.Hour
	t.Cleanup(func() { lookFor, lookLate = f, l })
}

// lookDue has the last look's second be up, past ago.
func lookDue(t *testing.T, past time.Duration) {
	t.Helper()
	c := *hasGateway.Load()
	c.until = time.Now().Add(-past).UnixNano()
	hasGateway.Store(&c)
}

const inFlight = 11

// askTogether has inFlight requests ask HasGateway, and gives how many
// said yes once all have.
func askTogether() (wait func() int64) {
	var yes atomic.Int64
	var wg sync.WaitGroup
	for range inFlight {
		wg.Go(func() {
			if HasGateway() {
				yes.Add(1)
			}
		})
	}
	return func() int64 { wg.Wait(); return yes.Load() }
}

// TestRequestsShareALookAtThePlugins: the requests in flight when a look
// at the plugins is due make one between them, not one each (#11204).
func TestRequestsShareALookAtThePlugins(t *testing.T) {
	sandbox(t)
	gatewayFixture(t, `export function onRequest(body){return body}`)
	synctest.Test(t, requestsShareALook)
}

func requestsShareALook(t *testing.T) {
	noHurry(t)
	looks := countGatewayLooks(t)

	// nothing known yet: they all wait for the one look
	lookAgain()
	letGo := looks.holdNext()
	defer letGo()
	wait := askTogether()
	synctest.Wait() // each looks or waits for the look
	letGo()
	if yes := wait(); yes != inFlight {
		t.Fatalf("%d of %d requests found the plugin's hooks", yes, inFlight)
	}
	if n := looks.n.Load(); n != 1 {
		t.Fatalf("%d looks at the plugins for %d requests at once, want 1", n, inFlight)
	}

	// its second is up: one looks, and the others are answered meanwhile
	lookDue(t, 0)
	letGo = looks.holdNext()
	defer letGo()
	looker := make(chan bool, 1)
	go func() { looker <- HasGateway() }()
	synctest.Wait() // its look is held
	answered := make(chan int64, 1)
	go func() { answered <- askTogether()() }()
	synctest.Wait() // each has its answer, looks, or waits for the look
	if n := looks.n.Load(); n != 2 {
		t.Fatalf("%d looks at the plugins with one under way, want 2", n)
	}
	select {
	case yes := <-answered:
		if yes != inFlight {
			t.Fatalf("%d of %d requests found the plugin's hooks", yes, inFlight)
		}
	default:
		t.Fatal("a request waited for another's look, with an answer to go by")
	}
	letGo()
	if !<-looker {
		t.Fatal("the request that looked found no hooks")
	}
	if n := looks.n.Load(); n != 2 {
		t.Fatalf("%d looks at the plugins, want 2: one more for %d requests", n, inFlight+1)
	}
}

// TestOldLookAtThePluginsIsWaitedPast: an answer lookLate past its second
// isn't gone by while the next look is made: another program changed the
// list since, and every request goes by that.
func TestOldLookAtThePluginsIsWaitedPast(t *testing.T) {
	sandbox(t)
	dir := gatewayFixture(t, `export function onRequest(body){return body}`)
	if !HasGateway() {
		t.Fatal("a plugin with hooks has no gateway")
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"name":"x"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, oldLookIsWaitedPast)
}

func oldLookIsWaitedPast(t *testing.T) {
	noHurry(t)
	looks := countGatewayLooks(t)
	lookDue(t, lookLate+time.Second)
	letGo := looks.holdNext()
	defer letGo()
	wait := askTogether()
	synctest.Wait() // each has its answer, or waits for the look
	letGo()
	if yes := wait(); yes != 0 {
		t.Fatalf("%d of %d requests went by a look %v past its second", yes, inFlight, lookLate+time.Second)
	}
	if n := looks.n.Load(); n != 1 {
		t.Fatalf("%d looks at the plugins, want 1", n)
	}
}

// TestLookAtThePluginsBeforeAChange: a look begun before magpie changed a
// plugin answers no request that comes after the change, and isn't kept.
func TestLookAtThePluginsBeforeAChange(t *testing.T) {
	sandbox(t)
	gatewayFixture(t, `export function onRequest(body){return body}`)
	if !HasGateway() {
		t.Fatal("a plugin with hooks has no gateway")
	}
	spec := Load().Plugins[0].Spec
	noHurry(t)
	looks := countGatewayLooks(t)
	lookDue(t, 0)
	letGo := looks.holdNext()
	defer letGo()
	old := make(chan bool, 1)
	go func() { old <- HasGateway() }()
	<-looks.held
	looks.hold.Store(nil) // that one alone
	if err := SetOff(spec, true); err != nil {
		t.Fatal(err)
	}
	if HasGateway() {
		t.Fatal("a plugin turned off still has its hooks asked, by a look from before")
	}
	letGo()
	<-old
	n := looks.n.Load()
	if HasGateway() {
		t.Fatal("the look from before the plugin was turned off was kept")
	}
	if looks.n.Load() != n {
		t.Fatal("the look from before the change threw the one after it away")
	}
}

// TestLookThatPanickedIsMadeAgain: the requests waiting for a look that
// panicked make one of their own.
func TestLookThatPanickedIsMadeAgain(t *testing.T) {
	sandbox(t)
	gatewayFixture(t, `export function onRequest(body){return body}`)
	lookAgain()
	old := beforeGatewayLook
	defer func() { beforeGatewayLook = old }()
	in, letGo := make(chan struct{}), make(chan struct{})
	var once atomic.Bool
	beforeGatewayLook = func() {
		if once.CompareAndSwap(false, true) {
			close(in)
			<-letGo
			panic("the look broke")
		}
	}
	broke := make(chan any, 1)
	go func() {
		defer func() { broke <- recover() }()
		HasGateway()
	}()
	<-in
	wait := askTogether()
	close(letGo)
	if yes := wait(); yes != inFlight {
		t.Fatalf("%d of %d requests found the plugin's hooks after a look that panicked", yes, inFlight)
	}
	if <-broke == nil {
		t.Fatal("the look didn't panic")
	}
}

// TestAnotherFileOfMagpiesNeedsNoLookAtThePlugins: magpie writes files of
// its own after most replies (sign-ins, readings), and none of those is a
// plugin's: a request after one goes by the look there is.
func TestAnotherFileOfMagpiesNeedsNoLookAtThePlugins(t *testing.T) {
	sandbox(t)
	noHurry(t)
	gatewayFixture(t, `export function onRequest(body){return body}`)
	lookAgain()
	if !HasGateway() {
		t.Fatal("a plugin with hooks has no gateway")
	}
	looks := countGatewayLooks(t)
	for range 20 {
		filememo.Forget()
		if !HasGateway() {
			t.Fatal("the plugin's hooks are gone")
		}
	}
	if n := looks.n.Load(); n != 0 {
		t.Fatalf("%d looks at the plugins for 20 files of magpie's own, want 0", n)
	}
}
