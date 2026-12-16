package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// What the ChatGPT backend says of a seat it is throttling: its
// server_is_overloaded carries the wait in the error's own headers, not
// the reply's (#9332, measured at 301 to 375s; DongMou85990 on X).
const (
	carriedOverloadError = `{"type":"service_unavailable_error","code":"server_is_overloaded","message":"Our servers are currently overloaded. Please try again later.","headers":{"retry-after":"371","retry-after-ms":"371000"}}`
	carriedOverloaded    = `{"error":` + carriedOverloadError + `}`
	carriedWait          = 371 * time.Second
)

// carriedOverloadedFailed is the same said in a stream, as Codex's
// response.failed.
var carriedOverloadedFailed = `event: response.failed` + "\n" + `data: {"type":"response.failed","response":{"id":"r0","status":"failed","error":` + carriedOverloadError + `}}`

// The wait a failure's body carries is read in each shape it comes in,
// as Codex reads it (codex-rs sse/responses_error.rs), and never over
// one the reply's headers said.
func TestCarriedWaitRead(t *testing.T) {
	now := time.Now()
	eventMsg := func(data string) []byte {
		_, _, msg := eventOf("", []byte(data))
		return []byte(msg)
	}
	for _, x := range []struct {
		name   string
		header http.Header
		body   []byte
		want   time.Duration
	}{
		{"http error", http.Header{}, []byte(carriedOverloaded), carriedWait},
		{"stream response.failed", http.Header{}, eventMsg(`{"type":"response.failed","response":{"id":"r0","status":"failed","error":` + carriedOverloadError + `}}`), carriedWait},
		{"error event, headers beside its error", http.Header{}, eventMsg(`{"type":"error","error":{"code":"server_is_overloaded","message":"Our servers are currently overloaded."},"headers":{"retry-after":42}}`), 42 * time.Second},
		{"ms alone", nil, []byte(`{"error":{"code":"server_is_overloaded","headers":{"Retry-After-Ms":"1500"}}}`), 1500 * time.Millisecond},
		{"the reply's own first", http.Header{"Retry-After": {"7"}}, []byte(carriedOverloaded), 7 * time.Second},
		{"none carried", http.Header{}, []byte(overloadedStatus), 0},
		{"other headers", http.Header{}, []byte(`{"error":{"code":"server_is_overloaded","headers":{"x-request-id":"abc"}}}`), 0},
		{"not an object", http.Header{}, []byte(`"headers" retry-after 9`), 0},
		{"a value that isn't one", http.Header{}, []byte(`{"error":{"headers":{"retry-after":{"s":9}}}}`), 0},
	} {
		t.Run(x.name, func(t *testing.T) {
			if got := retryAfter(withCarriedWait(x.header, x.body), now); got.Round(time.Second) != x.want.Round(time.Second) {
				t.Fatalf("read %v from %s, want %v", got, x.body, x.want)
			}
		})
	}
	// the error event's message is still the vendor's words, its status
	// still the overload's
	kind, status, msg := eventOf("", []byte(`{"type":"error","error":{"code":"server_is_overloaded","message":"Our servers are currently overloaded."},"headers":{"retry-after":"42"}}`))
	if kind != eventError || status != 529 || provider.APIError([]byte(msg), "") != "Our servers are currently overloaded." {
		t.Fatalf("error event read as %d %d %q", kind, status, msg)
	}
	var v map[string]any
	if json.Unmarshal([]byte(msg), &v) != nil || v["code"] != "server_is_overloaded" {
		t.Fatalf("the error event's error is no longer itself: %s", msg)
	}
	// a reply that carries nothing keeps its own headers, not a copy
	h := http.Header{"X-A": {"1"}}
	if got := withCarriedWait(h, []byte(overloadedStatus)); got == nil || got.Get("X-A") != "1" || got.Get("Retry-After") != "" {
		t.Fatalf("header changed: %v", got)
	}
}

