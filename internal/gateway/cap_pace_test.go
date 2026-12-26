package gateway

import (
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// chet030714 on X: an account whose five hours is kept to its pace is left
// out while more of it is used than its time gone by, and the request goes
// to the next; the routing trace says so, with when it goes on. Under its
// line it takes requests again, and turned off, whatever it has used.
func TestPaceMovesOn(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	// 60% of the five hours gone by
	b := newNearCapBackend(t, map[string]float64{"acct-1": 70, "acct-2": 20}, nil, nil)
	close(b.open)
	nearCapAccounts(t, 0, 70, "spare@example.com")
	srv := New()
	to := func() string {
		t.Helper()
		if code, body := resetPost(t, srv); code != 200 || !strings.Contains(body, "pong") {
			t.Fatalf("%d %s", code, body)
		}
		sent := b.sent()
		return sent[len(sent)-1]
	}
	if got := to(); got != "acct-1" {
		t.Fatalf("kept to no pace, it went to %s", got)
	}
	if err := provider.SetWindowPace("codex", "me@example.com", "5 hours", true); err != nil {
		t.Fatal(err)
	}
	if got := to(); got != "acct-2" {
		t.Fatalf("70%% used at 60%% gone by, it went to %s", got)
	}
	r := lastRoute(srv)
	if len(r.Left) != 1 {
		t.Fatalf("left out %+v", r.Left)
	}
	w := r.Left[0]
	if w.Who != "me@example.com" || !w.CapPace || !w.CapOwn || w.CapWindow != "5 hours" || w.Capped != 60 || w.Used != 70 || w.CapBack == nil {
		t.Fatalf("left out as %+v", w)
	}
	// 72% of five hours, 12% on
	if in := time.Until(*w.CapBack); in < 34*time.Minute || in > 36*time.Minute {
		t.Fatalf("goes on in %s, want 36 minutes", in)
	}
	// a new reading with less used frees it at once
	b.mu.Lock()
	b.used["acct-1"] = 59
	b.mu.Unlock()
	readNearCapUsage(t, "me@example.com")
	if got := to(); got != "acct-1" {
		t.Fatalf("59%% used at 60%% gone by, it went to %s", got)
	}
	b.mu.Lock()
	b.used["acct-1"] = 95
	b.mu.Unlock()
	readNearCapUsage(t, "me@example.com")
	if got := to(); got != "acct-2" {
		t.Fatalf("95%% used, it went to %s", got)
	}
	if err := provider.SetWindowPace("codex", "me@example.com", "5 hours", false); err != nil {
		t.Fatal(err)
	}
	if got := to(); got != "acct-1" {
		t.Fatalf("turned off, it went to %s", got)
	}
}

// The only account ahead of its pace: refused by magpie, nothing sent, and
// the refusal says which window, how far, when it goes on and what turns
// it off.
func TestPaceHoldsTheOnlyAccount(t *testing.T) {
	codexSignedIn(t)
	b := newNearCapBackend(t, map[string]float64{"acct-1": 70}, nil, nil)
	close(b.open)
	nearCapAccounts(t, 0, 70)
	if err := provider.SetWindowPace("codex", "me@example.com", "5 hours", true); err != nil {
		t.Fatal(err)
	}
	code, body := resetPost(t, New())
	if code != 429 || len(b.sent()) != 0 {
		t.Fatalf("%d, sent %v: %s", code, b.sent(), body)
	}
	for _, want := range []string{
		`is at 70% of its \"5 hours\" window and kept to its pace, with 60% of its time gone by, until `,
		"once time has caught up with its use; ",
		`turn off Keep pace on that window in magpie (Providers → the account's \"5 hours\" meter, or magpie provider account-cap codex me@example.com --window '5 hours' no-pace)`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("not said: %s\nin %s", want, body)
		}
	}
	if strings.Contains(body, "renews") || strings.Contains(body, "% cap") {
		t.Errorf("told as a share: %s", body)
	}
}

