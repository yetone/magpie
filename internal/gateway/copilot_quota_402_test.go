package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// copilotRefusal is GitHub's answer to AlanOpsLab's Copilot account
// (plugins#2123), logged "Copilot: 402 Payment Required: payment
// required": a 402 and these words alone.
const copilotRefusal = "payment required"

// copilotQuotaFake signs a Copilot account in to a fake Copilot API that
// answers each turn, over HTTP and on its WebSocket's handshake, 402 with
// copilotRefusal and header (nil: none); it counts what was asked.
func copilotQuotaFake(t *testing.T, header http.Header) (posts, handshakes *atomic.Int32, host func() string) {
	t.Helper()
	socketOn(t)
	provider.ForgetCopilotForTest()
	t.Cleanup(provider.ForgetCopilotForTest)
	posts, handshakes = &atomic.Int32{}, &atomic.Int32{}
	var at atomic.Value
	at.Store("")
	copilotFake(t, "gho_copilot_free_2123", func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		at.Store(r.Host)
		switch r.URL.Path {
		case "/models":
			io.WriteString(w, copilotWSModels)
			return
		case "/responses", "/chat/completions":
		default:
			http.NotFound(w, r)
			return
		}
		if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
			handshakes.Add(1)
		} else {
			posts.Add(1)
		}
		for k, vs := range header {
			w.Header()[k] = vs
		}
		w.WriteHeader(http.StatusPaymentRequired)
		io.WriteString(w, copilotRefusal)
	})
	return posts, handshakes, func() string { return at.Load().(string) }
}

// copilotRest is the rest the Copilot account is under, by its key.
func copilotRest(t *testing.T) Rest {
	t.Helper()
	restingUntil.Lock()
	defer restingUntil.Unlock()
	for k, r := range restingUntil.note {
		if strings.HasPrefix(k, "copilot") && restingUntil.m[k].After(time.Now()) {
			r.Until = restingUntil.m[k]
			return r
		}
	}
	t.Fatalf("the Copilot account isn't resting: %v", restingUntil.note)
	return Rest{}
}

