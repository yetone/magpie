package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/browserext"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

const (
	typedKey = "sunshine" // as short as one may be (access.ownSecret)
	longKey  = "0123456789abcdef0123456789abcdef"
)

// guessed serves with a key of the user's own value and one magpie made,
// the clock of the guesses held at the time it returns.
func guessed(t *testing.T) (h http.Handler, made string, clock *time.Time) {
	t.Helper()
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	_, secrets := newCaller(t, "made")
	for _, k := range []string{typedKey, longKey} {
		if _, err := access.Update("add-key", access.Change{Name: k, Secret: k}); err != nil {
			t.Fatal(err)
		}
	}
	cur := time.Unix(1_800_000_000, 0)
	resetAuthThrottle()
	t.Cleanup(resetAuthThrottle)
	guesses.Lock()
	guesses.now = func() time.Time { return cur }
	guesses.Unlock()
	return lanGuard(New().Handler()), secrets[0], &cur
}

type guessAsk struct {
	method, path, host, from string
	hdr                      []string
	// body is what is posted with key, nil to send key as the API key
	body func(key string) string
}

func (a guessAsk) do(h http.Handler, key string, more ...string) *httptest.ResponseRecorder {
	method, path := a.method, a.path
	if path == "" {
		method, path = "GET", "/v1/magpie/quotas"
	}
	body := ""
	if a.body != nil {
		body = a.body(key)
	}
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr, r.Host = a.from, a.host
	r.Header.Set("Content-Type", "application/json")
	if a.body == nil {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	for _, kv := range [][]string{a.hdr, more} {
		for i := 0; i+1 < len(kv); i += 2 {
			r.Header.Set(kv[i], kv[i+1])
		}
	}
	if a.body != nil { // a proof is bound to the address asked
		r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, net.Addr(&net.TCPAddr{IP: net.ParseIP("192.168.1.2"), Port: 3425})))
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// proofOf is what asks for the proof of key.
func proofOf(key string) string {
	b, _ := json.Marshal(map[string]string{"nonce": "00112233445566778899aabbccddeeff", "key_id": provider.RemoteKeyID(key)})
	return string(b)
}

const aLANHost = "192.168.1.2:3425"

// Every place a gateway key lets a request in tells a right one from a wrong
// one until too many wrong ones came from there, and then no more: 50 wrong
// keys got 429 while the 51st, the right one, got 200, so a short key was
// found at full speed.
func TestGuessedKeyIsNotToldApart(t *testing.T) {
	const loop = "127.0.0.1:5000"
	here := "127.0.0.1:3425"
	for _, c := range []struct {
		name string
		ask  guessAsk
		set  func(*settings.Settings)
	}{
		{name: "another computer", ask: guessAsk{from: "192.168.1.9:5000", host: aLANHost}},
		{name: "the proof of a key", ask: guessAsk{method: "POST", path: provider.RemoteProvePath, from: "192.168.1.9:5000", host: aLANHost,
			body: proofOf}},
		{name: "a sandboxed page", ask: guessAsk{from: loop, host: here, hdr: []string{"Origin", "null"}}},
		{name: "a localhost subdomain", ask: guessAsk{from: loop, host: here, hdr: []string{"Origin", "http://evil.localhost:8080"}}},
		{name: "a listed page", ask: guessAsk{from: loop, host: here, hdr: []string{"Origin", "https://listed.example"}},
			set: func(s *settings.Settings) { s.CORSOrigins = []string{"https://listed.example"} }},
		{name: "a rebound page", ask: guessAsk{from: loop, host: "evil.example:3425", hdr: []string{"Sec-Fetch-Mode", "cors"}}},
		{name: "a key asked here", ask: guessAsk{from: loop, host: here}, set: func(s *settings.Settings) { s.LocalKey = true }},
		{name: "usage reported", ask: guessAsk{method: "POST", path: "/v1/magpie/usage/requests", from: loop, host: here,
			hdr: []string{"User-Agent", "Mozilla/5.0"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, made, clock := guessed(t)
			if c.set != nil {
				s := settings.Load()
				c.set(&s)
				if err := settings.Save(s); err != nil {
					t.Fatal(err)
				}
			}
			same := func(a, b *httptest.ResponseRecorder) bool {
				return a.Code == b.Code && a.Body.String() == b.Body.String() && a.Header().Get("Retry-After") == b.Header().Get("Retry-After")
			}
			// it is a way in: the right key is told from a wrong one
			before := "Mozilla/5.0 (before)"
			if c.ask.body != nil {
				before = "magpie/before" // no browser asks for a proof
			}
			if right, wrong := c.ask.do(h, typedKey, "User-Agent", before), c.ask.do(h, "wrong-one", "User-Agent", before); right.Code == wrong.Code {
				t.Fatalf("the key lets nobody in here: %d %s", right.Code, right.Body)
			}
			for i := range guessBurst + 5 {
				c.ask.do(h, fmt.Sprintf("wrong-%d", i))
			}
			right, wrong := c.ask.do(h, typedKey), c.ask.do(h, "wrong-last")
			if !same(right, wrong) {
				t.Fatalf("the right key is told apart after %d wrong ones: %d %s, a wrong one %d %s", guessBurst+5, right.Code, right.Body, wrong.Code, wrong.Body)
			}
			if beside := c.ask.do(h, typedKey, "X-Api-Key", "wrong-beside"); !same(beside, wrong) {
				t.Errorf("the right key beside a wrong one is told apart: %d %s", beside.Code, beside.Body)
			}
			// the one let in before goes on, and so does a made key
			if w := c.ask.do(h, typedKey, "User-Agent", before); same(w, wrong) != (c.ask.hdr != nil && c.ask.hdr[1] == "null") {
				t.Errorf("who used the key before the wrong ones: %d %s", w.Code, w.Body)
			}
			if w := c.ask.do(h, made); same(w, wrong) {
				t.Errorf("a key magpie made is held: %d %s", w.Code, w.Body)
			}
			if w := c.ask.do(h, longKey); same(w, wrong) {
				t.Errorf("a long key is held: %d %s", w.Code, w.Body)
			}
			// and the key is read again once the tries are back
			*clock = clock.Add(2 * 10 * guessRefill)
			if w := c.ask.do(h, typedKey); same(w, wrong) {
				t.Errorf("the key is still held later: %d %s", w.Code, w.Body)
			}
		})
	}
}

// Nobody but the one guessing is held.
func TestGuessesHoldTheGuesserAlone(t *testing.T) {
	h, _, _ := guessed(t)
	guesser := guessAsk{from: "192.168.1.9:5000", host: aLANHost}
	other := guessAsk{from: "192.168.1.10:5000", host: aLANHost}
	flood := func() {
		for i := range guessBurst + 5 {
			guesser.do(h, fmt.Sprintf("wrong-%d", i))
		}
	}

	// a wrong key sent again and again (a client left with an old one), and
	// the placeholder agents are given, are no guesses
	for range guessBurst + 5 {
		guesser.do(h, "an-old-key")
		guesser.do(h, Token)
	}
	if w := guesser.do(h, typedKey); w.Code != 200 {
		t.Fatalf("the key beside a client with an old one: %d %s", w.Code, w.Body)
	}
	resetAuthThrottle()
	flood()
	if w := guesser.do(h, typedKey); w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" || !strings.Contains(w.Body.String(), "sk-magpie-") {
		t.Fatalf("the guesser: %d %v %s", w.Code, w.Header(), w.Body)
	}
	if w := other.do(h, typedKey); w.Code != 200 {
		t.Errorf("another computer: %d %s", w.Code, w.Body)
	}
	// this computer asks for no key, so none is held there, and the key is
	// still whose it is
	loop := guessAsk{from: "127.0.0.1:5000", host: "127.0.0.1:3425"}
	for i := range guessBurst + 5 {
		if w := loop.do(h, fmt.Sprintf("any-token-%d", i)); w.Code != 200 {
			t.Fatalf("this computer with any token: %d %s", w.Code, w.Body)
		}
	}
	asks := loop
	asks.method, asks.path, asks.body = "POST", provider.RemoteProvePath, proofOf
	for i := range guessBurst + 5 {
		if w := asks.do(h, fmt.Sprintf("any-token-%d", i), "User-Agent", "magpie/1"); w.Code != http.StatusNotFound {
			t.Fatalf("this computer asking for a proof: %d %s", w.Code, w.Body)
		}
	}
	if w := loop.do(h, typedKey); w.Code != 200 {
		t.Errorf("this computer: %d %s", w.Code, w.Body)
	}
	// behind one proxy, somebody the proxy tells apart who was let in before
	resetAuthThrottle()
	proxied := func(ip string) guessAsk {
		return guessAsk{from: "10.0.0.1:5000", host: "ai.example", hdr: []string{"X-Forwarded-For", ip}}
	}
	if w := proxied("203.0.113.7").do(h, typedKey); w.Code != 200 {
		t.Fatalf("behind the proxy: %d %s", w.Code, w.Body)
	}
	for i := range guessBurst + 5 {
		proxied(fmt.Sprintf("198.51.100.%d", i)).do(h, fmt.Sprintf("wrong-%d", i))
	}
	// the client's own port is another each time, and is not who it is
	if w := proxied("203.0.113.7:4711").do(h, typedKey); w.Code != 200 {
		t.Errorf("who was let in before, from another port: %d %s", w.Code, w.Body)
	}
	// a guesser that writes that client's address in front of its own
	if w := proxied("203.0.113.7, 198.51.100.9").do(h, typedKey); w.Code != http.StatusTooManyRequests {
		t.Errorf("a guesser naming who was let in: %d %s", w.Code, w.Body)
	}
	if w := proxied("203.0.113.7").do(h, typedKey); w.Code != 200 {
		t.Errorf("the one in use behind the proxy: %d %s", w.Code, w.Body)
	}
	if w := proxied("198.51.100.3").do(h, typedKey); w.Code != http.StatusTooManyRequests {
		t.Errorf("a guesser that names another address each time: %d %s", w.Code, w.Body)
	}
}

// What is kept stays small however many come.
func TestGuessesAreBounded(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	g := guessLimit{now: func() time.Time { return now }}
	r := httptest.NewRequest("GET", "/v1/models", nil)
	for i := range guessFromMax + 500 {
		a := netip.AddrFrom4([4]byte{10, byte(i >> 16), byte(i >> 8), byte(i)})
		r.RemoteAddr = netip.AddrPortFrom(a, 1).String()
		g.wrong(r, guessRemote, []string{"k"})
		g.right(r, guessRemote, "k")
	}
	if len(g.from) > guessFromMax+1 || len(g.known) > guessKnownMax {
		t.Fatalf("%d addresses, %d callers kept", len(g.from), len(g.known))
	}
	for i := range 200 {
		now = now.Add(guessRefill)
		g.wrong(r, guessRemote, []string{fmt.Sprint(i)})
	}
	for _, had := range g.from {
		if len(had.wrong) > guessWrongMax {
			t.Fatalf("%d wrong keys kept of one address", len(had.wrong))
		}
	}
	// the ones whose tries are back make room
	now = now.Add(time.Hour)
	r.RemoteAddr = "192.0.2.1:1"
	g.wrong(r, guessRemote, []string{"k"})
	if len(g.from) > 2 {
		t.Errorf("%d addresses kept after an hour", len(g.from))
	}
	// an IPv6 customer's addresses are one
	n := len(g.from)
	for i := range 300 {
		r.RemoteAddr = fmt.Sprintf("[2001:db8:1:%x::1]:1", i%256)
		g.wrong(r, guessRemote, []string{fmt.Sprint(i)})
	}
	if len(g.from) != n+1 {
		t.Errorf("one /56 is kept as %d", len(g.from)-n)
	}
}

// The browser extension's key at a container's published port.
func TestGuessedBrowserKeyIsNotToldApart(t *testing.T) {
	guessed(t)
	ask := func(key string) bool {
		r := httptest.NewRequest("GET", "/browser", nil)
		r.RemoteAddr, r.Host = "127.0.0.1:5000", "box.example:3425"
		r.Header.Set("Origin", browserext.Origin)
		r.Header.Set("Authorization", "Bearer "+key)
		_, ok := browserExtensionKey(r)
		return ok
	}
	for i := range guessBurst + 5 {
		if ask(fmt.Sprintf("wrong-%d", i)) {
			t.Fatal("a wrong key let in")
		}
	}
	if ask(typedKey) {
		t.Error("the right key is told apart after the wrong ones")
	}
	resetAuthThrottle()
	if !ask(typedKey) {
		t.Error("the right key isn't let in")
	}
}
