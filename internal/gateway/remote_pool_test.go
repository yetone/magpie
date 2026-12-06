package gateway

import (
	"context"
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

	"github.com/yetone/magpie/internal/provider"
)

// remoteClaude is another computer's magpie with a Claude Code account
// signed in there (baranwang on X: "Claude Code · Mac Mini", a Team plan),
// serving claude/claude-sonnet-5: its cards tell what that account has
// left, and its Messages API answers "from remote", or 429 out of its
// usage while out is set.
type remoteClaude struct {
	srv   *httptest.Server
	mu    sync.Mutex
	asked int
	out   bool
	cards []provider.SubscriptionQuota
}

func newRemoteClaude(t *testing.T, week float64, renews time.Duration) *remoteClaude {
	t.Helper()
	rc := &remoteClaude{}
	rc.week(week, renews)
	rc.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "sk-mini" && r.Header.Get("Authorization") != "Bearer sk-mini" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET " + provider.RemoteCardsPath:
			rc.mu.Lock()
			cards := provider.ToldRouting(rc.cards)
			rc.mu.Unlock()
			json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": cards})
		case "GET /v1/models":
			io.WriteString(w, `{"object":"list","data":[{"id":"claude/claude-sonnet-5","object":"model","native_endpoints":["anthropic"]}]}`)
		case "POST /v1/messages":
			io.ReadAll(r.Body)
			rc.mu.Lock()
			rc.asked++
			out := rc.out
			rc.mu.Unlock()
			w.Header().Set("X-Magpie-Provider", "claude")
			if out {
				w.WriteHeader(http.StatusTooManyRequests)
				io.WriteString(w, `{"type":"error","error":{"type":"rate_limit_error","message":"You've hit your limit"}}`)
				return
			}
			io.WriteString(w, `{"id":"m","type":"message","role":"assistant","model":"claude-sonnet-5","content":[{"type":"text","text":"from remote"}],"stop_reason":"end_turn","usage":{"input_tokens":3,"cache_read_input_tokens":5000,"output_tokens":2}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(rc.srv.Close)
	if err := provider.Save(provider.Provider{ID: "mini", Name: "Mac Mini", Preset: provider.RemoteMagpiePreset, Key: "sk-mini", Chat: rc.srv.URL, Models: []string{"claude/claude-sonnet-5"}}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(provider.ForgetRemoteCardsForTest)
	rc.read()
	return rc
}

// week sets the remote account's week: used, and renewing that far from now.
func (rc *remoteClaude) week(used float64, renews time.Duration) {
	now := time.Now()
	at := func(d time.Duration) *time.Time { t := now.Add(d); return &t }
	rc.mu.Lock()
	defer rc.mu.Unlock()
	rc.cards = []provider.SubscriptionQuota{{Provider: "claude", Name: "Claude Code", User: "team@x.com", Plan: "Team", Kind: "subscription", Windows: []provider.QuotaWindow{
		{Name: "5 hours", Used: 5, ResetsAt: at(4 * time.Hour), Span: 5 * time.Hour},
		{Name: "7 days", Used: used, ResetsAt: at(renews), Span: 7 * 24 * time.Hour},
	}}}
}

// read has this magpie read the remote's cards again.
func (rc *remoteClaude) read() {
	provider.ForgetRemoteCardsForTest()
	provider.RemoteCards(context.Background())
}

func (rc *remoteClaude) setOut(out bool) {
	rc.mu.Lock()
	rc.out = out
	rc.mu.Unlock()
}

func (rc *remoteClaude) count() int {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return rc.asked
}

// localWeeks has this computer's Claude accounts' weeks as given: used,
// and renewing that far from now.
func localWeeks(t *testing.T, weeks map[string][2]float64) {
	t.Helper()
	old := allowances
	t.Cleanup(func() { allowances = old })
	now := time.Now()
	allowances = func(agent string) map[string]provider.Allowance {
		out := map[string]provider.Allowance{}
		if agent != "claude" {
			return out
		}
		for u, w := range weeks {
			out[u] = provider.Allowance{
				{Used: 5, Resets: now.Add(4 * time.Hour), Span: 5 * time.Hour},
				{Used: w[0], Resets: now.Add(time.Duration(w[1]) * time.Hour), Span: 7 * 24 * time.Hour},
			}
		}
		return out
	}
}

// pool is a group of this computer's Claude Code and the remote's, routed
// as given (baranwang on X: a Max account here, a Team account on the Mac
// Mini's magpie), and the order its plan puts them in: the remote's ID, or
// claude:<user> for an account here.
func pool(t *testing.T, routing string) []string {
	t.Helper()
	if err := provider.SaveGroup(provider.Group{Name: "Pool", Members: []string{"claude/claude-sonnet-5", "mini/claude/claude-sonnet-5"}, Routing: routing}); err != nil {
		t.Fatal(err)
	}
	g, ms, ok := provider.FindGroup("group/pool")
	if !ok {
		t.Fatal("no group pool")
	}
	cs, _ := New().planGroup(g.Live(), ms, provider.Anthropic)
	var out []string
	for _, c := range cs {
		who := c.p.ID
		if c.p.Account != nil {
			who += ":" + c.p.Account.User
		}
		out = append(out, who)
	}
	return out
}

func poolAsk(t *testing.T, s *Server, session string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(`{"model":"group/pool","max_tokens":100,"messages":[{"role":"user","content":"hi `+session+`"}]}`))
	req.Header.Set("x-session-id", session)
	req.Header.Set("anthropic-version", "2023-06-01")
	s.Handler().ServeHTTP(rec, req)
	return fmt.Sprintf("%d %s", rec.Code, rec.Body.String())
}

// A group of this computer's Claude Code and a Remote magpie's weighs the
// remote as one more account: by what its card says the account on the
// remote has left and when it renews, beside each account here, under
// Smart, Pace and Least used alike.
func TestRemoteMagpiePooledAsAnAccount(t *testing.T) {
	claudeMadeFirst(t, false)
	rc := newRemoteClaude(t, 30, 20*time.Hour)
	localWeeks(t, map[string][2]float64{"a@example.com": {30, 100}, "b@example.com": {30, 120}})
	want := []string{"mini", "claude:a@example.com", "claude:b@example.com"}
	for _, routing := range []string{"", provider.Pace} {
		// the remote's week renews first: its share is spent before the others'
		if got := pool(t, routing); !slices.Equal(got, want) {
			t.Fatalf("%q, the remote's week renewing first: %v, want %v", routing, got, want)
		}
	}
	// Least used: the remote has used more of its week than a and b
	rc.week(60, 20*time.Hour)
	rc.read()
	if got, want := pool(t, provider.LeastUsed), []string{"claude:a@example.com", "claude:b@example.com", "mini"}; !slices.Equal(got, want) {
		t.Fatalf("least used, the remote used most: %v, want %v", got, want)
	}
	// and the remote renewing last goes last under Smart
	rc.week(30, 150*time.Hour)
	rc.read()
	if got, want := pool(t, ""), []string{"claude:a@example.com", "claude:b@example.com", "mini"}; !slices.Equal(got, want) {
		t.Fatalf("smart, the remote's week renewing last: %v, want %v", got, want)
	}
}

// Out of its usage (429), the remote's turn goes on to the accounts here,
// past one that is out too; an account here out goes on to the remote.
func TestRemoteMagpiePoolFailsOverBothWays(t *testing.T) {
	claudeMadeFirst(t, true) // b answers "you've hit your limit"
	rc := newRemoteClaude(t, 30, 20*time.Hour)
	localWeeks(t, map[string][2]float64{"a@example.com": {30, 100}, "b@example.com": {30, 60}})
	if got, want := pool(t, ""), []string{"mini", "claude:b@example.com", "claude:a@example.com"}; !slices.Equal(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}
	s := New()
	t.Cleanup(s.subscription.abortAll)
	if out := poolAsk(t, s, "s1"); !strings.Contains(out, "from remote") {
		t.Fatalf("first turn: %s", out)
	}
	rc.setOut(true)
	if out := poolAsk(t, s, "s1"); !strings.Contains(out, "tok-a") || rc.count() != 2 {
		t.Fatalf("the remote out, b out: %s (remote asked %d)", out, rc.count())
	}

	// an account here first and out: the remote answers
	rc.setOut(false)
	noRests()
	rc.week(30, 150*time.Hour)
	rc.read()
	localWeeks(t, map[string][2]float64{"a@example.com": {100, 100}, "b@example.com": {30, 60}})
	if got, want := pool(t, ""), []string{"claude:b@example.com", "mini", "claude:a@example.com"}; !slices.Equal(got, want) {
		t.Fatalf("order %v, want %v", got, want)
	}
	s2 := New()
	t.Cleanup(s2.subscription.abortAll)
	if out := poolAsk(t, s2, "s2"); !strings.Contains(out, "from remote") {
		t.Fatalf("b out: %s (remote asked %d)", out, rc.count())
	}
}

// A conversation the remote answered, with a cache worth keeping, stays on
// it when the accounts here move ahead; a new one goes to them.
func TestRemoteMagpiePoolKeepsTheConversation(t *testing.T) {
	claudeMadeFirst(t, false)
	rc := newRemoteClaude(t, 30, 20*time.Hour)
	localWeeks(t, map[string][2]float64{"a@example.com": {30, 100}, "b@example.com": {30, 60}})
	pool(t, "")
	s := New()
	t.Cleanup(s.subscription.abortAll)
	if out := poolAsk(t, s, "s1"); !strings.Contains(out, "from remote") {
		t.Fatalf("first turn: %s", out)
	}
	rc.week(30, 150*time.Hour)
	rc.read()
	if out := poolAsk(t, s, "s1"); !strings.Contains(out, "from remote") {
		t.Fatalf("its second turn left the remote: %s", out)
	}
	if why := lastWhy(t, s); why != "cache" {
		t.Fatalf("kept as %q, want cache", why)
	}
	if out := poolAsk(t, s, "s2"); !strings.Contains(out, "tok-b") {
		t.Fatalf("a new conversation: %s", out)
	}
}
