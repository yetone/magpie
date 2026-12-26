package gateway

import (
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// What celestial_eagle_99230's request log had from the ChatGPT backend on
// /backend-api/codex/responses (Discord, v0.1.2670, eight Plus accounts on
// gpt-6-sol): a 529 whose error is the server's overload.
const chatgptOverloaded = `{"error":{"type":"service_unavailable_error","code":"server_is_overloaded","message":"Our servers are currently overloaded. Please try again later."}}`

// An upstream overload is the vendor's moment, not the account's fault:
// every Codex account that met ChatGPT's 529 server_is_overloaded rests
// its model alone, on a ladder of its own (restOverload, a Retry-After
// honoured), and counts no failure on the account's ladder, however
// often it comes. Before, each overload counted
// as the account failing: "failed 5 times in a row", every one of the
// eight accounts resting up to the 10-minute cap, and nothing left to
// answer the user (celestial_eagle_99230 on Discord).
func TestOverloadRestsNoAccount(t *testing.T) {
	codexSignedIn(t, "b@example.com", "c@example.com")
	if err := provider.SetRouting("codex", provider.Ordered); err != nil {
		t.Fatal(err)
	}
	var tried []string
	chatgptRefusing(t, &tried, func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(529)
		io.WriteString(w, chatgptOverloaded)
	}, "acct-2")
	s := New()
	// every request of the spell: the first two accounts overloaded, the
	// third answers
	rested := 0
	for range 6 {
		restingUntil.Lock()
		for k := range restingUntil.m {
			restingUntil.m[k] = time.Now().Add(-time.Second)
		}
		restingUntil.Unlock()
		if code, out := codexAskOn(s, `{"model":"gpt-6-sol","stream":true,"input":"ping"}`); code != 200 {
			t.Fatalf("%d %s", code, out)
		}
		for _, who := range []string{"codex@me@example.com", "codex@b@example.com"} {
			if r, ok := restOf(who); ok {
				t.Fatalf("%s rests whole for an overload: %+v", who, r)
			}
			r, ok := restOf(who + "/gpt-6-sol")
			if !ok {
				continue
			}
			rested++
			if r.Why != failOther || r.By != "overloaded" || r.Model != "gpt-6-sol" || time.Until(r.Until) > 7*time.Second {
				t.Fatalf("%s rests %v by %s, %d failures in a row, for an overload", who, time.Until(r.Until).Round(time.Second), r.By, r.Failures)
			}
		}
	}
	if rested == 0 {
		t.Fatalf("no account's model rests (tried %v): the test proves nothing", tried)
	}
}

