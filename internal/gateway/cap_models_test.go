package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// The model a team's cap is to stop, and one that goes on past it.
const (
	capStopped = "gpt-6.3-astra"
	capGoesOn  = "gpt-5.5"
)

// capModelPost posts a turn of the Codex conversation session on model, and
// says which accounts the backend was asked it by.
func capModelPost(t *testing.T, srv *Server, b *resetBackend, session, model string) (int, string, string) {
	t.Helper()
	b.mu.Lock()
	b.tried = nil
	b.mu.Unlock()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", CodexPath+"/responses", strings.NewReader(`{"model":"`+model+`","stream":true,"input":"ping `+session+`"}`))
	req.Header.Set("Authorization", "Bearer chatgpt-token")
	req.Header.Set("chatgpt-account-id", "acct-1")
	if session != "" {
		req.Header.Set("session_id", session)
	}
	srv.Handler().ServeHTTP(rec, req)
	tried, _ := b.seen()
	return rec.Code, rec.Body.String(), tried
}

// capStops has me@example.com's caps stop models alone.
func capStops(t *testing.T, models ...string) {
	t.Helper()
	if err := provider.SetAccountCapModels("codex", "me@example.com", models); err != nil {
		t.Fatal(err)
	}
}

// qzcn2 on X: one ChatGPT account shared by a team, capped, with one model
// for the cap to stop. That model goes to the next account; the others go
// on where they were, and the routing trace holds nothing against the
// account for them. With no list the cap stops them all.
func TestCapOfChosenModelsMovesThoseOn(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	b := newResetBackend(t)
	capUsage(t, map[string]float64{"me@example.com": 75, "spare@example.com": 20})
	if err := provider.SetRouting("codex", provider.Ordered); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAccountCap("codex", "me@example.com", 70); err != nil {
		t.Fatal(err)
	}
	srv := New()
	to := func(model, want string) Route {
		t.Helper()
		code, body, tried := capModelPost(t, srv, b, "", model)
		if code != 200 || !strings.Contains(body, "pong") || tried != want {
			t.Fatalf("%s: %d %s tried %q, want %s", model, code, body, tried, want)
		}
		return lastRoute(srv)
	}
	for _, m := range []string{capStopped, capGoesOn} {
		if r := to(m, "acct-2"); len(r.Left) != 1 || r.Left[0].Capped != 70 || r.Left[0].CapSome {
			t.Fatalf("no list, %s: left out %+v", m, r.Left)
		}
	}
	capStops(t, capStopped)
	if r := to(capStopped, "acct-2"); len(r.Left) != 1 || r.Left[0].Who != "me@example.com" || r.Left[0].Capped != 70 || r.Left[0].Used != 75 || !r.Left[0].CapSome || r.Left[0].CapBack == nil {
		t.Fatalf("on the list: left out %+v", r.Left)
	}
	if r := to(capGoesOn, "acct-1"); len(r.Left) != 0 || len(r.Order) == 0 || r.Order[0].Who != "me@example.com" || r.Order[0].Capped != 0 {
		t.Fatalf("not on the list: left out %+v, in the order %+v", r.Left, r.Order)
	}
	capStops(t)
	to(capGoesOn, "acct-2")
}

// The only account: the model its cap stops is refused by magpie as at any
// cap, nothing sent, and told that it is that model's and the others still
// go; one that isn't on the list is answered. A window the vendor itself
// says is used up holds that one too: the list is the cap's alone.
func TestCapOfChosenModelsOnTheOnlyAccount(t *testing.T) {
	codexSignedIn(t)
	b := newResetBackend(t)
	used := map[string]float64{"me@example.com": 75}
	capUsage(t, used)
	if err := provider.SetAccountCap("codex", "me@example.com", 70); err != nil {
		t.Fatal(err)
	}
	capStops(t, capStopped)
	srv := New()
	code, body, tried := capModelPost(t, srv, b, "", capStopped)
	if code != 429 || tried != "" {
		t.Fatalf("%d tried %q: %s", code, tried, body)
	}
	for _, want := range []string{"usage cap reached", "past its 70% cap on " + capStopped, "(the account's other models still go)", "or take the model off those the cap stops"} {
		if !strings.Contains(body, want) {
			t.Errorf("not said: %s\nin %s", want, body)
		}
	}
	if code, body, tried = capModelPost(t, srv, b, "", capGoesOn); code != 200 || !strings.Contains(body, "pong") || tried != "acct-1" {
		t.Fatalf("not on the list: %d %s tried %q", code, body, tried)
	}

	// every model stopped: said as it always was
	capStops(t)
	if code, body, _ = capModelPost(t, srv, b, "", capGoesOn); code != 429 || !strings.Contains(body, "past its 70% cap") || strings.Contains(body, "cap on ") || strings.Contains(body, "other models") || strings.Contains(body, "take the model off") {
		t.Fatalf("no list: %d %s", code, body)
	}

	capStops(t, capStopped)
	used["me@example.com"] = 100
	b.mu.Lock()
	b.out["acct-1"], b.week["acct-1"] = true, 100
	b.mu.Unlock()
	if code, body, _ = capModelPost(t, New(), b, "", capGoesOn); code != 429 || strings.Contains(body, "pong") || strings.Contains(body, "past its 70% cap") {
		t.Fatalf("used up at ChatGPT: %d %s", code, body)
	}
}

