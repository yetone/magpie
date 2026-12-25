package gateway

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// heldSignedOut is what WorkBuddy's plugin answers by itself, in a few
// milliseconds, for an account whose sign-in lapsed (FarSignalX on X).
const heldSignedOut = `{"error":{"message":"WorkBuddy refused this account's sign-in (401); it refused the refresh token too (12153 refresh token revoked), first at 2026-12-25 17:02:11 +08:00; not sent to WorkBuddy: this account is held signed out until it is signed in again. Sign in to it again in magpie: Providers → WorkBuddy → this account's Sign in again.","type":"authentication_error","code":401}}`

// lapsing is a pool of a plugin's accounts, whose sign-ins lapse as the
// test says, and providers beside them, each holding its requests while
// told to.
type lapsing struct {
	mu    sync.Mutex
	asked map[string]int
	gone  map[string]bool          // accounts whose sign-in lapsed
	held  map[string]chan struct{} // who holds its requests until it is closed
	fails map[string]int           // who answers this status
}

func newLapsing(t *testing.T, teams ...string) *lapsing {
	t.Helper()
	bun := testenv.Bun(t)
	fresh(t)
	t.Setenv("MAGPIE_BUN", bun)
	t.Cleanup(plugin.Settle)
	v := &lapsing{asked: map[string]int{}, gone: map[string]bool{}, held: map[string]chan struct{}{}, fails: map[string]int{}}
	up := testenv.FakeVendor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v.answer(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer fresh-r-"), w, r)
	}))
	t.Cleanup(up.Close)
	t.Cleanup(v.letGo) // before the servers close: a failed test leaves no handler waiting
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	abs, err := filepath.Abs("../plugin/testdata/fake/index.js")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	for _, team := range teams {
		v.signIn(t, team)
	}
	return v
}

// signIn signs team in, again when it was: its sign-in works from then on.
func (v *lapsing) signIn(t *testing.T, team string) {
	t.Helper()
	v.mu.Lock()
	delete(v.gone, team)
	v.mu.Unlock()
	st, err := provider.StartPluginSignIn("fakeco", 1, map[string]string{"where": "work", "team": team})
	if err != nil {
		t.Fatal(err)
	}
	if err := provider.SubmitSignInCallback(st.ID, "good"); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func (v *lapsing) answer(who string, w http.ResponseWriter, r *http.Request) {
	io.Copy(io.Discard, r.Body)
	v.mu.Lock()
	v.asked[who]++
	hold := v.held[who]
	v.mu.Unlock()
	if hold != nil {
		<-hold
	}
	v.mu.Lock()
	gone, status := v.gone[who], v.fails[who]
	v.mu.Unlock()
	switch {
	case gone:
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Magpie-Sign-In", "expired")
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, heldSignedOut)
	case status != 0:
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Magpie-Sign-In", "kept")
		w.WriteHeader(status)
		io.WriteString(w, `{"error":{"message":"insufficient balance"}}`)
	default:
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"id":"c","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"from `+who+`"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}
}

// hold has who keep each request it gets until the func returned is called.
func (v *lapsing) hold(who string) func() {
	ch := make(chan struct{})
	v.mu.Lock()
	v.held[who] = ch
	v.mu.Unlock()
	return func() {
		v.mu.Lock()
		defer v.mu.Unlock()
		if v.held[who] == ch {
			delete(v.held, who)
			close(ch)
		}
	}
}

func (v *lapsing) letGo() {
	v.mu.Lock()
	defer v.mu.Unlock()
	for who, ch := range v.held {
		delete(v.held, who)
		close(ch)
	}
}

func (v *lapsing) lapse(who string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.gone[who] = true
}

func (v *lapsing) fail(who string, status int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.fails[who] = status
}

func (v *lapsing) times(who string) int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.asked[who]
}

// beside is another provider of the pool, id's "m".
func (v *lapsing) beside(t *testing.T, id string) {
	t.Helper()
	serveOn(t, id, "sk-"+id, []string{"m"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { v.answer(id, w, r) }))
}

