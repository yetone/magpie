package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
)

// forgetRated is a clean slate for what rests, sank and was read again.
func forgetRated(t *testing.T) {
	t.Helper()
	forgetSinks(t)
	noRests()
	clear := func() {
		rateReread.Lock()
		rateReread.m = map[string]time.Time{}
		rateReread.Unlock()
	}
	clear()
	t.Cleanup(func() { clear(); noRests() })
}

const (
	bareRate  = `{"error":{"message":"Too many requests","type":"rate_limit_error"}}`
	quotaGone = `{"error":{"message":"You've reached your usage limit","code":"usage_limit_reached"}}`
)

// window is one of an allowance's, spanning span and starting again in
// back (none told at 0).
func window(used float64, span, back time.Duration) provider.Limit {
	l := provider.Limit{Used: used, Span: span}
	if back > 0 {
		l.Resets = time.Now().Add(back)
	}
	return l
}

// asterwyx on X: with rests off, a week's window at 100% didn't rest
// either, where only a vendor's passing 429s were meant. A provider set to
// rest only for a quota used up (RateRestOff) rests for the vendor's own
// words and for a window at 100% till its last full one starts again; a
// 429 with quota left, or with nothing known of it, rests and counts
// nothing.
func TestRateRestOffRestsOnlyForQuotaUsedUp(t *testing.T) {
	const h, day = time.Hour, 24 * time.Hour
	s := &Server{}
	for _, x := range []struct {
		name    string
		status  int
		header  string // Retry-After
		body    string
		windows provider.Allowance // nil: a usage that couldn't be read
		by, why string
		rests   time.Duration // 0: not rested
	}{
		{"the vendor's words, nothing read", 429, "", quotaGone, nil, "quota", failQuota, quotaRest},
		{"out of credit", 402, "", `{"error":{"message":"Insufficient balance","type":"insufficient_balance"}}`, nil, "credit", failCredit, creditLadder[0]},
		{"a week at 100%", 429, "", bareRate, provider.Allowance{window(100, 7*day, 3*day)}, "window", failQuota, 3 * day},
		{"five hours and a week at 100%", 429, "", bareRate, provider.Allowance{window(100, 5*h, 2*h), window(100, 7*day, 3*day)}, "window", failQuota, 3 * day},
		{"five hours at 100%, the week with room", 429, "", bareRate, provider.Allowance{window(100, 5*h, 2*h), window(40, 7*day, 3*day)}, "window", failQuota, 2 * h},
		{"a full window, a short Retry-After", 429, "30", bareRate, provider.Allowance{window(100, 7*day, 3*day)}, "window", failQuota, 3 * day},
		{"a week at 99%", 429, "", bareRate, provider.Allowance{window(99, 7*day, 3*day)}, "rate-off", failRate, 0},
		{"a full window with no reset told", 429, "", bareRate, provider.Allowance{window(100, 7*day, 0)}, "rate-off", failRate, 0},
		{"usage not read", 429, "", bareRate, nil, "rate-off", failRate, 0},
		{"a wait of 5 minutes named", 429, "300", bareRate, nil, "rate-off", failRate, 0},
		{"a wait of 10 minutes named", 429, "600", bareRate, nil, "retry-after", failRate, 10 * time.Minute},
		{"a 429 that names nothing", 429, "", `{"error":{"message":"busy"}}`, nil, "rate-off", "", 0},
		{"a refused key", 401, "", `{"error":{"message":"invalid api key"}}`, nil, "backoff", failOther, -1},
	} {
		t.Run(x.name, func(t *testing.T) {
			forgetRated(t)
			of := map[string]provider.Allowance{}
			if x.windows != nil {
				of["k"] = x.windows
			}
			keyWindows(t, of)
			c := candidate{p: provider.Provider{ID: "lim", Key: "k", RateRestOff: true}, model: "m", rest: "lim#k"}
			head := http.Header{}
			if x.header != "" {
				head.Set("Retry-After", x.header)
			}
			r := s.restAfter(&c, x.status, head, []byte(x.body))
			if x.by != "" && r.By != x.by || x.why != "" && r.Why != x.why {
				t.Fatalf("%s by %s, want %s by %s", r.Why, r.By, x.why, x.by)
			}
			if x.rests == 0 {
				if resting(c) || r.Until.After(time.Now()) {
					t.Fatalf("rests %v", time.Until(r.Until))
				}
				routed.Lock()
				n := len(routed.failures)
				routed.Unlock()
				if n != 0 {
					t.Fatalf("%d failures counted", n)
				}
				return
			}
			if !resting(c) {
				t.Fatalf("not rested: %s by %s", r.Why, r.By)
			}
			if x.rests > 0 && !restNear(time.Until(r.Until), x.rests, time.Minute) {
				t.Fatalf("rests %v, want %v", time.Until(r.Until), x.rests)
			}
		})
	}
}

