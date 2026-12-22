package gateway

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// gaubeebangeel on X, with a pool of accounts: "Accounts that are signed
// out, or whose subscription has expired, still seem to get requests. I
// have to go to the dashboard and disable that account by hand before
// later requests route to an account that actually works." An account
// whose sign-in is gone, its row saying so, is asked only when nothing
// else is left: once its rest runs out, the next requests go to the
// accounts that work, never through its refusal first; a request it
// refuses goes on to the next at once; and a conversation kept on it,
// Stays: Strict too, goes on with another account in the same request
// rather than ending at its 401 every turn.
func TestPluginSignedOutLeavesThePool(t *testing.T) {
	bun := testenv.Bun(t)
	fresh(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Cleanup(plugin.Settle)

	var mu sync.Mutex
	var tried []string          // each request's account, as its token names it
	fail := map[string]string{} // account → "gone": the vendor refuses its sign-in; "quota": it is out of its allowance
	up := testenv.FakeVendor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		who := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer fresh-r-")
		mu.Lock()
		tried = append(tried, who)
		how := fail[who]
		mu.Unlock()
		switch how {
		case "gone":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(401)
			fmt.Fprint(w, `{"error":{"message":"token expired"}}`)
			return
		case "quota":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(429)
			fmt.Fprint(w, `{"error":{"message":"usage limit reached: your plan's allowance is used up"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"id":"c","object":"chat.completion.chunk","model":"fake-1","choices":[{"index":0,"delta":{"role":"assistant","content":"from `+who+`"},"finish_reason":null}]}`+"\n\n")
		fmt.Fprint(w, `data: {"id":"c","object":"chat.completion.chunk","model":"fake-1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	defer up.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	// "revoked": the fake's renewal is turned away, its plugin saying
	// the sign-in expired (X-Magpie-Sign-In), which the host answers 502
	for _, team := range []string{"a", "revoked", "b", "c"} {
		st, err := provider.StartPluginSignIn("fakeco", 1, map[string]string{"where": "work", "team": team})
		if err != nil {
			t.Fatal(err)
		}
		if err := provider.SubmitSignInCallback(st.ID, "good"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	if ls := provider.Logins("fakeco"); len(ls) != 4 {
		t.Fatalf("accounts %+v", ls)
	}
	lapsed := func(who string) string {
		for _, l := range provider.Logins("fakeco") {
			if l.User == who+"@fake" {
				return l.Lapsed
			}
		}
		return "?"
	}

	s := New()
	// time going by: every rest run out, no conversation held
	timePasses := func() {
		restingUntil.Lock()
		restingUntil.m = map[string]time.Time{}
		restingUntil.Unlock()
		sticks.Lock()
		sticks.m = map[string]stick{}
		sticks.Unlock()
	}
	ask := func(session string) (int, string, []string) {
		t.Helper()
		mu.Lock()
		tried = nil
		mu.Unlock()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"fakeco/fake-1","stream":true,"messages":[{"role":"user","content":"hello `+session+`"}]}`))
		if session != "" {
			req.Header.Set("x-session-id", session)
		}
		s.Handler().ServeHTTP(rec, req)
		mu.Lock()
		defer mu.Unlock()
		return rec.Code, rec.Body.String(), append([]string(nil), tried...)
	}
	servedBy := func(body string) string {
		for _, u := range []string{"a", "b", "c", "d"} {
			if strings.Contains(body, `"from `+u+`"`) {
				return u
			}
		}
		return ""
	}

	// a's vendor refuses its sign-in, twice (the first 401 on a token not
	// due yet only makes it due: plugins#618), and revoked's renewal is
	// turned away, while b and c are out of their allowance, so that
	// every account is asked: both are marked, as their rows say
	mu.Lock()
	fail = map[string]string{"a": "gone", "b": "quota", "c": "quota"}
	mu.Unlock()
	for n := 0; lapsed("a") == "" || lapsed("revoked") == ""; n++ {
		if n == 20 {
			t.Fatalf("not marked after %d requests: a %q, revoked %q", n, lapsed("a"), lapsed("revoked"))
		}
		timePasses()
		if code, body, seen := ask(""); code == 200 {
			t.Fatalf("with every account failing: %d %s (tried %v)", code, body, seen)
		}
	}
	// once marked, the 502 its plugin answers for the sign-in it turns
	// away is that sign-in's failure, not trouble of the account's to rest
	// it for (the mark is told after the answer that made it, so the
	// request that marked it may count it as other trouble)
	timePasses()
	ask("")
	if rs := s.Trace(t.Context(), 0, 0).Routes; len(rs) > 0 {
		asked := false
		for _, try := range rs[len(rs)-1].Tries {
			if strings.Contains(try.ID, "@revoked@") {
				asked = true
				if try.Fail != "auth" {
					t.Fatalf("revoked's renewal turned away, once marked, failed as %q", try.Fail)
				}
			}
		}
		if !asked {
			t.Fatalf("revoked wasn't asked with nothing else left: %+v", rs[len(rs)-1].Tries)
		}
	}
	mu.Lock()
	fail = map[string]string{"a": "gone"}
	mu.Unlock()
	for _, who := range []string{"a", "revoked"} {
		if l := lapsed(who); !strings.Contains(l, "sign in again") {
			t.Fatalf("%s's row doesn't say to sign in again: %q", who, l)
		}
	}
	// their rests run out, and they are still never asked while the
	// others answer; on the old code each was asked again first, its
	// refusal before every answer, until it was turned off by hand
	for i := 0; i < 8; i++ {
		timePasses()
		code, body, seen := ask("")
		rs := s.Trace(t.Context(), 0, 0).Routes
		if code != 200 || contains(seen, "a") || servedBy(body) == "" || len(rs) == 0 || len(rs[len(rs)-1].Tries) != 1 {
			t.Fatalf("request %d with a and revoked signed out: %d %s (tried %v, %+v)", i, code, body, seen, rs[len(rs)-1].Tries)
		}
	}
	// traced as signed out, last
	if rs := s.Trace(t.Context(), 0, 0).Routes; len(rs) == 0 || !signedOutTraced(rs[len(rs)-1].Order) {
		t.Fatalf("the trace doesn't weigh a signed-out account last: %+v", rs)
	}
	// taken In turn, a turn or a new conversation spread over the
	// accounts never comes round to one signed out while others answer
	if err := provider.SetRouting("fakeco", provider.Rotate); err != nil {
		t.Fatal(err)
	}
	timePasses()
	for i, session := range []string{"", "p1", "", "p2", "p3", "", "p4", ""} {
		code, body, seen := ask(session)
		rs := s.Trace(t.Context(), 0, 0).Routes
		if code != 200 || contains(seen, "a") || servedBy(body) == "" || len(rs) == 0 || len(rs[len(rs)-1].Tries) != 1 {
			t.Fatalf("In turn, request %d (%q) with a and revoked signed out: %d %s (tried %v, %+v)", i, session, code, body, seen, rs[len(rs)-1].Tries)
		}
	}
	if err := provider.SetRouting("fakeco", ""); err != nil {
		t.Fatal(err)
	}

	// a conversation kept strictly on the one that answered it: that
	// account signed out, the conversation goes on with the other in the
	// same request, and stays there
	if err := provider.SetAffinity("fakeco", provider.AffinityStrict); err != nil {
		t.Fatal(err)
	}
	timePasses()
	code, body, seen := ask("s1")
	x := servedBy(body)
	if code != 200 || (x != "b" && x != "c") {
		t.Fatalf("the first turn: %d %s (tried %v)", code, body, seen)
	}
	y := map[string]string{"b": "c", "c": "b"}[x]
	if code, body, seen := ask("s1"); code != 200 || servedBy(body) != x || strings.Join(seen, " ") != x {
		t.Fatalf("the second turn stays on %s: %d %s (tried %v)", x, code, body, seen)
	}
	mu.Lock()
	fail = map[string]string{"a": "gone", x: "gone"}
	mu.Unlock()
	marked := false
	for turn := 0; turn < 4 && !marked; turn++ {
		code, body, seen := ask("s1")
		marked = lapsed(x) != ""
		if marked {
			// the turn its refusal marked it went on to y at once
			if code != 200 || servedBy(body) != y || contains(seen, "a") {
				t.Fatalf("the turn %s was signed out at: %d %s (tried %v)", x, code, body, seen)
			}
		}
	}
	if !marked {
		t.Fatalf("%s isn't marked after its refusals", x)
	}
	for turn := 0; turn < 3; turn++ {
		code, body, seen := ask("s1")
		if code != 200 || servedBy(body) != y || strings.Join(seen, " ") != y {
			t.Fatalf("turn %d after %s was signed out: %d %s (tried %v)", turn, x, code, body, seen)
		}
	}

	// signed out by another request while the conversation waits for its
	// next turn: that turn goes to another account without asking it
	// first, Strict or not
	st, err := provider.StartPluginSignIn("fakeco", 1, map[string]string{"where": "work", "team": "d"})
	if err != nil {
		t.Fatal(err)
	}
	if err := provider.SubmitSignInCallback(st.ID, "good"); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	fail = map[string]string{"a": "gone", x: "gone"}
	mu.Unlock()
	timePasses()
	code, body, seen = ask("s2")
	z := servedBy(body)
	if code != 200 || (z != y && z != "d") {
		t.Fatalf("s2's first turn: %d %s (tried %v)", code, body, seen)
	}
	w := map[string]string{y: "d", "d": y}[z]
	mu.Lock()
	fail = map[string]string{"a": "gone", x: "gone", z: "gone", w: "quota"}
	mu.Unlock()
	for n := 0; lapsed(z) == ""; n++ {
		if n == 20 {
			t.Fatalf("%s isn't marked after %d requests", z, n)
		}
		restingUntil.Lock()
		restingUntil.m = map[string]time.Time{}
		restingUntil.Unlock()
		ask("")
	}
	mu.Lock()
	fail = map[string]string{"a": "gone", x: "gone", z: "gone"}
	mu.Unlock()
	restingUntil.Lock()
	restingUntil.m = map[string]time.Time{}
	restingUntil.Unlock()
	if code, body, seen := ask("s2"); code != 200 || !strings.Contains(body, `"from `+w+`"`) || strings.Join(seen, " ") != w || lastWhy(t, s) != "gone" {
		t.Fatalf("s2's turn after %s was signed out: %d %s (tried %v, %s)", z, code, body, seen, lastWhy(t, s))
	}
}

func signedOutTraced(order []Weighed) bool {
	for i, w := range order {
		if w.SignedOut {
			return i > 0 && !order[0].SignedOut
		}
	}
	return false
}
