package gateway

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

// budgetHome is a home with plan/m1 and spare/m2 priced at $1 a million
// tokens in and out, a provider "plan" serving m1 and "spare" serving m2,
// each upstream answering with usage of usageIn and 1 output tokens after
// delay. It gives what each upstream was sent, by name.
func budgetHome(t *testing.T, usageIn int, delay time.Duration) (calls func() []string) {
	t.Helper()
	fresh(t)
	s := settings.Load()
	s.ModelPrices = map[string]settings.ModelPrice{
		"plan/m1":  {Input: new(1.0), Output: new(1.0), CacheRead: new(0.0), CacheWrite: new(0.0)},
		"spare/m2": {Input: new(1.0), Output: new(1.0), CacheRead: new(0.0), CacheWrite: new(0.0)},
	}
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var got []string
	serve := func(name string) *httptest.Server {
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			got = append(got, name)
			mu.Unlock()
			time.Sleep(delay)
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":`+
				itoa(usageIn)+`,"completion_tokens":1}}`)
		}))
		t.Cleanup(up.Close)
		return up
	}
	planUp, spareUp := serve("plan"), serve("spare")
	if err := provider.Save(provider.Provider{ID: "plan", Name: "Plan", Key: "sk-plan", Chat: planUp.URL + "/v1", Models: []string{"m1"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "spare", Name: "Spare", Key: "sk-spare", Chat: spareUp.URL + "/v1", Models: []string{"m2"}}); err != nil {
		t.Fatal(err)
	}
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := got
		got = nil
		return out
	}
}

func setBudget(t *testing.T, period string, usd float64) {
	t.Helper()
	var c *provider.SpendCap
	if usd > 0 {
		c = &provider.SpendCap{USD: usd}
	}
	if err := provider.SetBudget("plan", period, c); err != nil {
		t.Fatal(err)
	}
}

func postBody(t *testing.T, h http.Handler, body string) (int, string, string) {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body)))
	var e struct{ Error struct{ Message string } }
	json.Unmarshal(w.Body.Bytes(), &e)
	return w.Code, w.Body.String(), e.Error.Message
}

