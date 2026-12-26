package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// unpaid1008 is what MiniMax Code's plugin answers for a model the
// account's plan hasn't (FarSignalX on X: a free account, MiniMax-M3.1-Flash).
const unpaid1008 = `{"type":"error","error":{"type":"permission_error","message":"model MiniMax-M3.1-Flash is not available to this MiniMax Code account (MiniMax 1008): MiniMax Code serves it with an M Plan (Go, Explore, Build or Scale). The account's other models are not affected."}}`

const outOfCredit = `{"error":{"message":"insufficient balance"}}`

// comeback is vendors told apart by the key they are asked with: each
// answers, refuses with a status, holds its requests, or begins to answer
// and holds the rest of it, as the test says.
type comeback struct {
	mu     sync.Mutex
	asked  map[string]int
	status map[string]int           // 0 answers
	held   map[string]chan struct{} // its requests are kept until it is closed
	midway map[string]chan struct{} // the first word is said, and the end once it is closed
}

func newComeback(t *testing.T) *comeback {
	t.Helper()
	fresh(t)
	v := &comeback{asked: map[string]int{}, status: map[string]int{}, held: map[string]chan struct{}{}, midway: map[string]chan struct{}{}}
	was := backAskWait
	backAskWait = time.Minute // a test that waits it out sets its own
	t.Cleanup(func() { backAskWait = was })
	return v
}

