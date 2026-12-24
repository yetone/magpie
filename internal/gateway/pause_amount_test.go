package gateway

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// office is 08:30 to 17:30 every day, on this computer's clock.
var office = &provider.TimeWindow{From: "08:30", To: "17:30"}

const groupReq = `{"model":"group/r","messages":[{"role":"user","content":"hi"}]}`

// amountHome is budgetHome, each call 301 tokens, with group/r of members
// and these rules, and a clock for its rules that starts at noon of a past
// day: the calls are logged now, later than that, and an amount counts
// every call since its hours began.
func amountHome(t *testing.T, delay time.Duration, members []string, rules ...provider.Rule) (h http.Handler, s *Server, calls func() []string, clock *time.Time) {
	t.Helper()
	calls = budgetHome(t, 300, delay)
	at := time.Date(2026, 9, 29, 12, 0, 0, 0, time.Local)
	ruleClock = func() time.Time { return at }
	t.Cleanup(func() { ruleClock = time.Now })
	saveAmountGroup(t, members, rules...)
	s = New()
	return s.Handler(), s, calls, &at
}

func saveAmountGroup(t *testing.T, members []string, rules ...provider.Rule) {
	t.Helper()
	if err := provider.SaveGroup(provider.Group{ID: "r", Name: "R", Members: members, Routing: provider.Ordered, Rules: rules}); err != nil {
		t.Fatal(err)
	}
}

func pauseAfter(use string, tokens int64, w *provider.TimeWindow) provider.Rule {
	return provider.Rule{Use: use, Pause: true, Time: w, After: &provider.PauseAfter{Tokens: tokens}}
}

// noneUnderWay fails the test when a request that is over still counts.
func noneUnderWay(t *testing.T) {
	t.Helper()
	amountFlight.Lock()
	defer amountFlight.Unlock()
	if len(amountFlight.of) != 0 {
		t.Fatalf("still under way: %v", amountFlight.of)
	}
}

// IsaacInJoy on X: from 08:30 to 17:30 a model may use so many tokens,
// then the group's others take over; outside those hours it is not
// limited, and the next day begins anew.
func TestPauseOnceItsTokensAreUsed(t *testing.T) {
	h, s, calls, clock := amountHome(t, 0, []string{"plan/m1", "spare/m2"}, pauseAfter("plan/m1", 1000, office))
	ask := func(what, body, want string) {
		t.Helper()
		if code, out, _, _ := postLocal(t, h, "", body); code != 200 || strings.Join(calls(), ",") != want {
			t.Fatalf("%s: %d %s, want %s asked", what, code, out, want)
		}
	}
	// what it used that morning before the hours began isn't in them
	usage.Append(usage.Record{Time: time.Date(2026, 9, 29, 8, 29, 0, 0, time.Local), Agent: "claude", Provider: "plan", Model: "m1", Input: 5000, Status: 200})
	// 0, 301, 602 and 903 used are under 1000. A call to the model on its
	// own counts as the group's do
	ask("nothing used", groupReq, "plan")
	ask("301 used", chatReq, "plan")
	ask("602 used", groupReq, "plan")
	if p := lastRoute(s).Group.Paused; len(p) != 0 {
		t.Fatalf("paused with 602 of 1000 used: %+v", p)
	}
	ask("903 used", groupReq, "plan")
	ask("used up", groupReq, "spare")
	p := lastRoute(s).Group.Paused
	if len(p) != 1 || p[0].Member != "plan/m1" || p[0].Rule != 1 || strings.Join(p[0].When, " · ") != "time 08:30–17:30 · after 1K tokens" ||
		p[0].After == nil || p[0].After.Used != 1204 || !p[0].After.Until.Equal(time.Date(2026, 9, 29, 17, 30, 0, 0, time.Local)) {
		t.Fatalf("the trace: %+v", p)
	}
	// it is a rule of the group: the model on its own isn't held
	ask("the model on its own", chatReq, "plan")
	// after the hours, and before them, there is no limit
	*clock = time.Date(2026, 9, 29, 17, 30, 0, 0, time.Local)
	ask("after its hours", groupReq, "plan")
	*clock = time.Date(2026, 9, 30, 8, 29, 0, 0, time.Local)
	ask("before its hours", groupReq, "plan")
	*clock = time.Date(2026, 9, 30, 8, 30, 0, 0, time.Local)
	ask("in its hours", groupReq, "spare")
	// a day none of the calls was made since
	y, m, d := time.Now().Date()
	*clock = time.Date(y, m, d+2, 9, 0, 0, 0, time.Local)
	ask("the next day", groupReq, "plan")
	noneUnderWay(t)
}