// #1410: a provider of API keys with a day's, a week's or a month's budget
// spent, as magpie's usage prices its calls (every key and model of it),
// is never asked: a request goes to its fallback, or a group to its next
// member; with none, it is answered 429 naming the provider, the budget
// and when it renews. Raised past what was spent, the provider serves
// again, and each period's budget holds on its own.
func TestBudgetPassesTheProviderOver(t *testing.T) {
	calls := budgetHome(t, 3, 0)
	// $6 spent today, on two keys and two models of plan: $4 + $2. A
	// call turned away, one an agent reported and spare's are not plan's
	now := time.Now()
	usage.Append(usage.Record{Time: now.Add(-time.Second), Agent: "codex", Provider: "plan", Model: "m1", ProviderKeyID: provider.KeyID("sk-plan"), Input: 4e6, Status: 200})
	usage.Append(usage.Record{Time: now.Add(-time.Second), Agent: "codex", Provider: "plan", Model: "m1", ProviderKeyID: provider.KeyID("sk-other"), Output: 2e6, Status: 200})
	usage.Append(usage.Record{Time: now.Add(-time.Second), Agent: "codex", Provider: "plan", Model: "m1", Input: 50e6, Status: 429, Rejected: true})
	usage.Append(usage.Record{Time: now.Add(-time.Second), Agent: "codex", Provider: "plan", Model: "m1", Input: 50e6, Status: 200, Source: usage.SourceReported})
	usage.Append(usage.Record{Time: now.Add(-time.Second), Agent: "codex", Provider: "spare", Model: "m2", Input: 50e6, Status: 200})
	h := New().Handler()

	// under its budget it serves
	setBudget(t, "day", 7)
	if code, body, _ := postBody(t, h, chatReq); code != 200 || strings.Join(calls(), ",") != "plan" {
		t.Fatalf("under its budget: %d %s", code, body)
	}
	// at it, with nothing else to ask: a 429 that says which and when
	setBudget(t, "day", 5)
	code, body, msg := postBody(t, h, chatReq)
	if code != 429 || len(calls()) != 0 || !strings.Contains(msg, "budget reached") || !strings.Contains(msg, "Plan has spent $6.00 of the $5.00 daily budget") ||
		!strings.Contains(msg, "local estimate") || !strings.Contains(msg, "magpie provider budget") || !strings.Contains(msg, "renews") {
		t.Fatalf("at its daily budget: %d %s", code, body)
	}
	// raised past it, plan serves; a week's budget spent holds it alone
	setBudget(t, "day", 50)
	if code, body, _ := postBody(t, h, chatReq); code != 200 || strings.Join(calls(), ",") != "plan" {
		t.Fatalf("raised: %d %s", code, body)
	}
	setBudget(t, "week", 6)
	if code, body, msg := postBody(t, h, chatReq); code != 429 || len(calls()) != 0 || !strings.Contains(msg, "weekly budget") {
		t.Fatalf("at its weekly budget: %d %s", code, body)
	}
	setBudget(t, "week", 0)
	setBudget(t, "month", 1)
	if code, body, msg := postBody(t, h, chatReq); code != 429 || !strings.Contains(msg, "monthly budget") {
		t.Fatalf("at its monthly budget: %d %s", code, body)
	}
	// a budget typed in yuan is told in yuan, at the rate it was set at
	p, err := provider.Find("plan")
	if err != nil {
		t.Fatal(err)
	}
	yuan := 7.2
	p.Budgets = []provider.SpendCap{{USD: 1, CNY: &yuan, Rate: 7.2, Period: provider.SpendMonth}}
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	if code, body, msg := postBody(t, h, chatReq); code != 429 || !strings.Contains(msg, "of the ¥7.20 monthly budget") {
		t.Fatalf("a budget in yuan: %d %s", code, body)
	}
	// with a fallback, it serves
	p, _ = provider.Find("plan")
	p.Fallback = []string{"spare/m2"}
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	if code, body, _ := postBody(t, h, chatReq); code != 200 || strings.Join(calls(), ",") != "spare" {
		t.Fatalf("with a fallback: %d %s", code, body)
	}
	// a group goes on to its next member
	p.Fallback = nil
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{Name: "Pair", Members: []string{"plan/m1", "spare/m2"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	if code, body, _ := postBody(t, h, `{"model":"group/pair","messages":[{"role":"user","content":"hi"}]}`); code != 200 || strings.Join(calls(), ",") != "spare" {
		t.Fatalf("a group: %d %s", code, body)
	}
	// taken off, plan serves again
	if err := provider.SetBudget("plan", "month", nil); err != nil {
		t.Fatal(err)
	}
	if code, body, _ := postBody(t, h, chatReq); code != 200 || strings.Join(calls(), ",") != "plan" {
		t.Fatalf("no budget: %d %s", code, body)
	}
}

// A budget counts its own period: a call before today's start is not
// today's, and the provider is asked again once the period renews. Run it
// with TZ=UTC and in a far zone too: the window is the Usage page's day.
func TestBudgetRenews(t *testing.T) {
	calls := budgetHome(t, 3, 0)
	setBudget(t, "day", 1)
	p, _ := provider.Find("plan")
	start, reset := p.Budgets[0].Window(time.Now())
	// $5 a second before today began
	usage.Append(usage.Record{Time: start.Add(-time.Second), Agent: "codex", Provider: "plan", Model: "m1", Input: 5e6, Status: 200})
	h := New().Handler()
	if code, body, _ := postBody(t, h, chatReq); code != 200 || strings.Join(calls(), ",") != "plan" {
		t.Fatalf("yesterday's spend held today: %d %s", code, body)
	}
	usage.Append(usage.Record{Time: time.Now(), Agent: "codex", Provider: "plan", Model: "m1", Input: 2e6, Status: 200})
	if code, body, _ := postBody(t, h, chatReq); code != 429 {
		t.Fatalf("today's spend let in: %d %s", code, body)
	}
	if h := budgetHeld(*p, time.Now()); h == nil || !h.back.Equal(reset) {
		t.Fatalf("held until %v, want %v", h, reset)
	}
	// the next day it is asked again, by itself
	if h := budgetHeld(*p, reset.Add(time.Minute)); h != nil {
		t.Fatalf("still held the next day, until %v", h.back)
	}
}

// N requests at once can't all pass a check made before any is counted:
// each try holds what a call costs until its call is in the log, so the
// provider goes past its budget by about one call, not by N.
func TestBudgetHoldsParallelRequests(t *testing.T) {
	// each call is 300 in and 1 out: $0.000301
	calls := budgetHome(t, 300, 80*time.Millisecond)
	const perCall, limit = 0.000301, 0.002
	setBudget(t, "day", limit)
	h := New().Handler()
	if code, body, _ := postBody(t, h, chatReq); code != 200 {
		t.Fatalf("first call: %d %s", code, body)
	}
	calls()
	var wg sync.WaitGroup
	var ok, refused atomic.Int64
	for range 20 {
		wg.Go(func() {
			switch code, _, _ := postBody(t, h, chatReq); code {
			case 200:
				ok.Add(1)
			case 429:
				refused.Add(1)
			}
		})
	}
	wg.Wait()
	spent, n, read := usage.ProviderSpent("plan", time.Now().Add(-time.Hour))
	if !read || spent > limit+perCall+1e-9 || refused.Load() == 0 || ok.Load()+refused.Load() != 20 {
		t.Fatalf("20 at once: %d let in, %d refused, $%.6f spent of $%.3f in %d calls, upstream sent %d", ok.Load(), refused.Load(), spent, limit, n, len(calls()))
	}
	budgetFlight.Lock()
	left := len(budgetFlight.held) + len(budgetFlight.n)
	budgetFlight.Unlock()
	if left != 0 {
		t.Fatal("holds left behind", left)
	}
	if code, _, _ := postBody(t, h, chatReq); code != 429 {
		t.Fatal("a spent provider let in")
	}
}

// A usage log that is there but can't be read is unknown spend, never
// none: the provider is held, and told so, until it can be read again.
func TestBudgetUnreadableLogHolds(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a file's mode doesn't keep its owner out on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads a file whatever its mode")
	}
	calls := budgetHome(t, 3, 0)
	setBudget(t, "day", 100)
	usage.Append(usage.Record{Time: time.Now(), Agent: "codex", Provider: "plan", Model: "m1", Input: 1e6, Status: 200})
	path := usage.Path()
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(path, 0o600) })
	h := New().Handler()
	code, body, msg := postBody(t, h, chatReq)
	if code != 429 || len(calls()) != 0 || !strings.Contains(msg, "budget unknown") || !strings.Contains(msg, "can't be read") {
		t.Fatalf("an unreadable log: %d %s", code, body)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if code, body, _ := postBody(t, h, chatReq); code != 200 || strings.Join(calls(), ",") != "plan" {
		t.Fatalf("read again: %d %s", code, body)
	}
}

