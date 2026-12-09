package middleware

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gwmw"
)

// A hook that takes longer than an idle machine needs is still applied:
// on a busy one it waits for a CPU as well as running, and one cut short
// sent the body as the agent wrote it, past the prompt cache of every
// turn a rewriting middleware had shaped (ZoeCats: plugins failing under
// high CPU, cache hits to 0%). The 400ms and 100ms here stand for a busy
// machine; the limits were 250ms a request and 50ms an event.
func TestSlowHookStillApplied(t *testing.T) {
	e := file(t, `
function work(ms) { const end = Date.now() + ms; while (Date.now() < end) {} }
export function onRequest(body) { work(400); body.trimmed = true; return body; }
export function onProvider(body) { work(400); body.shaped = true; return body; }
export function onEvent(ev) { work(100); ev.masked = true; return ev; }`)
	use(t, e)
	r := Begin(info())
	defer r.End()
	body, rej := r.Request([]byte(`{"messages":[]}`))
	if rej != nil || !strings.Contains(string(body), `"trimmed":true`) {
		t.Fatalf("onRequest at 400ms: %s %v", body, rej)
	}
	if b := r.Tried(body, gwmw.To{ID: "p", Model: "m"}); !strings.Contains(string(b), `"shaped":true`) {
		t.Fatalf("onProvider at 400ms: %s", b)
	}
	rec := httptest.NewRecorder()
	w, done := r.Wrap(rec)
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(200)
	w.Write([]byte("event: a\ndata: {\"n\":1}\n\nevent: b\ndata: {\"n\":2}\n\n"))
	done()
	if got := rec.Body.String(); strings.Count(got, `"masked":true`) != 2 {
		t.Fatalf("onEvent at 100ms: %q", got)
	}
	if st := States()[e.Spec]; st.Failures != 0 {
		t.Fatalf("state %+v", st)
	}
}

// A middleware that runs out of time sits out the rest of its request:
// its later hooks aren't called, so a stuck one costs the request one
// limit, not one a try and one an event, and what they would have had
// goes on as it was. The next request calls it again.
func TestOutOfTimeSitsOutTheRequest(t *testing.T) {
	e := file(t, `
export function onRequest(body) { if (body.spin) for (;;) {} body.req = true; return body; }
export function onProvider(body) { body.prov = true; return body; }
export function onEvent(ev) { ev.seen = true; return ev; }`)
	use(t, e)
	was := requestLimit
	t.Cleanup(func() { requestLimit = was })
	requestLimit = 50 * time.Millisecond

	r := Begin(info())
	in := `{"spin":true}`
	if body, _ := r.Request([]byte(in)); string(body) != in {
		t.Fatalf("the spin: %s", body)
	}
	requestLimit = was
	if b := r.Tried([]byte(in), gwmw.To{ID: "p", Model: "m"}); string(b) != in {
		t.Fatalf("onProvider after running out: %s", b)
	}
	rec := httptest.NewRecorder()
	w, done := r.Wrap(rec)
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(200)
	w.Write([]byte(sse))
	done()
	if got := rec.Body.String(); got != sse {
		t.Fatalf("events after running out: %q", got)
	}
	r.End()
	st := States()[e.Spec]
	if st.Calls != 1 || st.Failures != 1 || !strings.Contains(st.Last, "too long") {
		t.Fatalf("state %+v", st)
	}

	// the next request has it again
	r = Begin(info())
	defer r.End()
	body, _ := r.Request([]byte(`{}`))
	if b := r.Tried(body, gwmw.To{ID: "p", Model: "m"}); !strings.Contains(string(b), `"req":true`) || !strings.Contains(string(b), `"prov":true`) {
		t.Fatalf("the next request: %s", b)
	}
}

// An onEvent stuck on every event is cut once a stream: the other events
// go on as they came, without waiting for the limit each.
func TestStuckOnEventCutOnce(t *testing.T) {
	e := file(t, `export function onEvent(ev) { for (;;) {} }`)
	use(t, e)
	was := eventLimit
	t.Cleanup(func() { eventLimit = was })
	eventLimit = 50 * time.Millisecond
	r := Begin(info())
	defer r.End()
	rec := httptest.NewRecorder()
	w, done := r.Wrap(rec)
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	w.Write([]byte(sse))
	done()
	if got := rec.Body.String(); got != sse {
		t.Fatalf("got %q", got)
	}
	if st := States()[e.Spec]; st.Calls != 1 || st.Failures != 1 {
		t.Fatalf("state %+v", st)
	}
}