// Hours kept in another zone begin and end by that zone's clock, wherever
// this computer is: the words and Retry-After name one end, its 17:30.
func TestPausedOutUntilTheHoursEndInTheirZone(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip(err)
	}
	office := &provider.TimeWindow{From: "08:30", To: "17:30", Zone: "Europe/Berlin"}
	h, _, calls, clock := amountHome(t, 0, []string{"plan/m1"}, pauseAfter("plan/m1", 300, office))
	in := func(h, m int) time.Time { return time.Date(2026, 9, 29, h, m, 0, 0, berlin) }
	for _, at := range []time.Time{in(8, 29), in(8, 31)} {
		usage.Append(usage.Record{Time: at, Agent: "claude", Provider: "plan", Model: "m1", Input: 400, Status: 200})
	}
	*clock = in(14, 0)
	code, out, msg, retry := postLocal(t, h, "", groupReq)
	if code != 429 || len(calls()) != 0 || retry != strconv.Itoa(int((3*time.Hour+30*time.Minute)/time.Second)) ||
		!strings.Contains(msg, "400 used, until "+heldClock(in(17, 30), *clock)) {
		t.Fatalf("used up at 14:00 in Berlin: %d %s (Retry-After %q)", code, out, retry)
	}
	*clock = in(17, 30)
	if code, out, _, _ := postLocal(t, h, "", groupReq); code != 200 {
		t.Fatalf("at 17:30 in Berlin: %d %s", code, out)
	}
}

// Nobody left: the agent is told what was used, of how much, by which rule
// and until when, as a budget's 429 with Retry-After. One paused by its
// hours alone beside it is as before, and its 503 without one.
func TestEveryMemberPausedByItsTokens(t *testing.T) {
	h, _, calls, clock := amountHome(t, 0, []string{"plan/m1"}, pauseAfter("plan/m1", 300, office))
	if code, out, _, _ := postLocal(t, h, "", groupReq); code != 200 {
		t.Fatalf("under it: %d %s", code, out)
	}
	calls()
	code, out, msg, retry := postLocal(t, h, "", groupReq)
	if code != 429 || len(calls()) != 0 || retry != strconv.Itoa(int((5*time.Hour+30*time.Minute)/time.Second)) {
		t.Fatalf("used up: %d %s (Retry-After %q)", code, out, retry)
	}
	for _, want := range []string{"every model of group/r is paused now by its rules: plan/m1 (rule 1: time 08:30–17:30 · after 300 tokens: 301 used, until 17:30 UTC", "uncached input, output and cache writes"} {
		if !strings.Contains(msg, want) {
			t.Errorf("the answer doesn't say %q: %s", want, msg)
		}
	}
	// the next one paused by its hours alone
	saveAmountGroup(t, []string{"plan/m1", "spare/m2"}, pauseAfter("plan/m1", 300, office), provider.Rule{Use: "spare/m2", Pause: true, Time: office})
	if code, out, msg, retry := postLocal(t, h, "", groupReq); code != 429 || retry == "" || !strings.Contains(msg, "spare/m2 (rule 2: time 08:30–17:30)") {
		t.Fatalf("one of each: %d %s (Retry-After %q)", code, out, retry)
	}
	saveAmountGroup(t, []string{"spare/m2"}, provider.Rule{Use: "spare/m2", Pause: true, Time: office})
	if code, out, msg, retry := postLocal(t, h, "", groupReq); code != 503 || retry != "" || strings.Contains(msg, "An amount") {
		t.Fatalf("by its hours alone: %d %s (Retry-After %q)", code, out, retry)
	}
	// embeddings go by the same rules
	saveAmountGroup(t, []string{"plan/m1"}, pauseAfter("plan/m1", 300, office))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/embeddings", strings.NewReader(`{"model":"group/r","input":"x"}`)))
	if rec.Code != 429 || rec.Header().Get("Retry-After") == "" || !strings.Contains(rec.Body.String(), "301 used") {
		t.Fatalf("embeddings: %d %s", rec.Code, rec.Body.String())
	}
	*clock = time.Date(2026, 9, 29, 18, 0, 0, 0, time.Local)
	if code, out, _, _ := postLocal(t, h, "", groupReq); code != 200 || strings.Join(calls(), ",") != "plan" {
		t.Fatalf("after its hours: %d %s", code, out)
	}
	noneUnderWay(t)
}