// An embeddings request never takes a try's hold (budgetTake is the chat
// path's), so a provider at its budget is held for it where routing plans
// it: refused 429, its vendor never asked.
func TestBudgetHoldsEmbeddings(t *testing.T) {
	s, l := shelved(t)
	st := settings.Load()
	st.ModelPrices = map[string]settings.ModelPrice{"lib/embed-1": {Input: new(1.0), Output: new(1.0), CacheRead: new(0.0), CacheWrite: new(0.0)}}
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetBudget("lib", "day", &provider.SpendCap{USD: 1}); err != nil {
		t.Fatal(err)
	}
	if code, raw := postRetrieval(t, s, "/v1/embeddings", `{"model":"lib/embed-1","input":"hi"}`); code != 200 {
		t.Fatalf("under its budget: %d %s", code, raw)
	}
	usage.Append(usage.Record{Time: time.Now(), Agent: "codex", Provider: "lib", Model: "embed-1", Input: 2e6, Status: 200})
	code, raw := postRetrieval(t, s, "/v1/embeddings", `{"model":"lib/embed-1","input":"hi"}`)
	if code != 429 || !strings.Contains(raw, "budget reached") || len(l.got("/v1/embeddings")) != 1 {
		t.Fatalf("at its budget: %d %s, vendor sent %d", code, raw, len(l.got("/v1/embeddings")))
	}
}

// postLocal is postBody as an agent on this computer sends it: from
// loopback, with no gateway key (bearer, the bare "magpie" token or
// none). It gives the Retry-After too.
func postLocal(t *testing.T, h http.Handler, bearer, body string) (int, string, string, string) {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
	r.RemoteAddr = "127.0.0.1:5000"
	if bearer != "" {
		r.Header.Set("Authorization", "Bearer "+bearer)
	}
	h.ServeHTTP(w, r)
	var e struct{ Error struct{ Message string } }
	json.Unmarshal(w.Body.Bytes(), &e)
	return w.Code, w.Body.String(), e.Error.Message, w.Header().Get("Retry-After")
}

