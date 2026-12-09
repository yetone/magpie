package middleware

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/MoeForge/moejs"
)

// A hook can end just as its time runs out: the timer's func has begun
// and not yet taken the lock. Stop doesn't wait for it, so it went on to
// find the runtime's next call armed and interrupted that one, which had
// its own time left: it read "took too long" and its input went on as it
// was (#3742). Here the timer's func is held at that moment while the
// next call arms, and the next call must run.
func TestLateInterruptSparesTheNextCall(t *testing.T) {
	e := file(t, `export function onRequest(body) { body.ran = true; return body; }`)
	use(t, e)
	synctest.Test(t, func(t *testing.T) {
		begun, release := make(chan struct{}), make(chan struct{})
		afterFunc = func(d time.Duration, f func()) *time.Timer {
			return time.AfterFunc(d, func() {
				close(begun)
				<-release
				f()
			})
		}
		t.Cleanup(func() { afterFunc = time.AfterFunc })
		m := current().list[0]
		in, err := m.newInst() // its timer made in the bubble, with afterFunc
		if err != nil {
			t.Fatal(err)
		}
		defer in.timer.Stop()

		// the first call's time runs out as it ends: the timer's func
		// has begun, and is held before it takes the lock
		in.arm(10 * time.Millisecond)
		time.Sleep(10 * time.Millisecond)
		<-begun
		synctest.Wait()

		// the request's goroutine ends that call and arms the next; it
		// is held between arming and calling, where the late interrupt
		// would land
		step := make(chan struct{})
		type result struct {
			v   moejs.Value
			err error
		}
		got := make(chan result, 1)
		go func() {
			in.disarm()
			in.arm(time.Second)
			<-step
			arg, err := in.rt.ParseJSON([]byte(`{}`))
			if err != nil {
				got <- result{err: err}
				return
			}
			v, err := in.rt.Call(in.m.onReq, arg)
			if in.disarm() {
				err = errTimeout
			}
			got <- result{v, err}
		}()
		synctest.Wait()
		close(release) // the timer's func goes on
		synctest.Wait()
		close(step)
		r := <-got
		if r.err != nil {
			t.Fatalf("the next call, with a second of its own, was stopped: %v", r.err)
		}
		if !strings.Contains(in.text(r.v), `"ran"`) {
			t.Fatalf("the next call didn't run its hook: %s", in.text(r.v))
		}
	})
}

// The everyday case stays: a hook that outstays its limit is stopped,
// reads "took too long", and the next request runs it.
func TestLimitStopsAHookStillRunning(t *testing.T) {
	e := file(t, `
export function onRequest(body) { if (body.spin) for (;;) {} body.ran = true; return body; }`)
	use(t, e)
	was := requestLimit
	t.Cleanup(func() { requestLimit = was })
	requestLimit = 50 * time.Millisecond
	r := Begin(info())
	if body, _ := r.Request([]byte(`{"spin":true}`)); strings.Contains(string(body), `"ran"`) {
		t.Fatalf("the call that runs out: %s", body)
	}
	r.End()
	st := States()[e.Spec]
	if st.Failures != 1 || !strings.Contains(st.Last, "too long") {
		t.Fatalf("state %+v", st)
	}
	requestLimit = was
	r = Begin(info())
	defer r.End()
	if body, _ := r.Request([]byte(`{}`)); !strings.Contains(string(body), `"ran"`) {
		t.Fatalf("the call after: %s", body)
	}
}
