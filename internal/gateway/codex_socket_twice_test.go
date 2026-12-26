package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/yetone/magpie/internal/provider"
)

// silent is an upstream whose socket takes a turn and closes without a
// word, except one answers says to answer; its HTTP answers every turn.
func silent(answers func(socketTurn) bool) *fakeSocketBackend {
	f := &fakeSocketBackend{whole: true, closeWith: websocket.StatusTryAgainLater}
	f.frames = func(turn socketTurn) []string {
		if answers != nil && answers(turn) {
			return wholeReply(turn)
		}
		return nil
	}
	return f
}

func shunEnds(host string) {
	codexShunMu.Lock()
	defer codexShunMu.Unlock()
	codexShun[host] = socketShun{until: time.Now().Add(-time.Second)}
	if tb, ok := codexTooBig[host]; ok {
		tb.until = time.Now().Add(-time.Second)
		codexTooBig[host] = tb
	}
}

// DreamOneX (Discord): with the WebSocket on Auto, a relay whose socket
// took each turn and ended it without a reply had every turn uploaded
// twice, on the socket and over HTTP. After three in a row its turns go
// over HTTP alone, and one tries the socket again once the while is over.
func TestSocketThatNeverRepliesIsLeftAlone(t *testing.T) {
	socketOn(t)
	f := silent(nil)
	up, _ := relaySocket(t, f, provider.SocketAuto)
	for range 6 {
		relayPost(t, relayPing)
	}
	if posts, sockets := f.counts(); posts != 6 || sockets != 3 {
		t.Fatalf("%d turns uploaded over HTTP and %d on the socket; want 6 and only the first 3 twice", posts, sockets)
	}
	u, _ := url.Parse(up.URL)
	if _, why, ok := SocketFallback(u.Host); !ok || !strings.Contains(why, "without a reply") {
		t.Errorf("fallback %v %q; want it said why", ok, why)
	}
	shunEnds(u.Host)
	for range 3 {
		relayPost(t, relayPing)
	}
	if posts, sockets := f.counts(); posts != 9 || sockets != 4 {
		t.Fatalf("after the while: %d over HTTP, %d on the socket; want one more turn to try the socket", posts, sockets)
	}
}

// A socket that answers small turns and ends big ones is left alone for
// the big ones only.
func TestSocketThatEndsBigTurnsKeepsSmallOnes(t *testing.T) {
	socketOn(t)
	f := silent(func(turn socketTurn) bool { return len(turn.msg) < 2000 })
	up, _ := relaySocket(t, f, provider.SocketAuto)
	big := strings.Replace(relayPing, "ping", strings.Repeat("a long conversation ", 200), 1)
	for range 5 {
		relayPost(t, relayPing)
		relayPost(t, big)
	}
	if posts, sockets := f.counts(); posts != 5 || sockets != 8 {
		t.Fatalf("%d over HTTP, %d on the socket; want the 5 big over HTTP, 3 of them and the 5 small on the socket", posts, sockets)
	}
	u, _ := url.Parse(up.URL)
	shunEnds(u.Host)
	relayPost(t, big)
	relayPost(t, big)
	relayPost(t, relayPing)
	if posts, sockets := f.counts(); posts != 7 || sockets != 10 {
		t.Fatalf("after the while: %d over HTTP, %d on the socket; want one big turn to try the socket", posts, sockets)
	}
}

// A turn answered on the socket ends the count: faults now and then never
// take a host off its socket.
func TestSocketAnsweredEndsTheCount(t *testing.T) {
	socketOn(t)
	n := 0
	f := silent(func(socketTurn) bool { n++; return n%3 == 0 })
	relaySocket(t, f, provider.SocketAuto)
	for range 9 {
		relayPost(t, relayPing)
	}
	if posts, sockets := f.counts(); posts != 6 || sockets != 9 {
		t.Fatalf("%d over HTTP, %d on the socket; want each turn to ask the socket first", posts, sockets)
	}
}

// On asks the socket every turn, as it does of a host that refuses the
// handshake.
func TestSocketOnIsNeverLeftAlone(t *testing.T) {
	socketOn(t)
	f := silent(nil)
	relaySocket(t, f, provider.SocketOn)
	for range 5 {
		relayPost(t, relayPing)
	}
	if posts, sockets := f.counts(); posts != 5 || sockets != 5 {
		t.Fatalf("%d over HTTP, %d on the socket; want every turn to ask the socket", posts, sockets)
	}
}

// Ten turns cut by one drop of the network are one fault, and turns
// hours apart aren't in a row.
func TestSentTwiceCountsTurnsInARow(t *testing.T) {
	socketOn(t)
	const host = "relay.test"
	// begun well before any of them ends: two readings of the clock can be
	// the same instant
	began := time.Now().Add(-time.Second)
	for range 10 {
		codexSentTwice(host, 100, began)
	}
	if codexShunned(host) {
		t.Fatal("ten turns that ended together took the host off its socket")
	}
	codexSentTwice(host, 100, time.Now())
	codexShunMu.Lock()
	tw := codexTwice[host]
	if tw.turns != 2 {
		t.Errorf("%d turns counted, want 2", tw.turns)
	}
	tw.last = tw.last.Add(-2 * codexTwiceKept)
	codexTwice[host] = tw
	codexShunMu.Unlock()
	codexSentTwice(host, 100, time.Now())
	if codexShunned(host) {
		t.Fatal("a fault hours after two others took the host off its socket")
	}
	codexSentTwice(host, 100, time.Now())
	codexSentTwice(host, 100, time.Now())
	if !codexShunned(host) {
		t.Fatal("three in a row left the host on its socket")
	}
}

// A turn HTTP doesn't answer either says nothing about the socket.
func TestSocketNotLeftAloneWhenHTTPFailsToo(t *testing.T) {
	socketOn(t)
	f := silent(nil)
	f.path = "/v1/responses"
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Upgrade") == "" {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		f.ServeHTTP(w, r)
	}))
	t.Cleanup(up.Close)
	for range 5 {
		req, err := http.NewRequestWithContext(context.Background(), "POST", up.URL+"/v1/responses", strings.NewReader(`{"model":"m1","stream":true,"input":"ping"}`))
		if err != nil {
			t.Fatal(err)
		}
		res, err := codexSocket{next: http.DefaultTransport}.overSocket(req, true, false)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != http.StatusBadGateway {
			t.Fatalf("status %d, want HTTP's own 502", res.StatusCode)
		}
	}
	if _, sockets := f.counts(); sockets != 5 {
		t.Fatalf("%d turns on the socket, want all 5", sockets)
	}
	if codexShunned(strings.TrimPrefix(up.URL, "http://")) {
		t.Fatal("the host was taken off its socket though HTTP answered nothing")
	}
}
