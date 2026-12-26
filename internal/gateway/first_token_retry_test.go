package gateway

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// stallVendor is a vendor over TLS whose replies begin with the
// assistant's role at once and say their text after stall(n), n being the
// request's number from 0: a stream stalled before its first token, as a
// busy connection's often is (uk.jent on Discord). It writes down the
// connection each request came on and each connection it was dialled.
type stallVendor struct {
	srv    *httptest.Server
	stall  func(n int) time.Duration
	refuse func(n int) int // a status the request is answered with at once, 0 for none
	dials  atomic.Int32
	mu     sync.Mutex
	warmed []string // the connections of the requests warm made
	warmup bool
	conns  []string
	protos []int
	closed map[string]bool
}

func newStallVendor(t *testing.T, h2 bool, stall func(n int) time.Duration) *stallVendor {
	v := &stallVendor{stall: stall, closed: map[string]bool{}}
	v.srv = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		v.mu.Lock()
		if v.warmup {
			v.warmed = append(v.warmed, r.RemoteAddr)
			v.mu.Unlock()
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, "data: {\"id\":\"warm\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"content\":\"warm\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
			return
		}
		n := len(v.conns)
		v.conns = append(v.conns, r.RemoteAddr)
		v.protos = append(v.protos, r.ProtoMajor)
		v.mu.Unlock()
		if v.refuse != nil {
			if code := v.refuse(n); code != 0 {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(code)
				fmt.Fprintf(w, `{"error":{"message":"refused try%d","type":"invalid_request_error"}}`, n)
				return
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		fmt.Fprintf(w, "data: {\"id\":\"try%d\",\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\"}}]}\n\n", n)
		w.(http.Flusher).Flush()
		if d := v.stall(n); d > 0 {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(d):
			}
		}
		fmt.Fprintf(w, "data: {\"id\":\"try%d\",\"choices\":[{\"index\":0,\"delta\":{\"content\":\"answer %d\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", n, n)
	}))
	v.srv.Config.ConnState = func(c net.Conn, st http.ConnState) {
		switch st {
		case http.StateNew:
			v.dials.Add(1)
		case http.StateClosed, http.StateHijacked:
			v.mu.Lock()
			v.closed[c.RemoteAddr().String()] = true
			v.mu.Unlock()
		}
	}
	v.srv.EnableHTTP2 = h2
	v.srv.StartTLS()
	t.Cleanup(v.srv.Close)
	trustVendor(t, v.srv)
	return v
}

// warm has s's connection to v up before the test asks anything: it asks
// model, unstalled, until two requests in a row came on one connection,
// and v numbers its requests and its dials from there. A try is let go
// FirstToken after it was asked, its dial and TLS handshake in that: on a
// loaded computer these alone took the second, the try let go never
// reached v, and the one asked again, waited for, was v's stalled first.
func (v *stallVendor) warm(t *testing.T, s *Server, model string) {
	t.Helper()
	v.mu.Lock()
	v.warmup = true
	v.mu.Unlock()
	for deadline := time.Now().Add(time.Minute); ; {
		if code, body := postAs(t, s, "", `{"model":"`+model+`","stream":true,"messages":[{"role":"user","content":"warm"}]}`); code != 200 || !strings.Contains(body, "warm") {
			t.Fatalf("warming %s: %d %s", model, code, body)
		}
		v.mu.Lock()
		n := len(v.warmed)
		up := n > 1 && v.warmed[n-1] == v.warmed[n-2]
		if up {
			v.warmup = false
			v.dials.Store(0)
		}
		v.mu.Unlock()
		if up {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no connection to %s kept: asked on %v", model, v.warmed)
		}
	}
}

func (v *stallVendor) asked() (conns []string, protos []int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([]string(nil), v.conns...), append([]int(nil), v.protos...)
}

func (v *stallVendor) isClosed(addr string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.closed[addr]
}

// stalledOn saves provider id, one key, its chat API on v.
func stalledOn(t *testing.T, id string, firstToken int, v *stallVendor) {
	t.Helper()
	p := provider.Provider{ID: id, Name: strings.ToUpper(id), Key: "k-" + id, Models: []string{"m"}, Chat: v.srv.URL + "/v1", FirstToken: firstToken}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
}

// stallFirst stalls the first request for long, longer than any test
// waits for it, and answers the others at once. The old gateway waited
// the first out, and answered with it.
func stallFirst(n int) time.Duration {
	if n == 0 {
		return 20 * time.Second
	}
	return 0
}

