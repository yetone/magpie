package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/netproxy"
)

// 蛋仔 on Discord (12-14): with many ChatGPT accounts on Usage, a few of
// them said "As of … — couldn't be read just now" and "Couldn't reach
// ChatGPT" while the others read, a refresh cleared it, and it came back
// a while later. Every account's read goes to one host over HTTP/1.1
// (codexBackend), whose transport keeps two idle connections to it; HTTP/1.1
// has no ping to find one whose path died while it sat idle (a proxy's
// way out, a NAT forgetting the flow), so the next reads handed one waited
// out their whole 20 seconds and failed, and nothing tried again. A dead
// connection, or one dropped as it was dialled, is now tried once more on
// a connection of its own.

type usageConnKey struct{}

// chatgptConnFake is /wham/usage behind a path that goes wrong per
// connection: silent says what a connection's nth request (0 its first)
// meets, never answered while the client holds the connection; dropped
// says whether the kth connection dialled is closed before any answer.
type chatgptConnFake struct {
	mu    sync.Mutex
	seen  map[net.Conn]int
	conns int
	reqs  int
}

func chatgptUsageFake(t *testing.T, silent func(nth int) bool, dropped func(k int) bool) *chatgptConnFake {
	t.Helper()
	f := &chatgptConnFake{seen: map[net.Conn]int{}}
	stop := make(chan struct{})
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/backend-api/wham/usage" {
			w.WriteHeader(404)
			return
		}
		c := r.Context().Value(usageConnKey{}).(net.Conn)
		f.mu.Lock()
		nth := f.seen[c]
		f.seen[c]++
		f.reqs++
		f.mu.Unlock()
		if silent(nth) {
			// the path died: the request went out, nothing comes back
			select {
			case <-r.Context().Done():
			case <-stop:
			}
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"plan_type": "plus", "rate_limit": map[string]any{
			"primary_window": map[string]any{"used_percent": 12, "limit_window_seconds": 18000}}})
	}))
	srv.Config.ConnContext = func(ctx context.Context, c net.Conn) context.Context {
		f.mu.Lock()
		k := f.conns
		f.conns++
		f.mu.Unlock()
		if dropped(k) {
			c.Close() // closed as it was dialled: the request reads EOF
		}
		return context.WithValue(ctx, usageConnKey{}, c)
	}
	srv.Start()
	t.Cleanup(func() { close(stop); srv.Close() })
	old := CodexBase
	CodexBase = srv.URL + "/backend-api/codex"
	t.Cleanup(func() { CodexBase = old })
	// as magpie sends them: through netproxy's transports, the ChatGPT
	// backend's over HTTP/1.1 (netproxy.Install)
	oldT := http.DefaultClient.Transport
	http.DefaultClient.Transport = netproxy.Dispatch(http.DefaultTransport.(*http.Transport).Clone())
	t.Cleanup(func() { http.DefaultClient.Transport = oldT })
	oldTry, oldPause := accountTry, accountRetryPause
	accountTry, accountRetryPause = 300*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() { accountTry, accountRetryPause = oldTry, oldPause })
	return f
}

func (f *chatgptConnFake) counts() (conns, reqs int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.conns, f.reqs
}

// The reporter's case: many accounts read at once, read again a minute
// later, the connections kept from the first read gone dead. Every
// account reads, none says it couldn't, and none waits out its 20s.
func TestChatGPTUsageReadsPastADeadConnection(t *testing.T) {
	home := signIn(t)
	rememberLogins(true)
	users := []string{"me@example.com"}
	for i := range 7 {
		u := fmt.Sprintf("plus%d@example.com", i)
		codexSignIn(t, home, u, "r-"+u)
		rememberLogins(true)
		users = append(users, u)
	}
	f := chatgptUsageFake(t, func(nth int) bool { return nth > 0 }, func(int) bool { return false })
	old := subscriptionTimeout
	subscriptionTimeout = 5 * time.Second
	t.Cleanup(func() { subscriptionTimeout = old })

	for round := range 3 {
		loginUsageCache.Lock()
		loginUsageCache.m = nil
		loginUsageCache.Unlock()
		start := time.Now()
		u := LoginUsage(context.Background(), "codex")
		took := time.Since(start)
		var failed []string
		for _, user := range users {
			q := u[user]
			if q.Error != "" || q.ReadError != "" || len(q.Windows) != 1 || q.Windows[0].Used != 12 {
				failed = append(failed, fmt.Sprintf("%s: error %q read error %q windows %+v", user, q.Error, q.ReadError, q.Windows))
			}
		}
		if len(failed) > 0 {
			t.Fatalf("round %d, %d of %d accounts not read (in %s):\n%s", round+1, len(failed), len(users), took, strings.Join(failed, "\n"))
		}
		if took >= subscriptionTimeout {
			t.Fatalf("round %d took %s, the read's whole time", round+1, took)
		}
	}
	if conns, reqs := f.counts(); conns < len(users) {
		t.Fatalf("%d connections for %d requests", conns, reqs)
	}
}