// An account that goes on past a full window on its credits still
// answers, so a bare 429 there is a passing one; the same window without
// credits rests it till the reset. A plugin that says so, and a Codex
// account let spend them (as providers.json may have it by hand).
func TestRateRestOffOnCreditsIsPassing(t *testing.T) {
	fresh(t)
	forgetRated(t)
	s := &Server{}
	now := time.Now()
	reads := func(credits bool) provider.Allowance {
		return provider.PluginAllowanceForTest([]byte(`{"windows":[{"name":"week","used":100,"span":604800,"resetsAt":`+
			strconv.Quote(now.Add(72*time.Hour).UTC().Format(time.RFC3339))+`,"credits":`+strconv.FormatBool(credits)+`}]}`), now)
	}
	plug := provider.PluginAccountForTest("fake-plan", "fakeco", "k1")
	plug.RateRestOff = true
	codex := provider.Provider{ID: "codex", RateRestOff: true, Account: &provider.Account{Agent: "codex", User: "me@example.com"}}
	var a provider.Allowance
	old, oldStale := allowances, staleAllowance
	t.Cleanup(func() { allowances, staleAllowance = old, oldStale })
	staleAllowance = func(string, string) {}
	allowances = func(string) map[string]provider.Allowance {
		return map[string]provider.Allowance{plug.Account.User: a, codex.Account.User: a}
	}
	check := func(name string, p provider.Provider, credits, rests bool) {
		t.Helper()
		noRests()
		if a = reads(credits); len(a) != 1 || a[0].Credits != credits || a[0].Used != 100 {
			t.Fatalf("read %+v", a)
		}
		c := candidate{p: p, model: "m", rest: p.ID + "@" + p.Account.User}
		r := s.restAfter(&c, 429, http.Header{}, []byte(bareRate))
		if resting(c) != rests || !rests && r.By != "rate-off" || rests && r.By != "window" {
			t.Fatalf("%s, credits %v: rests %v by %s (%s)", name, credits, time.Until(r.Until), r.By, r.Why)
		}
	}
	check("a plugin's", plug, true, false)
	check("a plugin's", plug, false, true)
	check("Codex, let spend them", codex, true, false)
	if err := provider.SetCodexCredits(codex.Account.User, false); err != nil {
		t.Fatal(err)
	}
	check("Codex, not let spend them", codex, true, true)
}