// A window ChatGPT has used up sends a model that isn't on the list to the
// next account, as it does with no cap set.
func TestCapListLoosensNoUsedUpWindow(t *testing.T) {
	codexSignedIn(t, "spare@example.com")
	b := newResetBackend(t, "acct-1")
	b.held["acct-1"] = 0
	capUsage(t, map[string]float64{"me@example.com": 100, "spare@example.com": 20})
	if err := provider.SetRouting("codex", provider.Ordered); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetAccountCap("codex", "me@example.com", 70); err != nil {
		t.Fatal(err)
	}
	capStops(t, capStopped)
	srv := New()
	code, body, tried := capModelPost(t, srv, b, "", capGoesOn)
	if code != 200 || !strings.Contains(body, "pong") || !strings.HasSuffix(tried, "acct-2") {
		t.Fatalf("%d %s tried %q", code, body, tried)
	}
	// rested by that answer, or by the reading, it isn't asked again
	if code, _, tried := capModelPost(t, srv, b, "", capGoesOn); code != 200 || tried != "acct-2" {
		t.Fatalf("again: %d tried %q", code, tried)
	}
}

// Each window's own cap, an amount and Keep pace go by the same list.
func TestEveryCapGoesByTheChosenModels(t *testing.T) {
	for name, set := range map[string]func() error{
		"a window's own": func() error { return provider.SetWindowCap("codex", "me@example.com", "5 hours", 50) },
		"keep pace":      func() error { return provider.SetWindowPace("codex", "me@example.com", "5 hours", true) },
	} {
		t.Run(name, func(t *testing.T) {
			codexSignedIn(t, "spare@example.com")
			b := newResetBackend(t)
			old := allowances
			t.Cleanup(func() { allowances = old })
			m := map[string]provider.Allowance{"me@example.com": pacedFive(75), "spare@example.com": pacedFive(20)}
			allowances = func(string) map[string]provider.Allowance { return m }
			if err := provider.SetRouting("codex", provider.Ordered); err != nil {
				t.Fatal(err)
			}
			if err := set(); err != nil {
				t.Fatal(err)
			}
			capStops(t, capStopped)
			srv := New()
			if code, body, tried := capModelPost(t, srv, b, "", capStopped); code != 200 || tried != "acct-2" {
				t.Fatalf("on the list: %d %s tried %q", code, body, tried)
			}
			if r := lastRoute(srv); len(r.Left) != 1 || !r.Left[0].CapSome || r.Left[0].CapWindow != "5 hours" || r.Left[0].CapPace != (name == "keep pace") {
				t.Fatalf("left out %+v", r.Left)
			}
			if code, body, tried := capModelPost(t, srv, b, "", capGoesOn); code != 200 || tried != "acct-1" {
				t.Fatalf("not on the list: %d %s tried %q", code, body, tried)
			}
		})
	}
}

// A conversation the vendor holds in its cache stays on its account once that
// is past a cap which stops other models, as it does with no cap at all,
// though a new one goes to the least used; one on a model the cap stops
// moves on, as every conversation does at a cap with no list.
func TestConversationStaysPastACapOfOtherModels(t *testing.T) {
	for _, c := range []struct {
		name            string
		cap             float64
		stops           []string
		goesOn, stopped string
	}{
		{"no cap", 0, nil, "acct-1", "acct-1"},
		{"a cap of another model", 70, []string{capStopped}, "acct-1", "acct-2"},
		{"a cap of every model", 70, nil, "acct-2", "acct-2"},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := strictSetup(t)
			b.cached = 4000 // a cache worth staying for
			if err := provider.SetAffinity("codex", ""); err != nil {
				t.Fatal(err)
			}
			if err := provider.SetRouting("codex", provider.LeastUsed); err != nil {
				t.Fatal(err)
			}
			used := map[string]float64{"me@example.com": 50, "spare@example.com": 60}
			capUsage(t, used)
			if err := provider.SetAccountCap("codex", "me@example.com", c.cap); err != nil {
				t.Fatal(err)
			}
			capStops(t, c.stops...)
			srv := New()
			turn := func(session, model, want string) {
				t.Helper()
				if code, body, tried := capModelPost(t, srv, b, session, model); code != 200 || tried != want {
					t.Fatalf("%s on %s: %d %s tried %q, want %s", session, model, code, body, tried, want)
				}
			}
			turn("s1", capGoesOn, "acct-1")
			turn("s2", capStopped, "acct-1")
			used["me@example.com"] = 75
			turn("s1", capGoesOn, c.goesOn)
			turn("s2", capStopped, c.stopped)
			turn("s3", capGoesOn, "acct-2") // the least used, for a new one
		})
	}
}