// With no hours an amount is a day's. Cache reads count only when the rule
// says so, and the calls of another model of the provider never.
func TestPauseAmountADay(t *testing.T) {
	h, _, calls, _ := amountHome(t, 0, []string{"plan/m1", "spare/m2"}, pauseAfter("plan/m1", 1000, nil))
	usage.Append(usage.Record{Time: time.Now(), Agent: "claude", Provider: "plan", Model: "m9", Input: 9000, Status: 200})
	usage.Append(usage.Record{Time: time.Now(), Agent: "claude", Provider: "plan", Model: "m1", Input: 100, CacheRead: 5000, Status: 200})
	if code, out, _, _ := postLocal(t, h, "", groupReq); code != 200 || strings.Join(calls(), ",") != "plan" {
		t.Fatalf("100 used: %d %s", code, out)
	}
	r := pauseAfter("plan/m1", 1000, nil)
	r.After.CacheReads = true
	saveAmountGroup(t, []string{"plan/m1", "spare/m2"}, r)
	if code, out, _, _ := postLocal(t, h, "", groupReq); code != 200 || strings.Join(calls(), ",") != "spare" {
		t.Fatalf("5100 with cache reads: %d %s", code, out)
	}
	saveAmountGroup(t, []string{"plan/m1", "spare/m2"}, pauseAfter("plan/m1", 401, nil))
	if code, out, _, _ := postLocal(t, h, "", groupReq); code != 200 || strings.Join(calls(), ",") != "spare" {
		t.Fatalf("401 of 401 used: %d %s", code, out)
	}
}

// Requests at once: each counts while it is under way, whichever way it
// goes to the model, so the model goes past its amount by about one call,
// not by all of them. The rest are answered by the next member, and with
// none are told the amount is gone.
func TestPauseAmountHoldsParallelRequests(t *testing.T) {
	for _, members := range [][]string{{"plan/m1", "spare/m2"}, {"plan/m1"}} {
		t.Run(strings.Join(members, " then "), func(t *testing.T) {
			h, _, calls, _ := amountHome(t, 80*time.Millisecond, members, pauseAfter("plan/m1", 2000, office))
			if code, out, _, _ := postLocal(t, h, "", groupReq); code != 200 {
				t.Fatalf("first call: %d %s", code, out)
			}
			calls()
			var wg sync.WaitGroup
			var ok, refused atomic.Int64
			ask := func(body string) {
				wg.Go(func() {
					switch code, _, msg, retry := postLocal(t, h, "", body); {
					case code == 200:
						ok.Add(1)
					case code == 429 && retry != "" && strings.Contains(msg, "after 2K tokens"):
						refused.Add(1)
					}
				})
			}
			// four to the model on its own, never held, are under way or
			// logged when the group's come
			for range 4 {
				ask(chatReq)
			}
			plan := 0
			for by := time.Now().Add(30 * time.Second); plan < 4 && time.Now().Before(by); time.Sleep(time.Millisecond) {
				plan += len(calls())
			}
			for range 16 {
				ask(groupReq)
			}
			wg.Wait()
			plan += strings.Count(strings.Join(calls(), ","), "plan")
			use, err := usage.ProviderUsed("plan", time.Now().Add(-time.Hour), time.Time{})
			if err != nil || ok.Load()+refused.Load() != 20 || (refused.Load() == 0) != (len(members) > 1) || plan < 5 || plan > 6 || use.Tokens(false) > 2000+301 {
				t.Fatalf("20 at once: %d answered, %d refused, %d by plan, %d tokens of 2000 (%v)", ok.Load(), refused.Load(), plan, use.Tokens(false), err)
			}
			noneUnderWay(t)
		})
	}
}