// The rest an overload takes climbs on a ladder of its own, for every
// vendor's way of saying it: overloadRest() the first time, twice as long
// each time it is overloaded again once its rest is over, up to 20 times
// that, each a fifth either way at random; a Retry-After longer than that
// is honoured up to overloadRestMost. Flat at 30s, an account answering
// 529 for days was asked again every half a minute and more (希莉綾 on
// Discord: two ChatGPT Business accounts banned). The account's own
// failures, a 401 and a usage limit, rest it as before, and climb the
// account's ladder from the first step, the overloads counting nothing
// on it.
func TestOverloadRestClimbsOnItsOwnLadder(t *testing.T) {
	fresh(t)
	// the rests at their real length (overloadRest() 30s), not the 30ms
	// the package's retryPause of 1ms makes them (retry_test.go's init):
	// "overloaded again while it still rests" is asked right after the
	// rest is taken, and a 24ms rest could end in between on a loaded
	// race runner, read as a rest over and climbed (#10138)
	pause := retryPause
	retryPause = time.Second
	t.Cleanup(func() { retryPause = pause })
	s := New()
	c := candidate{p: provider.Provider{ID: "codex", Account: &provider.Account{Agent: "codex", User: "me@example.com"}}, model: "gpt-6-sol", rest: "codex@me@example.com"}
	over := func() {
		restingUntil.Lock()
		for k := range restingUntil.m {
			restingUntil.m[k] = time.Now().Add(-time.Second)
		}
		restingUntil.Unlock()
	}
	for _, x := range []struct {
		name   string
		status int
		body   string
	}{
		{"chatgpt 529", 529, chatgptOverloaded},
		{"chatgpt stream", 529, `{"error":{"code":"server_is_overloaded","message":"Our servers are currently overloaded. Please try again later."}}`},
		{"anthropic 529", 529, `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`},
		{"gemini 503", 503, `{"error":{"code":503,"message":"The model is overloaded. Please try again later.","status":"UNAVAILABLE"}}`},
	} {
		t.Run(x.name, func(t *testing.T) {
			forgetRouting()
			for i := range 8 {
				over()
				r := s.restAfter(&c, x.status, http.Header{}, []byte(x.body))
				step := min(overloadRest()<<i, 20*overloadRest())
				lo, hi := time.Duration(float64(step)*0.8)-50*time.Millisecond, time.Duration(float64(step)*1.2)
				if d := time.Until(r.Until); r.Why != failOther || r.Failures != i+1 || r.Key != c.restID() || r.By != "overloaded" || d < lo || d > hi {
					t.Fatalf("overload %d: rests %s %v by %s, %d in a row; want %v..%v", i+1, r.Key, d, r.By, r.Failures, lo, hi)
				}
				// overloaded again while it still rests (another request
				// that took it before the rest): the ladder stays where it is
				if again := s.restAfter(&c, x.status, http.Header{}, []byte(x.body)); again.Failures != i+1 {
					t.Fatalf("overload %d again while resting: %d in a row", i+1, again.Failures)
				}
			}
			// an answer ends the spell: the next overload is the first step
			over()
			servedCandidate(&c, 10)
			if r := s.restAfter(&c, x.status, http.Header{}, []byte(x.body)); r.Failures != 1 || time.Until(r.Until) > time.Duration(float64(overloadRest())*1.2) {
				t.Fatalf("after an answer: %d in a row, %v", r.Failures, time.Until(r.Until))
			}
			// so does a long quiet
			over()
			routed.Lock()
			run := routed.overloads[c.restID()]
			run.at = run.at.Add(-overloadForget)
			routed.overloads[c.restID()] = run
			routed.Unlock()
			if r := s.restAfter(&c, x.status, http.Header{}, []byte(x.body)); r.Failures != 1 {
				t.Fatalf("after %v quiet: %d in a row", overloadForget, r.Failures)
			}
		})
	}

	h := http.Header{}
	h.Set("Retry-After", "600")
	over()
	if r := s.restAfter(&c, 529, h, []byte(chatgptOverloaded)); r.By != "overloaded" || time.Until(r.Until) < 599*time.Second || time.Until(r.Until) > overloadRestMost {
		t.Fatalf("Retry-After 600: rests %v by %s", time.Until(r.Until).Round(time.Second), r.By)
	}

	// a plain 5xx is the account's failure, as before: the first step,
	// not one past the overloads
	over()
	if r := s.restAfter(&c, 500, http.Header{}, []byte(`{"error":{"message":"An error occurred while processing your request.","type":"server_error"}}`)); r.Failures != 1 || r.By != "backoff" {
		t.Fatalf("a 500 after the overloads: %d failures by %s", r.Failures, r.By)
	}
	over()
	if r := s.restAfter(&c, 401, http.Header{}, []byte(`{"error":{"message":"Your authentication token has expired.","code":"token_expired"}}`)); r.Key != c.restKey() || r.Failures != 2 {
		t.Fatalf("a 401 rests %s, %d failures", r.Key, r.Failures)
	}
	over()
	if r := s.restAfter(&c, 429, http.Header{}, []byte(`{"error":{"type":"usage_limit_reached","message":"The usage limit has been reached"}}`)); r.Why != failQuota {
		t.Fatalf("a usage limit rests as %s", r.Why)
	}
}
