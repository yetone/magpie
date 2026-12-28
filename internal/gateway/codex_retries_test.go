package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// What the ChatGPT backend and what is before it say of a turn they fail.
const (
	backend500  = `{"error":{"message":"The server had an error while processing your request.","type":"server_error"}}`
	backendRate = `{"error":{"type":"rate_limit_exceeded","code":"rate_limit_exceeded","message":"Rate limit reached for gpt-5.5. Please try again in 20ms."}}`
	backendOut  = `{"error":{"type":"usage_limit_reached","message":"The usage limit has been reached","plan_type":"plus","resets_in_seconds":7200}}`
)

// cutStream is a turn's first frames, its connection then closed.
var cutStream = reply{200, "cut", sse(overloadedLead...)}

// dropped is a connection closed with nothing of a reply.
var dropped = reply{ctype: "cut"}

// acctBackend is a ChatGPT backend that answers an account's n-th request
// (from 0) as says does, and keeps who was asked.
type acctBackend struct {
	says func(acct string, n int) reply
	mu   sync.Mutex
	asks []string
}

func (b *acctBackend) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	io.ReadAll(r.Body)
	if !strings.HasSuffix(r.URL.Path, "/responses") {
		http.NotFound(w, r)
		return
	}
	acct := strings.TrimPrefix(r.Header.Get("chatgpt-account-id"), "acct-")
	b.mu.Lock()
	n := 0
	for _, a := range b.asks {
		if a == acct {
			n++
		}
	}
	b.asks = append(b.asks, acct)
	x := b.says(acct, n)
	b.mu.Unlock()
	if x.ctype == "cut" {
		if x.code != 0 {
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, x.body)
			w.(http.Flusher).Flush()
		}
		if c, _, err := w.(http.Hijacker).Hijack(); err == nil {
			c.Close()
		}
		return
	}
	if x.ctype != "" {
		w.Header().Set("Content-Type", x.ctype)
	} else {
		w.Header()["Content-Type"] = nil
	}
	w.WriteHeader(x.code)
	io.WriteString(w, x.body)
}

// got is the accounts asked since the last look, in order.
func (b *acctBackend) got() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := strings.Join(b.asks, " ")
	b.asks = nil
	return s
}

// acctsSaying signs Codex in to ChatGPT with acct-1, and magpie to the
// spares, asked after it in order, on a backend that answers as says does.
// The pauses are short, not the rounds nor the waits' order.
func acctsSaying(t *testing.T, says func(acct string, n int) reply, spares ...string) *acctBackend {
	t.Helper()
	codexSignedIn(t, spares...)
	if len(spares) > 0 {
		if err := provider.SetRouting("codex", provider.Ordered); err != nil {
			t.Fatal(err)
		}
	}
	b := &acctBackend{says: says}
	up := httptest.NewServer(b)
	t.Cleanup(up.Close)
	was, pause := provider.CodexBase, retryPause
	provider.CodexBase, retryPause = up.URL+"/backend-api/codex", time.Millisecond
	t.Cleanup(func() { provider.CodexBase, retryPause = was, pause })
	return b
}

