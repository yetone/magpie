package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/codexsummary"
	"github.com/yetone/magpie/internal/provider"
)

// localPool stands in for the ChatGPT backend behind two of Codex's
// accounts, acct-1 (me@example.com) and acct-2 (spare@example.com). It
// notes the account each request went to; one in out is out of its
// allowance, hold, when set, keeps every reply back until it is closed, and
// used is how much of its five hours each has used, when it is asked.
type localPool struct {
	mu    sync.Mutex
	out   map[string]bool
	used  map[string]float64
	hold  chan struct{}
	asked []string
}

func newLocalPool(t *testing.T) *localPool {
	t.Helper()
	b := &localPool{out: map[string]bool{}}
	five, week := time.Now().Add(2*time.Hour).Unix(), time.Now().Add(4*24*time.Hour).Unix()
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		acct := r.Header.Get("chatgpt-account-id")
		b.mu.Lock()
		used, told := b.used[acct]
		b.mu.Unlock()
		if told && r.URL.Path == "/backend-api/wham/usage" {
			json.NewEncoder(w).Encode(map[string]any{"plan_type": "plus", "rate_limit": map[string]any{"allowed": true,
				"primary_window":   map[string]any{"used_percent": used, "limit_window_seconds": 18000, "reset_at": five},
				"secondary_window": map[string]any{"used_percent": 10, "limit_window_seconds": 604800, "reset_at": week}}})
			return
		}
		if r.URL.Path != "/backend-api/codex/responses" {
			w.WriteHeader(404)
			return
		}
		io.Copy(io.Discard, r.Body)
		b.mu.Lock()
		b.asked = append(b.asked, acct)
		out, hold := b.out[acct], b.hold
		b.mu.Unlock()
		if hold != nil {
			select {
			case <-hold:
			case <-r.Context().Done():
				return
			}
		}
		if out {
			w.WriteHeader(429)
			io.WriteString(w, `{"error":{"type":"usage_limit_reached","message":"The usage limit has been reached","plan_type":"plus","resets_in_seconds":7200}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"type":"response.created","response":{"id":"r1","model":"gpt-5.5"}}`,
			`data: {"type":"response.output_text.delta","delta":"pong from `+acct+`"}`,
			`data: {"type":"response.output_item.done","item":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"pong from `+acct+`"}]}}`,
			`data: {"type":"response.completed","response":{"id":"r1","usage":{"input_tokens":70,"output_tokens":1}}}`))
	}))
	t.Cleanup(up.Close)
	codexBaseIs(t, up.URL+"/backend-api/codex")
	return b
}

func (b *localPool) took() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := strings.Join(b.asked, ",")
	b.asked = nil
	return out
}

// localTurn asks srv a Codex turn of session with input's items.
func localTurn(t *testing.T, srv *Server, session string, input ...any) (int, string) {
	t.Helper()
	return localTurnOf(t, srv, session, map[string]any{"model": "gpt-5.5", "stream": true, "input": input})
}

func localTurnOf(t *testing.T, srv *Server, session string, req map[string]any) (int, string) {
	t.Helper()
	body, _ := json.Marshal(req)
	rec := httptest.NewRecorder()
	r := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(string(body)))
	r.Header.Set("Authorization", "Bearer chatgpt-token")
	r.Header.Set("chatgpt-account-id", "acct-1")
	r.Header.Set("session_id", session)
	srv.Handler().ServeHTTP(rec, r)
	return rec.Code, rec.Body.String()
}

func summaryItem(text string) any {
	return map[string]any{"type": "compaction", "encrypted_content": codexsummary.Encrypted(text)}
}

// onSpare has srv answer session's first turn on acct-2, acct-1 held at
// its usage cap, then lets acct-1, first in the user's order, go again.
func onSpare(t *testing.T, srv *Server, b *localPool, session string) {
	t.Helper()
	if err := provider.SetRouting("codex", provider.Ordered); err != nil {
		t.Fatal(err)
	}
	capUsage(t, map[string]float64{"me@example.com": 75, "spare@example.com": 20})
	if err := provider.SetAccountCap("codex", "me@example.com", 70); err != nil {
		t.Fatal(err)
	}
	if code, out := localTurn(t, srv, session, codexsummary.UserMessage("fix the login bug")); code != 200 {
		t.Fatalf("%d %s", code, out)
	}
	if code, out := localTurn(t, srv, session, codexsummary.UserMessage("fix the login bug"), map[string]any{"type": "compaction_trigger"}); code != 200 || !strings.Contains(out, codexsummary.Mark) {
		t.Fatalf("compaction: %d %s", code, out)
	}
	if got := b.took(); got != "acct-2,acct-2" {
		t.Fatalf("the conversation and its compaction went to %q, want acct-2 for both", got)
	}
	if err := provider.SetAccountCap("codex", "me@example.com", 0); err != nil {
		t.Fatal(err)
	}
}