// uk.jent on Discord: with FirstToken set, the last one left (one model,
// one key) slow to begin is let go once at FirstToken and asked again,
// on a connection dialled for the new request: over HTTP/2 the stalled
// stream's connection stays open after its cancel, and the request after
// would go out on it. Nothing of the try let go reaches the agent, and
// the new connection is closed once its reply is read.
func TestLastOneSlowIsAskedAgainOnANewConnection(t *testing.T) {
	for _, h2 := range []bool{true, false} {
		t.Run(fmt.Sprintf("h2=%v", h2), func(t *testing.T) {
			fresh(t)
			v := newStallVendor(t, h2, stallFirst)
			stalledOn(t, "a", 1, v)
			s := New()
			v.warm(t, s, "a/m")
			began := time.Now()
			code, body := postAs(t, s, "", `{"model":"a/m",`+streamHi)
			took := time.Since(began)
			conns, protos := v.asked()
			if code != 200 || !strings.Contains(body, "answer 1") || strings.Contains(body, "try0") {
				t.Fatalf("%d %s (asked on %v)", code, body, conns)
			}
			if took < time.Second || took > 15*time.Second {
				t.Fatalf("took %s; the first try is let go at 1s", took)
			}
			if len(conns) != 2 || conns[0] == conns[1] {
				t.Fatalf("asked on %v; want the second on a new connection", conns)
			}
			if want := map[bool]int{true: 2, false: 1}[h2]; protos[0] != want || protos[1] != want {
				t.Fatalf("spoken HTTP/%v", protos)
			}
			if d := v.dials.Load(); d != 1 {
				t.Fatalf("dialled %d times since the first was up", d)
			}
			r := lastRoute(s)
			if len(r.Tries) != 2 || r.Tries[0].Fail != failSlow || !strings.HasSuffix(r.Tries[0].Error, "no first token in 1s") || r.Tries[0].Rest != nil || r.Tries[1].Status != 200 {
				t.Fatalf("tries %+v", r.Tries)
			}
			// the connection dialled for the try asked again is the
			// request's alone: closed once its reply is read
			deadline := time.Now().Add(10 * time.Second)
			for !v.isClosed(conns[1]) {
				if time.Now().After(deadline) {
					t.Fatalf("the new connection %s is still open", conns[1])
				}
				time.Sleep(10 * time.Millisecond)
			}
		})
	}
}

// The try let go and asked again doesn't rest the only key: request after
// request, the key is asked first and let go once. The try asked again is
// refused, as an answer would clear the count of slow starts that rests a
// model (servedCandidate), and the cuts are counted for nothing.
func TestLastOneSlowDoesNotRest(t *testing.T) {
	fresh(t)
	v := newStallVendor(t, true, func(n int) time.Duration {
		if n%2 == 0 {
			return 20 * time.Second
		}
		return 0
	})
	v.refuse = func(n int) int { return map[bool]int{true: http.StatusBadRequest}[n%2 == 1] }
	stalledOn(t, "a", 1, v)
	s := New()
	v.warm(t, s, "a/m")
	for i := range slowRests + 1 {
		code, body := postAs(t, s, "", `{"model":"a/m",`+streamHi)
		if want := fmt.Sprintf("refused try%d", 2*i+1); code != http.StatusBadRequest || !strings.Contains(body, want) {
			t.Fatalf("request %d: %d %s; want %q", i, code, body, want)
		}
		r := lastRoute(s)
		if len(r.Tries) != 2 || r.Tries[0].Fail != failSlow || r.Tries[0].Rest != nil {
			t.Fatalf("request %d: tries %+v", i, r.Tries)
		}
	}
	for _, id := range []string{"a/m", "a#" + provider.KeyID("k-a") + "/m"} {
		if r, ok := restOf(id); ok {
			t.Fatalf("%s rests: %+v", id, r)
		}
	}
}

// Asked again, the last one is waited for: a second slow start is let go
// no more, and answers when it does. A third request would answer at
// once, so a gateway that let the second go too ends with it, not hangs.
func TestLastOneSlowIsAskedAgainOnce(t *testing.T) {
	fresh(t)
	v := newStallVendor(t, true, func(n int) time.Duration {
		switch n {
		case 0:
			return 20 * time.Second
		case 1:
			return 2500 * time.Millisecond
		}
		return 0
	})
	stalledOn(t, "a", 1, v)
	s := New()
	v.warm(t, s, "a/m")
	code, body := postAs(t, s, "", `{"model":"a/m",`+streamHi)
	conns, _ := v.asked()
	if code != 200 || !strings.Contains(body, "answer 1") || len(conns) != 2 {
		t.Fatalf("%d %s (asked %d times)", code, body, len(conns))
	}
	if r := lastRoute(s); len(r.Tries) != 2 || r.Tries[1].Status != 200 {
		t.Fatalf("tries %+v", r.Tries)
	}
}