// A full window that counts some models only rests those: the account's or
// the key's others go on.
func TestRateRestOffModelsOwnWindow(t *testing.T) {
	forgetRated(t)
	s := &Server{}
	big := window(100, 7*24*time.Hour, 72*time.Hour)
	big.Model = "big"
	own := provider.Allowance{big, window(30, 7*24*time.Hour, 48*time.Hour)}
	keyWindows(t, map[string]provider.Allowance{"k": own})
	old, oldStale := allowances, staleAllowance
	t.Cleanup(func() { allowances, staleAllowance = old, oldStale })
	staleAllowance = func(string, string) {}
	allowances = func(string) map[string]provider.Allowance { return map[string]provider.Allowance{"u": own} }
	for _, p := range []provider.Provider{
		{ID: "lim", Key: "k", RateRestOff: true},
		{ID: "acct", RateRestOff: true, Account: &provider.Account{Agent: "workbuddy", User: "u"}},
	} {
		of := func(model string) candidate { return candidate{p: p, model: model, rest: p.ID + "#u"} }
		if r := s.restAfter(ptrTo(of("small")), 429, http.Header{}, []byte(bareRate)); r.By != "rate-off" {
			t.Fatalf("%s: small rests by %s", p.ID, r.By)
		}
		r := s.restAfter(ptrTo(of("big")), 429, http.Header{}, []byte(bareRate))
		if r.By != "window" || !restNear(time.Until(r.Until), 72*time.Hour, time.Minute) || !resting(of("big")) {
			t.Fatalf("%s: big rests %v by %s", p.ID, time.Until(r.Until), r.By)
		}
		if resting(of("small")) {
			t.Fatalf("%s: small rests for big's window", p.ID)
		}
	}
}

// "Rate limited: goes to the back" (Sink) is a setting of its own, and
// works as it did beside each of the three.
func TestRateRestOffStillSinks(t *testing.T) {
	s := &Server{}
	keyWindows(t, map[string]provider.Allowance{"a": week(40, time.Now().Add(72*time.Hour))})
	for _, x := range []struct {
		rests         string
		sink          bool
		now, restOver []string // the order right after a's 429, and with its rest over
	}{
		{provider.LimitRestBoth, false, []string{"b", "c", "a"}, []string{"a", "b", "c"}},
		{provider.LimitRestBoth, true, []string{"b", "c", "a"}, []string{"b", "c", "a"}},
		{provider.LimitRestQuota, false, []string{"a", "b", "c"}, []string{"a", "b", "c"}},
		{provider.LimitRestQuota, true, []string{"b", "c", "a"}, []string{"b", "c", "a"}},
		{provider.LimitRestNever, false, []string{"a", "b", "c"}, []string{"a", "b", "c"}},
		{provider.LimitRestNever, true, []string{"a", "b", "c"}, []string{"a", "b", "c"}},
	} {
		forgetRated(t)
		p, err := provider.Provider{ID: "lim", Routing: provider.Ordered, Sink: x.sink}.WithLimitRests(x.rests)
		if err != nil {
			t.Fatal(err)
		}
		var cs []candidate
		for _, k := range []string{"a", "b", "c"} {
			q := p
			q.Key = k
			cs = append(cs, candidate{p: q, model: "m", rest: "lim#" + k})
		}
		order := func() (keys []string) {
			out, _ := weigh(p, slices.Clone(cs), "m", "")
			out, _ = restLast(out, planned{order: make([]Weighed, len(out))})
			for _, c := range out {
				keys = append(keys, c.p.Key)
			}
			return keys
		}
		r := s.restAfter(&cs[0], 429, http.Header{}, []byte(bareRate))
		if got := order(); !slices.Equal(got, x.now) {
			t.Errorf("%s, sink %v: %v right after, want %v", x.rests, x.sink, got, x.now)
		}
		if resting(cs[0]) {
			rested(r.Key)
		}
		if got := order(); !slices.Equal(got, x.restOver) {
			t.Errorf("%s, sink %v: %v later, want %v", x.rests, x.sink, got, x.restOver)
		}
	}
}