// A ChatGPT seat the backend says is overloaded for 371s rests its model
// at least that long, in a group of the user's accounts as on Codex's
// one: its wait carried in the error's body, over HTTP and in a stream.
// Before, it rested on the ladder alone — 30s, 60s, 120s — and was asked
// again in each of its six minutes, a 529 every time, and the agent got
// the error (DongMou85990 on X: "529 · 失败 · 它休息 2 分钟").
func TestOverloadRestsTheWaitItsBodyCarries(t *testing.T) {
	for name, refuse := range map[string]func(w http.ResponseWriter){
		"status": func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(529)
			io.WriteString(w, carriedOverloaded)
		},
		"stream": func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, sse(append(slices.Clone(overloadedLead), carriedOverloadedFailed)...))
		},
	} {
		t.Run(name, func(t *testing.T) {
			codexSignedIn(t, "b@example.com", "c@example.com")
			if err := provider.SetRouting("codex", provider.Ordered); err != nil {
				t.Fatal(err)
			}
			var tried []string
			chatgptRefusing(t, &tried, refuse, "acct-2")
			s := New()
			if code, out := codexAskOn(s, `{"model":"gpt-6-sol","stream":true,"input":"ping"}`); code != 200 {
				t.Fatalf("%d %s", code, out)
			}
			for _, who := range []string{"codex@me@example.com", "codex@b@example.com"} {
				r, ok := restOf(who + "/gpt-6-sol")
				if !ok {
					t.Fatalf("%s's model doesn't rest (tried %v)", who, tried)
				}
				if d := time.Until(r.Until); r.By != "overloaded" || d < carriedWait-5*time.Second || d > overloadRestMost {
					t.Fatalf("%s rests %v by %s, the backend said %v", who, d.Round(time.Second), r.By, carriedWait)
				}
			}
			rt := lastRoute(s)
			for _, tr := range rt.Tries[:len(rt.Tries)-1] {
				if tr.Fail != failOverloaded {
					t.Errorf("try %s reads %d · %q, want %q", tr.ID, tr.Status, tr.Fail, failOverloaded)
				}
			}
			// the next request leaves them be
			tried = nil
			if code, out := codexAskOn(s, `{"model":"gpt-6-sol","stream":true,"input":"ping"}`); code != 200 || slices.Contains(tried, "acct-1") || slices.Contains(tried, "acct-2") {
				t.Fatalf("%d %s, asked %v", code, out, tried)
			}
		})
	}
}

// Codex's one account, the backend saying it is overloaded for 371s:
// not asked again in place a second later — Codex itself waits the 371s
// — and its model held that long for the turns after (noteCodexOverload).
// Before, it was asked 1+lastRetries times in the turn, and again on the
// next turn 30s later.
func TestCodexOneAccountWaitsItsBodyCarries(t *testing.T) {
	for name, failed := range map[string]reply{
		"status": {529, "application/json", carriedOverloaded},
		"stream": {200, "", sse(append(slices.Clone(overloadedLead), carriedOverloadedFailed)...)},
	} {
		t.Run(name, func(t *testing.T) {
			o := &overloadedBackend{replies: []reply{failed, {200, "", codexAnswer}}}
			oneCodexAccount(t, o)
			code, body := codexPost(t, oneAccountTurn)
			if o.asked() != 1 || strings.Contains(body, "hello") || !strings.Contains(body, "server_is_overloaded") {
				t.Fatalf("asked %d times: %d %q", o.asked(), code, body)
			}
			h, _, ok := overloadHold("gpt-5.5")
			if d := time.Until(h.until); !ok || d < carriedWait-5*time.Second || d > overloadRestMost {
				t.Fatalf("held %v for %v, the backend said %v", ok, d.Round(time.Second), carriedWait)
			}
			codexPost(t, oneAccountTurn)
			if o.asked() != 1 {
				t.Fatalf("the turn after asked the backend: %d asks", o.asked())
			}
		})
	}
}
