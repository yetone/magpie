package gateway

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
)

// sessionTime is the time sessionClock is held at; a test moves it on.
type sessionTime struct {
	mu  sync.Mutex
	now time.Time
}

func (c *sessionTime) get() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *sessionTime) on(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// sessionHeld is the clock a test holds, nil while none does.
var sessionHeld atomic.Pointer[sessionTime]

// sessionClock is set once, before any test, and asks sessionHeld: a
// socket's request leaves its conversation after the client has seen it
// end, while its test may be letting the clock go (#11202).
func init() {
	sessionClock = func() time.Time {
		if c := sessionHeld.Load(); c != nil {
			return c.get()
		}
		return time.Now()
	}
}

// sessionClockHeld holds sessionClock at a time the test moves, and gives
// it back after.
func sessionClockHeld(t *testing.T) *sessionTime {
	t.Helper()
	c := &sessionTime{now: time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)}
	was := sessionHeld.Swap(c)
	t.Cleanup(func() { sessionHeld.Store(was) })
	return c
}

// A sessionSet lets an owner hold its max of conversations: one more is
// refused, one of them always goes on, and one idle sessionIdle lets the
// next in. A request let go unanswered (kept false) forgets a
// conversation it began; one let in on two owners is let in on both or
// neither.
func TestSessionSetHoldsConversations(t *testing.T) {
	now := sessionClockHeld(t)
	var s sessionSet
	two := []sessionCap{{"k", 2}}
	in := func(caps []sessionCap, id string) func(bool) {
		t.Helper()
		leave, full, _ := s.enter(caps, id)
		if full != nil {
			t.Fatalf("%s refused by %s", id, full.owner)
		}
		return leave
	}
	in(two, "a")(true)
	in(two, "b")(true)
	if _, full, at := s.enter(two, "c"); full == nil || full.owner != "k" || !at.Equal(now.get().Add(sessionIdle)) {
		t.Fatalf("a third conversation: full %v, free at %v", full, at)
	}
	in(two, "a")(true) // one of them goes on
	if got := s.count("k"); got != 2 {
		t.Fatalf("count %d, want 2", got)
	}

	// a request of c unanswered leaves no trace of c
	now.on(sessionIdle - time.Minute)
	leaveB := in(two, "b") // b's request still out at the idle mark
	now.on(2 * time.Minute)
	if got := s.count("k"); got != 1 {
		t.Fatalf("a idle %v: count %d, want 1 (b's request is out)", sessionIdle+time.Minute, got)
	}
	in(two, "c")(false)
	if got := s.count("k"); got != 1 {
		t.Fatalf("c never answered: count %d, want 1", got)
	}
	leaveB(true)

	// all or none: d fits on k but not on the issuer i
	in([]sessionCap{{"i", 1}}, "x")(true)
	if _, full, _ := s.enter([]sessionCap{{"k", 2}, {"i", 1}}, "d"); full == nil || full.owner != "i" {
		t.Fatalf("d past i's limit: full %v", full)
	}
	if got := s.count("k"); got != 1 {
		t.Fatalf("d refused by i counted on k: %d", got)
	}

	// moved: once answered on k2, it isn't held against k as well
	in([]sessionCap{{"k2", 5}}, "b")(true)
	s.movedFrom("b", "k2")
	if got := s.count("k"); got != 0 {
		t.Fatalf("b moved to k2 still counted on k: %d", got)
	}
}

// sessionReq is a chat request of the conversation session (empty: none
// named, told by the body's opening) with key secret.
func sessionReq(h http.Handler, secret, session, opening string, hdr ...string) *httptest.ResponseRecorder {
	body := fmt.Sprintf(`{"model":"ses/m","messages":[{"role":"user","content":%q}]}`, opening)
	if session != "" {
		hdr = append(hdr, "x-session-id", session)
	}
	return keysCall(h, "POST", "/v1/chat/completions", fromThere, secret, body, hdr...)
}