// A connection dropped as it was dialled (a proxy turning one of a burst
// away) is a read tried once more, on a connection of its own: Go tries
// again only a request that went out on a connection used before.
func TestChatGPTUsageReadTriesADroppedConnectionAgain(t *testing.T) {
	isolate(t)
	f := chatgptUsageFake(t, func(int) bool { return false }, func(k int) bool { return k == 0 })
	plan, ws, _, _, _, err := codexWindows(context.Background(), "tok", "acct")
	if err != nil || plan != "plus" || len(ws) != 1 {
		t.Fatalf("plan %q windows %+v err %v", plan, ws, err)
	}
	if conns, reqs := f.counts(); conns != 2 || reqs != 1 {
		t.Fatalf("%d connections, %d requests: want the dropped one and one more", conns, reqs)
	}
}

// A read that fails again is told as it is, after two tries and no
// more: the card still says ChatGPT couldn't be reached, in words the
// last reading kept stands under (passing).
func TestChatGPTUsageReadFailingAgainSaysSo(t *testing.T) {
	isolate(t)
	t.Run("dropped", func(t *testing.T) {
		f := chatgptUsageFake(t, func(int) bool { return false }, func(int) bool { return true })
		_, _, _, _, _, err := codexWindows(context.Background(), "tok", "acct")
		if err == nil || !strings.HasPrefix(err.Error(), "couldn't reach chatgpt.com for the usage read: ") || !passing.MatchString(err.Error()) {
			t.Fatalf("said %v", err)
		}
		if conns, _ := f.counts(); conns != 2 {
			t.Fatalf("%d connections, want 2 tries", conns)
		}
	})
	t.Run("silent", func(t *testing.T) {
		f := chatgptUsageFake(t, func(int) bool { return true }, func(int) bool { return false })
		start := time.Now()
		_, _, _, _, _, err := codexWindows(context.Background(), "tok", "acct")
		if err == nil || !strings.HasPrefix(err.Error(), "couldn't reach chatgpt.com for the usage read: ") || !strings.Contains(err.Error(), "no answer") || !passing.MatchString(err.Error()) {
			t.Fatalf("said %v", err)
		}
		if _, reqs := f.counts(); reqs != 2 {
			t.Fatalf("%d requests, want 2 tries", reqs)
		}
		if took := time.Since(start); took > 10*accountTry {
			t.Fatalf("took %s", took)
		}
	})
	// the caller's own time running out is not tried again
	t.Run("caller gave up", func(t *testing.T) {
		f := chatgptUsageFake(t, func(int) bool { return true }, func(int) bool { return false })
		accountTry = time.Minute
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		_, _, _, _, _, err := codexWindows(ctx, "tok", "acct")
		if err == nil || !strings.Contains(err.Error(), "deadline exceeded") {
			t.Fatalf("said %v", err)
		}
		if _, reqs := f.counts(); reqs != 1 {
			t.Fatalf("%d requests, want 1", reqs)
		}
	})
}

// Go's words for a connection the path dropped say nothing about the
// account: the last reading stands under them as under EOF.
func TestDroppedConnectionWordsArePassing(t *testing.T) {
	for _, s := range []string{
		"couldn't reach chatgpt.com for the usage read: http: server closed idle connection",
		"couldn't reach chatgpt.com for the usage read: write tcp 127.0.0.1:50000->127.0.0.1:7901: write: broken pipe",
		"couldn't reach chatgpt.com for the usage read: net/http: HTTP/1.x transport connection broken: malformed HTTP response",
		"couldn't reach chatgpt.com for the usage read: EOF",
	} {
		if !passing.MatchString(s) {
			t.Errorf("%q isn't passing", s)
		}
	}
	for _, s := range []string{"couldn't reach chatgpt.com for the usage read: tls: failed to verify certificate: x509: certificate signed by unknown authority", "HTTP 401: token expired"} {
		if passing.MatchString(s) {
			t.Errorf("%q is passing", s)
		}
	}
}