// A try let go as the plan was made is held as it begins, when what was
// ahead of it took the rest of the amount: it moves on, and the trace says
// why; as the last one it is refused. Its hours over by then, it goes.
func TestPauseAmountCheckedAgainAsATryBegins(t *testing.T) {
	_, _, _, clock := amountHome(t, 0, []string{"plan/m1", "spare/m2"}, pauseAfter("plan/m1", 1000, office))
	g, ms, ok := provider.FindGroup("group/r")
	if !ok {
		t.Fatal("no group")
	}
	live, _ := provider.PausedOut(g, ms, "", "", *clock, amountUsed)
	if len(live) != 2 || len(live[0].Amounts) != 1 {
		t.Fatalf("planned: %+v", live)
	}
	c := candidate{p: live[0].Provider, model: live[0].Model, amounts: live[0].Amounts}
	// 700 tokens' worth of a body goes; another beside it would be past
	// 1000 with the one ahead of it only once that is 1000
	first, held := amountTake(c, 4*700, *clock)
	if held != nil {
		t.Fatalf("the first: %+v", held)
	}
	second, held := amountTake(c, 4*700, *clock)
	if held != nil {
		t.Fatalf("the second, 700 ahead of it: %+v", held)
	}
	if _, held = amountTake(c, 4*700, *clock); held == nil || held.After.Flight != 1400 || held.After.Used != 0 {
		t.Fatalf("the third, 1400 ahead of it: %+v", held)
	}
	if let, held := amountTake(c, 4*700, clock.Add(6*time.Hour)); held != nil {
		t.Fatalf("its hours over: %+v", held)
	} else {
		let()
	}
	first()
	first() // once is enough
	if third, held := amountTake(c, 4*700, *clock); held != nil {
		t.Fatalf("one of them over: %+v", held)
	} else {
		third()
	}
	second()
	noneUnderWay(t)
}