// change saves id's provider as f makes it.
func change(t *testing.T, id string, f func(*provider.Provider)) {
	t.Helper()
	p, err := provider.Find(id)
	if err != nil {
		t.Fatal(err)
	}
	f(p)
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
}

func oneAtOnce(p *provider.Provider) { one := 1; p.MaxConcurrency = &one }

// heldAsks sends n requests to model at once, each a conversation of its own
// without a session, as python-httpx sends them, and answers what each got.
type heldAsks struct {
	wg  sync.WaitGroup
	mu  sync.Mutex
	got []string
}

func (a *heldAsks) send(t *testing.T, s *Server, model, tag string, n int) {
	for i := range n {
		a.wg.Go(func() {
			code, body := postAs(t, s, "", fmt.Sprintf(`{"model":%q,"stream":true,"messages":[{"role":"user","content":"q %s %d"}]}`, model, tag, i))
			from := body
			if _, after, ok := strings.Cut(body, `"content":"from `); ok {
				from, _, _ = strings.Cut(after, `"`)
			}
			a.mu.Lock()
			defer a.mu.Unlock()
			a.got = append(a.got, fmt.Sprintf("%d %s", code, from))
		})
	}
}

// from is how many were answered 200 by one of who; the others fail t.
func (a *heldAsks) from(t *testing.T, who ...string) int {
	t.Helper()
	a.wg.Wait()
	n := 0
	for _, g := range a.got {
		if code, from, _ := strings.Cut(g, " "); code == "200" && slices.Contains(who, from) {
			n++
		} else {
			t.Errorf("a request was answered %.200s, want one of %v", g, who)
		}
	}
	return n
}

func newestRoute(s *Server) Route {
	return slices.MaxFunc(s.Trace(context.Background(), 0, 0).Routes, func(a, b Route) int { return cmp.Compare(a.Seq, b.Seq) })
}

func waiting(s *Server, id string) int {
	return s.Lanes()[id+"#"+provider.KeyID("sk-"+id)].Waiting
}

func saveGroup(t *testing.T, g provider.Group) {
	t.Helper()
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
}

// Requests waiting for a place, the pool's every place taken: the
// account's sign-in lapses, and its place, free from then on, is given to
// none of them, nor to those that come after. Before, each was handed to
// it as the one with room, to be refused (FarSignalX on X: 41 refusals in
// two minutes, whenever the front provider was full).
func TestSignedOutTakesNoneWaiting(t *testing.T) {
	v := newLapsing(t, "a")
	v.beside(t, "front")
	v.beside(t, "other")
	for _, id := range []string{"front", "fakeco", "other"} {
		change(t, id, oneAtOnce)
	}
	saveGroup(t, provider.Group{Name: "G", Members: []string{"front/m", "fakeco/fake-1", "other/m"}, Routing: provider.Ordered})
	s := New()
	letFront, letA, letOther := v.hold("front"), v.hold("a"), v.hold("other")
	var a heldAsks
	for i, who := range []string{"front", "a", "other"} {
		a.send(t, s, "group/g", who, 1)
		within(t, who+" asked", func() bool { return v.times(who) == 1 && i >= 0 })
	}
	a.send(t, s, "group/g", "waits", 3)
	within(t, "three waiting", func() bool { return waiting(s, "front") == 3 })
	v.lapse("a")
	letA()
	// a's own request is refused and waits with them
	within(t, "a's own waiting", func() bool { return waiting(s, "front")+waiting(s, "other") == 4 })
	a.send(t, s, "group/g", "late", 3)
	within(t, "those after waiting", func() bool { return waiting(s, "front")+waiting(s, "other") == 7 })
	letFront()
	letOther()
	if n := a.from(t, "front", "other"); n != 9 {
		t.Errorf("%d of 9 answered by the others: %v", n, a.got)
	}
	if n := v.times("a"); n != 1 {
		t.Errorf("the signed-out account was asked %d times, want only the one that found it out", n)
	}
}

