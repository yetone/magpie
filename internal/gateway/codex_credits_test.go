package gateway

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// A ChatGPT account at 100% of its five hours that holds credits answers
// on them (the backend answers it): by default it is asked first as the
// order says and spends them; set not to spend its credits, it is held as
// used up and the next account takes the request, the trace saying why.
func TestCodexNoCreditsMovesOn(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	b := newResetBackend(t) // every account answers: the first on its credits
	capUsage(t, map[string]float64{"me@example.com": 100, "spare@example.com": 20})
	if err := provider.SetRouting("codex", provider.Ordered); err != nil {
		t.Fatal(err)
	}
	code, body := resetPost(t, New())
	if tried, _ := b.seen(); code != 200 || !strings.Contains(body, "pong") || tried != "acct-1" {
		t.Fatalf("credits spent: %d %s tried %s", code, body, tried)
	}

	if err := provider.SetCodexCredits("Me@Example.com", false); err != nil {
		t.Fatal(err)
	}
	b.mu.Lock()
	b.tried = nil
	b.mu.Unlock()
	srv := New()
	code, body = resetPost(t, srv)
	if tried, _ := b.seen(); code != 200 || !strings.Contains(body, "pong") || tried != "acct-2" {
		t.Fatalf("credits not spent: %d %s tried %s", code, body, tried)
	}
	var left []string
	for _, r := range srv.Trace(t.Context(), 0, 0).Routes {
		for _, w := range r.Left {
			if w.NoCredits && w.Capped == 100 && w.CapBack != nil {
				left = append(left, w.Who)
			}
		}
	}
	if len(left) != 1 || left[0] != "me@example.com" {
		t.Fatalf("traced as held for its credits: %v", left)
	}
}

// Every account held, as none may spend its credits or one is at its cap:
// the client is refused as when all are used up (429), told why in the
// words of what holds each, and how to go on; nothing reaches the vendor.
func TestCodexNoCreditsEveryAccount(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	b := newResetBackend(t)
	capUsage(t, map[string]float64{"me@example.com": 100, "spare@example.com": 100})
	for _, u := range []string{"me@example.com", "spare@example.com"} {
		if err := provider.SetCodexCredits(u, false); err != nil {
			t.Fatal(err)
		}
	}
	srv := New()
	code, body := resetPost(t, srv)
	if tried, _ := b.seen(); code != 429 || tried != "" {
		t.Fatalf("%d tried %q: %s", code, tried, body)
	}
	// the wait is hours away, so Codex is told it as a used-up allowance that ends the turn (far_reset.go)
	for _, want := range []string{"usage_limit_reached", "set in magpie not to spend its credits", "me@example.com", "spare@example.com", "if an account holds credits, let it spend them", "quota credits"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in %s", want, body)
		}
	}
	if strings.Contains(body, "usage cap reached") {
		t.Errorf("told as a cap: %s", body)
	}
	// the request's record says the same as the client was told
	if c := srv.Recent()[0]; c.Status != 429 || c.Error != "every account held: set not to spend its credits" {
		t.Errorf("recorded %d %q", c.Status, c.Error)
	}

	// one held at its cap, the other for its credits: both told
	if err := provider.SetAccountCap("codex", "me@example.com", 70); err != nil {
		t.Fatal(err)
	}
	code, body = resetPost(t, srv)
	if tried, _ := b.seen(); code != 429 || tried != "" {
		t.Fatalf("%d tried %q: %s", code, tried, body)
	}
	for _, want := range []string{"held by magpie", "past its 70% cap", "(spare@example.com) has used up a usage window and is set not to spend its credits", "account-cap", "if an account holds credits, let it spend them", "quota credits"} {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in %s", want, body)
		}
	}
	if c := srv.Recent()[0]; c.Status != 429 || c.Error != "every account held: at its usage cap or set not to spend its credits" {
		t.Errorf("recorded %d %q", c.Status, c.Error)
	}
}