// The only account in the first minute of its five hours: its first request
// takes 1 to 3 points with 0.3 gone by, and every request after it still
// goes to it, till 5 points are used. Past those it waits, once.
func TestPaceLeavesAFreshWindow(t *testing.T) {
	codexSignedIn(t)
	b := newNearCapBackend(t, map[string]float64{"acct-1": 0}, map[string]float64{"acct-1": 3}, nil)
	b.five = time.Now().Add(5*time.Hour - time.Minute).Unix()
	close(b.open)
	nearCapAccounts(t, 0, 10) // its week's, the fuller one
	if err := provider.SetWindowPace("codex", "me@example.com", "5 hours", true); err != nil {
		t.Fatal(err)
	}
	srv := New()
	post := func(what string) {
		t.Helper()
		if code, body := resetPost(t, srv); code != 200 || !strings.Contains(body, "pong") {
			t.Fatalf("%s: %d %s", what, code, body)
		}
	}
	for i := range 4 {
		post(fmt.Sprintf("request %d", i+1)) // each reply says 3% is used
	}
	read := func(used float64) {
		t.Helper()
		b.mu.Lock()
		b.used["acct-1"] = used
		b.mu.Unlock()
		readNearCapUsage(t, "me@example.com")
	}
	read(4.9)
	post("4.9% used")
	read(12)
	n := len(b.sent())
	if code, body := resetPost(t, srv); code != 429 || !strings.Contains(body, "kept to its pace") || len(b.sent()) != n {
		t.Fatalf("12%% used in the first minute: %d %s", code, body)
	}
	h := lastRoute(srv).CapHeld
	if h == nil || h.CapBack == nil {
		t.Fatalf("held as %+v", h)
	}
	// 14% of five hours, a minute of it gone
	if in := time.Until(*h.CapBack); in < 40*time.Minute || in > 42*time.Minute {
		t.Errorf("goes on in %s, want 41 minutes", in)
	}
}

// Just under its line an account kept to its pace alone takes every turn
// sent at once, and a usage cap checked carefully asks nothing more of it:
// a turn past the line costs a wait, not the rest of the window.
func TestPaceTakesTurnsTogether(t *testing.T) {
	codexSignedIn(t)
	b := newNearCapBackend(t, map[string]float64{"acct-1": 59.9}, nil, nil)
	nearCapAccounts(t, 0, 59.9)
	if err := provider.SetWindowPace("codex", "me@example.com", "5 hours", true); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetCapCareful("codex", true); err != nil {
		t.Fatal(err)
	}
	r := standInReads(t) // never read, as far as a careful cap can tell
	srv := New()
	replies := postAtOnce(t, srv, 3)
	waitFor(t, "every turn sent", func() bool { return len(b.sent()) == 3 })
	close(b.open)
	for range 3 {
		if r := <-replies; r.code != 200 {
			t.Fatalf("%d %s", r.code, r.body)
		}
	}
	if asked := r.askedFor(); len(asked) != 0 {
		t.Fatalf("read again before a turn: %v", asked)
	}
	// a share beside it keeps to one turn at a time near that share, as it
	// does alone
	a := &provider.Account{Agent: "codex", User: "me@example.com"}
	p, err := provider.Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	p.Account = a
	c := candidate{p: *p, model: "gpt-5.5"}
	if userCapped(&c) {
		t.Error("a pace alone taken for a limit of the user's")
	}
	if _, _, ok := capWatched(&c); ok {
		t.Error("a pace alone watched as a cap")
	}
	if err := provider.SetAccountCap("codex", "me@example.com", 90); err != nil {
		t.Fatal(err)
	}
	if p, err = provider.Find("codex"); err != nil {
		t.Fatal(err)
	}
	p.Account = a
	c.p = *p
	if _, caps, ok := capWatched(&c); !ok || caps.All != 90 || caps.Paces != nil || !userCapped(&c) {
		t.Errorf("a share beside it: watched %v, %+v", ok, caps)
	}
}

// pacedFive is an account's reading: used of its five hours, 40% of them
// gone by.
func pacedFive(used float64) provider.Allowance {
	now := time.Now()
	return provider.PluginAllowanceForTest(fmt.Appendf(nil, `{"windows":[{"name":"5 hours","used":%v,"span":18000,"resetsAt":%q}]}`,
		used, now.Add(3*time.Hour).UTC().Format(time.RFC3339)), now)
}

