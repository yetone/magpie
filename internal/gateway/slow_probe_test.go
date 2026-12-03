package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// heldModel answers only once let go (or its request is given up on),
// counting each ask and telling of it on arrived.
type heldModel struct {
	asks    atomic.Int32
	arrived chan struct{}
	let     chan struct{}
}

func newHeldModel() *heldModel {
	return &heldModel{arrived: make(chan struct{}, 8), let: make(chan struct{})}
}

func (h *heldModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	io.ReadAll(r.Body)
	h.asks.Add(1)
	h.arrived <- struct{}{}
	select {
	case <-h.let:
	case <-r.Context().Done():
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	io.WriteString(w, chatStreamOK)
}

// countedOK answers at once and counts its asks.
type countedOK struct{ asks atomic.Int32 }

func (c *countedOK) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	io.ReadAll(r.Body)
	c.asks.Add(1)
	w.Header().Set("Content-Type", "text/event-stream")
	io.WriteString(w, chatStreamOK)
}

// slowRested puts a/m where restSlow leaves a model slow to start again
// and again: resting for it, its rest ending at until.
func slowRested(until time.Time) {
	id := "a/m" // provider a's one key, model m (restID)
	restingUntil.Lock()
	restingUntil.m[id] = until
	restingUntil.note[id] = Rest{Why: failSlow, Status: http.StatusGatewayTimeout, By: "cooldown", Failures: slowRests, Key: id, Model: "m", Until: until}
	restingUntil.Unlock()
}

// twoGroupsShareA is a slow-to-start a/m and a ready b/m, both members of
// groups G and H, in that order, each timing a first token at 60s.
func twoGroupsShareA(t *testing.T) (*heldModel, *countedOK) {
	t.Helper()
	a, b := newHeldModel(), &countedOK{}
	serveOn(t, "a", "ka", []string{"m"}, a)
	serveOn(t, "b", "kb", []string{"m"}, b)
	for _, name := range []string{"G", "H"} {
		if err := provider.SaveGroup(provider.Group{Name: name, Members: []string{"a/m", "b/m"}, Routing: provider.Ordered, FirstToken: 60}); err != nil {
			t.Fatal(err)
		}
	}
	return a, b
}

const streamTo = `{"model":"%s","stream":true,"messages":[{"role":"user","content":"hi"}]}`

func streamReq(model string) string { return strings.Replace(streamTo, "%s", model, 1) }

// askIn sends model a request in the background; its status comes on
// the channel. cancel gives the request up.
func askIn(t *testing.T, s *Server, model string) (<-chan int, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(streamReq(model))).WithContext(ctx)
		s.Handler().ServeHTTP(rec, req)
		done <- rec.Code
	}()
	return done, cancel
}

func arrives(t *testing.T, a *heldModel, what string) {
	t.Helper()
	select {
	case <-a.arrived:
	case <-time.After(10 * time.Second):
		t.Fatalf("%s: a/m was not asked", what)
	}
}

// A model that rested for slow starts and is shared by two groups is asked
// by one request at a time once its rest is over (lumokato on Discord, 63
// slow starts in a rest of one model shared by several groups): while the
// first request finds out whether it is back, another group's request goes
// on to its next member at once, rather than wait out its own 60s for a
// first token on the same model. Once it answers, it is everyone's again.
func TestSlowModelAskedOnceAcrossGroups(t *testing.T) {
	fresh(t)
	a, b := twoGroupsShareA(t)
	slowRested(time.Now().Add(-time.Second))
	s := New()
	probe, cancel := askIn(t, s, "group/g")
	defer cancel()
	arrives(t, a, "the first request after its rest")

	other, cancelOther := askIn(t, s, "group/h")
	defer cancelOther()
	select {
	case code := <-other:
		if code != 200 || b.asks.Load() != 1 {
			t.Fatalf("the other group's request: %d, b asked %d times", code, b.asks.Load())
		}
	case <-a.arrived:
		t.Fatal("a/m was asked again while the first request asked it whether it is back")
	case <-time.After(10 * time.Second):
		t.Fatal("the other group's request didn't end")
	}
	if n := a.asks.Load(); n != 1 {
		t.Fatalf("a/m asked %d times", n)
	}

	close(a.let)
	if code := <-probe; code != 200 {
		t.Fatalf("the request asking a/m: %d", code)
	}
	if _, ok := restOf("a/m"); ok {
		t.Fatal("a/m answered and still rests")
	}
	if code, _ := postAs(t, s, "", streamReq("group/h")); code != 200 || a.asks.Load() != 2 || b.asks.Load() != 1 {
		t.Fatalf("after it answered: %d, a asked %d times, b %d", code, a.asks.Load(), b.asks.Load())
	}
}

// A model with no other candidate behind it is asked while another
// request asks it whether it is back, and while it rests for slow starts:
// a user with one provider waits for a slow answer rather than be told
// 503.
func TestLoneSlowModelStillAsked(t *testing.T) {
	fresh(t)
	a, b := twoGroupsShareA(t)
	slowRested(time.Now().Add(-time.Second))
	s := New()
	probe, cancel := askIn(t, s, "group/g")
	defer cancel()
	arrives(t, a, "the first request after its rest")
	lone, cancelLone := askIn(t, s, "a/m")
	defer cancelLone()
	arrives(t, a, "asked by name while another request asks it")
	slowRested(time.Now().Add(time.Minute))
	resting, cancelResting := askIn(t, s, "a/m")
	defer cancelResting()
	arrives(t, a, "asked by name while it rests")
	close(a.let)
	for _, ch := range []<-chan int{probe, lone, resting} {
		if code := <-ch; code != 200 {
			t.Fatalf("%d", code)
		}
	}
	if n := b.asks.Load(); n != 0 {
		t.Fatalf("b/m asked %d times", n)
	}
}

// The one ask is given back when its request is given up on, so the next
// request asks the model whether it is back.
func TestSlowModelAskGivenBackOnCancel(t *testing.T) {
	fresh(t)
	a, b := twoGroupsShareA(t)
	slowRested(time.Now().Add(-time.Second))
	s := New()
	probe, cancel := askIn(t, s, "group/g")
	arrives(t, a, "the first request after its rest")
	cancel()
	<-probe
	next, cancelNext := askIn(t, s, "group/h")
	defer cancelNext()
	arrives(t, a, "the request after the first was given up on")
	close(a.let)
	if code := <-next; code != 200 || b.asks.Load() != 0 {
		t.Fatalf("%d, b asked %d times", code, b.asks.Load())
	}
}