// gakiclin1 on X: a gateway key held to 2 conversations at once serves
// two, and its next is refused with a 429 naming the limit, not to be
// retried, while the two go on; another key isn't held by it; once one
// has been idle 30 minutes the next starts. A client that names no
// session is counted by how its conversation opens, a Codex subagent as
// the thread that spawned it, and count_tokens isn't counted at all.
func TestKeySessionsHoldConversations(t *testing.T) {
	fresh(t)
	now := sessionClockHeld(t)
	v := &atOnceVendor{}
	up := httptest.NewServer(v)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "ses", Name: "Ses", Key: "k1", Models: []string{"m"}, Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "Team", "Other")
	if _, err := access.Update("sessions-key", access.Change{Key: keys[0].ID, MaxSessions: 2}); err != nil {
		t.Fatal(err)
	}
	h := lanGuard(New().Handler())
	ok := func(what string, w *httptest.ResponseRecorder) {
		t.Helper()
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", what, w.Code, w.Body.String())
		}
	}
	ok("s1", sessionReq(h, secrets[0], "s1", "hi"))
	ok("no session named", sessionReq(h, secrets[0], "", "the opening"))
	w := sessionReq(h, secrets[0], "s3", "hi")
	if w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), `the gateway key \"Team\" has 2 conversations active`) ||
		!strings.Contains(w.Body.String(), "Sessions at once") || !strings.Contains(w.Body.String(), "in about 30 minutes") {
		t.Fatalf("a third conversation: %d %s", w.Code, w.Body.String())
	}
	if w.Header().Get("X-Should-Retry") != "false" || w.Header().Get("Retry-After") != "" {
		t.Fatalf("refusal headers %v: not to be retried, no Retry-After for a remote magpie to rest on", w.Header())
	}
	asked := len(v.asked)
	ok("s1 goes on", sessionReq(h, secrets[0], "s1", "more"))
	ok("the unnamed one's next turn", sessionReq(h, secrets[0], "", "the opening"))
	ok("a Codex subagent of s1", sessionReq(h, secrets[0], "sub-1", "spawned", "x-codex-parent-thread-id", "s1"))
	ok("another key", sessionReq(h, secrets[1], "s3", "hi"))
	if got := len(v.asked); got != asked+4 {
		t.Fatalf("vendor asked %d more times, want 4: the refused one reached it", got-asked)
	}
	if w := keysCall(h, "POST", "/v1/messages/count_tokens", fromThere, secrets[0], `{"model":"ses/m","messages":[{"role":"user","content":"x"}]}`, "x-session-id", "s9"); w.Code == http.StatusTooManyRequests {
		t.Fatalf("count_tokens held to the conversations: %d %s", w.Code, w.Body.String())
	}
	now.on(29 * time.Minute)
	if w := sessionReq(h, secrets[0], "s3", "hi"); w.Code != http.StatusTooManyRequests {
		t.Fatalf("29 minutes on: %d", w.Code)
	}
	ok("s1 again", sessionReq(h, secrets[0], "s1", "again"))
	now.on(2 * time.Minute) // the unnamed one idle 31 minutes, s1 2
	ok("s3 once one is idle", sessionReq(h, secrets[0], "s3", "hi"))
	if w := sessionReq(h, secrets[0], "", "the opening"); w.Code != http.StatusTooManyRequests {
		t.Fatalf("the idle one back, past s1 and s3: %d", w.Code)
	}
}

// A key issued under one with a limit is held to it too: their
// conversations count together on the issuer, and the refusal names it.
func TestKeySessionsHoldIssued(t *testing.T) {
	fresh(t)
	sessionClockHeld(t)
	up := httptest.NewServer(&atOnceVendor{})
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "ses", Name: "Ses", Key: "k1", Models: []string{"m"}, Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "Orchestrator")
	for _, c := range []struct {
		action string
		in     access.Change
	}{{"issuer-key", access.Change{Issues: true}}, {"sessions-key", access.Change{MaxSessions: 1}}} {
		c.in.Key = keys[0].ID
		if _, err := access.Update(c.action, c.in); err != nil {
			t.Fatal(c.action, err)
		}
	}
	h := lanGuard(New().Handler())
	issued := issuedFrom(t, keysCall(h, "POST", KeysPath, fromThere, secrets[0], `{"ttl":"1h","name":"sandbox"}`))
	if w := sessionReq(h, issued.Key, "s1", "hi"); w.Code != http.StatusOK {
		t.Fatalf("the issued key's first: %d %s", w.Code, w.Body.String())
	}
	w := sessionReq(h, secrets[0], "s2", "hi")
	if w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), "has 1 conversations active") {
		t.Fatalf("the issuer's own past its limit: %d %s", w.Code, w.Body.String())
	}
	w = sessionReq(h, issued.Key, "s2", "hi")
	if w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), `the gateway key it was issued under, \"Orchestrator\"`) {
		t.Fatalf("the issued key's second: %d %s", w.Code, w.Body.String())
	}
}