// The windows are read again after a 429 that rests nothing, for the one
// that filled since, and once a minute at most however often it is
// refused.
func TestRateRestOffReadsUsageAgain(t *testing.T) {
	forgetRated(t)
	staled := keyWindows(t, map[string]provider.Allowance{"k": week(97, time.Now().Add(72*time.Hour))})
	s := &Server{}
	c := candidate{p: provider.Provider{ID: "lim", Key: "k", RateRestOff: true}, model: "m", rest: "lim#k"}
	for range 5 {
		s.restAfter(&c, 429, http.Header{}, []byte(bareRate))
	}
	if len(*staled) != 1 {
		t.Fatalf("read again %d times for 5 refusals at once", len(*staled))
	}
	rateReread.Lock()
	rateReread.m[c.rest] = time.Now().Add(-fallbackCooldown)
	rateReread.Unlock()
	s.restAfter(&c, 429, http.Header{}, []byte(bareRate))
	if len(*staled) != 2 {
		t.Fatalf("read again %d times, a minute on", len(*staled))
	}
}

// rateRelay is a relay that refuses the keys in limited with a bare 429
// and answers the others, counting how often each is asked.
type rateRelay struct {
	*httptest.Server
	mu      sync.Mutex
	limited map[string]bool
	asked   map[string]int
	when    []time.Time // each ask, in order
}

func newRateRelay(t *testing.T, limited ...string) *rateRelay {
	r := &rateRelay{limited: map[string]bool{}, asked: map[string]int{}}
	for _, k := range limited {
		r.limited[k] = true
	}
	r.Server = httptest.NewServer(http.HandlerFunc(r.serve))
	t.Cleanup(r.Close)
	return r
}