// The usage log can't be read: what the model used is unknown, not
// nothing. It is left out for the next member; with none, the answer says
// so and to ask again in a minute, and a gateway key's holder isn't told
// where the log is.
func TestPauseAmountWithTheUsageLogUnreadable(t *testing.T) {
	const file = "usage-000001.jsonl.gz"
	t.Setenv("MAGPIE_ADDR", "")
	_, s, calls, clock := amountHome(t, 0, []string{"plan/m1", "spare/m2"}, pauseAfter("plan/m1", 1000, office))
	budget.Forget()
	_, secrets := newCaller(t, "Friend")
	part := filepath.Join(filepath.Dir(usage.Path()), "usage-archive", file)
	if err := os.MkdirAll(filepath.Dir(part), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(part, []byte("not gzip"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := lanGuard(s.Handler())
	if code, out, _, _ := postLocal(t, h, "", groupReq); code != 200 || strings.Join(calls(), ",") != "spare" {
		t.Fatalf("with another member: %d %s", code, out)
	}
	if p := lastRoute(s).Group.Paused; len(p) != 1 || p[0].After == nil || p[0].After.Unread == "" {
		t.Fatalf("the trace: %+v", p)
	}
	saveAmountGroup(t, []string{"plan/m1"}, pauseAfter("plan/m1", 1000, office))
	for _, secret := range []string{"", secrets[0]} {
		code, out, msg, retry := postLocal(t, h, secret, groupReq)
		if code != 429 || len(calls()) != 0 || retry != "60" || !strings.Contains(msg, "what it used can't be checked") || !strings.Contains(msg, "can't be read") ||
			strings.Contains(msg, " used, until") || strings.Contains(out, file) != (secret == "") {
			t.Fatalf("with none, key %v: %d %s (Retry-After %q)", secret != "", code, out, retry)
		}
	}
	*clock = time.Date(2026, 9, 29, 18, 0, 0, 0, time.Local)
	if code, out, _, _ := postLocal(t, h, "", groupReq); code != 200 || strings.Join(calls(), ",") != "plan" {
		t.Fatalf("after its hours nothing is asked of the log: %d %s", code, out)
	}
	*clock = time.Date(2026, 9, 29, 12, 0, 0, 0, time.Local)
	if err := os.Remove(part); err != nil {
		t.Fatal(err)
	}
	if code, out, _, _ := postLocal(t, h, "", groupReq); code != 200 || strings.Join(calls(), ",") != "plan" {
		t.Fatalf("put right: %d %s", code, out)
	}
	noneUnderWay(t)
}

// The group among another provider's fallbacks: its pause holds there too.
func TestFallbackGroupPauseAmountHolds(t *testing.T) {
	_, a, b := fallbackToGroup(t, provider.Group{Members: []string{"a/x", "b/x"}, Routing: provider.Ordered,
		Rules: []provider.Rule{pauseAfter("a/x", 1000, nil)}})
	usage.Append(usage.Record{Time: time.Now(), Agent: "codex", Provider: "a", Model: "x", Input: 1000, Status: 200})
	// a day's amount: a midnight between the call and the request empties it
	at := time.Date(2026, 9, 29, 12, 0, 0, 0, time.Local)
	ruleClock = func() time.Time { return at }
	t.Cleanup(func() { ruleClock = time.Now })
	code, body := postAs(t, New(), "", `{"model":"plan/m","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "from kb") || len(a.tried) != 0 {
		t.Fatalf("a/x used up: %d %s, a %v, b %v", code, body, a.tried, b.tried)
	}
	noneUnderWay(t)
}

// Pictures and videos are held as they are routed: a member whose amount
// is gone isn't asked to draw, and with none left the answer is the same.
func TestPauseAmountHoldsMedia(t *testing.T) {
	_, _, calls, _ := amountHome(t, 0, []string{"plan/m1", "spare/m2"}, pauseAfter("plan/m1", 1000, office), pauseAfter("spare/m2", 1000, office))
	for _, m := range [][2]string{{"plan", "m1"}, {"spare", "m2"}} {
		usage.Append(usage.Record{Time: time.Now(), Agent: "codex", Provider: m[0], Model: m[1], Input: 1000, Status: 200})
	}
	h := New().Handler()
	for _, path := range []string{"/v1/images/generations", "/v1/videos"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(`{"model":"group/r","prompt":"a magpie"}`)))
		if rec.Code != 429 || rec.Header().Get("Retry-After") == "" || !strings.Contains(rec.Body.String(), "1K used") || len(calls()) != 0 {
			t.Errorf("%s: %d %s (Retry-After %q)", path, rec.Code, rec.Body.String(), rec.Header().Get("Retry-After"))
		}
	}
}

// Where the group's requests would go now, in its editor: a member whose
// amount is gone is out, with how much and until when.
func TestPlanGroupTellsAnAmountGone(t *testing.T) {
	budgetHome(t, 300, 0)
	usage.Append(usage.Record{Time: time.Now(), Agent: "codex", Provider: "plan", Model: "m1", Input: 1000, Status: 200})
	r := pauseAfter("plan/m1", 1000, nil)
	plan := PlanGroup(provider.Group{ID: "r", Name: "R", Members: []string{"plan/m1", "spare/m2"}, Routing: provider.Ordered, Rules: []provider.Rule{r}})
	if y, m, d := time.Now().Date(); time.Since(time.Date(y, m, d, 0, 0, 0, 0, time.Local)) < time.Minute {
		t.Skip("a day began as it was asked")
	}
	if len(plan.Rows) != 1 || plan.Rows[0].Member != "spare/m2" || len(plan.Out) != 1 || !plan.Out[0].Paused || plan.Out[0].After == nil ||
		plan.Out[0].After.Used != 1000 || !plan.Out[0].After.Until.After(time.Now()) {
		t.Fatalf("%+v", plan)
	}
	r.After.Tokens = 1001
	if plan = PlanGroup(provider.Group{ID: "r", Name: "R", Members: []string{"plan/m1", "spare/m2"}, Routing: provider.Ordered, Rules: []provider.Rule{r}}); len(plan.Rows) != 2 || len(plan.Out) != 0 {
		t.Fatalf("1000 of 1001: %+v", plan)
	}
}
