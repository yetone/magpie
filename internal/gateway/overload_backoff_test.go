package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// overloadedPool signs in Codex accounts me (acct-1) and spares (acct-2
// on), and serves ChatGPT's backend: acct-1 out of its allowance for two
// hours, every other account ChatGPT's 529 server_is_overloaded with the
// given Retry-After ("" for none), or the answer when its account is in
// answers. It says when each account was asked.
func overloadedPool(t *testing.T, retryAfter string, answers []string, spares ...string) func() map[string][]time.Time {
	t.Helper()
	codexSignedIn(t, spares...)
	var mu sync.Mutex
	asked := map[string][]time.Time{}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		acct := r.Header.Get("chatgpt-account-id")
		mu.Lock()
		asked[acct] = append(asked[acct], time.Now())
		mu.Unlock()
		for _, a := range answers {
			if a == acct {
				w.Header().Set("Content-Type", "text/event-stream")
				io.WriteString(w, sse(
					`data: {"type":"response.created","response":{"id":"r1","model":"gpt-5.5"}}`,
					`data: {"type":"response.output_text.delta","delta":"pong"}`,
					`data: {"type":"response.completed","response":{"id":"r1","usage":{"input_tokens":7,"output_tokens":1}}}`))
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		if acct == "acct-1" {
			w.WriteHeader(429)
			io.WriteString(w, `{"error":{"type":"usage_limit_reached","message":"The usage limit has been reached","plan_type":"plus","resets_in_seconds":7200}}`)
			return
		}
		if retryAfter != "" {
			w.Header().Set("Retry-After", retryAfter)
		}
		w.WriteHeader(529)
		io.WriteString(w, chatgptOverloaded)
	}))
	t.Cleanup(up.Close)
	was := provider.CodexBase
	provider.CodexBase = up.URL + "/backend-api/codex"
	t.Cleanup(func() { provider.CodexBase = was })
	return func() map[string][]time.Time {
		mu.Lock()
		defer mu.Unlock()
		out := map[string][]time.Time{}
		for k, v := range asked {
			out[k] = append([]time.Time(nil), v...)
		}
		return out
	}
}

// codexAskTold is codexAskOn with the reply's headers.
func codexAskTold(s *Server) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(`{"model":"gpt-5.5","stream":true,"input":"ping"}`))
	req.Header.Set("Authorization", "Bearer chatgpt-token")
	req.Header.Set("chatgpt-account-id", "acct-1")
	s.Handler().ServeHTTP(rec, req)
	return rec
}

// 希莉綾 on Discord: a pool of ChatGPT accounts, A out of its allowance,
// B answering 529 server_is_overloaded, and Codex asking again. Each of
// Codex's requests asked B again and again (seven times in 33s, at 0, 1,
// 3, 5, 9, 17 and 33s, measured against this fake with production
// pauses), and the next request started over: 17 asks of B in 70s for
// three requests. Two Business accounts that met days of 529s were
// banned. Now B is asked twice a request at most, the second time after
// its overload rest, and a request that comes while B still rests is told
// the 529 at once, with a Retry-After, without asking ChatGPT. The agent
// is told B's overload, not A's usage limit.
func TestOverloadedPoolNotHammered(t *testing.T) {
	asked := overloadedPool(t, "", nil, "b@example.com")
	pause := retryPause
	retryPause = 100 * time.Millisecond // an overload rests 2.4s to 3.6s
	t.Cleanup(func() { retryPause = pause })
	s := New()
	for i := range 3 {
		start := time.Now()
		rec := codexAskTold(s)
		took := time.Since(start)
		t.Logf("request %d: %v, told %d %q, Retry-After %q", i+1, took.Round(time.Millisecond), rec.Code, rec.Body.String(), rec.Header().Get("Retry-After"))
		// a stream that waited was told 200 at once, its keepalives
		// holding Codex, and the overload in the stream
		if rec.Code != 529 && (rec.Code != 200 || !strings.Contains(rec.Body.String(), "overloaded")) || strings.Contains(rec.Body.String(), "usage limit") {
			t.Fatalf("request %d: told %d %s, want B's overload", i+1, rec.Code, rec.Body)
		}
		if i > 0 {
			if rec.Code != 529 {
				t.Errorf("request %d told %d, want the 529 at once", i+1, rec.Code)
			}
			if took > time.Second {
				t.Errorf("request %d took %v: B was waited for, or asked, while it rests", i+1, took)
			}
			if ra, _ := strconv.Atoi(rec.Header().Get("Retry-After")); ra < 1 {
				t.Errorf("request %d: Retry-After %q, want when B is back", i+1, rec.Header().Get("Retry-After"))
			}
		}
	}
	b := asked()["acct-2"]
	if len(b) == 0 || len(b) > 2 {
		t.Fatalf("B was asked %d times for three requests, want 1 or 2", len(b))
	}
	if len(b) == 2 {
		if gap := b[1].Sub(b[0]); gap < 2*time.Second {
			t.Fatalf("B asked again %v after its 529, before its overload rest ended", gap)
		}
	}
}