// An account set not to spend its credits whose last reading says it still
// holds some is told so, in the words Codex shows too: what stops it is the
// one setting, not the credits run out (sunlin1234 on X, every parallel
// task failed beside credits that then expired unspent). One without any
// keeps the words that don't claim them.
func TestCodexHeldCreditsSaid(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	b := newResetBackend(t)
	used := map[string]float64{"me@example.com": 100, "spare@example.com": 100}
	for u := range used {
		if err := provider.SetCodexCredits(u, false); err != nil {
			t.Fatal(err)
		}
	}
	const (
		left   = " has used up a usage window and still has credits, but Use credits is off for it in magpie"
		none   = " has used up a usage window and is set not to spend its credits"
		turnOn = "turn on Use credits for an account that still has credits"
		may    = "if an account holds credits, let it spend them"
	)
	for _, c := range []struct {
		name    string
		credits []string
		want    []string
		not     []string
	}{
		{"one holds credits", []string{"me@example.com"}, []string{"(me@example.com)" + left, "(spare@example.com)" + none, turnOn}, []string{"(spare@example.com)" + left, may}},
		{"both hold credits", []string{"me@example.com", "spare@example.com"}, []string{"(me@example.com)" + left, "(spare@example.com)" + left, turnOn}, []string{none, may}},
		{"none told", nil, []string{"(me@example.com)" + none, "(spare@example.com)" + none, may}, []string{left, turnOn}},
	} {
		t.Run(c.name, func(t *testing.T) {
			creditsUsage(t, used, c.credits...)
			srv := New()
			rec := httptest.NewRecorder()
			req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(`{"model":"gpt-5.5","stream":true,"input":"ping"}`))
			req.Header.Set("Authorization", "Bearer chatgpt-token")
			req.Header.Set("chatgpt-account-id", "acct-1")
			srv.Handler().ServeHTTP(rec, req)
			body := rec.Body.String()
			if tried, spent := b.seen(); rec.Code != 429 || tried != "" || spent != "" {
				t.Fatalf("%d tried %q spent %q: %s", rec.Code, tried, spent, body)
			}
			for _, want := range c.want {
				if !strings.Contains(body, want) {
					t.Errorf("no %q in %s", want, body)
				}
			}
			for _, not := range c.not {
				if strings.Contains(body, not) {
					t.Errorf("%q in %s", not, body)
				}
			}
			// what Codex shows is the head of it, cut to promoMost
			if p := rec.Header().Get("X-Codex-Promo-Message"); !strings.Contains(p, c.want[0]) {
				t.Errorf("Codex isn't shown %q: %q", c.want[0], p)
			}
			// the accounts as they are weighed tell the two apart
			now := time.Now()
			var ws []Weighed
			for _, u := range []string{"me@example.com", "spare@example.com"} {
				p := provider.Provider{ID: "codex", Name: "Codex", Account: &provider.Account{Agent: "codex", User: u}}
				h := capHeld(&p, &p, "gpt-5.5", now)
				if h == nil {
					t.Fatalf("%s isn't held", u)
				}
				ws = append(ws, barredOf([]candidate{{p: p, model: "gpt-5.5", rest: "codex#" + u, capped: h}}, &p, false, provider.Responses, nil)...)
			}
			if len(ws) != 2 {
				t.Fatalf("%d accounts weighed, want 2", len(ws))
			}
			for _, w := range ws {
				if has := slices.Contains(c.credits, w.Who); !w.NoCredits || w.CreditsLeft != has {
					t.Errorf("%s weighed with no credits to spend %v, credits left %v, want %v", w.Who, w.NoCredits, w.CreditsLeft, has)
				}
			}
			// a gateway key's holder is told no more of the account than
			// before, by the answer or by the record it can read
			if said, _ := cappedError("gpt-5.5", toldTo(true, ws), now); strings.Contains(said, left) || strings.Contains(said, turnOn) || !strings.Contains(said, none) {
				t.Errorf("a request with a key is told %q", said)
			}
			if b, err := json.Marshal(ws); err != nil || strings.Contains(strings.ToLower(string(b)), "creditsleft") {
				t.Errorf("the record says it (%v): %s", err, b)
			}
		})
	}
}

// sunlin1234's own case: Codex's one account, nobody else to take the
// request. The refusal says the credits are there and what spends them.
func TestCodexHeldCreditsSaidForOneAccount(t *testing.T) {
	codexSignedIn(t)
	b := newResetBackend(t)
	if err := provider.SetCodexCredits("me@example.com", false); err != nil {
		t.Fatal(err)
	}
	creditsUsage(t, map[string]float64{"me@example.com": 100}, "me@example.com")
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(`{"model":"gpt-5.5","stream":true,"input":"ping"}`))
	req.Header.Set("Authorization", "Bearer chatgpt-token")
	req.Header.Set("chatgpt-account-id", "acct-1")
	New().Handler().ServeHTTP(rec, req)
	if tried, spent := b.seen(); rec.Code != 429 || tried != "" || spent != "" {
		t.Fatalf("%d tried %q spent %q: %s", rec.Code, tried, spent, rec.Body)
	}
	for _, want := range []string{"still has credits, but Use credits is off for it in magpie", "turn on Use credits for an account that still has credits"} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("no %q in %s", want, rec.Body)
		}
	}
}