func (r *rateRelay) serve(w http.ResponseWriter, req *http.Request) {
	io.Copy(io.Discard, req.Body)
	k := strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer ")
	r.mu.Lock()
	r.asked[k]++
	r.when = append(r.when, time.Now())
	no := r.limited[k]
	r.mu.Unlock()
	if no {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, bareRate)
		return
	}
	if strings.HasPrefix(k, "stream-") {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, `data: {"id":"c","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{"role":"assistant","content":"from `+k+`"},"finish_reason":null}]}`+"\n\n")
		io.WriteString(w, `data: {"id":"c","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"id":"x","object":"chat.completion","model":"m1","choices":[{"index":0,"message":{"role":"assistant","content":"from `+k+`"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
}

// took is how often each key was asked since the last took.
func (r *rateRelay) took() map[string]int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := r.asked
	r.asked = map[string]int{}
	return n
}

func quickRetries(t *testing.T) {
	pause := retryPause
	retryPause = time.Millisecond
	t.Cleanup(func() { retryPause = pause })
}

// The request a passing 429 refused goes on to the next key and the next
// group member, as it does with rests off; the next request asks the
// limited one first again. Once its window reads 100% it isn't asked
// before the other.
func TestRateRestOffSameRequestGoesOn(t *testing.T) {
	fresh(t)
	forgetRated(t)
	quickRetries(t)
	up := newRateRelay(t, "k1", "solo")
	of := map[string]provider.Allowance{"k1": week(60, time.Now().Add(72*time.Hour))}
	keyWindows(t, of)
	for _, p := range []provider.Provider{
		{ID: "two", Name: "Two", Key: "k1", Keys: []provider.KeyAccount{{Key: "k2"}}, Models: []string{"m1"}, Chat: up.URL + "/v1", Routing: provider.Ordered, RateRestOff: true},
		{ID: "one", Name: "One", Key: "solo", Models: []string{"m1"}, Chat: up.URL + "/v1", RateRestOff: true},
		{ID: "back", Name: "Back", Key: "kb", Models: []string{"m1"}, Chat: up.URL + "/v1"},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"one/m1", "back/m1"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	said := 0
	ask := func(model, from string, want map[string]int) {
		t.Helper()
		said++ // a chat of its own: one goes on with the key that answered it
		code, body := sendTo(s, "/v1/chat/completions", `{"model":"`+model+`","messages":[{"role":"user","content":"hi `+strconv.Itoa(said)+`"}]}`)
		if code != 200 || !strings.Contains(body, "from "+from) {
			t.Fatalf("%s: %d %s, want it from %s", model, code, body, from)
		}
		got := up.took()
		for k, n := range want {
			if got[k] != n {
				t.Fatalf("%s: asked %v, want %v", model, got, want)
			}
		}
	}
	for range 2 {
		ask("two/m1", "k2", map[string]int{"k1": 1, "k2": 1})
		ask("group/g", "kb", map[string]int{"solo": 1, "kb": 1})
	}
	of["k1"] = week(100, time.Now().Add(72*time.Hour))
	for range 2 {
		ask("two/m1", "k2", map[string]int{"k1": 0, "k2": 1})
	}
}

// The only key there is, refused with a passing 429, is asked again as
// often as with rests off, and as the first request is with rests on,
// each time after a pause twice as long as the last: no tight loop
// against the one account. The next request asks it again rather than
// being answered from a rest.
func TestRateRestOffOneKeyNoTightLoop(t *testing.T) {
	fresh(t)
	forgetRated(t)
	quickRetries(t)
	keyWindows(t, nil)
	up := newRateRelay(t, "solo")
	first := map[string]int{}
	for _, rests := range []string{provider.LimitRestBoth, provider.LimitRestNever, provider.LimitRestQuota} {
		noRests()
		p, _ := provider.Provider{ID: "one", Name: "One", Key: "solo", Models: []string{"m1"}, Chat: up.URL + "/v1"}.WithLimitRests(rests)
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		s := New()
		for i := range 2 {
			up.when = nil
			code, body := sendTo(s, "/v1/chat/completions", `{"model":"one/m1","messages":[{"role":"user","content":"hi `+strconv.Itoa(i)+`"}]}`)
			if code != 429 {
				t.Fatalf("%s: %d %s", rests, code, body)
			}
			n := up.took()["solo"]
			if i == 0 {
				first[rests] = n
			} else if rests != provider.LimitRestBoth && n != first[rests] {
				t.Fatalf("%s: the second request asked %d times, the first %d", rests, n, first[rests])
			}
			for j := 1; j < len(up.when) && j <= rateRetries; j++ {
				if gap, least := up.when[j].Sub(up.when[j-1]), retryPause<<(j-1); gap < least {
					t.Fatalf("%s: asked again after %v, want a pause of %v", rests, gap, least)
				}
			}
		}
	}
	if first[provider.LimitRestQuota] != first[provider.LimitRestNever] || first[provider.LimitRestQuota] != first[provider.LimitRestBoth] {
		t.Fatalf("a request asks the key %v times", first)
	}
	if n := first[provider.LimitRestQuota]; n < 2 || n > 1+rateRetries+replanRounds {
		t.Fatalf("one request asked the key %d times", n)
	}
}

// A plugin's accounts, saved as the editor saves them: a passing 429 goes
// on to the next account, both are asked on every request, and one whose
// window is full rests.
func TestRateRestOffPluginAccounts(t *testing.T) {
	up := &rateRelay{limited: map[string]bool{"stream-k1": true}, asked: map[string]int{}}
	pid := besideFake(t, "fakeco", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// a plugin's account is asked for a stream
		r.Header.Set("Authorization", "Bearer stream-"+strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		up.serve(w, r)
	}))
	forgetRated(t)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := plugin.APIKey(ctx, "fakeco", 0, nil, "k2", plugin.NewAccount); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetLimitRests(pid, provider.LimitRestQuota); err != nil {
		t.Fatal(err)
	}
	p, err := provider.Find(pid)
	if err != nil {
		t.Fatal(err)
	}
	q := *p
	q.Routing = provider.Ordered
	if err := provider.Save(q); err != nil {
		t.Fatal(err)
	}
	if p, _ = provider.Find(pid); p == nil || !p.IsPlugin() || !p.RateRestOff || p.LimitRestOff {
		t.Fatalf("read back %+v", p)
	}
	s := New()
	ask := func() map[string]int {
		t.Helper()
		code, body := sendTo(s, "/v1/chat/completions", `{"model":"`+pid+`/fake-1","messages":[{"role":"user","content":"hi"}]}`)
		if code != 200 || !strings.Contains(body, "from stream-k2") {
			t.Fatalf("%d %s", code, body)
		}
		return up.took()
	}
	for i := range 2 {
		if n := ask(); n["stream-k1"] != 1 || n["stream-k2"] != 1 {
			t.Fatalf("request %d asked %v, want each account once", i+1, n)
		}
	}
	// the first account's window filled: told on the next refusal, it rests
	users := []string{}
	for _, c := range perKey(*p, "fake-1", provider.Chat) {
		users = append(users, c.p.Account.User)
	}
	if len(users) != 2 {
		t.Fatalf("accounts %v", users)
	}
	old := allowances
	t.Cleanup(func() { allowances = old })
	allowances = func(string) map[string]provider.Allowance {
		full, room := week(100, time.Now().Add(72*time.Hour)), week(10, time.Now().Add(72*time.Hour))
		return map[string]provider.Allowance{users[0]: full, users[1]: room}
	}
	ask()
	if n := ask(); n["stream-k1"] != 0 || n["stream-k2"] != 1 {
		t.Fatalf("its window at 100%%: asked %v, want k2 alone", n)
	}
}

// A Codex sign-in's own hold: a wait of a moment that a rate limit names
// holds nothing under it, its allowance's hours hold it as ever.
func TestRateRestOffCodexHold(t *testing.T) {
	forgetRated(t)
	const limited = `{"error":{"code":"rate_limit_exceeded","message":"Rate limit reached for gpt-5.5 on tokens per min. Please try again in 11.054s."}}`
	const spent = `{"error":{"type":"usage_limit_reached","message":"The usage limit has been reached","resets_in_seconds":7200}}`
	held := func() bool {
		codexHolds.Lock()
		defer codexHolds.Unlock()
		_, ok := codexHolds.m["me"]
		return ok
	}
	for _, x := range []struct {
		body            string
		onlySpent, want bool
	}{{limited, false, true}, {limited, true, false}, {spent, true, true}} {
		noRests()
		noteCodexHold("me", 429, http.Header{}, []byte(x.body), false, x.onlySpent, 0)
		if held() != x.want {
			t.Errorf("only spent %v, %s: held %v, want %v", x.onlySpent, x.body, held(), x.want)
		}
	}
}

// A drawing: an account out of its image quota rests, one rate limited for
// a moment doesn't, as without the setting.
func TestRateRestOffDrawing(t *testing.T) {
	c := candidate{p: provider.Provider{ID: "acct", RateRestOff: true, Account: &provider.Account{Agent: "workbuddy", User: "u"}}, model: "img", rest: "acct@u"}
	forgetRated(t)
	restDrawer(&c, 429, bareRate)
	if resting(c) {
		t.Fatal("rests for a passing 429")
	}
	restDrawer(&c, 429, quotaGone)
	if !resting(c) {
		t.Fatal("doesn't rest out of its quota")
	}
}

// A restart keeps what it kept (keptRest): a key the vendor said is out of
// credit rests on, and a passing 429 left nothing to keep.
func TestRateRestOffOverARestart(t *testing.T) {
	fresh(t)
	forgetRated(t)
	keyWindows(t, nil)
	s := New()
	p := provider.Provider{ID: "agg", Name: "Agg", Key: "sk-x", Chat: "http://127.0.0.1:1/v1", Models: []string{"m"}, RateRestOff: true}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	c := candidate{p: p, model: "m", rest: "agg"}
	s.restAfter(&c, 429, http.Header{}, []byte(bareRate))
	saveRests()
	restartRests()
	if resting(c) {
		t.Fatal("a passing 429 rests it after a restart")
	}
	r := s.restAfter(&c, 429, http.Header{}, []byte(`{"error":{"message":"You exceeded your current quota","code":"insufficient_quota"}}`))
	saveRests()
	restartRests()
	if got, ok := restOf(r.Key); !ok || !got.Until.Equal(r.Until) {
		t.Fatalf("after a restart %+v, want %+v", got, r)
	}
}