// gakiclin1 on X: a provider whose accounts each serve one conversation
// at once sends a new one to its next account, keeps each on the account
// it began on, and refuses one only when every account serves its one,
// with a 429 naming the limit; 30 minutes idle frees an account.
func TestAccountSessionsMoveOn(t *testing.T) {
	fresh(t)
	now := sessionClockHeld(t)
	v := &atOnceVendor{}
	up := httptest.NewServer(v)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "ses", Name: "Ses", Key: "k1", Keys: []provider.KeyAccount{{Key: "k2"}}, Models: []string{"m"}, Chat: up.URL + "/v1",
		Routing: provider.Ordered, MaxSessions: 1}); err != nil {
		t.Fatal(err)
	}
	h := lanGuard(New().Handler())
	from := func(session, want string) {
		t.Helper()
		w := keysCall(h, "POST", "/v1/chat/completions", fromHere, "", `{"model":"ses/m","messages":[{"role":"user","content":"hi"}]}`, "x-session-id", session)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "from "+want) {
			t.Fatalf("%s: %d %s, want from %s", session, w.Code, w.Body.String(), want)
		}
	}
	from("s1", "k1")
	from("s2", "k2")
	from("s1", "k1")
	from("s2", "k2")
	asked := len(v.asked)
	w := keysCall(h, "POST", "/v1/chat/completions", fromHere, "", `{"model":"ses/m","messages":[{"role":"user","content":"hi"}]}`, "x-session-id", "s3")
	if w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), "serves 1 conversations already") || !strings.Contains(w.Body.String(), "Sessions at once") {
		t.Fatalf("s3 with both accounts full: %d %s", w.Code, w.Body.String())
	}
	if w.Header().Get("X-Should-Retry") != "false" {
		t.Fatalf("s3's refusal headers %v", w.Header())
	}
	if len(v.asked) != asked {
		t.Fatalf("s3 reached the vendor: %v", v.asked[asked:])
	}
	now.on(20 * time.Minute)
	from("s2", "k2")
	now.on(11 * time.Minute) // s1 idle 31 minutes, s2 11
	from("s3", "k1")
	from("s2", "k2")
}

// FarSignalX on X (0.1.7615): a request passed over an account full of
// sessions had it first in its order with nothing on it to say why. Its row
// says how many it serves at once and when a place is free, or no time
// while each of them has a request out; an account asked says nothing.
func TestAccountSessionsFullIsOnTheRecord(t *testing.T) {
	fresh(t)
	now := sessionClockHeld(t)
	v := &atOnceVendor{}
	up := httptest.NewServer(v)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "ses", Name: "Ses", Key: "k1", Keys: []provider.KeyAccount{{Key: "k2"}}, Models: []string{"m"}, Chat: up.URL + "/v1",
		Routing: provider.Ordered, MaxSessions: 1}); err != nil {
		t.Fatal(err)
	}
	s := New()
	h := lanGuard(s.Handler())
	ask := func(opens string) Route {
		t.Helper()
		// a client that names no session, as the reporter's: each request
		// opens in words of its own, so each is a conversation
		keysCall(h, "POST", "/v1/chat/completions", fromHere, "", `{"model":"ses/m","messages":[{"role":"user","content":"`+opens+`"}]}`)
		s.trace.mu.Lock()
		defer s.trace.mu.Unlock()
		return *s.trace.routes[len(s.trace.routes)-1]
	}
	began := now.get()
	if r := ask("one"); len(r.Order) != 2 || r.Order[0].SessionsFull != 0 || r.Order[1].SessionsFull != 0 {
		t.Fatalf("with room on both: %+v", r.Order)
	}
	now.on(5 * time.Minute)
	r := ask("two")
	if a, b := r.Order[0], r.Order[1]; a.SessionsFull != 1 || a.SessionsFree == nil || !a.SessionsFree.Equal(began.Add(sessionIdle)) || b.SessionsFull != 0 {
		t.Fatalf("the first full: %+v; want its place free at %v", r.Order, began.Add(sessionIdle))
	}
	r = ask("three")
	if a, b := r.Order[0], r.Order[1]; r.Status != http.StatusTooManyRequests || a.SessionsFull != 1 || b.SessionsFull != 1 || b.SessionsFree == nil || !b.SessionsFree.Equal(began.Add(5*time.Minute+sessionIdle)) {
		t.Fatalf("both full: %d %+v", r.Status, r.Order)
	}
	// its one conversation with a request out: no time to tell
	s = New()
	h = lanGuard(s.Handler())
	ask("four")
	s.acctSessions.mu.Lock()
	var first string
	for owner := range s.acctSessions.by {
		first = owner
	}
	s.acctSessions.mu.Unlock()
	now.on(sessionIdle + time.Minute)
	leave, full, _ := s.acctSessions.enter([]sessionCap{{first, 1}}, "held")
	if full != nil {
		t.Fatalf("no room for a conversation after the idle time")
	}
	defer leave(true)
	r = ask("five")
	if a, b := r.Order[0], r.Order[1]; a.SessionsFull != 1 || a.SessionsFree != nil || b.SessionsFull != 0 || r.Status != http.StatusOK {
		t.Fatalf("the first full, its request out: %d %+v", r.Status, r.Order)
	}
}