// Requests waiting for the account itself as its sign-in lapses go on to
// the next, not to it as each one's place comes; the record says why.
func TestSignedOutWhileWaitedFor(t *testing.T) {
	v := newLapsing(t, "a")
	v.beside(t, "other")
	change(t, "fakeco", oneAtOnce)
	saveGroup(t, provider.Group{Name: "G", Members: []string{"fakeco/fake-1", "other/m"}, Routing: provider.Ordered, WaitFull: true})
	s := New()
	letA := v.hold("a")
	var a heldAsks
	a.send(t, s, "group/g", "first", 1)
	within(t, "a asked", func() bool { return v.times("a") == 1 })
	a.send(t, s, "group/g", "waits", 3)
	within(t, "three waiting for a", func() bool {
		n := 0
		for _, l := range s.Lanes() {
			n += l.Waiting
		}
		return n == 3
	})
	v.lapse("a")
	letA()
	if n := a.from(t, "other"); n != 4 {
		t.Errorf("%d of 4 answered by the other: %v", n, a.got)
	}
	if n := v.times("a"); n != 1 {
		t.Errorf("the signed-out account was asked %d times, want only the one that found it out", n)
	}
	said := 0
	for _, r := range s.Trace(context.Background(), 0, 0).Routes {
		if len(r.Tries) == 1 && r.Tries[0].ID == "other" && len(r.Order) == 2 && r.Order[0].Provider == "fakeco" && r.Order[0].SignedOut && !r.Order[1].SignedOut {
			said++
		}
	}
	if said != 3 {
		t.Errorf("%d of the 3 records say the account passed over was signed out", said)
	}
}