// A key's window is kept to its pace as an account's is: the next key
// takes over, and which window it is ahead in is told.
func TestPacePassesTheKeyOver(t *testing.T) {
	fresh(t)
	of := map[string]provider.Allowance{"go-a": pacedFive(60), "go-b": pacedFive(90)}
	keyWindows(t, of)
	p := provider.Provider{ID: "go", Name: "OpenCode Go", Chat: "https://opencode.ai/zen/go/v1", Models: []string{"m1"}, Routing: provider.Ordered,
		Key: "go-a", KeyName: "A", Keys: []provider.KeyAccount{{Name: "B", Key: "go-b"}},
		AccountWindowPaces: map[string]map[string]bool{provider.KeyID("go-a"): {"5 hours": true}}}
	plan := func() (on string, barred []candidate) {
		out, _, _, bar := perKeyEvery(&p, "m1", provider.Chat)
		for _, c := range out {
			on += c.p.KeyName + " "
		}
		return on, bar
	}
	on, barred := plan()
	if on != "B " || len(barred) != 1 || barred[0].p.KeyName != "A" {
		t.Fatalf("on %q, barred %d", on, len(barred))
	}
	if h := barred[0].capped; h == nil || !h.pace || !h.own || h.window != "5 hours" || h.used != 60 || h.cap != 40 || h.back.IsZero() {
		t.Fatalf("held as %+v", h)
	}
	of["go-a"] = pacedFive(39)
	if on, barred = plan(); on != "A B " || len(barred) != 0 {
		t.Fatalf("under its line: on %q, barred %d", on, len(barred))
	}
	delete(of, "go-a")
	if on, barred = plan(); on != "A B " || len(barred) != 0 {
		t.Fatalf("not known: on %q, barred %d", on, len(barred))
	}
}

// What a refusal says goes on once: a share's window renewing, time
// catching up for a pace, either for both, in every refusal that says it.
func TestPaceRefusalSaysWhatEndsIt(t *testing.T) {
	now := time.Now()
	back := now.Add(time.Hour)
	share := Weighed{ID: "codex@a", Name: "Codex", Provider: "codex", Who: "a@example.com", Used: 92, Capped: 90, CapShare: 90, CapWindow: "weekly", CapBack: &back}
	pace := Weighed{ID: "codex@b", Name: "Codex", Provider: "codex", Who: "b@example.com", Used: 70, Capped: 60, CapShare: 60, CapWindow: "5 hours", CapOwn: true, CapPace: true, CapBack: &back}
	const renews, caught = "that window renews", "time has caught up with its use"
	for _, c := range []struct {
		name   string
		ws     []Weighed
		has    string
		hasnt  string
		advice string
	}{
		{"a share", []Weighed{share}, "once " + renews + "; ", caught, "<percent|off>"},
		{"a pace", []Weighed{pace}, "once " + caught + "; ", "renews", " no-pace)"},
		{"both", []Weighed{share, pace}, "renews, or " + caught + "; ", "", ""},
	} {
		msg, _ := cappedError("gpt-5.5", c.ws, now)
		sealed, _ := checkpointCappedError("gpt-5.5", checkpointWriter{}, c.ws, now)
		for what, s := range map[string]string{"refusal": msg, "compacted": sealed} {
			if !strings.Contains(s, c.has) || c.hasnt != "" && strings.Contains(s, c.hasnt) || !strings.Contains(s, c.advice) {
				t.Errorf("%s, %s: %s", c.name, what, s)
			}
		}
	}
}