// A Retry-After longer than the overload's own rest is honoured: B is
// asked again no sooner than it says, and only once more.
func TestOverloadedPoolHonoursRetryAfter(t *testing.T) {
	asked := overloadedPool(t, "2", nil, "b@example.com")
	pause := retryPause
	retryPause = 10 * time.Millisecond // an overload rests 240ms to 360ms
	t.Cleanup(func() { retryPause = pause })
	s := New()
	if rec := codexAskTold(s); rec.Code != 529 && (rec.Code != 200 || !strings.Contains(rec.Body.String(), "overloaded")) {
		t.Fatalf("told %d %s, want B's overload", rec.Code, rec.Body)
	}
	b := asked()["acct-2"]
	if len(b) == 0 || len(b) > 2 {
		t.Fatalf("B was asked %d times in one request, want 1 or 2", len(b))
	}
	if len(b) == 2 && b[1].Sub(b[0]) < 2*time.Second-50*time.Millisecond {
		t.Fatalf("B asked again %v after a Retry-After of 2s", b[1].Sub(b[0]))
	}
}

// With an account left to ask, an overloaded one is passed over, and
// while it rests it isn't asked first again: the next request goes
// straight to the one that answers.
func TestOverloadedAccountPassedOver(t *testing.T) {
	asked := overloadedPool(t, "", []string{"acct-3"}, "b@example.com", "c@example.com")
	pause := retryPause
	retryPause = 100 * time.Millisecond
	t.Cleanup(func() { retryPause = pause })
	if err := provider.SetRouting("codex", provider.Ordered); err != nil {
		t.Fatal(err)
	}
	s := New()
	for i := range 3 {
		if rec := codexAskTold(s); rec.Code != 200 {
			t.Fatalf("request %d: told %d %s, want C's answer", i+1, rec.Code, rec.Body)
		}
	}
	if b := asked()["acct-2"]; len(b) != 1 {
		t.Fatalf("B was asked %d times for three requests C answered, want once", len(b))
	}
}

// Codex's /goal sends turn after turn for hours (希莉綾 on Discord, gpt
// astra), so whatever one request asks is multiplied by the run. The
// overload rest is the account's, not the request's: across a run of
// back-to-back requests B is asked less and less often, the rest
// doubling each time it is overloaded again, and every request that
// comes while it rests is told so at once.
func TestOverloadedPoolLongRunBacksOff(t *testing.T) {
	asked := overloadedPool(t, "", nil, "b@example.com")
	pause := retryPause
	retryPause = 10 * time.Millisecond // rests of 300ms, 600ms, 1.2s, 2.4s, 4.8s, then 6s, a fifth either way
	t.Cleanup(func() { retryPause = pause })
	s := New()
	start := time.Now()
	requests := 0
	for time.Since(start) < 8*time.Second {
		codexAskTold(s)
		requests++
		time.Sleep(20 * time.Millisecond)
	}
	b := asked()["acct-2"]
	t.Logf("%d requests in %v, B asked %d times", requests, time.Since(start).Round(time.Millisecond), len(b))
	if len(b) > 10 {
		t.Fatalf("B was asked %d times in 8s of requests, want 10 at most: its rest doesn't climb across requests", len(b))
	}
	if len(b) < 3 {
		t.Fatalf("B was asked %d times, the test proves nothing", len(b))
	}
	if gap := b[len(b)-1].Sub(b[len(b)-2]); gap < 1500*time.Millisecond {
		t.Fatalf("B's last two asks %v apart, want the rest climbed past 1.5s", gap)
	}
}

// PaulT on Discord: the Codex app "thinking" for over 40 minutes, every
// account answering 529, until it was stopped by hand. One request kept
// asking the accounts for as long as its patience allowed, Codex sent it
// again on the error, and each time it started over. Now a request ends
// within its patience whatever the accounts say of when they are back,
// and the agent's own retries while they rest are told the 529 at once:
// five requests in a row (Codex's request and its four retries) take
// about one request's wait, and no account is asked more than twice a
// request.
func TestOverloadedRequestsEndWithinPatience(t *testing.T) {
	for _, x := range []struct {
		retryAfter string
		patience   time.Duration
	}{
		{"1", 3 * time.Second},    // back within the patience, again and again
		{"600", 60 * time.Second}, // back long after it: nothing to wait for
		{"", 3 * time.Second},     // no Retry-After: the overload ladder
	} {
		t.Run("Retry-After="+x.retryAfter, func(t *testing.T) {
			asked := overloadedPool(t, x.retryAfter, nil, "b@example.com", "c@example.com", "d@example.com")
			pause, was := retryPause, singlePatience
			retryPause, singlePatience = 10*time.Millisecond, x.patience
			t.Cleanup(func() { retryPause, singlePatience = pause, was })
			s := New()
			bound := min(x.patience, 3*time.Second) + 1500*time.Millisecond
			start := time.Now()
			for i := range 5 {
				before := asked()
				at := time.Now()
				rec := codexAskTold(s)
				took := time.Since(at)
				for acct, times := range asked() {
					if n := len(times) - len(before[acct]); acct != "acct-1" && n > overloadAsks {
						t.Errorf("request %d asked %s %d times", i+1, acct, n)
					}
				}
				t.Logf("request %d: %v, told %d, Retry-After %q", i+1, took.Round(time.Millisecond), rec.Code, rec.Header().Get("Retry-After"))
				if rec.Code != 529 && (rec.Code != 200 || !strings.Contains(rec.Body.String(), "overloaded")) {
					t.Fatalf("request %d: told %d %s, want the overload", i+1, rec.Code, rec.Body)
				}
				if took > bound {
					t.Errorf("request %d took %v, past its patience %v", i+1, took, x.patience)
				}
			}
			// (with no Retry-After a request may come as a rest ends, and
			// wait out the next step within its patience: the ladder)
			if total := time.Since(start); x.retryAfter != "" && total > bound+time.Second {
				t.Errorf("five requests took %v: the agent's retries were waited on again", total)
			}
		})
	}
}
