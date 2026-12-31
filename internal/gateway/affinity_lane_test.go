package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// keptLane is a provider of two keys at one request apiece, Stays: Session,
// in front of a slow vendor, with a way to send a named session's request.
func keptLane(t *testing.T, queueWait int) (*atOnceKeys, *slowVendor, *laneRig, func(session, body string) <-chan laneReply) {
	t.Helper()
	fresh(t)
	v := &slowVendor{release: map[string]chan struct{}{}, quit: make(chan struct{})}
	rec := &atOnceKeys{next: v}
	up := httptest.NewServer(rec)
	t.Cleanup(up.Close)
	t.Cleanup(func() { close(v.quit) })
	one := 1
	if err := provider.Save(provider.Provider{ID: "two", Name: "Two", Key: "k1", Keys: []provider.KeyAccount{{Key: "k2"}}, Models: []string{"m"}, Chat: up.URL + "/v1",
		MaxConcurrency: &one, QueueWait: queueWait}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAffinity("two", provider.AffinitySession); err != nil {
		t.Fatal(err)
	}
	g := newLaneRig(t)
	// Let the test deadline cancel a stuck request in time for cleanup.
	if end, ok := t.Deadline(); ok {
		var cancel context.CancelFunc
		g.ctx, cancel = context.WithDeadline(g.ctx, end.Add(-time.Second))
		t.Cleanup(cancel)
	}
	send := func(session, body string) <-chan laneReply {
		req, err := http.NewRequestWithContext(g.ctx, "POST", g.gw.URL+"/v1/chat/completions", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-session-id", session)
		// Hold each reply for its own request. A later turn can already
		// be at the vendor while this client's last read is still pending.
		done := make(chan laneReply, 1)
		go func() {
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				done <- laneReply{err: err}
				return
			}
			b, err := io.ReadAll(res.Body)
			res.Body.Close()
			done <- laneReply{body: string(b), status: res.StatusCode, header: res.Header, err: err}
		}()
		return done
	}
	return rec, v, g, send
}

// A kept tool-result request waits on the account holding its turn instead
// of replaying the conversation on another account when its lane is full
// (sinsoul #9058). The provider's QueueWait still bounds the wait.
func TestKeptTurnWaitsForItsOwnLane(t *testing.T) {
	first := `{"model":"two/m","stream":true,"messages":[{"role":"user","content":"u1"}]}`
	tools := func(u string) string {
		return `{"model":"two/m","stream":true,"messages":[{"role":"user","content":"` + u + `"},` +
			`{"role":"assistant","content":null,"tool_calls":[{"id":"c1","type":"function","function":{"name":"read","arguments":"{}"}}]},` +
			`{"role":"tool","tool_call_id":"c1","content":"out"}]}`
	}
	waiting := func(g *laneRig) bool {
		for _, l := range g.s.Lanes() {
			if l.Waiting == 1 {
				return true
			}
		}
		return false
	}
	// Both giving-way paths run before this observation interval ends:
	// laneMate before queuing and waitMate immediately on entering the queue.
	notAsked := func(t *testing.T, rec *atOnceKeys, want int) {
		t.Helper()
		for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			if ks := rec.seen(); len(ks) != want {
				t.Fatalf("keys asked %v: the kept turn gave way as soon as it found the lane full", ks)
			}
		}
	}

	t.Run("waits for its own", func(t *testing.T) {
		rec, v, g, send := keptLane(t, 0)
		initial := send("s1", first)
		within(t, "the first turn out at k1", func() bool { return len(rec.seen()) == 1 && rec.seen()[0] == "k1" })
		close(v.gate("u1"))
		if r := <-initial; r.err != nil || !strings.Contains(r.body, "[DONE]") {
			t.Fatalf("the first turn: %+v", r)
		}
		held := send("s1", tools("u2"))
		within(t, "it out at k1", func() bool { return len(rec.seen()) == 2 && rec.seen()[1] == "k1" })
		next := send("s1", tools("u3"))
		notAsked(t, rec, 2)
		within(t, "it waiting in k1's lane", func() bool { return waiting(g) })
		close(v.gate("u2"))
		within(t, "the third out at k1", func() bool { return len(rec.seen()) == 3 && rec.seen()[2] == "k1" })
		if r := <-held; r.err != nil || !strings.Contains(r.body, "from u2") || !strings.Contains(r.body, "[DONE]") {
			t.Fatalf("the held tool turn: %+v", r)
		}
		close(v.gate("u3"))
		if r := <-next; r.err != nil || !strings.Contains(r.body, "from u3") || !strings.Contains(r.body, "[DONE]") {
			t.Fatalf("the waiting tool turn: %+v", r)
		}
		if ks := rec.seen(); len(ks) != 3 || ks[0] != "k1" || ks[1] != "k1" || ks[2] != "k1" {
			t.Fatalf("keys asked %v, want the whole turn at k1", ks)
		}
	})

	t.Run("another lane frees while it waits", func(t *testing.T) {
		rec, v, g, send := keptLane(t, 0)
		initial := send("s1", first)
		within(t, "the first turn out", func() bool { return len(rec.seen()) == 1 })
		close(v.gate("u1"))
		if r := <-initial; r.err != nil || !strings.Contains(r.body, "[DONE]") {
			t.Fatalf("the first turn: %+v", r)
		}
		held := send("s1", tools("u2"))
		within(t, "k1 occupied", func() bool { return len(rec.seen()) == 2 && rec.seen()[1] == "k1" })
		other := send("other", strings.Replace(first, `"u1"`, `"other"`, 1))
		within(t, "k2 occupied", func() bool { return len(rec.seen()) == 3 && rec.seen()[2] == "k2" })
		next := send("s1", tools("u3"))
		within(t, "the kept tool result queued", func() bool { return waiting(g) })
		close(v.gate("other"))
		if r := <-other; r.err != nil || !strings.Contains(r.body, "from other") || !strings.Contains(r.body, "[DONE]") {
			t.Fatalf("the other lane's reply: %+v", r)
		}
		notAsked(t, rec, 3)
		close(v.gate("u2"))
		within(t, "the queued turn at k1", func() bool { return len(rec.seen()) == 4 && rec.seen()[3] == "k1" })
		if r := <-held; r.err != nil || !strings.Contains(r.body, "from u2") || !strings.Contains(r.body, "[DONE]") {
			t.Fatalf("the held tool turn: %+v", r)
		}
		close(v.gate("u3"))
		if r := <-next; r.err != nil || !strings.Contains(r.body, "from u3") || !strings.Contains(r.body, "[DONE]") {
			t.Fatalf("the queued tool turn: %+v", r)
		}
	})

	t.Run("a new turn can give way", func(t *testing.T) {
		rec, v, _, send := keptLane(t, 0)
		initial := send("s1", first)
		within(t, "the first turn out", func() bool { return len(rec.seen()) == 1 })
		close(v.gate("u1"))
		if r := <-initial; r.err != nil || !strings.Contains(r.body, "[DONE]") {
			t.Fatalf("the first turn: %+v", r)
		}
		held := send("s1", tools("u2"))
		within(t, "k1 occupied", func() bool { return len(rec.seen()) == 2 && rec.seen()[1] == "k1" })
		next := send("s1", `{"model":"two/m","stream":true,"messages":[{"role":"user","content":"u1"},{"role":"assistant","content":"answered"},{"role":"user","content":"u3"}]}`)
		within(t, "the new turn at k2", func() bool { return len(rec.seen()) == 3 && rec.seen()[2] == "k2" })
		close(v.gate("u2"))
		close(v.gate("u3"))
		for _, reply := range []<-chan laneReply{held, next} {
			if r := <-reply; r.err != nil || !strings.Contains(r.body, "[DONE]") {
				t.Fatalf("a turn: %+v", r)
			}
		}
	})

	t.Run("waits only its QueueWait", func(t *testing.T) {
		rec, v, _, send := keptLane(t, 1)
		initial := send("s1", first)
		within(t, "the first turn out at k1", func() bool { return len(rec.seen()) == 1 && rec.seen()[0] == "k1" })
		close(v.gate("u1"))
		if r := <-initial; r.err != nil || !strings.Contains(r.body, "[DONE]") {
			t.Fatalf("the first turn: %+v", r)
		}
		held := send("s1", tools("u2"))
		within(t, "it out at k1", func() bool { return len(rec.seen()) == 2 && rec.seen()[1] == "k1" })
		began := time.Now()
		next := send("s1", tools("u3"))
		within(t, "the third at k2 after its wait", func() bool {
			if ks := rec.seen(); len(ks) == 3 && ks[2] == "k2" {
				if d := time.Since(began); d < 900*time.Millisecond {
					t.Fatalf("keys asked %v after %s: the kept turn gave way without waiting its QueueWait", ks, d)
				}
				return true
			}
			return false
		})
		close(v.gate("u2"))
		close(v.gate("u3"))
		for _, reply := range []<-chan laneReply{held, next} {
			if r := <-reply; r.err != nil || !strings.Contains(r.body, "[DONE]") {
				t.Fatalf("a tool turn: %+v", r)
			}
		}
	})
}