// Codex's one account, its week used up and credits left, set not to
// spend them and to spend its resets by itself: relayed as it came it
// would answer on its credits; routed, it is held, and with nobody else
// left a reset is spent first and the turn goes through on the windows
// started again — the trace says so. Without leave to spend resets, it is
// refused, and nothing is spent.
func TestCodexNoCreditsSpendsAReset(t *testing.T) {
	codexSignedIn(t)
	b := newResetBackend(t)
	b.week["acct-1"], b.held["acct-1"] = 100, 1 // answers all the same: credits
	capUsage(t, map[string]float64{"me@example.com": 100})
	if err := provider.SetCodexCredits("me@example.com", false); err != nil {
		t.Fatal(err)
	}
	srv := New()
	code, body := resetPost(t, srv)
	if tried, spent := b.seen(); code != 429 || !strings.Contains(body, "not to spend its credits") || tried != "" || spent != "" {
		t.Fatalf("no auto-reset: %d %s tried %q spent %q", code, body, tried, spent)
	}

	if err := provider.SetCodexAutoReset("me@example.com", true); err != nil {
		t.Fatal(err)
	}
	code, body = resetPost(t, srv)
	if tried, spent := b.seen(); code != 200 || !strings.Contains(body, "pong") || tried != "acct-1" || spent != "acct-1" {
		t.Fatalf("auto-reset: %d %s tried %q spent %q", code, body, tried, spent)
	}
	if got := resetsTraced(srv); len(got) != 1 || got[0] != "me@example.com: 2 windows started again" {
		t.Fatalf("traced %v", got)
	}
	// the account it was spent on is in the trace's order, tried, not
	// left out; the first request, refused before routing, has a row of
	// its own beside it
	routes := srv.Trace(t.Context(), 0, 0).Routes
	i := slices.IndexFunc(routes, func(r Route) bool { return r.Status == 200 })
	if i < 0 || len(routes) != 2 {
		t.Fatalf("routes %+v; want the refused one and the answered one", routes)
	}
	r := routes[i]
	if len(r.Order) != 1 || r.Order[0].Who != "me@example.com" || r.Order[0].Capped != 0 || len(r.Left) != 0 {
		t.Fatalf("order %+v left %+v", r.Order, r.Left)
	}
}

// The account Codex is signed in to is out of its allowance, its credits
// spent or none, and the only other is held as it won't spend its credits,
// its week used up, with leave to spend its resets: once the first is
// refused, the held one spends a reset and answers.
func TestCodexNoCreditsResetAfterTheLastRefusal(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	b := newResetBackend(t, "acct-1")
	b.held["acct-1"] = 0
	b.week["acct-2"], b.held["acct-2"] = 100, 1
	capUsage(t, map[string]float64{"me@example.com": 60, "spare@example.com": 100})
	if err := provider.SetCodexCredits("spare@example.com", false); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetCodexAutoReset("spare@example.com", true); err != nil {
		t.Fatal(err)
	}
	srv := New()
	code, body := resetPost(t, srv)
	if tried, spent := b.seen(); code != 200 || !strings.Contains(body, "pong") || tried != "acct-1,acct-2" || spent != "acct-2" {
		t.Fatalf("%d %s tried %q spent %q", code, body, tried, spent)
	}
	if got := resetsTraced(srv); len(got) != 1 || got[0] != "spare@example.com: 2 windows started again" {
		t.Fatalf("traced %v", got)
	}
}

// creditsUsage is capUsage for Codex accounts whose five hours and week
// are each at used's share, those named in credits holding credits as
// /wham/usage says (provider.QuotaWindow.Credits).
func creditsUsage(t *testing.T, used map[string]float64, credits ...string) {
	t.Helper()
	old := allowances
	t.Cleanup(func() { allowances = old })
	allowances = func(string) map[string]provider.Allowance {
		out := map[string]provider.Allowance{}
		for u, n := range used {
			c := slices.Contains(credits, u)
			out[u] = provider.Allowance{
				{Used: n, Resets: time.Now().Add(2 * time.Hour), Span: 5 * time.Hour, Credits: c},
				{Used: n, Resets: time.Now().Add(3 * 24 * time.Hour), Span: 7 * 24 * time.Hour, Credits: c},
			}
		}
		return out
	}
}