// In a routing group it is the member's own model that counts, not the
// group's name.
func TestCapOfChosenModelsInAGroup(t *testing.T) {
	for member, codex := range map[string]bool{capStopped: false, capStopped + ":high": false, capGoesOn: true} {
		t.Run(member, func(t *testing.T) {
			codexSignedIn(t)
			b := newResetBackend(t)
			capUsage(t, map[string]float64{"me@example.com": 75})
			if err := provider.SetAccountCap("codex", "me@example.com", 70); err != nil {
				t.Fatal(err)
			}
			capStops(t, capStopped, "g", "group/g") // a group's name is no model of the account
			a := &scripted{replies: []reply{{200, "", chatSSEReply("OK")}}}
			scriptedOn(t, "a", provider.Chat, a)
			if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"codex/" + member, "a/m"}, Routing: provider.Ordered}); err != nil {
				t.Fatal(err)
			}
			code, body := postTo(t, New(), "/v1/chat/completions", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
			if tried, _ := b.seen(); code != 200 || (tried == "acct-1") != codex || (a.n == 1) == codex {
				t.Fatalf("%d %s (codex %q, a %d)", code, body, tried, a.n)
			}
		})
	}
}

// Checked carefully, an account whose usage can't be read is held for the
// models its cap stops; the others don't wait for a reading, nor is one
// taken for them. Nor do they take turns near the cap.
func TestCarefulAndNearCapAskOnlyForChosenModels(t *testing.T) {
	b := carefulPool(t, 89, 10, true)
	capStops(t, capStopped)
	r := standInReads(t)
	r.set("me@example.com", time.Now(), true)
	srv := New()
	if code, body, tried := capModelPost(t, srv, b, "", capGoesOn); code != 200 || tried != "acct-1" {
		t.Fatalf("not on the list: %d %s tried %q", code, body, tried)
	}
	if asked := r.askedFor(); len(asked) != 0 {
		t.Fatalf("read again for %v", asked)
	}
	if code, body, tried := capModelPost(t, srv, b, "", capStopped); code != 200 || tried != "acct-2" {
		t.Fatalf("on the list: %d %s tried %q", code, body, tried)
	}
	if asked := r.askedFor(); len(asked) != 1 {
		t.Fatalf("read again for %v", asked)
	}

	p, err := provider.Find("codex")
	if err != nil {
		t.Fatal(err)
	}
	p.Account = &provider.Account{Agent: "codex", User: "me@example.com"}
	for m, want := range map[string]bool{capStopped: true, capGoesOn: false} {
		c := candidate{p: *p, model: m}
		if _, _, ok := capWatched(&c); ok != want || userCapped(&c) != want {
			t.Errorf("%s: watched %v, capped %v, want %v", m, ok, userCapped(&c), want)
		}
	}
}

// A key's cap that stops chosen models only passes the key over for those.
func TestKeyCapOfChosenModels(t *testing.T) {
	fresh(t)
	now := time.Now()
	five := func(used float64) provider.Allowance {
		return provider.Allowance{{Name: "5 hours", Used: used, Resets: now.Add(2 * time.Hour), Span: 5 * time.Hour}}
	}
	keyWindows(t, map[string]provider.Allowance{"go-a": five(85), "go-b": five(20)})
	p := provider.Provider{ID: "go", Name: "OpenCode Go", Chat: "https://opencode.ai/zen/go/v1", Models: []string{"m1", "m2"}, Routing: provider.Ordered,
		Key: "go-a", KeyName: "A", Keys: []provider.KeyAccount{{Name: "B", Key: "go-b"}},
		AccountCaps: map[string]int{provider.KeyID("go-a"): 80}, AccountCapModels: map[string][]string{provider.KeyID("go-a"): {"m1"}}}
	for model, want := range map[string][2]string{"m1": {"B ", "A "}, "m2": {"A B ", ""}} {
		on, barred := "", ""
		out, _, _, bar := perKeyEvery(&p, model, provider.Chat)
		for _, c := range out {
			on += c.p.KeyName + " "
		}
		for _, c := range bar {
			barred += c.p.KeyName + " "
			if c.capped == nil || c.capped.cap != 80 || !c.capped.some {
				t.Errorf("%s: %s held as %+v", model, c.p.KeyName, c.capped)
			}
		}
		if on != want[0] || barred != want[1] {
			t.Errorf("%s: on %q, barred %q", model, on, barred)
		}
	}
}
