package gateway

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// #1421 (LoneFireBlossom): an agent that retries and fails over by itself
// wants the last one left's 429, busy moment or dropped connection at
// once. With RetryInPlaceOff the provider isn't asked again in place
// (passing), nor in its patience's rounds; without it, as before, the
// same failures are asked again and answered.
func TestRetryInPlaceOffTellsTheAgentAtOnce(t *testing.T) {
	limited := reply{429, "", `{"error":{"message":"Rate limit exceeded, please try again later"}}`}
	busy := reply{503, "", `{"error":{"message":"upstream connect error"}}`}
	for _, x := range []struct {
		name  string
		first reply
	}{{"429", limited}, {"busy", busy}} {
		for _, off := range []bool{false, true} {
			fresh(t)
			a := &scripted{replies: []reply{x.first, x.first, {200, "", chatOK}}}
			if off {
				// An upstream "true" cannot override the user's setting.
				a.limited = http.Header{"X-Should-Retry": {"true"}}
			}
			up := httptest.NewServer(a)
			t.Cleanup(up.Close)
			if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "k", Models: []string{"m"}, Chat: up.URL + "/v1", RetryInPlaceOff: off}); err != nil {
				t.Fatal(err)
			}
			code, body := postAs(t, New(), "", `{"model":"a/m","messages":[{"role":"user","content":"hi"}]}`)
			if off && (code != x.first.code || a.n != 1) {
				t.Errorf("%s, off: %d after %d tries, want the vendor's %d at once: %s", x.name, code, a.n, x.first.code, body)
			}
			if !off && (code != 200 || a.n != 3) {
				t.Errorf("%s, on: %d after %d tries, want it asked again and answered: %s", x.name, code, a.n, body)
			}
		}
	}

	// a connection the vendor drops before it answers
	for _, off := range []bool{false, true} {
		fresh(t)
		var n atomic.Int32
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// the whole request read first: dropped before the body went
			// out, the try is resent as never sent (replayable, #5519),
			// whatever RetryInPlaceOff says, and counted twice (#9903)
			io.Copy(io.Discard, r.Body)
			if n.Add(1) == 1 {
				c, _, _ := w.(http.Hijacker).Hijack()
				c.(*net.TCPConn).SetLinger(0)
				c.Close()
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(chatOK))
		}))
		t.Cleanup(up.Close)
		if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "k", Models: []string{"m"}, Chat: up.URL + "/v1", RetryInPlaceOff: off}); err != nil {
			t.Fatal(err)
		}
		code, body := postAs(t, New(), "", `{"model":"a/m","messages":[{"role":"user","content":"hi"}]}`)
		if off && (code == 200 || n.Load() != 1) {
			t.Errorf("dropped, off: %d after %d tries, want the failure at once: %s", code, n.Load(), body)
		}
		if !off && (code != 200 || !strings.Contains(body, "hello") || n.Load() != 2) {
			t.Errorf("dropped, on: %d after %d tries: %s", code, n.Load(), body)
		}
	}
}