// triesOf is each try of srv's routes, as account: why it failed, how
// long it rests and why, and whether it was asked again onto its credits.
func triesOf(srv *Server) []Try {
	var out []Try
	for _, r := range srv.Trace(context.Background(), 0, 0).Routes {
		out = append(out, r.Tries...)
	}
	return out
}

// Zhenzhen on Discord: a Codex account that holds credits used up its
// allowance mid-session, and the turn that ran it out was refused
// (usage_limit_reached) while the next session answered on its credits.
// The refused turn is asked again of the same account at once, and
// answers: the session doesn't end. Codex's one account goes through the
// relay, two or more through routing; each asks again once a request.
func TestCodexCreditsAskedAgainAtTheEdge(t *testing.T) {
	t.Run("relayed", func(t *testing.T) {
		codexSignedIn(t)
		b := newResetBackend(t, "acct-1")
		b.credits["acct-1"], b.edge["acct-1"] = true, 1
		creditsUsage(t, map[string]float64{"me@example.com": 100}, "me@example.com")
		srv := New()
		code, body := resetPost(t, srv)
		if tried, spent := b.seen(); code != 200 || !strings.Contains(body, "pong") || tried != "acct-1,acct-1" || spent != "" {
			t.Fatalf("%d %s tried %s spent %s", code, body, tried, spent)
		}
		if ts := triesOf(srv); len(ts) == 0 || !ts[0].Credits {
			t.Fatalf("not traced as asked again onto its credits: %+v", ts)
		}
		// refused again: told as it came, not asked a third time
		b.mu.Lock()
		b.tried, b.edge["acct-1"] = nil, 2
		b.mu.Unlock()
		if code, _ := resetPost(t, srv); code != 429 {
			t.Fatalf("refused twice: %d", code)
		}
		if tried, _ := b.seen(); tried != "acct-1,acct-1" {
			t.Fatalf("refused twice, tried %s", tried)
		}
	})
	t.Run("routed", func(t *testing.T) {
		codexSignedIn(t, "spare@example.com")
		b := newResetBackend(t, "acct-1", "acct-2")
		b.credits["acct-1"], b.edge["acct-1"] = true, 1
		creditsUsage(t, map[string]float64{"me@example.com": 100, "spare@example.com": 100}, "me@example.com")
		if err := provider.SetRouting("codex", provider.Ordered); err != nil {
			t.Fatal(err)
		}
		srv := New()
		code, body := resetPost(t, srv)
		if tried, _ := b.seen(); code != 200 || !strings.Contains(body, "pong") || tried != "acct-1,acct-1" {
			t.Fatalf("%d %s tried %s", code, body, tried)
		}
		ts := triesOf(srv)
		if len(ts) != 2 || !ts[0].Credits || ts[0].Rest != nil || ts[1].Status != 200 {
			t.Fatalf("traced %+v", ts)
		}
	})
	t.Run("set not to spend them", func(t *testing.T) {
		codexSignedIn(t)
		b := newResetBackend(t, "acct-1")
		b.credits["acct-1"], b.edge["acct-1"] = true, 1
		creditsUsage(t, map[string]float64{"me@example.com": 100}, "me@example.com")
		if err := provider.SetCodexCredits("me@example.com", false); err != nil {
			t.Fatal(err)
		}
		// held as used up (TestCodexNoCreditsEveryAccount): never sent,
		// so never asked again
		code, _ := resetPost(t, New())
		if tried, _ := b.seen(); code != 429 || tried != "" {
			t.Fatalf("%d tried %s", code, tried)
		}
	})
}