// A key's limit holds on every route a conversation reaches a model by,
// not only the chat routes: System One, a native call and a Realtime
// session each open one, and past the limit each is refused before a
// vendor is asked, as a chat request is.
func TestKeySessionsHoldEveryRoute(t *testing.T) {
	fresh(t)
	sessionClockHeld(t)
	v := &atOnceVendor{}
	up := httptest.NewServer(v)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "ses", Name: "Ses", Key: "k1", Models: []string{"m"}, Chat: up.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	keys, secrets := newCaller(t, "Team")
	if _, err := access.Update("sessions-key", access.Change{Key: keys[0].ID, MaxSessions: 1}); err != nil {
		t.Fatal(err)
	}
	h := lanGuard(New().Handler())
	body := `{"model":"ses/m","messages":[{"role":"user","content":"hi"}]}`
	native := keysCall(h, "POST", NativePath+"ses/chat/completions", fromThere, secrets[0], body, "x-session-id", "n1")
	if native.Code == http.StatusTooManyRequests {
		t.Fatalf("the key's first conversation, a native call: %d %s", native.Code, native.Body.String())
	}
	held := func(what string, w *httptest.ResponseRecorder) {
		t.Helper()
		if w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), "has 1 conversations active") {
			t.Fatalf("%s past the key's limit of 1: %d %s", what, w.Code, w.Body.String())
		}
	}
	asked := len(v.asked)
	held("a chat request after a native call", sessionReq(h, secrets[0], "c1", "hi"))
	held("a native call", keysCall(h, "POST", NativePath+"ses/chat/completions", fromThere, secrets[0], body, "x-session-id", "n2"))
	held("a native call naming no session", keysCall(h, "POST", NativePath+"ses/chat/completions", fromThere, secrets[0], `{"model":"m","messages":[{"role":"user","content":"another"}]}`))
	held("System One", keysCall(h, "POST", "/v1/systemone", fromThere, secrets[0], body, "x-session-id", "o1"))
	held("a Realtime session", keysCall(h, "GET", "/v1/realtime?model=ses/m", fromThere, secrets[0], "", "Connection", "Upgrade", "Upgrade", "websocket", "Sec-WebSocket-Version", "13", "Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ=="))
	if got := len(v.asked); got != asked {
		t.Fatalf("vendor asked %d more times past the key's limit, want 0", got-asked)
	}
	if w := keysCall(h, "POST", NativePath+"ses/chat/completions", fromThere, secrets[0], body, "x-session-id", "n1"); w.Code == http.StatusTooManyRequests {
		t.Fatalf("the native conversation's next turn: %d %s", w.Code, w.Body.String())
	}
}

// heldVendor answers "from <key>" at once, but holds a request whose
// message says "hold" until release is closed.
type heldVendor struct {
	mu      sync.Mutex
	asked   []string
	release chan struct{}
}

func (v *heldVendor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	k := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	v.mu.Lock()
	v.asked = append(v.asked, k)
	v.mu.Unlock()
	if strings.Contains(string(b), "hold") {
		<-v.release
	}
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"id":"x","object":"chat.completion","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"from %s"},"finish_reason":"stop"}]}`, k)
}

func (v *heldVendor) n() int { v.mu.Lock(); defer v.mu.Unlock(); return len(v.asked) }