// In a group the member set never to be asked again isn't, while the
// other members' rounds go on: the one that answers on its second ask
// still does.
func TestRetryInPlaceOffInAGroup(t *testing.T) {
	fresh(t)
	limited := reply{429, "", `{"error":{"message":"Rate limit exceeded, please try again later"}}`}
	a := &scripted{replies: []reply{limited}}
	b := &scripted{replies: []reply{limited, {200, "", chatOK}}}
	for id, s := range map[string]*scripted{"a": a, "b": b} {
		up := httptest.NewServer(s)
		t.Cleanup(up.Close)
		if err := provider.Save(provider.Provider{ID: id, Name: strings.ToUpper(id), Key: "k", Models: []string{"m"}, Chat: up.URL + "/v1", RetryInPlaceOff: id == "a"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	code, body := postAs(t, New(), "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "hello") || a.n != 1 || b.n != 2 {
		t.Fatalf("%d (a asked %d times, b %d): %s", code, a.n, b.n, body)
	}
}

// A vendor can decline another try for this request. A later request
// to the same provider still follows its usual retry and cooldown rules.
func TestUpstreamNoRetry(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		hint   string
		want   int
	}{
		{"request timeout", 408, "false", 408},
		{"limited", 429, "false", 429},
		{"internal error", 500, "false", 500},
		{"bad gateway", 502, " FaLsE ", 502},
		{"busy", 503, "False", 503},
		{"gateway timeout", 504, "false", 504},
		{"cloudflare timeout", 524, "false", 524},
		{"overloaded", 529, "false", 529},
		{"true on bad request", 400, "true", 400},
		{"true", 429, "true", 200},
		{"unknown", 429, "no", 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			var calls atomic.Int32
			serveOn(t, "a", "k", []string{"m"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch calls.Add(1) {
				case 1:
					w.Header().Set("X-Should-Retry", tc.hint)
					w.WriteHeader(tc.status)
					io.WriteString(w, `{"error":{"message":"busy"}}`)
				case 2:
					w.WriteHeader(503)
					io.WriteString(w, `{"error":{"message":"busy"}}`)
				default:
					io.WriteString(w, chatOK)
				}
			}))
			s := New()
			const req = `{"model":"a/m","messages":[{"role":"user","content":"hi"}]}`
			if code, body := postAs(t, s, "", req); code != tc.want || (tc.want != 200 && calls.Load() != 1) {
				t.Fatalf("got %d after %d calls, want %d: %s", code, calls.Load(), tc.want, body)
			}
			if tc.status == 529 {
				// Check the recorded rest; it may expire before a second request.
				tries := s.trace.routes[len(s.trace.routes)-1].Tries
				if len(tries) != 1 || tries[0].Rest == nil || tries[0].Rest.By != "overloaded" {
					t.Fatalf("want one try with an overload rest: %+v", tries)
				}
			} else if tc.want != 200 {
				if code, body := postAs(t, s, "", req); code != 200 || calls.Load() != 3 {
					t.Fatalf("next request: %d after %d total calls: %s", code, calls.Load(), body)
				}
			}
		})
	}
}

func TestUpstreamNoRetryInAGroup(t *testing.T) {
	fresh(t)
	a := &scripted{limited: http.Header{"X-Should-Retry": {"false"}}, replies: []reply{{429, "", `{"error":{"message":"Rate limit exceeded"}}`}}}
	b := &scripted{replies: []reply{{503, "", `{"error":{"message":"upstream connect error"}}`}, {200, "", chatOK}}}
	scriptedOn(t, "a", provider.Chat, a)
	scriptedOn(t, "b", provider.Chat, b)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	code, body := postAs(t, New(), "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || a.n != 1 || b.n != 2 {
		t.Fatalf("got %d (A %d, B %d), want 200 after A B B: %s", code, a.n, b.n, body)
	}
}

// A configured retry budget cannot override a refusal to retry. A pass
// code also rules out handing the request to the next member (#10287).
func TestUpstreamNoRetryWithRules(t *testing.T) {
	for _, tc := range []struct {
		name, hint, pass string
		group            bool
		want, a, b       int
	}{
		{"listed", "false", "", false, 503, 1, 0},
		{"ordinary", "", "", false, 503, 3, 0},
		{"fallback", "false", "", true, 200, 1, 1},
		{"pass", "false", "503", true, 503, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			fastPauses(t)
			retryRulesSet(t, 2, "500-504", tc.pass)
			var calls atomic.Int32
			serveOn(t, "a", "k", []string{"m"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if tc.hint != "" {
					w.Header().Set("X-Should-Retry", tc.hint)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(503)
				io.WriteString(w, busy502)
			}))
			req := hiChat
			b := &scripted{replies: []reply{{200, "", chatOK}}}
			if tc.group {
				scriptedOn(t, "b", provider.Chat, b)
				if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
					t.Fatal(err)
				}
				req = `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`
			}
			code, body := postAs(t, New(), "", req)
			if a := int(calls.Load()); code != tc.want || a != tc.a || b.n != tc.b {
				t.Fatalf("got %d (A %d, B %d), want %d (A %d, B %d): %s", code, a, b.n, tc.want, tc.a, tc.b, body)
			}
		})
	}
}