// A request planned before the sign-in lapsed, its first member failing
// after: the account isn't the next asked, but the last.
func TestSignedOutAfterThePlan(t *testing.T) {
	v := newLapsing(t, "a")
	v.beside(t, "front")
	v.beside(t, "other")
	saveGroup(t, provider.Group{Name: "G", Members: []string{"front/m", "fakeco/fake-1", "other/m"}, Routing: provider.Ordered})
	s := New()
	letFront := v.hold("front")
	v.fail("front", http.StatusPaymentRequired)
	var a heldAsks
	a.send(t, s, "group/g", "planned", 1)
	within(t, "front asked", func() bool { return v.times("front") == 1 })
	v.lapse("a")
	if code, body := postAs(t, s, "", `{"model":"fakeco/fake-1","stream":true,"messages":[{"role":"user","content":"finds it out"}]}`); code != 401 || !strings.Contains(body, "held signed out until it is signed in again") {
		t.Fatalf("the only account signed out told %d %.300s, want its own words", code, body)
	}
	letFront()
	a.from(t, "other")
	if n := v.times("a"); n != 1 {
		t.Errorf("the signed-out account was asked %d times, want 1", n)
	}
	// nothing else left, it is asked after all, and the agent told what
	// the one before it said
	v.fail("other", http.StatusPaymentRequired)
	code, body := postAs(t, s, "", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"none left"}]}`)
	if code == 200 || v.times("a") > 2 {
		t.Errorf("with none left: %d %.200s, the account asked %d times", code, body, v.times("a"))
	}
}

// A rule that names the member whose accounts are all signed out has the
// others asked, as when they rest; signed in again, the rule has its own
// first at once, with nothing else to do.
func TestSignedOutRuleGoesOn(t *testing.T) {
	for _, nested := range []bool{false, true} {
		t.Run(fmt.Sprint("nested=", nested), func(t *testing.T) {
			v := newLapsing(t, "a", "b")
			v.beside(t, "other")
			g := provider.Group{Name: "G", Members: []string{"other/m", "fakeco/fake-1"}, Routing: provider.Ordered, Rules: []provider.Rule{{Use: "fakeco/fake-1", Tokens: 1}}}
			if nested {
				saveGroup(t, provider.Group{Name: "In", Members: []string{"fakeco/fake-1"}, Routing: provider.Ordered})
				g.Members[1], g.Rules[0].Use = "group/in", "group/in"
			}
			saveGroup(t, g)
			s := New()
			ask := func(n int) (int, string) {
				return postAs(t, s, "", fmt.Sprintf(`{"model":"group/g","stream":true,"messages":[{"role":"user","content":"%s %d"}]}`, strings.Repeat("a word ", 40), n))
			}
			if code, body := ask(0); code != 200 || !strings.Contains(body, "from a") {
				t.Fatalf("the rule's member before: %d %.200s", code, body)
			}
			v.lapse("a")
			v.lapse("b")
			ask(1) // finds both out
			a, b := v.times("a"), v.times("b")
			if a != 2 || b != 1 {
				t.Fatalf("asked a %d and b %d times, want 2 and 1", a, b)
			}
			for n := range 4 {
				if code, body := ask(2 + n); code != 200 || !strings.Contains(body, "from other") {
					t.Errorf("request %d: %d %.200s, want the other member", n, code, body)
				}
			}
			if v.times("a") != a || v.times("b") != b {
				t.Errorf("signed out, a was asked %d more times and b %d", v.times("a")-a, v.times("b")-b)
			}
			r := newestRoute(s)
			if len(r.Tries) != 1 || r.Order[0].Provider != "other" || !r.Order[1].SignedOut || !r.Order[2].SignedOut || r.Rule == nil || !r.Rule.Unready {
				t.Errorf("record: %d tries, order %+v, rule %+v; want the rule's accounts signed out, behind, and the rule not ready", len(r.Tries), r.Order, r.Rule)
			}
			v.signIn(t, "b")
			if code, body := ask(9); code != 200 || !strings.Contains(body, "from b") {
				t.Errorf("signed in again: %d %.200s, want the rule's account that was", code, body)
			}
		})
	}
}

// An account signed out holds none of its provider's accounts at once: the
// next in the user's order has its place, as when it rests.
func TestSignedOutGivesUpItsSeat(t *testing.T) {
	v := newLapsing(t, "a", "b", "c")
	one := 1
	change(t, "fakeco", func(p *provider.Provider) { p.MaxAccounts = &one })
	saveGroup(t, provider.Group{Name: "G", Members: []string{"fakeco/fake-1"}, Routing: provider.Ordered})
	s := New()
	reserves := func() string {
		var out []string
		for _, w := range newestRoute(s).Order {
			out = append(out, fmt.Sprintf("%s %d %v", w.Who, w.Reserve, w.SignedOut))
		}
		return strings.Join(out, ", ")
	}
	ask := func() {
		postAs(t, s, "", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"q"}]}`)
	}
	ask()
	if got := reserves(); got != "a@fake 0 false, b@fake 1 false, c@fake 1 false" {
		t.Fatalf("before: %s", got)
	}
	v.lapse("a")
	ask()
	ask()
	if got := reserves(); got != "b@fake 0 false, c@fake 1 false, a@fake 1 true" {
		t.Errorf("a signed out: %s, want b in its place", got)
	}
}