// Under Sessions at once, a conversation with a request out on an account
// sends its next one there too (WhiCCX on X: one conversation an
// account, one request at a time, a new conversation on the next
// account): with Requests at once 1 it waits for that account's slot,
// not given way to a free account, and whatever the routing it isn't
// sent to another one. Before, it went to the free account and held it
// too, and a new conversation was turned away with an account free.
func TestBusyConversationStaysOnItsAccount(t *testing.T) {
	for _, tc := range []struct {
		routing string
		atOnce  int
	}{{"", 1}, {provider.Ordered, 1}, {provider.Rotate, 1}, {provider.LeastUsed, 1}, {provider.Rotate, 0}, {provider.LeastUsed, 0}} {
		t.Run(fmt.Sprintf("routing=%q,at once=%d", tc.routing, tc.atOnce), func(t *testing.T) {
			fresh(t)
			sessionClockHeld(t)
			v := &heldVendor{release: make(chan struct{})}
			up := httptest.NewServer(v)
			t.Cleanup(up.Close)
			released := false
			release := func() {
				if !released {
					released = true
					close(v.release)
				}
			}
			t.Cleanup(release)
			p := provider.Provider{ID: "ses", Name: "Ses", Key: "k1", Keys: []provider.KeyAccount{{Key: "k2"}, {Key: "k3"}}, Models: []string{"m"}, Chat: up.URL + "/v1",
				Routing: tc.routing, MaxSessions: 1}
			if tc.atOnce > 0 {
				p.MaxConcurrency = &tc.atOnce
			}
			if err := provider.Save(p); err != nil {
				t.Fatal(err)
			}
			s := New()
			h := lanGuard(s.Handler())
			call := func(session, text string) (int, string) {
				w := keysCall(h, "POST", "/v1/chat/completions", fromHere, "", `{"model":"ses/m","messages":[{"role":"user","content":"`+text+`"}]}`, "x-session-id", session)
				if w.Code != http.StatusOK {
					return w.Code, w.Body.String()
				}
				_, from, _ := strings.Cut(w.Body.String(), "from ")
				return w.Code, from[:2]
			}
			code, k2 := call("s2", "hi")
			if code != http.StatusOK {
				t.Fatalf("s2: %d %s", code, k2)
			}
			// s1 opens, held at the vendor
			type answer struct {
				code int
				from string
			}
			first, second := make(chan answer, 1), make(chan answer, 1)
			go func() { c, f := call("s1", "hold"); first <- answer{c, f} }()
			for v.n() < 2 {
				time.Sleep(5 * time.Millisecond)
			}
			v.mu.Lock()
			k1 := v.asked[1]
			v.mu.Unlock()
			if k1 == k2 {
				t.Fatalf("s1 went to s2's account %s", k2)
			}
			go func() { c, f := call("s1", "and then"); second <- answer{c, f} }()
			if tc.atOnce > 0 {
				// it waits in s1's account's lane, nowhere else
				for waiting := 0; waiting == 0; {
					select {
					case a := <-second:
						t.Fatalf("s1's second request, while its first is out: %d %s, want it to wait for %s", a.code, a.from, k1)
					default:
					}
					waiting = 0
					for _, ln := range s.Lanes() {
						waiting += ln.Waiting
					}
					time.Sleep(5 * time.Millisecond)
				}
				if n := v.n(); n != 2 {
					t.Fatalf("the vendor was asked %d times, want 2: s1's second request went on beside its first", n)
				}
			} else {
				a := <-second
				if a.code != http.StatusOK || a.from != k1 {
					t.Fatalf("s1's second request, while its first is out on %s: %d %s", k1, a.code, a.from)
				}
			}
			// the third account is free for a new conversation
			code, k3 := call("s3", "hi")
			if code != http.StatusOK || k3 == k1 || k3 == k2 {
				t.Fatalf("s3 with an account free: %d %s", code, k3)
			}
			release()
			if a := <-first; a.code != http.StatusOK || a.from != k1 {
				t.Fatalf("s1's held request: %d %s", a.code, a.from)
			}
			if tc.atOnce > 0 {
				if a := <-second; a.code != http.StatusOK || a.from != k1 {
					t.Fatalf("s1's second request: %d %s, want %s", a.code, a.from, k1)
				}
			}
		})
	}
}