func (v *comeback) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var q struct {
		Model  string
		Stream bool
	}
	json.NewDecoder(r.Body).Decode(&q)
	who := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	v.mu.Lock()
	v.asked[who]++
	hold, midway := v.held[who], v.midway[who]
	v.mu.Unlock()
	if hold != nil {
		select {
		case <-hold:
		case <-r.Context().Done():
			return
		}
	}
	v.mu.Lock()
	status := v.status[who]
	v.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch {
	case status == http.StatusForbidden:
		w.WriteHeader(status)
		io.WriteString(w, unpaid1008)
	case status == http.StatusPaymentRequired:
		w.WriteHeader(status)
		io.WriteString(w, outOfCredit)
	case status != 0:
		w.WriteHeader(status)
		io.WriteString(w, `{"error":{"message":"slow down"}}`)
	case strings.HasSuffix(r.URL.Path, "/embeddings"):
		io.WriteString(w, `{"object":"list","model":"m","data":[{"object":"embedding","index":0,"embedding":[0.1]}],"usage":{"prompt_tokens":1,"total_tokens":1}}`)
	case strings.HasSuffix(r.URL.Path, "/images/generations"):
		io.WriteString(w, `{"created":1,"data":[{"b64_json":"iVBORw0KGgo="}]}`)
	case strings.HasSuffix(r.URL.Path, "/systemone"):
		io.WriteString(w, `{"model":"m","answers":{"intent":{"type":"choice","choice":"bug","confidence":0.9}},"usage":{"input_tokens":1,"output_tokens":1}}`)
	default:
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"id":"c","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"from `+who+`"}}]}`+"\n\n")
		if midway != nil {
			w.(http.Flusher).Flush()
			select {
			case <-midway:
			case <-r.Context().Done():
				return
			}
		}
		fmt.Fprint(w, `data: {"id":"c","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}
}

// closes keeps a channel in m for who, closed by the func returned, or as
// the test ends.
func (v *comeback) closes(t *testing.T, m map[string]chan struct{}, who string) func() {
	ch := make(chan struct{})
	v.mu.Lock()
	m[who] = ch
	v.mu.Unlock()
	end := sync.OnceFunc(func() {
		v.mu.Lock()
		if m[who] == ch {
			delete(m, who)
		}
		v.mu.Unlock()
		close(ch)
	})
	t.Cleanup(end)
	return end
}

func (v *comeback) hold(t *testing.T, who string) func() { return v.closes(t, v.held, who) }

func (v *comeback) answers(who string, status int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.status[who] = status
}

func (v *comeback) times(who ...string) int {
	v.mu.Lock()
	defer v.mu.Unlock()
	n := 0
	for _, w := range who {
		n += v.asked[w]
	}
	return n
}

// restsOver ends every rest there is, as its time coming does, and has
// those waiting in a lane look again.
func restsOver(t *testing.T, s *Server) {
	t.Helper()
	restingUntil.Lock()
	n := len(restingUntil.m)
	for id := range restingUntil.m {
		r := restingUntil.note[id]
		r.Until, r.askAt = time.Now().Add(-time.Millisecond), time.Time{}
		restingUntil.m[id], restingUntil.note[id] = r.Until, r
	}
	restingUntil.Unlock()
	if n == 0 {
		t.Fatal("nothing rests")
	}
	s.lanes.signal()
}

// The rest of a model its vendor refused three accounts ends, requests
// waiting for a place beside it: each account is asked once, by one of
// them. Before, every one of them went to it at once and was refused by
// all three (FarSignalX on X: 11 refusals in the second it ended).
func TestBackFromARefusalOneAsks(t *testing.T) {
	v := newComeback(t)
	serveOn(t, "front", "sk-front", []string{"m"}, v)
	serveOn(t, "mini", "k1", []string{"m"}, v, "k2", "k3")
	serveOn(t, "other", "sk-other", []string{"m"}, v)
	change(t, "front", oneAtOnce)
	change(t, "other", oneAtOnce)
	saveGroup(t, provider.Group{Name: "G", Members: []string{"front/m", "mini/m", "other/m"}, Routing: provider.Ordered})
	mini := []string{"k1", "k2", "k3"}
	for _, k := range mini {
		v.answers(k, 403)
	}
	s := New()
	letFront, letOther := v.hold(t, "sk-front"), v.hold(t, "sk-other")
	var a heldAsks
	a.send(t, s, "group/g", "front", 1)
	within(t, "front asked", func() bool { return v.times("sk-front") == 1 })
	a.send(t, s, "group/g", "other", 1)
	within(t, "mini refused, other asked", func() bool { return v.times("sk-other") == 1 })
	if n := v.times(mini...); n != 3 {
		t.Fatalf("mini asked %d times to begin with, want once an account", n)
	}
	a.send(t, s, "group/g", "waits", 8)
	within(t, "eight waiting", func() bool { return waiting(s, "front")+waiting(s, "other") == 8 })
	if n := v.times(mini...); n != 3 {
		t.Fatalf("mini asked %d times as it rests, want 3", n)
	}
	restsOver(t, s)
	within(t, "mini asked again", func() bool { return v.times(mini...) >= 6 })
	within(t, "eight waiting again", func() bool { return waiting(s, "front")+waiting(s, "other") == 8 })
	letFront()
	letOther()
	if n := a.from(t, "sk-front", "sk-other"); n != 10 {
		t.Errorf("%d of 10 answered by the others: %v", n, a.got)
	}
	for _, k := range mini {
		if n := v.times(k); n != 2 {
			t.Errorf("%s was asked %d times, want once before its rest and once after", k, n)
		}
	}
}

// While one request asks whether it is back, those that come go on to the
// next, the record saying why; once it answers they go to it again.
func TestBackFromARefusalOthersGoOn(t *testing.T) {
	v := newComeback(t)
	serveOn(t, "mini", "k1", []string{"m"}, v)
	serveOn(t, "other", "sk-other", []string{"m"}, v)
	saveGroup(t, provider.Group{Name: "G", Members: []string{"mini/m", "other/m"}, Routing: provider.Ordered})
	s := New()
	v.answers("k1", 402)
	var a heldAsks
	a.send(t, s, "group/g", "refused", 1)
	a.from(t, "sk-other")
	restsOver(t, s)
	v.answers("k1", 0)
	end := v.closes(t, v.midway, "k1")
	let := v.hold(t, "k1")
	var first, others heldAsks
	first.send(t, s, "group/g", "asks", 1)
	within(t, "the one asks", func() bool { return v.times("k1") == 2 })
	others.send(t, s, "group/g", "others", 5)
	within(t, "the others go on", func() bool {
		others.mu.Lock()
		defer others.mu.Unlock()
		return len(others.got) == 5
	})
	if n := others.from(t, "sk-other"); n != 5 || v.times("k1") != 2 {
		t.Errorf("%d of 5 went on to the other as one asked, which was asked %d times, want 1", n, v.times("k1")-1)
	}
	if !slices.ContainsFunc(s.Recent(), func(c Call) bool { return strings.Contains(c.Fallback, backAskedSaid) }) {
		t.Errorf("no call's record says why it went on: %+v", s.Recent())
	}
	// its first word: the rest of its answer isn't waited for
	let()
	var after []*heldAsks
	within(t, "back once it speaks", func() bool {
		a := &heldAsks{}
		after = append(after, a)
		a.send(t, s, "group/g", "after", 1)
		within(t, "asked or answered", func() bool {
			a.mu.Lock()
			defer a.mu.Unlock()
			return v.times("k1") > 2 || len(a.got) == 1
		})
		return v.times("k1") > 2
	})
	end()
	first.from(t, "k1")
	for _, a := range after {
		a.wg.Wait()
	}
}

// With nothing else to ask, the others wait for the one that asks: refused
// again, it is told to them all; answered, they are all sent.
func TestBackFromARefusalAlone(t *testing.T) {
	for _, status := range []int{403, 0} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			v := newComeback(t)
			serveOn(t, "mini", "k1", []string{"m"}, v)
			s := New()
			v.answers("k1", 403)
			for range 3 { // refused, asked once more to confirm, and held
				if code, body := postAs(t, s, "", `{"model":"mini/m","stream":true,"messages":[{"role":"user","content":"q"}]}`); code != 403 {
					t.Fatalf("%d %.200s", code, body)
				}
			}
			before := v.times("k1")
			restsOver(t, s)
			let := v.hold(t, "k1")
			var a heldAsks
			a.send(t, s, "mini/m", "waits", 6)
			within(t, "one asks", func() bool { return v.times("k1") == before+1 })
			time.Sleep(100 * time.Millisecond) // room for the others to ask, were they to
			if n := v.times("k1") - before; n != 1 {
				t.Errorf("%d asked at once, want 1", n)
			}
			v.answers("k1", status)
			let()
			a.wg.Wait()
			want, asked := "403", 1
			if status == 0 {
				want, asked = "200", 6
			}
			for _, g := range a.got {
				if !strings.HasPrefix(g, want) {
					t.Errorf("one was answered %.200s, want %s", g, want)
				}
			}
			if n := v.times("k1") - before; n != asked {
				t.Errorf("asked %d times, want %d", n, asked)
			}
		})
	}
}

// The one that asks is slow, or its agent goes away: the others aren't
// held back past backAskWait, or at all.
func TestBackFromARefusalAskNeverHolds(t *testing.T) {
	back := func(t *testing.T) (*comeback, *Server, int) {
		v := newComeback(t)
		serveOn(t, "mini", "k1", []string{"m"}, v)
		s := New()
		v.answers("k1", 403)
		postAs(t, s, "", `{"model":"mini/m","stream":true,"messages":[{"role":"user","content":"q"}]}`)
		restsOver(t, s)
		v.answers("k1", 0)
		return v, s, v.times("k1")
	}
	t.Run("slow", func(t *testing.T) {
		v, s, n := back(t)
		backAskWait = 300 * time.Millisecond
		let := v.hold(t, "k1")
		var a heldAsks
		began := time.Now()
		a.send(t, s, "mini/m", "waits", 4)
		within(t, "all sent though the first is still out", func() bool { return v.times("k1") == n+4 })
		if d := time.Since(began); d < backAskWait {
			t.Errorf("they were sent after %v, before the %v they wait", d, backAskWait)
		}
		let()
		a.from(t, "k1")
	})
	t.Run("gone", func(t *testing.T) {
		v, s, n := back(t)
		let := v.hold(t, "k1")
		ctx, leave := context.WithCancel(t.Context())
		gone := make(chan struct{})
		go func() {
			defer close(gone)
			req := httptest.NewRequestWithContext(ctx, "POST", "/v1/chat/completions", strings.NewReader(`{"model":"mini/m","stream":true,"messages":[{"role":"user","content":"leaves"}]}`))
			s.Handler().ServeHTTP(httptest.NewRecorder(), req)
		}()
		within(t, "it asks", func() bool { return v.times("k1") == n+1 })
		var a heldAsks
		a.send(t, s, "mini/m", "waits", 3)
		within(t, "three waiting", func() bool { return len(s.Active()) == 4 })
		leave()
		<-gone
		within(t, "another asks", func() bool { return v.times("k1") == n+2 })
		let()
		a.from(t, "k1")
	})
}

// Requests waiting in the refused one's own lane don't ask it one after
// the other as their turns come: once its rest is known they go on to the
// next. The one whose turn came with the refused one's place, before then,
// may still ask.
func TestRefusedWhileWaitedFor(t *testing.T) {
	v := newComeback(t)
	serveOn(t, "mini", "k1", []string{"m"}, v)
	serveOn(t, "other", "sk-other", []string{"m"}, v)
	change(t, "mini", oneAtOnce)
	change(t, "other", oneAtOnce)
	saveGroup(t, provider.Group{Name: "G", Members: []string{"mini/m", "other/m"}, Routing: provider.Ordered, WaitFull: true})
	s := New()
	// the other is full, so none of those waiting is drawn off to it
	full := v.hold(t, "sk-other")
	var b heldAsks
	b.send(t, s, "other/m", "fills", 1)
	within(t, "the other is full", func() bool { return v.times("sk-other") == 1 })
	first := v.hold(t, "k1")
	v.answers("k1", 403)
	var a heldAsks
	a.send(t, s, "group/g", "first", 1)
	within(t, "it is asked", func() bool { return v.times("k1") == 1 })
	a.send(t, s, "group/g", "waits", 4)
	within(t, "four waiting", func() bool { return s.Lanes()["mini#"+provider.KeyID("k1")].Waiting == 4 })
	second := v.hold(t, "k1")
	first()
	within(t, "it rests", func() bool {
		restingUntil.Lock()
		defer restingUntil.Unlock()
		return len(restingUntil.m) > 0
	})
	second()
	within(t, "all five go on to the other", func() bool { return waiting(s, "other") == 5 })
	full()
	b.from(t, "sk-other")
	a.from(t, "sk-other")
	if n := v.times("k1"); n > 2 {
		t.Errorf("it was asked %d times, want no more once it was known to rest", n)
	}
}

// What is back at the time its vendor or its window named, a rate limit, an
// outage or a slow start: everyone goes to it as before.
func TestBackFromARateLimitUnchanged(t *testing.T) {
	v := newComeback(t)
	serveOn(t, "mini", "k1", []string{"m"}, v)
	serveOn(t, "other", "sk-other", []string{"m"}, v)
	saveGroup(t, provider.Group{Name: "G", Members: []string{"mini/m", "other/m"}, Routing: provider.Ordered})
	s := New()
	v.answers("k1", 429)
	var a, b heldAsks
	a.send(t, s, "group/g", "limited", 1)
	a.from(t, "sk-other")
	restsOver(t, s)
	v.answers("k1", 0)
	n := v.times("k1")
	let := v.hold(t, "k1")
	b.send(t, s, "group/g", "back", 4)
	within(t, "all four sent", func() bool { return v.times("k1") == n+4 })
	let()
	b.from(t, "k1")

	for _, c := range []struct {
		r    Rest
		want bool
	}{
		{Rest{Why: failCredit, By: "backoff", Status: 402}, true},
		{Rest{Why: failQuota, By: "backoff", Status: 429}, true},
		{Rest{Why: failRestricted, Status: 403}, true},
		{Rest{Why: failVerify, Status: 403}, true},
		{Rest{Why: failOther, By: "backoff", Status: 403}, true},
		{Rest{Why: failOther, By: "backoff", Status: 404, unserved: true}, true},
		{Rest{Why: failOther, By: "backoff", Status: 404}, false},
		{Rest{Why: failOther, By: "backoff", Status: 500}, false},
		{Rest{Why: failQuota, By: "resets", Status: 429}, false},
		{Rest{Why: failCredit, By: "retry-after", Status: 402}, false},
		{Rest{Why: failQuota, By: "window", Status: 429}, false},
		{Rest{Why: failRate, By: "backoff", Status: 429}, false},
	} {
		if got := c.r.refusal(); got != c.want {
			t.Errorf("%s by %q, %d: refusal %v, want %v", c.r.Why, c.r.By, c.r.Status, got, c.want)
		}
	}
}

// Embeddings, pictures and decisions pass over the key one request is
// asking, as chats do, and all go to it again once that one is answered.
func TestBackFromARefusalBesideChat(t *testing.T) {
	for _, c := range []struct{ name, path, body string }{
		{"embeddings", "/v1/embeddings", `{"model":"mini/m","input":"hi"}`},
		{"images", "/v1/images/generations", `{"model":"mini/gpt-image-2","prompt":"a magpie"}`},
		{"decide", "/v1/systemone", `{"model":"mini/m","state":{"message":"hi"},"questions":{"intent":{"type":"choice"}}}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			v := newComeback(t)
			serveOn(t, "mini", "k1", []string{"m", "gpt-image-2"}, v, "k2")
			change(t, "mini", func(p *provider.Provider) {
				p.Routing = provider.Ordered
				if c.name == "decide" {
					p.Decide, p.Chat = p.Chat, ""
				}
			})
			s := New()
			// the first key is out of credit, and its rest is over
			p, err := provider.Find("mini")
			if err != nil {
				t.Fatal(err)
			}
			s.restAfter(&candidate{p: p.WithKey(provider.KeyAccount{Key: "k1"}), model: "m", rest: "mini#" + provider.KeyID("k1")},
				http.StatusPaymentRequired, nil, []byte(outOfCredit))
			restsOver(t, s)
			ask := func() string {
				code, raw := postJSON(t, s, c.path, c.body)
				return fmt.Sprintf("%d %.200s", code, raw)
			}
			let := v.hold(t, "k1")
			done := make(chan string, 3)
			go func() { done <- ask() }()
			within(t, "one asks", func() bool { return v.times("k1") == 1 })
			others := make(chan string, 3)
			for range 3 {
				go func() { others <- ask() }()
			}
			within(t, "the others pass it over", func() bool { return len(others) == 3 })
			for range 3 {
				if got := <-others; !strings.HasPrefix(got, "200") {
					t.Fatal(got)
				}
			}
			if v.times("k1") != 1 || v.times("k2") != 3 {
				t.Errorf("as one asked k1, the others asked it %d times and k2 %d, want 0 and 3", v.times("k1")-1, v.times("k2"))
			}
			let()
			if got := <-done; !strings.HasPrefix(got, "200") {
				t.Errorf("the one that asked: %s", got)
			}
			// answered, it is back for every one, together too
			let = v.hold(t, "k1")
			for range 3 {
				go func() { done <- ask() }()
			}
			within(t, "all ask it", func() bool { return v.times("k1") == 4 })
			let()
			for range 3 {
				if got := <-done; !strings.HasPrefix(got, "200") {
					t.Errorf("back: %s", got)
				}
			}
		})
	}
}