// With no FirstToken, the last one is waited for as before: asked once.
func TestLastOneSlowWithoutFirstTokenWaits(t *testing.T) {
	fresh(t)
	v := newStallVendor(t, true, func(int) time.Duration { return 1500 * time.Millisecond })
	stalledOn(t, "a", 0, v)
	s := New()
	code, body := postAs(t, s, "", `{"model":"a/m",`+streamHi)
	conns, _ := v.asked()
	if code != 200 || !strings.Contains(body, "answer 0") || len(conns) != 1 {
		t.Fatalf("%d %s (asked %d times)", code, body, len(conns))
	}
}

// In a group with a FirstToken, a member slow to begin goes on to the
// next as before; the last member, slow too, is asked again once, on a
// new connection.
func TestGroupsLastMemberSlowIsAskedAgain(t *testing.T) {
	fresh(t)
	a := newStallVendor(t, true, func(int) time.Duration { return 20 * time.Second })
	b := newStallVendor(t, true, stallFirst)
	stalledOn(t, "a", 0, a)
	stalledOn(t, "b", 0, b)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered, FirstToken: 1}); err != nil {
		t.Fatal(err)
	}
	s := New()
	a.warm(t, s, "a/m")
	b.warm(t, s, "b/m")
	code, body := postAs(t, s, "", `{"model":"group/g",`+streamHi)
	ac, _ := a.asked()
	bc, _ := b.asked()
	if code != 200 || !strings.Contains(body, "answer 1") || len(ac) != 1 || len(bc) != 2 || bc[0] == bc[1] {
		t.Fatalf("%d %s (a asked on %v, b on %v)", code, body, ac, bc)
	}
	r := lastRoute(s)
	if len(r.Tries) != 3 || r.Tries[0].Fail != failSlow || r.Tries[1].Fail != failSlow || r.Tries[1].Rest != nil || r.Tries[2].Status != 200 {
		t.Fatalf("tries %+v", r.Tries)
	}
}

// slowOnce stalls the first request it takes until it is let go, and
// answers each after it as then does.
type slowOnce struct {
	n    atomic.Int32
	then rateUp
}

func (h *slowOnce) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.n.Add(1) == 1 {
		// read whole, so the server sees the try let go and ends it
		io.Copy(io.Discard, r.Body)
		select {
		case <-time.After(20 * time.Second):
		case <-r.Context().Done():
		}
		return
	}
	h.then.ServeHTTP(w, r)
}

// A group's slow last try is the last one left when no member left out
// can be asked after it (#9166): the other member rests for good (its
// quota), or rests for a moment but another request was handed it
// within handOnEvery. The slow one is asked again on a new connection,
// as a lone provider's is, and the member left out isn't asked.
func TestGroupSlowLastWithNobodyBriefIsAskedAgain(t *testing.T) {
	for name, tc := range map[string]struct {
		rest         Rest
		handedLately bool
	}{
		"other out for its quota":           {rest: Rest{Why: failQuota, Status: http.StatusTooManyRequests, By: "quota"}},
		"other handed another a moment ago": {rest: momentsRate, handedLately: true},
	} {
		t.Run(name, func(t *testing.T) {
			a, b := &slowOnce{}, &rateUp{}
			s := rateLeftGroupOf(t, tc.rest, provider.PatienceOff, a, b)
			g, ms, _ := provider.FindGroup("group/g")
			g.FirstToken = 1
			if err := provider.SaveGroup(g); err != nil {
				t.Fatal(err)
			}
			if tc.handedLately {
				cs, _ := s.planGroup(g.Live(), ms, provider.Chat)
				for _, c := range cs {
					if c.p.ID == "b" {
						noteAskedResting(&c)
					}
				}
			}
			code, body := postAs(t, s, "", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
			if code != 200 || !strings.Contains(body, "answered") || a.n.Load() != 2 || b.asked() != 0 {
				t.Fatalf("%d %s (a %d, b %d)", code, body, a.n.Load(), b.asked())
			}
			r := lastRoute(s)
			if len(r.Tries) != 2 || r.Tries[0].Fail != failSlow || r.Tries[0].Rest != nil || r.Tries[1].Status != 200 {
				t.Fatalf("tries %+v", r.Tries)
			}
		})
	}
}