// A Codex conversation compacted into a plain summary on one ChatGPT
// account isn't carried on to another of them by routing: the turn after
// the compaction has next to nothing cached, and went wherever routing
// put first. One not compacted goes there as it did.
func TestLocalCompactionStaysOnItsAccount(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	b := newLocalPool(t)
	srv := New()
	onSpare(t, srv, b, "sess-a")
	say := codexsummary.UserMessage
	for _, c := range []struct {
		name  string
		input []any
		want  string
	}{
		{"compacted", []any{say("fix the login bug"), summaryItem("the parser was split"), say("now add a test")}, "acct-2"},
		{"not compacted", []any{say("fix the login bug"), say("now add a test")}, "acct-1"},
	} {
		code, out := localTurn(t, srv, "sess-a", c.input...)
		if got := b.took(); code != 200 || got != c.want {
			t.Errorf("%s: the next turn went to %q, want %q: %d %s", c.name, got, c.want, code, out)
		}
	}
}

// compactedInput is a conversation going on from its summary.
func compactedInput() []any {
	return []any{codexsummary.UserMessage("fix the login bug"), summaryItem("the parser was split"), codexsummary.UserMessage("now add a test")}
}

// The Routing page is told why it stayed.
func TestLocalCompactionStaySaysWhy(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	b := newLocalPool(t)
	srv := New()
	onSpare(t, srv, b, "sess-a")
	localTurn(t, srv, "sess-a", compactedInput()...)
	if a := lastRoute(srv).Affinity; a == nil || a.Why != "compacted" || !a.Kept || a.Forked {
		t.Fatalf("%+v", a)
	}
}

// Its account out of its allowance, a compacted conversation goes on where
// there is some left, and stays there once the first is back.
func TestLocalCompactionMovesWhenItsAccountIsOut(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	b := newLocalPool(t)
	srv := New()
	onSpare(t, srv, b, "sess-a")
	b.mu.Lock()
	b.out["acct-2"] = true
	b.mu.Unlock()
	if code, out := localTurn(t, srv, "sess-a", compactedInput()...); code != 200 {
		t.Fatalf("%d %s", code, out)
	}
	if got := b.took(); !strings.HasPrefix(got, "acct-2") || !strings.HasSuffix(got, "acct-1") {
		t.Fatalf("went to %q, want acct-2 then acct-1", got)
	}
	if code, out := localTurn(t, srv, "sess-a", compactedInput()...); code != 200 {
		t.Fatalf("%d %s", code, out)
	}
	if got := b.took(); got != "acct-1" {
		t.Fatalf("the turn after went to %q, want acct-1", got)
	}
}

// Stays: Off and Within a turn are the user's own, and an order they set
// after the conversation was answered counts.
func TestLocalCompactionLeavesTheUsersOwn(t *testing.T) {
	for _, mode := range []string{provider.AffinityOff, provider.AffinityTurn, "reordered"} {
		t.Run(mode, func(t *testing.T) {
			codexSignedIn(t, "spare@example.com")
			b := newLocalPool(t)
			srv := New()
			onSpare(t, srv, b, "sess-a")
			var err error
			if mode == "reordered" {
				time.Sleep(5 * time.Millisecond)
				err = provider.SetAccountOrder("codex", []string{"me@example.com", "spare@example.com"})
			} else {
				err = provider.SetAffinity("codex", mode)
			}
			if err != nil {
				t.Fatal(err)
			}
			if code, out := localTurn(t, srv, "sess-a", compactedInput()...); code != 200 {
				t.Fatalf("%d %s", code, out)
			}
			if got := b.took(); got != "acct-1" {
				t.Fatalf("went to %q, want acct-1, as the user has it", got)
			}
		})
	}
}

// A subagent or a fork of a compacted conversation, and the conversation
// itself under another model, carry the same summary: they go where it is.
// Without a summary each is routed as before.
func TestLocalCompactionKinGoWithIt(t *testing.T) {
	meta := func(m map[string]any) map[string]any {
		b, _ := json.Marshal(m)
		return map[string]any{"x-codex-turn-metadata": string(b)}
	}
	for _, c := range []struct {
		name, session, model string
		meta                 map[string]any
	}{
		{"subagent", "sess-b", "gpt-5.5", meta(map[string]any{"thread_id": "sess-b", "thread_source": "subagent", "parent_thread_id": "sess-a"})},
		{"fork", "sess-b", "gpt-5.5", meta(map[string]any{"thread_id": "sess-b", "forked_from_thread_id": "sess-a"})},
		{"another model", "sess-a", "gpt-5.4", nil},
	} {
		for _, compacted := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s compacted=%v", c.name, compacted), func(t *testing.T) {
				codexSignedIn(t, "spare@example.com")
				b := newLocalPool(t)
				srv := New()
				onSpare(t, srv, b, "sess-a")
				input, want := compactedInput(), "acct-2"
				if !compacted {
					input, want = []any{codexsummary.UserMessage("look at the tests")}, "acct-1"
				}
				req := map[string]any{"model": c.model, "stream": true, "input": input}
				if c.meta != nil {
					req["client_metadata"] = c.meta
				}
				code, out := localTurnOf(t, srv, c.session, req)
				if got := b.took(); code != 200 || got != want {
					t.Fatalf("went to %q, want %q: %d %s", got, want, code, out)
				}
				if a := lastRoute(srv).Affinity; compacted && (a == nil || a.Why != "compacted" || a.Forked != (c.session != "sess-a")) {
					t.Errorf("%+v", a)
				}
			})
		}
	}
}