// The hooks that decide what is sent and to whom have room past the 5s
// they had: one cut short sends the prompt as the agent wrote it, or to
// an account the middleware passed over, and the vendor's prompt cache
// misses that turn (ZoeCats: rather wait than miss it). A strategy has
// room past its old 2s for the same reason. Each runs in a request of its
// own at once, so the test takes one hook's time, not four. The spins
// are past the old limits by at least a second whatever the load, and
// leave 9s (hooks) and 2.5s (strategy) of room under the new ones.
func TestPromptAndAccountHooksHaveRoom(t *testing.T) {
	const hook, strat = 6000, 2500 // ms
	e := file(t, fmt.Sprintf(`
function work(ms) { const end = Date.now() + ms; while (Date.now() < end) {} }
export function onRequest(body, ctx) {
  ctx.state.slow = body.slow;
  if (body.slow === "req") work(%[1]d);
  body.req = true;
  return body;
}
export function onAccount(a, ctx) { if (ctx.state.slow === "acct") { work(%[1]d); return {skip: true}; } }
export function onProvider(body, ctx) { if (ctx.state.slow === "prov") work(%[1]d); body.prov = true; return body; }
export const strategies = { slow: (p, s) => { work(%[2]d); return s.map((_, i) => s.length - 1 - i); } };`, hook, strat))
	use(t, e)
	serve(t)
	acct := gwmw.Account{Agent: "codex", User: "me@example.com", Plan: "plus", ID: "codex", Name: "Codex", Model: "m"}
	var wg sync.WaitGroup
	errs := make([]string, 4)
	for i, slow := range []string{"req", "acct", "prov"} {
		wg.Go(func() {
			r := Begin(info())
			defer r.End()
			body, rej := r.Request([]byte(`{"slow":"` + slow + `"}`))
			if rej != nil || !strings.Contains(string(body), `"req":true`) {
				errs[i] = fmt.Sprintf("onRequest: %s %v", body, rej)
				return
			}
			skip, _ := r.Account(acct)
			if skip != (slow == "acct") {
				errs[i] = fmt.Sprintf("onAccount skip %v", skip)
				return
			}
			if b := r.Tried(body, gwmw.To{ID: "p", Model: "m"}); !strings.Contains(string(b), `"prov":true`) {
				errs[i] = fmt.Sprintf("onProvider: %s", b)
			}
		})
	}
	wg.Go(func() {
		if got := order(t, "x/slow", 3); !slices.Equal(got, []int{2, 1, 0}) {
			errs[3] = fmt.Sprintf("strategy: %v", got)
		}
	})
	wg.Wait()
	for i, s := range errs {
		if s != "" {
			t.Errorf("%d at %dms: %s", i, hook, s)
		}
	}
	if st := States()[e.Spec]; st.Failures != 0 {
		t.Fatalf("state %+v", st)
	}
}

// A runtime whose load runs out, made on the request's path when the
// pool has none ready, has its middleware sit out the rest of the
// request: a later hook or event doesn't load one again and wait out the
// limit for it each time.
func TestOutOfTimeLoadSitsOutTheRequest(t *testing.T) {
	e := file(t, `
const end = Date.now() + 200; while (Date.now() < end) {}
export function onRequest(body) { body.req = true; return body; }
export function onProvider(body) { body.prov = true; return body; }
export function onEvent(ev) { ev.seen = true; return ev; }`)
	use(t, e)
	held := Begin(info()) // takes the runtime the load made
	if body, _ := held.Request([]byte(`{}`)); !strings.Contains(string(body), `"req":true`) {
		t.Fatalf("the first request: %s", body)
	}
	was := loadLimit
	t.Cleanup(func() { loadLimit = was })
	loadLimit = 50 * time.Millisecond

	r := Begin(info())
	if body, _ := r.Request([]byte(`{}`)); string(body) != `{}` {
		t.Fatalf("onRequest with no runtime: %s", body)
	}
	if b := r.Tried([]byte(`{}`), gwmw.To{ID: "p", Model: "m"}); string(b) != `{}` {
		t.Fatalf("onProvider after the load ran out: %s", b)
	}
	rec := httptest.NewRecorder()
	w, done := r.Wrap(rec)
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(200)
	w.Write([]byte(sse))
	done()
	if got := rec.Body.String(); got != sse {
		t.Fatalf("events after the load ran out: %q", got)
	}
	r.End()
	if st := States()[e.Spec]; st.Failures != 1 || !strings.Contains(st.Last, "too long") {
		t.Fatalf("state %+v", st)
	}
	loadLimit = was
	held.End()
}