// What chooses between a pool's accounts beside the plan passes over one
// signed out: the conversation busy on it isn't brought back to it, the
// one resting that is back soonest isn't it, and a round gives it no turn
// nor a share.
func TestSignedOutChosenByNone(t *testing.T) {
	v := newLapsing(t, "a", "b")
	v.beside(t, "other")
	v.beside(t, "third")
	change(t, "fakeco", func(p *provider.Provider) { p.MaxSessions = 4 })
	s := New()
	p, err := provider.Find("fakeco")
	if err != nil {
		t.Fatal(err)
	}
	cs, _ := s.plan(*p, "fake-1", provider.Chat)
	if len(cs) != 2 {
		t.Fatalf("%d accounts", len(cs))
	}
	s.acctSessions.enter([]sessionCap{{cs[1].who(), 4}}, "convo")
	if _, at := s.convoBusy(cs, 0, "convo"); at != 1 {
		t.Fatalf("the conversation is out on %s: at %d", cs[1].who(), at)
	}
	v.lapse("a")
	v.lapse("b")
	for range 2 {
		postAs(t, s, "", `{"model":"fakeco/fake-1","stream":true,"messages":[{"role":"user","content":"finds both out"}]}`)
	}
	if !signedOutNow(cs[0]) || !signedOutNow(cs[1]) {
		t.Fatal("not both marked signed out")
	}
	if _, at := s.convoBusy(cs, 0, "convo"); at != -1 {
		t.Errorf("the conversation is brought to the signed-out account at %d", at)
	}

	saveGroup(t, provider.Group{Name: "W", Members: []string{"fakeco/fake-1", "other/m", "third/m"}, Routing: provider.Weighted,
		Weights: map[string]int{"fakeco/fake-1": 2, "other/m": 1, "third/m": 1}})
	other, third := v.times("other"), v.times("third")
	for n := range 8 {
		postAs(t, s, "", fmt.Sprintf(`{"model":"group/w","stream":true,"messages":[{"role":"user","content":"w %d"}]}`, n))
	}
	if o, d := v.times("other")-other, v.times("third")-third; o != 4 || d != 4 {
		t.Errorf("a round of two alike with the third signed out took %d and %d, want 4 each", o, d)
	}
	g, ms, _ := provider.FindGroup("group/w")
	pl := PlanGroup(g)
	for _, row := range pl.Rows {
		if want := map[string]float64{"other": .5, "third": .5}[row.Provider]; row.Share != want {
			t.Errorf("%s's share is %v, want %v", row.Provider, row.Share, want)
		}
	}
	for _, m := range remotePlanOf(g, ms, pl, false).Members {
		if want := map[string]int{"fakeco": 0, "other": 1, "third": 1}[m.Provider]; m.Ready != want {
			t.Errorf("%s has %d ready, want %d", m.Provider, m.Ready, want)
		}
	}

	restFor(t, s, "w", map[string]time.Time{"other": time.Now().Add(time.Hour), "fakeco": time.Now().Add(time.Minute)})
	all, _ := s.planGroup(g.Live(), ms, provider.Chat)
	if got := probeOne(all); !slices.ContainsFunc(got, func(c candidate) bool { return c.p.ID == "other" }) || slices.ContainsFunc(got, func(c candidate) bool { return c.p.ID == "fakeco" }) {
		t.Errorf("of those resting, the signed-out one is asked as back soonest: %+v", got)
	}
}

// A 401 that isn't a lapse, as the plugin says (X-Magpie-Sign-In: kept),
// marks nothing: the account stays in the pool, and is asked again.
func TestRefusedOnceIsNotSignedOut(t *testing.T) {
	v := newLapsing(t, "a")
	v.beside(t, "other")
	saveGroup(t, provider.Group{Name: "G", Members: []string{"fakeco/fake-1", "other/m"}, Routing: provider.Ordered})
	s := New()
	v.fail("a", http.StatusUnauthorized)
	postAs(t, s, "", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"refused once"}]}`)
	v.fail("a", 0)
	p, err := provider.Find("fakeco")
	if err != nil {
		t.Fatal(err)
	}
	if cs, _ := s.plan(*p, "fake-1", provider.Chat); len(cs) != 1 || signedOutNow(cs[0]) {
		t.Fatalf("one plain 401 has the account signed out")
	}
	restingUntil.Lock()
	for k, until := range restingUntil.m {
		if d := time.Until(until); d > time.Hour {
			t.Errorf("%s rests %s after one refusal", k, d)
		}
	}
	restingUntil.m = map[string]time.Time{}
	restingUntil.Unlock()
	if code, body := postAs(t, s, "", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"again"}]}`); code != 200 || !strings.Contains(body, "from a") {
		t.Errorf("its rest over: %d %.200s, want the account again", code, body)
	}
}
