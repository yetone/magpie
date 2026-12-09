package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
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