// AlanOpsLab (plugins#2123): a Copilot account GitHub answers 402
// "payment required", its allowance used up, was asked again on every
// request, each refused after 6 to 12 seconds, as the 402 rested it as
// out of credit, and an account resting so is never held. GitHub's own
// client reads every 402 from Copilot as its quota exceeded: it rests out
// of quota, and is held from its first refusal, a Codex turn (Responses,
// over the WebSocket first) and a chat turn alike: one refusal asked of
// GitHub, the agent's next requests answered without asking, with the
// vendor's words.
func TestCopilot402IsHeldAsQuota(t *testing.T) {
	for _, tc := range []struct {
		name, path, body string
		socket           bool
	}{
		{"codex", "/v1/responses", `{"model":"copilot/gpt-5.5","stream":true,"instructions":"be brief","input":[` + userPing + `]}`, true},
		{"chat", "/v1/chat/completions", `{"model":"copilot/gpt-5.3-codex","messages":[{"role":"user","content":"hi"}]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			posts, handshakes, _ := copilotQuotaFake(t, nil)
			s := New()
			for i := range 3 {
				rec := httptest.NewRecorder()
				s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body)))
				if rec.Code != http.StatusPaymentRequired || !strings.Contains(rec.Body.String(), copilotRefusal) {
					t.Fatalf("request %d answered %d %s", i, rec.Code, rec.Body)
				}
			}
			if posts.Load() != 1 {
				t.Fatalf("GitHub asked %d times over HTTP, %d handshakes; want the one refusal", posts.Load(), handshakes.Load())
			}
			if want := map[bool]int32{true: 1, false: 0}[tc.socket]; handshakes.Load() != want {
				t.Fatalf("%d handshakes, want %d", handshakes.Load(), want)
			}
			r := copilotRest(t)
			if r.Why != failQuota || r.By != "quota" || r.Failures != 1 || r.first || !r.askAt.IsZero() {
				t.Fatalf("rests %+v", r)
			}
			if d := time.Until(r.Until); d < quotaRest-time.Minute || d > quotaRest {
				t.Fatalf("rests %s", d)
			}
			var held int
			for _, c := range s.Recent() {
				if strings.Count(c.Error, "Copilot:") != 1 {
					t.Errorf("the call's record: %q", c.Error)
				}
				if strings.Contains(c.Error, "out of its allowance: not asked again before") {
					held++
				}
			}
			if held != 2 {
				t.Fatalf("%d held answers recorded, want 2: %+v", held, s.Recent())
			}
		})
	}
}

// The 402 on the WebSocket's handshake is the account's, as a 401 or 429
// is: the host isn't left to HTTP for every account there. Shunned, the
// spent account's socket was asked again as each shun ended, about every
// quarter of an hour in the reporter's log, and another Copilot account
// lost its socket meanwhile.
func TestCopilot402HandshakeLeavesTheHost(t *testing.T) {
	_, handshakes, host := copilotQuotaFake(t, nil)
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/responses",
		strings.NewReader(`{"model":"copilot/gpt-5.5","stream":true,"instructions":"be brief","input":[`+userPing+`]}`)))
	if handshakes.Load() != 1 {
		t.Fatalf("%d handshakes", handshakes.Load())
	}
	if codexShunned(host()) {
		t.Fatalf("a 402 left %s to HTTP for every account", host())
	}
}

// GitHub naming when the account is back (Retry-After, as its client
// reads it) holds it till then, not the ladder's guess (up to the hour a
// header is trusted for, as any vendor's).
func TestCopilot402RetryAfterNamesTheTime(t *testing.T) {
	copilotQuotaFake(t, http.Header{"Retry-After": {"1800"}})
	s := New()
	code, _ := postAs(t, s, "", `{"model":"copilot/gpt-5.3-codex","messages":[{"role":"user","content":"hi"}]}`)
	if code != http.StatusPaymentRequired {
		t.Fatalf("answered %d", code)
	}
	r := copilotRest(t)
	if r.Why != failQuota || r.By != "retry-after" {
		t.Fatalf("rests %+v", r)
	}
	if d := time.Until(r.Until); d < 30*time.Minute-time.Minute || d > 30*time.Minute {
		t.Fatalf("rests %s", d)
	}
}

// Each 402 after a rest ended rests the Copilot account a rung longer,
// up to a day; a 402 while it still rests (the lone account asked all
// the same) stays on its rung.
func TestCopilot402Climbs(t *testing.T) {
	fresh(t)
	c := candidate{p: provider.Provider{ID: "copilot", Name: "Copilot", Account: &provider.Account{Agent: "copilot", User: "student"}}, model: "gpt-4.1"}
	s := New()
	now := time.Now()
	var got []time.Duration
	for i := range len(copilotQuotaLadder) + 2 {
		r := s.restAfter(&c, http.StatusPaymentRequired, http.Header{}, []byte(copilotRefusal))
		if r.Why != failQuota || r.By != "quota" {
			t.Fatalf("refusal %d rests %+v", i, r)
		}
		got = append(got, r.Until.Sub(now).Round(time.Minute))
		if i == 0 {
			// refused again while it rests: the same rung
			if again := s.restAfter(&c, http.StatusPaymentRequired, http.Header{}, []byte(copilotRefusal)); again.Failures != r.Failures {
				t.Fatalf("refused while resting: rung %d, then %d", r.Failures, again.Failures)
			}
		}
		// the rest ends
		restingUntil.Lock()
		restingUntil.m[r.Key] = now.Add(-time.Second)
		restingUntil.Unlock()
	}
	want := append(append([]time.Duration(nil), copilotQuotaLadder...), copilotQuotaLadder[len(copilotQuotaLadder)-1], copilotQuotaLadder[len(copilotQuotaLadder)-1])
	for i := range want {
		if got[i] < want[i]-time.Minute || got[i] > want[i]+time.Minute {
			t.Fatalf("rests %v, want %v", got, want)
		}
	}
}

// Another vendor's 402 is its own: a key's, a ChatGPT account's and a
// Grok account's read as before (out of credit, or Grok's own words).
func TestOther402sStayTheirOwn(t *testing.T) {
	for _, tc := range []struct {
		name string
		p    provider.Provider
		body string
		want string
	}{
		{"a key", provider.Provider{ID: "relay", Key: "k"}, copilotRefusal, failCredit},
		{"a ChatGPT account", provider.Provider{ID: "codex", Account: &provider.Account{Agent: "codex", User: "u"}}, copilotRefusal, failCredit},
		{"Copilot's own", provider.Provider{ID: "copilot", Account: &provider.Account{Agent: "copilot", User: "u"}}, copilotRefusal, failQuota},
		{"Copilot's in JSON", provider.Provider{ID: "copilot", Account: &provider.Account{Agent: "copilot", User: "u"}}, `{"error":{"message":"You have exceeded your monthly quota","code":"quota_exceeded"}}`, failQuota},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := failureOf(&candidate{p: tc.p, model: "m"}, http.StatusPaymentRequired, []byte(tc.body)); got != tc.want {
				t.Fatalf("read as %s, want %s", got, tc.want)
			}
		})
	}
	// and a key out of credit is still asked again after its first
	// refusal, as before (quotaHeld's first)
	c := candidate{p: provider.Provider{ID: "relay", Key: "k"}, model: "m"}
	fresh(t)
	r := New().restAfter(&c, http.StatusPaymentRequired, http.Header{}, []byte(copilotRefusal))
	if r.Why != failCredit || !r.first {
		t.Fatalf("a key's 402 rests %+v", r)
	}
}

// A group with the spent Copilot account in it goes on to the next
// member, and its later requests aren't asked of Copilot while it rests.
func TestCopilot402GroupSkipsIt(t *testing.T) {
	posts, _, _ := copilotQuotaFake(t, nil)
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"c1","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"from the next"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
	}))
	t.Cleanup(other.Close)
	if err := provider.Save(provider.Provider{ID: "next", Name: "Next", Key: "k", Chat: other.URL + "/v1", Models: []string{"m"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "g", Name: "G", Members: []string{"copilot/gpt-5.3-codex", "next/m"}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	for i := range 3 {
		code, body := postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
		if code != 200 || !strings.Contains(body, "from the next") {
			t.Fatalf("request %d answered %d %s", i, code, body)
		}
	}
	if posts.Load() != 1 {
		t.Fatalf("Copilot asked %d times", posts.Load())
	}
}