// vkbr8958's mail: a budget of tokens on a provider holds every caller,
// an agent on this computer with no gateway key included, and a model
// with no price (a money budget never fills on it): the calls magpie
// sent it count their uncached input, output and cache writes; at the
// limit the provider is passed over, to a fallback or a group's next
// member, else 429 naming the budget, with Retry-After until it renews.
// Cache reads count only when the budget says so.
func TestTokenBudgetHoldsLocalCallsWithNoKey(t *testing.T) {
	calls := budgetHome(t, 300, 0) // each call 300 in, 1 out: 301 tokens
	s := settings.Load()
	s.ModelPrices = nil // no price: a money budget would never fill
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetBudget("plan", "day", &provider.SpendCap{USD: 0.01}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetTokenBudget("plan", "day", &provider.SpendCap{Tokens: 1000}); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	// 0, 301 and 602 used are under 1000: three serve, without a key or
	// with the bare magpie token; at 903 + this call's hold it stops
	for i, bearer := range []string{"", "magpie", ""} {
		if code, body, _, _ := postLocal(t, h, bearer, chatReq); code != 200 || strings.Join(calls(), ",") != "plan" {
			t.Fatalf("call %d under the budget: %d %s", i+1, code, body)
		}
	}
	use, err := usage.ProviderUsed("plan", time.Now().Add(-time.Hour), time.Time{})
	if err != nil || use.Tokens(false) != 903 || use.USD != 0 {
		t.Fatalf("counted %+v (%v): want 903 tokens at $0", use, err)
	}
	if code, body, _, _ := postLocal(t, h, "", chatReq); code != 200 {
		t.Fatalf("903 of 1000 turned away: %d %s", code, body)
	}
	calls()
	code, body, msg, retry := postLocal(t, h, "", chatReq)
	if code != 429 || len(calls()) != 0 || !strings.Contains(msg, "budget reached") || !strings.Contains(msg, "Plan has used 1.2K of the 1K tokens daily budget") ||
		strings.Contains(msg, "local estimate") || !strings.Contains(msg, "renews") || retry == "" {
		t.Fatalf("at its budget of tokens: %d %s (Retry-After %q)", code, body, retry)
	}
	// a fallback serves
	p, _ := provider.Find("plan")
	p.Fallback = []string{"spare/m2"}
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	if code, body, _, _ := postLocal(t, h, "", chatReq); code != 200 || strings.Join(calls(), ",") != "spare" {
		t.Fatalf("with a fallback: %d %s", code, body)
	}
	p, _ = provider.Find("plan")
	p.Fallback = nil
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	// raised, it serves; cache reads count only when it says so
	if err := provider.SetTokenBudget("plan", "day", &provider.SpendCap{Tokens: 50_000}); err != nil {
		t.Fatal(err)
	}
	usage.Append(usage.Record{Time: time.Now(), Agent: "claude", Provider: "plan", Model: "m1", CacheRead: 100_000, Status: 200})
	if code, body, _, _ := postLocal(t, h, "", chatReq); code != 200 || strings.Join(calls(), ",") != "plan" {
		t.Fatalf("cache reads counted unasked: %d %s", code, body)
	}
	if err := provider.SetTokenBudget("plan", "day", &provider.SpendCap{Tokens: 50_000, CacheReads: true}); err != nil {
		t.Fatal(err)
	}
	if code, body, msg, _ := postLocal(t, h, "", chatReq); code != 429 || len(calls()) != 0 || !strings.Contains(msg, "cache reads") {
		t.Fatalf("cache reads asked for: %d %s", code, body)
	}
	// it renews with the day, by itself
	p, _ = provider.Find("plan")
	var tb provider.SpendCap
	for _, b := range p.BudgetsOn() {
		if b.IsTokens() {
			tb = b
		}
	}
	_, reset := tb.Window(time.Now())
	if h := budgetHeld(*p, time.Now()); h == nil || !h.back.Equal(reset) {
		t.Fatalf("held until %v, want %v", h, reset)
	}
	if h := budgetHeld(*p, reset.Add(time.Minute)); h != nil {
		t.Fatalf("still held the next day, until %v", h.back)
	}
}

// N requests at once against a budget of tokens: each try holds a call's
// tokens until it is in the log, so the provider goes past by about one
// call, not by N.
func TestTokenBudgetHoldsParallelRequests(t *testing.T) {
	calls := budgetHome(t, 300, 80*time.Millisecond)
	const perCall, limit = 301, 2000
	if err := provider.SetTokenBudget("plan", "day", &provider.SpendCap{Tokens: limit}); err != nil {
		t.Fatal(err)
	}
	h := New().Handler()
	if code, body, _, _ := postLocal(t, h, "", chatReq); code != 200 {
		t.Fatalf("first call: %d %s", code, body)
	}
	calls()
	var wg sync.WaitGroup
	var ok, refused atomic.Int64
	for range 20 {
		wg.Go(func() {
			switch code, _, _, _ := postLocal(t, h, "", chatReq); code {
			case 200:
				ok.Add(1)
			case 429:
				refused.Add(1)
			}
		})
	}
	wg.Wait()
	use, err := usage.ProviderUsed("plan", time.Now().Add(-time.Hour), time.Time{})
	if err != nil || use.Tokens(false) > limit+perCall || refused.Load() == 0 || ok.Load()+refused.Load() != 20 {
		t.Fatalf("20 at once: %d let in, %d refused, %d tokens of %d, upstream sent %d", ok.Load(), refused.Load(), use.Tokens(false), limit, len(calls()))
	}
	budgetFlight.Lock()
	left := len(budgetFlight.held) + len(budgetFlight.n)
	budgetFlight.Unlock()
	if left != 0 {
		t.Fatal("holds left behind", left)
	}
}