// Claude Code's auto mode check passes a pace as it passes a usage cap: the
// account ahead of its pace is left out of a main request and serves the
// check.
func TestPaceLeavesTheAutoModeCheck(t *testing.T) {
	log := claudeSubscriptionFirstSays(t, `    echo '{"type":"stream_event","event":{"type":"message_start","message":{"id":"m","model":"claude-sonnet-5","usage":{"input_tokens":1}}}}'
    echo '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"pong"}}}'
    echo '{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":1}}}'
    echo '{"type":"stream_event","event":{"type":"message_stop"}}'
    echo '{"type":"result","subtype":"success","is_error":false,"result":"pong"}'
`)
	was, old := usage.PluginAgents, allowances
	usage.PluginAgents = func() []usage.Known {
		return []usage.Known{{ID: "claude", Names: []string{"claude"}, UA: []string{"claude-cli"}}}
	}
	allowances = func(string) map[string]provider.Allowance {
		return map[string]provider.Allowance{"me@example.com": pacedFive(60), "spare@example.com": pacedFive(20)}
	}
	t.Cleanup(func() { usage.PluginAgents, allowances = was, old })
	if err := provider.SetRouting("claude", provider.Ordered); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetWindowPace("claude", "me@example.com", "5 hours", true); err != nil {
		t.Fatal(err)
	}
	ask := func(body string) (Route, string) {
		t.Helper()
		os.Remove(log)
		s := New()
		t.Cleanup(s.subscription.abortAll)
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
		req.Header.Set("User-Agent", "claude-cli/2.1.316 (external, cli)")
		req.Header.Set("anthropic-version", "2023-06-01")
		s.Handler().ServeHTTP(rec, req)
		b, _ := os.ReadFile(log)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "pong") {
			t.Fatalf("status %d: %.400s", rec.Code, rec.Body.String())
		}
		return lastRoute(s), strings.Join(strings.Fields(string(b)), ",")
	}
	r, runs := ask(`{"model":"claude/claude-sonnet-5","max_tokens":50,"stream":true,"messages":[{"role":"user","content":"ping"}]}`)
	if runs != "tok-spare" || len(r.Left) != 1 || !r.Left[0].CapPace {
		t.Fatalf("a main request ran on %q, left out %+v", runs, r.Left)
	}
	if _, runs = ask(autoModeAsk("claude/claude-sonnet-5")); runs != "own" {
		t.Fatalf("the check ran on %q, want the account ahead of its pace", runs)
	}
}

// An account let past what held it says nothing of a pace any more.
func TestPaceForgottenOnceLetPast(t *testing.T) {
	back := time.Now()
	w := Weighed{ID: "codex@a", NoCredits: true, Capped: 100, CapWindow: "weekly", CapOwn: true, CapPace: true, CapBack: &back}
	order, left := unhold(nil, []Weighed{w}, &candidate{rest: "codex@a"})
	if len(order) != 1 || len(left) != 0 || order[0].CapPace || order[0].CapWindow != "" || order[0].Capped != 0 {
		t.Fatalf("order %+v, left %+v", order, left)
	}
}

// A conversation kept strictly on its account goes on there once a window
// of it is ahead of its pace, as past a cap, and the trace says nothing of
// a pace where the request went; a new one goes to the next account.
func TestPaceLeavesAStrictConversation(t *testing.T) {
	b := strictSetup(t)
	old := allowances
	t.Cleanup(func() { allowances = old })
	used := func(me float64) {
		m := map[string]provider.Allowance{"me@example.com": pacedFive(me), "spare@example.com": pacedFive(20)}
		allowances = func(string) map[string]provider.Allowance { return m }
	}
	if err := provider.SetWindowPace("codex", "me@example.com", "5 hours", true); err != nil {
		t.Fatal(err)
	}
	used(30)
	srv := New()
	if code, _, tried := strictPost(t, srv, b, "s1"); code != 200 || tried != "acct-1" {
		t.Fatalf("within its pace: %d tried %s", code, tried)
	}
	used(75)
	if code, body, tried := strictPost(t, srv, b, "s1"); code != 200 || !strings.Contains(body, "pong") || tried != "acct-1" {
		t.Fatalf("strict, ahead of its pace: %d %s tried %s", code, body, tried)
	}
	if r := lastRoute(srv); len(r.Order) == 0 || r.Order[0].Who != "me@example.com" || r.Order[0].CapPace || r.Order[0].CapWindow != "" {
		t.Errorf("it went by %+v", r.Order)
	}
	if code, _, tried := strictPost(t, srv, b, "s2"); code != 200 || tried != "acct-2" {
		t.Fatalf("a new conversation: %d tried %s", code, tried)
	}
	if r := lastRoute(srv); len(r.Left) != 1 || !r.Left[0].CapPace {
		t.Errorf("left out %+v", r.Left)
	}
}