// turnAs asks s for a turn of model as Codex sends one, or, codex false,
// with Codex's name and ids but without the headers its binary puts on
// every turn: an app that goes by its name.
func turnAs(s *Server, codex bool, model string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(codexKindBody(model, "th-parent", "th-parent")))
	req.Header = codexKindHeaders("", "th-parent")
	if !codex {
		req.Header.Del("x-codex-window-id")
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

// timesAsked is how often each account was asked, in the order first asked.
func timesAsked(got string) string {
	n := map[string]int{}
	var order []string
	for _, a := range strings.Fields(got) {
		if n[a]++; n[a] == 1 {
			order = append(order, a)
		}
	}
	for i, a := range order {
		order[i] = a + "x" + strconv.Itoa(n[a])
	}
	return strings.Join(order, " ")
}

// notKeptAlive holds the keepalive off for a test that asks tens of times
// and wants the failure's status: the asks take seconds on a slow computer,
// and a reply held that long is kept alive, a 200 with its failure inside.
func notKeptAlive(t *testing.T) {
	t.Helper()
	held := keepHeldAfter
	keepHeldAfter = time.Hour
	t.Cleanup(func() { keepHeldAfter = held })
}

// A real Codex asks again by itself for a backend that fails: 37 requests
// for one turn on one that answers 500 to each. Through magpie each of
// those was asked again too, 216 of the same turn. Each account is asked
// once now and the failure told, with one ChatGPT account, two or three;
// an app that goes by Codex's name alone, which may not ask again, has
// magpie's tries as before.
func TestCodexTurnAsksEachAccountOnce(t *testing.T) {
	notKeptAlive(t)
	for _, f := range []struct {
		name string
		says reply
		told int
		// what a turn of Codex asks of one, two and three accounts, and
		// one of an app that goes by its name
		codex, other [3]string
	}{
		{"500", reply{500, "application/json", backend500}, 500, [3]string{"1", "1 2", "1 2 3"}, [3]string{"1x3", "1x13 2x13", "1x13 2x13 3x13"}},
		{"503", reply{503, "text/plain", "upstream connect error"}, 503, [3]string{"1", "1 2", "1 2 3"}, [3]string{"1x3", "1x13 2x13", "1x13 2x13 3x13"}},
		// the connection closed: every account goes the same way, so one
		// is asked for them all (offRoute)
		{"dropped", dropped, 502, [3]string{"1", "1", "1"}, [3]string{"1x3", "1x3", "1x3"}},
		// Codex's own sign-in is relayed the stream as it came
		{"cut", cutStream, 200, [3]string{"1", "1 2", "1 2 3"}, [3]string{"1x1", "1x13 2x13", "1x13 2x13 3x13"}},
	} {
		for i, spares := range [][]string{nil, {"b@example.com"}, {"b@example.com", "c@example.com"}} {
			t.Run(f.name+" on "+strconv.Itoa(i+1), func(t *testing.T) {
				b := acctsSaying(t, func(string, int) reply { return f.says }, spares...)
				rec := turnAs(New(), true, "gpt-5.5")
				if got := b.got(); got != f.codex[i] || rec.Code != f.told {
					t.Errorf("Codex: asked %q, want %q; told %d %s", got, f.codex[i], rec.Code, rec.Body)
				}
				noRests()
				rec = turnAs(New(), false, "gpt-5.5")
				if got := timesAsked(b.got()); got != f.other[i] || rec.Code != f.told {
					t.Errorf("another agent: asked %s, want %s; told %d %s", got, f.other[i], rec.Code, rec.Body)
				}
			})
		}
	}
}

// What a turn moves on to is asked as for any agent: another account, a
// member of the group, the subscription's fallbacks, an account the
// request may have to wait a moment for.
func TestCodexTurnMovesOnAsBefore(t *testing.T) {
	fails := reply{500, "application/json", backend500}
	answers := reply{200, "", codexAnswer}
	const two = "b@example.com"
	for _, c := range []struct {
		name   string
		spares []string
		says   func(acct string, n int) reply
		model  string
		setup  func(t *testing.T)
		// who was asked before the answer, and its words
		asks, answer string
	}{
		{"the next account", []string{two}, func(acct string, _ int) reply {
			if acct == "1" {
				return fails
			}
			return answers
		}, "gpt-5.5", nil, "1x1 2x1", "hello"},
		// Codex's own sign-in is asked as often as before on the way to a
		// fallback, which Codex's own tries would come to no sooner
		{"a fallback after one account", nil, func(string, int) reply { return fails }, "gpt-5.5", fallbackSaved, "1x3", "from the fallback"},
		{"a fallback after two", []string{two}, func(string, int) reply { return fails }, "gpt-5.5", fallbackSaved, "1x1 2x1", "from the fallback"},
		{"a group's next member", []string{two}, func(string, int) reply { return fails }, "group/g", func(t *testing.T) {
			fallbackServed(t)
			if err := provider.SaveGroup(provider.Group{ID: "g", Name: "G", Members: []string{"codex/gpt-5.5", "fb/m"}, Routing: provider.Ordered}); err != nil {
				t.Fatal(err)
			}
		}, "1x1 2x1", "from the fallback"},
		{"an account limited for a moment", []string{two}, func(acct string, n int) reply {
			if acct == "1" && n == 0 {
				return reply{429, "application/json", backendRate}
			} else if acct == "1" {
				return answers
			}
			return fails
		}, "gpt-5.5", nil, "1x2 2x1", "hello"},
	} {
		for _, codex := range []bool{true, false} {
			t.Run(c.name+"/Codex "+strconv.FormatBool(codex), func(t *testing.T) {
				b := acctsSaying(t, c.says, c.spares...)
				if c.setup != nil {
					c.setup(t)
				}
				rec := turnAs(New(), codex, c.model)
				if got := timesAsked(b.got()); rec.Code != 200 || got != c.asks || !strings.Contains(rec.Body.String(), c.answer) {
					t.Errorf("asked %s, want %s; told %d %s", got, c.asks, rec.Code, rec.Body)
				}
			})
		}
	}
}

// fallbackServed adds the provider fb, whose model m answers.
func fallbackServed(t *testing.T) {
	t.Helper()
	responsesOn(t, "fb", &scripted{replies: []reply{{200, "text/event-stream", sse(
		`event: response.output_text.delta`+"\n"+`data: {"type":"response.output_text.delta","delta":"from the fallback"}`,
		`event: response.completed`+"\n"+`data: {"type":"response.completed","response":{"id":"f1","status":"completed","output":[]}}`)}}})
}

// fallbackSaved is fallbackServed, m the Codex subscription's fallback.
func fallbackSaved(t *testing.T) {
	t.Helper()
	fallbackServed(t)
	if err := provider.Save(provider.Provider{ID: "codex", Fallback: []string{"fb/m"}}); err != nil {
		t.Fatal(err)
	}
}

// With one account failing and the other out of its allowance, Codex is
// told the failure, which it asks again for, never the usage limit, which
// ends its turn; the account that fails is asked once.
func TestCodexTurnToldTheFailureNotTheLimit(t *testing.T) {
	for _, spent := range []string{"1", "2"} {
		t.Run("account "+spent+" out", func(t *testing.T) {
			b := acctsSaying(t, func(acct string, _ int) reply {
				if acct == spent {
					return reply{429, "application/json", backendOut}
				}
				return reply{500, "application/json", backend500}
			}, "b@example.com")
			s := New()
			// Codex's own next tries too, the one out known to be by then
			for i := range 3 {
				rec := turnAs(s, true, "gpt-5.5")
				got := strings.Fields(b.got())
				failing := len(slices.DeleteFunc(got, func(a string) bool { return a == spent }))
				if failing != 1 || rec.Code != 500 || strings.Contains(rec.Body.String(), "usage limit") {
					t.Errorf("try %d: the failing account asked %d times, told %d %s", i+1, failing, rec.Code, rec.Body)
				}
			}
		})
	}
}

// What the user set for retries holds for a real Codex too: a number of
// them, the statuses asked again for, a Patience of the subscription.
// Codex's own sign-in goes by Settings', an account by its provider's.
func TestCodexTurnKeepsTheUsersRetries(t *testing.T) {
	notKeptAlive(t)
	one, spare := 1, []string{"b@example.com"}
	for _, c := range []struct {
		name   string
		count  int // Settings', -1 unset
		codes  string
		p      provider.Provider
		spares []string
		asks   string
	}{
		{"one retry", 1, "", provider.Provider{}, nil, "1x2"},
		{"500 asked again", -1, "500", provider.Provider{}, nil, "1x3"},
		{"one retry, two accounts", -1, "", provider.Provider{RetryCount: &one, Patience: -1}, spare, "1x1 2x2"},
		{"500 asked again, two accounts", -1, "", provider.Provider{RetryCodes: "500", Patience: -1}, spare, "1x1 2x3"},
		{"a Patience, two accounts", -1, "", provider.Provider{Patience: 30}, spare, "1x13 2x13"},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := acctsSaying(t, func(string, int) reply { return reply{500, "application/json", backend500} }, c.spares...)
			retryRulesSet(t, c.count, c.codes, "")
			c.p.ID = "codex"
			if err := provider.Save(c.p); err != nil {
				t.Fatal(err)
			}
			rec := turnAs(New(), true, "gpt-5.5")
			if got := timesAsked(b.got()); got != c.asks || rec.Code != 500 {
				t.Errorf("asked %s, want %s; told %d", got, c.asks, rec.Code)
			}
		})
	}
}