// 豆子 on Discord: a Codex account out of its allowance that holds credits
// still answers on them, so it isn't benched until its window renews —
// neither when ChatGPT refuses it as out of its allowance (it rests a
// minute, and its usage is read again) nor when it fails otherwise with
// its windows full (it rests as any account that failed does). One with
// no credits still rests until its allowance is back.
func TestCodexCreditsNoLongRest(t *testing.T) {
	t.Run("refused as out", func(t *testing.T) {
		codexSignedIn(t, "spare@example.com")
		b := newResetBackend(t, "acct-1")
		b.credits["acct-1"], b.edge["acct-1"] = true, 5
		creditsUsage(t, map[string]float64{"me@example.com": 100, "spare@example.com": 20}, "me@example.com")
		if err := provider.SetRouting("codex", provider.Ordered); err != nil {
			t.Fatal(err)
		}
		srv := New()
		code, body := resetPost(t, srv)
		if tried, _ := b.seen(); code != 200 || !strings.Contains(body, "pong") || tried != "acct-1,acct-1,acct-2" {
			t.Fatalf("%d %s tried %s", code, body, tried)
		}
		ts := triesOf(srv)
		if len(ts) != 3 || !ts[0].Credits || ts[1].Rest == nil {
			t.Fatalf("traced %+v", ts)
		}
		if r := ts[1].Rest; r.By != "credits" || r.Why != failQuota || time.Until(r.Until) > fallbackCooldown {
			t.Fatalf("rests %s for %s until %v", r.By, r.Why, r.Until)
		}
	})
	t.Run("failed otherwise", func(t *testing.T) {
		codexSignedIn(t, "spare@example.com")
		b := newResetBackend(t)
		b.fails["acct-1"] = 500
		creditsUsage(t, map[string]float64{"me@example.com": 100, "spare@example.com": 20}, "me@example.com")
		if err := provider.SetRouting("codex", provider.Ordered); err != nil {
			t.Fatal(err)
		}
		srv := New()
		if code, body := resetPost(t, srv); code != 200 || !strings.Contains(body, "pong") {
			t.Fatalf("%d %s", code, body)
		}
		ts := triesOf(srv)
		if len(ts) == 0 || ts[0].Rest == nil || ts[0].Rest.By != "backoff" || time.Until(ts[0].Rest.Until) > longestRetry {
			t.Fatalf("traced %+v", ts)
		}
	})
	t.Run("no credits", func(t *testing.T) {
		codexSignedIn(t, "spare@example.com")
		b := newResetBackend(t, "acct-1")
		creditsUsage(t, map[string]float64{"me@example.com": 100, "spare@example.com": 20})
		if err := provider.SetRouting("codex", provider.Ordered); err != nil {
			t.Fatal(err)
		}
		srv := New()
		if code, _ := resetPost(t, srv); code != 200 {
			t.Fatalf("%d", code)
		}
		if tried, _ := b.seen(); tried != "acct-1,acct-2" {
			t.Fatalf("tried %s", tried)
		}
		ts := triesOf(srv)
		if len(ts) == 0 || ts[0].Credits || ts[0].Rest == nil || time.Until(ts[0].Rest.Until) < time.Hour {
			t.Fatalf("traced %+v", ts)
		}
	})
}

// Every account all but used up: one at 99% with no credits is asked
// before one at 100% that goes on on its credits, as what it has left
// of its allowance costs nothing more (#8141); the trace says the second
// holds them.
func TestCodexCreditsFirstOfTheSpent(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	b := newResetBackend(t)
	b.credits["acct-2"] = true
	creditsUsage(t, map[string]float64{"me@example.com": 99, "spare@example.com": 100}, "spare@example.com")
	srv := New()
	code, body := resetPost(t, srv)
	if tried, _ := b.seen(); code != 200 || !strings.Contains(body, "pong") || tried != "acct-1" {
		t.Fatalf("%d %s tried %s", code, body, tried)
	}
	rs := srv.Trace(t.Context(), 0, 0).Routes
	if len(rs) == 0 || len(rs[0].Order) != 2 || rs[0].Order[0].Who != "me@example.com" || rs[0].Order[0].Credits || !rs[0].Order[1].Credits {
		t.Fatalf("order %+v", rs)
	}
}

// The account on its credits is asked only once the one at 99% is
// refused (#8141): that turn goes on to it at once, and the next goes
// to it first while the refused one rests.
func TestCodexCreditsOnlyAfterTheEdgeIsRefused(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	b := newResetBackend(t, "acct-1") // refused: its allowance is out
	b.credits["acct-2"] = true
	creditsUsage(t, map[string]float64{"me@example.com": 99, "spare@example.com": 100}, "spare@example.com")
	srv := New()
	code, body := resetPost(t, srv)
	if tried, _ := b.seen(); code != 200 || !strings.Contains(body, "pong") || tried != "acct-1,acct-2" {
		t.Fatalf("%d %s tried %s", code, body, tried)
	}
	b.mu.Lock()
	b.tried = nil
	b.mu.Unlock()
	code, body = resetPost(t, srv)
	if tried, spent := b.seen(); code != 200 || !strings.Contains(body, "pong") || tried != "acct-2" || spent != "" {
		t.Fatalf("after the refusal: %d %s tried %s, reset spent on %q", code, body, tried, spent)
	}
}