// In turn goes round the accounts at each of the user's messages. A
// compacted conversation doesn't, while one that isn't goes on round.
func TestLocalCompactionStaysInTurn(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	b := newLocalPool(t)
	srv := New()
	onSpare(t, srv, b, "sess-a")
	if err := provider.SetRouting("codex", provider.Rotate); err != nil {
		t.Fatal(err)
	}
	// the user's new choice counts at the next turn, a compacted
	// conversation's too, as a reorder of the accounts does (#6718)
	if code, out := localTurn(t, srv, "sess-a", compactedInput()...); code != 200 {
		t.Fatalf("%d %s", code, out)
	}
	on := b.took()
	for range 3 {
		if code, out := localTurn(t, srv, "sess-a", compactedInput()...); code != 200 {
			t.Fatalf("%d %s", code, out)
		}
	}
	if got := b.took(); got != on+","+on+","+on {
		t.Errorf("compacted: went to %q, want %s each time", got, on)
	}
	say := codexsummary.UserMessage
	for range 2 {
		if code, out := localTurn(t, srv, "sess-c", say("fix the login bug"), say("and the other")); code != 200 {
			t.Fatalf("%d %s", code, out)
		}
	}
	if got := b.took(); got != "acct-1,acct-2" && got != "acct-2,acct-1" {
		t.Errorf("not compacted: went to %q, want each account once", got)
	}
}

// A compacted conversation waits for its account, busy with another turn,
// rather than go on another that is free: in its lane when that is full,
// and for the turn before it when the account is near its cap, which takes
// one at a time.
func TestLocalCompactionWaitsForItsAccount(t *testing.T) {
	for _, c := range []struct {
		name    string
		busy    func(t *testing.T, b *localPool)
		waiting func(srv *Server) bool
	}{
		{"lane full", func(t *testing.T, _ *localPool) {
			one := 1
			if err := provider.SetAccountConcurrency("codex", "spare@example.com", &one); err != nil {
				t.Fatal(err)
			}
		}, func(srv *Server) bool {
			for _, l := range srv.Lanes() {
				if l.Waiting == 1 {
					return true
				}
			}
			return false
		}},
		{"near its cap", func(t *testing.T, b *localPool) {
			// read from the backend: with no reading that has the turns
			// come back, each is taken to have spent a few points, and
			// the account to be at its cap
			b.mu.Lock()
			b.used = map[string]float64{"acct-1": 20, "acct-2": 88}
			b.mu.Unlock()
			allowances = provider.Allowances // capUsage puts it back
			t.Cleanup(func() {
				provider.StaleAllowance("codex", "me@example.com")
				provider.StaleAllowance("codex", "spare@example.com")
			})
			readNearCapUsage(t, "me@example.com", "spare@example.com")
			if err := provider.SetAccountCap("codex", "spare@example.com", 90); err != nil {
				t.Fatal(err)
			}
		}, func(srv *Server) bool { return srv.nearCap.waiting() == 1 || srv.lanes.idling() == 1 }},
	} {
		t.Run(c.name, func(t *testing.T) {
			codexSignedIn(t, "spare@example.com")
			b := newLocalPool(t)
			srv := New()
			onSpare(t, srv, b, "sess-a")
			c.busy(t, b)
			hold := make(chan struct{})
			b.mu.Lock()
			b.hold = hold
			b.mu.Unlock()
			letGo := sync.OnceFunc(func() { close(hold) })
			var turns sync.WaitGroup
			defer turns.Wait()
			defer letGo()
			asked := func() []string {
				b.mu.Lock()
				defer b.mu.Unlock()
				return slices.Clone(b.asked)
			}
			codes := make(chan int, 2)
			turn := func() {
				turns.Go(func() {
					code, _ := localTurn(t, srv, "sess-a", compactedInput()...)
					codes <- code
				})
			}
			turn()
			waitFor(t, "the first turn sent", func() bool { return len(asked()) == 1 })
			turn()
			waitFor(t, "the second sent or waiting", func() bool { return len(asked()) == 2 || c.waiting(srv) })
			if got := asked(); len(got) != 1 {
				t.Fatalf("asked %v while the account was busy, want the second turn waiting for it", got)
			}
			letGo()
			for range 2 {
				if code := <-codes; code != 200 {
					t.Errorf("a turn answered %d", code)
				}
			}
			if got := b.took(); got != "acct-2,acct-2" {
				t.Errorf("went to %q, want acct-2 for both", got)
			}
		})
	}
}