// A model overloaded on Codex's one account is asked again for a moment
// at the first 529, as it often passes, and then once a rest while the
// overload goes on: Codex asks again for each by itself, and each of
// those asked three times. An answer ends it. Overloaded on the stream,
// which ends Codex's turn, and for another agent, it is asked again each
// time as before.
func TestCodexOverloadAskedOnceARest(t *testing.T) {
	status := reply{529, "application/json", overloadedStatus}
	stream := reply{200, "", sse(append(slices.Clone(overloadedLead), overloadedFailed)...)}
	for _, c := range []struct {
		name  string
		says  reply
		codex bool
		asks  []string // by each turn, one after each rest
	}{
		{"Codex", status, true, []string{"1x3", "1x1", "1x1"}},
		{"Codex, on the stream", stream, true, []string{"1x3", "1x3", "1x3"}},
		{"another agent", status, false, []string{"1x3", "1x3", "1x3"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var over atomic.Bool
			over.Store(true)
			b := acctsSaying(t, func(string, int) reply {
				if over.Load() {
					return c.says
				}
				return reply{200, "", codexAnswer}
			})
			s := New()
			for i, want := range c.asks {
				rec := turnAs(s, c.codex, "gpt-5.5")
				if got := timesAsked(b.got()); got != want || rec.Code != c.says.code || !strings.Contains(rec.Body.String(), "server_is_overloaded") {
					t.Fatalf("turn %d: asked %s, want %s; told %d %s", i+1, got, want, rec.Code, rec.Body)
				}
				overloadOver("gpt-5.5")
			}
			over.Store(false)
			if rec := turnAs(s, c.codex, "gpt-5.5"); rec.Code != 200 || !strings.Contains(rec.Body.String(), "hello") {
				t.Fatalf("answered: %d %s", rec.Code, rec.Body)
			}
			b.got()
			over.Store(true)
			turnAs(s, c.codex, "gpt-5.5")
			if got := timesAsked(b.got()); got != "1x3" {
				t.Errorf("a new overload after an answer: asked %s, want 1x3", got)
			}
		})
	}
}

// Another magpie testing a model as Codex, which waits for one answer and
// asks no more (provider.WaitHeader), has magpie's tries.
func TestCodexModelTestKeepsRetries(t *testing.T) {
	b := acctsSaying(t, func(_ string, n int) reply {
		if n == 0 {
			return reply{500, "application/json", backend500}
		}
		return reply{200, "", codexAnswer}
	})
	req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(codexKindBody("gpt-5.5", "th-parent", "th-parent")))
	req.Header = codexKindHeaders("", "th-parent")
	req.Header.Set(provider.WaitHeader, "60")
	rec := httptest.NewRecorder()
	New().Handler().ServeHTTP(rec, req)
	if got := b.got(); got != "1 1" || rec.Code != 200 {
		t.Errorf("asked %q; told %d %s", got, rec.Code, rec.Body)
	}
}
