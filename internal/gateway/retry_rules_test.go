package gateway

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// The retry rules HeavenZhi asked for (#10287, on X): a count of asks
// again, codes to retry and codes handed to the agent at once, in
// Settings and over them a provider's own.

// retryRulesSet sets Settings' retry rules for the test, count -1 for none.
func retryRulesSet(t *testing.T, count int, retry, pass string) {
	t.Helper()
	s := settings.Load()
	s.RetryCount = nil
	if count >= 0 {
		s.RetryCount = &count
	}
	s.RetryCodes, s.PassCodes = retry, pass
	if err := settings.Save(s); err != nil {
		t.Fatal(err)
	}
}

// fastPauses makes each pause between asks a millisecond.
func fastPauses(t *testing.T) {
	pause := retryPause
	retryPause = time.Millisecond
	t.Cleanup(func() { retryPause = pause })
}

// loneWith saves a as scriptedLone does, with edit applied first.
func loneWith(t *testing.T, a *scripted, edit func(*provider.Provider)) {
	t.Helper()
	scriptedLone(t, a)
	p, err := provider.Find("a")
	if err != nil {
		t.Fatal(err)
	}
	edit(p)
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
}

const (
	hiChat   = `{"model":"a/m","messages":[{"role":"user","content":"hi"}]}`
	busy502  = `{"error":{"message":"upstream busy"}}`
	vendor4x = `{"error":{"message":"something about this request went wrong"}}`
)

// The count is how many times the request is asked again: more than
// magpie's two, or none.
func TestRetryCountIsHonoured(t *testing.T) {
	for _, x := range []struct{ count, asks int }{{5, 6}, {1, 2}, {0, 1}} {
		fresh(t)
		fastPauses(t)
		retryRulesSet(t, x.count, "", "")
		a := &scripted{replies: []reply{{502, "", busy502}}}
		scriptedLone(t, a)
		if code, out := postAs(t, New(), "", hiChat); code != 502 || a.n != x.asks {
			t.Errorf("count %d: %d after %d asks, want 502 after %d: %s", x.count, code, a.n, x.asks, out)
		}
	}
}

// A code to pass goes to the agent as the vendor said it: not asked
// again, nor handed to a group's next member.
func TestPassCodesReachTheAgentAtOnce(t *testing.T) {
	fresh(t)
	fastPauses(t)
	retryRulesSet(t, 5, "", "502, 520-529")
	a := &scripted{replies: []reply{{502, "", busy502}, {200, "", chatOK}}}
	scriptedLone(t, a)
	if code, out := postAs(t, New(), "", hiChat); code != 502 || a.n != 1 || !strings.Contains(out, "upstream busy") {
		t.Errorf("a 502 to pass: %d after %d asks: %s", code, a.n, out)
	}

	fresh(t)
	fastPauses(t)
	retryRulesSet(t, -1, "", "502")
	a = &scripted{replies: []reply{{502, "", busy502}}}
	b := &scripted{replies: []reply{{200, "", chatOK}}}
	scriptedOn(t, "a", provider.Chat, a)
	scriptedOn(t, "b", provider.Chat, b)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	if code, out := postAs(t, New(), "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`); code != 502 || a.n != 1 || b.n != 0 {
		t.Errorf("a group's 502 to pass: %d (a %d, b %d): %s", code, a.n, b.n, out)
	}
	restingUntil.Lock()
	for k := range restingUntil.note {
		t.Errorf("%s rests for a code passed on", k)
	}
	restingUntil.Unlock()
}

// A provider's own rules are over Settings'.
func TestProviderRetryRulesOverSettings(t *testing.T) {
	fresh(t)
	fastPauses(t)
	retryRulesSet(t, 5, "", "")
	one := 1
	a := &scripted{replies: []reply{{502, "", busy502}}}
	loneWith(t, a, func(p *provider.Provider) { p.RetryCount = &one })
	if code, _ := postAs(t, New(), "", hiChat); code != 502 || a.n != 2 {
		t.Errorf("the provider's count 1 under Settings' 5: %d after %d asks, want 2", code, a.n)
	}

	// Settings retry only 429s; the provider all of 500-599
	fresh(t)
	fastPauses(t)
	retryRulesSet(t, -1, "429", "")
	a = &scripted{replies: []reply{{502, "", busy502}, {200, "", chatOK}}}
	scriptedLone(t, a)
	if code, _ := postAs(t, New(), "", hiChat); code != 502 || a.n != 1 {
		t.Errorf("Settings' 429 only: a 502 answered %d after %d asks, want it not asked again", code, a.n)
	}
	fresh(t)
	fastPauses(t)
	retryRulesSet(t, -1, "429", "")
	a = &scripted{replies: []reply{{502, "", busy502}, {200, "", chatOK}}}
	loneWith(t, a, func(p *provider.Provider) { p.RetryCodes = "500-599" })
	if code, out := postAs(t, New(), "", hiChat); code != 200 || a.n != 2 {
		t.Errorf("the provider's 500-599 over Settings' 429: %d after %d asks: %s", code, a.n, out)
	}

	// and its pass codes over Settings' count
	fresh(t)
	fastPauses(t)
	retryRulesSet(t, 5, "", "")
	a = &scripted{replies: []reply{{503, "", busy502}}}
	loneWith(t, a, func(p *provider.Provider) { p.PassCodes = "503" })
	if code, _ := postAs(t, New(), "", hiChat); code != 503 || a.n != 1 {
		t.Errorf("the provider's 503 to pass: %d after %d asks", code, a.n)
	}
}

// While retries remain the agent sees none of the errors: only the last
// ask's comes back.
func TestOnlyTheLastErrorReachesTheAgent(t *testing.T) {
	fresh(t)
	fastPauses(t)
	retryRulesSet(t, 4, "", "")
	a := &scripted{replies: []reply{
		{500, "", `{"error":{"message":"first"}}`},
		{502, "", `{"error":{"message":"second"}}`},
		{503, "", `{"error":{"message":"third"}}`},
		{504, "", `{"error":{"message":"fourth"}}`},
		{500, "", `{"error":{"message":"fifth"}}`},
	}}
	scriptedLone(t, a)
	code, out := postAs(t, New(), "", hiChat)
	if code != 500 || a.n != 5 || !strings.Contains(out, "fifth") {
		t.Fatalf("%d after %d asks, want the fifth's 500: %s", code, a.n, out)
	}
	for _, w := range []string{"first", "second", "third", "fourth"} {
		if strings.Contains(out, w) {
			t.Errorf("the agent was told the %s error: %s", w, out)
		}
	}
}

// A code the user lists is asked again though magpie would hand it on;
// never a refusal of what the request says, nor of the account, and
// nobody rests for it.
func TestListedCodesAskAgainButNoRefusal(t *testing.T) {
	fresh(t)
	fastPauses(t)
	retryRulesSet(t, -1, "400, 401, 500-599", "")
	a := &scripted{replies: []reply{{400, "", vendor4x}, {200, "", chatOK}}}
	scriptedLone(t, a)
	if code, out := postAs(t, New(), "", hiChat); code != 200 || a.n != 2 {
		t.Errorf("a listed 400: %d after %d asks: %s", code, a.n, out)
	}

	for _, x := range []reply{
		{400, "", `{"error":{"code":"content_filter","message":"The response was filtered due to the prompt triggering content management policy"}}`},
		{400, "", `{"error":{"message":"This model's maximum context length is 128000 tokens. However, your messages resulted in 200000 tokens"}}`},
		{401, "", `{"error":{"message":"invalid api key"}}`},
	} {
		fresh(t)
		fastPauses(t)
		retryRulesSet(t, 5, "400, 401, 500-599", "")
		a := &scripted{replies: []reply{x, {200, "", chatOK}}}
		scriptedLone(t, a)
		if code, out := postAs(t, New(), "", hiChat); code == 200 || a.n != 1 {
			t.Errorf("%d %s asked again: %d after %d asks: %s", x.code, x.body, code, a.n, out)
		}
	}

	// in a group, the next member answers a listed 400, and the first
	// doesn't rest for it
	fresh(t)
	fastPauses(t)
	retryRulesSet(t, -1, "400", "")
	a = &scripted{replies: []reply{{400, "", vendor4x}}}
	b := &scripted{replies: []reply{{200, "", chatOK}}}
	scriptedOn(t, "a", provider.Chat, a)
	scriptedOn(t, "b", provider.Chat, b)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	if code, out := postAs(t, New(), "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`); code != 200 || a.n != 1 || b.n != 1 {
		t.Errorf("a group's listed 400: %d (a %d, b %d): %s", code, a.n, b.n, out)
	}
	restingUntil.Lock()
	for k := range restingUntil.note {
		t.Errorf("%s rests for a listed 400", k)
	}
	restingUntil.Unlock()
}

// The count changes how often, never how fast: a 429 asked again past
// magpie's own waits no less than magpie's longest pause would, a
// Retry-After is waited, and one longer than magpie waits in place isn't
// asked again here.
func TestRetryCountKeepsMagpiesPauses(t *testing.T) {
	r := retryRules{count: 6}
	limited := []byte(`{"error":{"message":"rate limit exceeded, please slow down"}}`)
	var prev time.Duration
	for again := range 6 {
		own := func(n int) (time.Duration, bool) { return passing(429, http.Header{}, limited, n) }
		wait, ok := r.asksAgain(429, http.Header{}, limited, again, own)
		if !ok {
			t.Fatalf("ask %d of a 429 not asked again under count 6", again)
		}
		if mw, mok := own(again); mok && wait < mw {
			t.Errorf("ask %d waits %s, magpie's own %s", again, wait, mw)
		}
		if wait < prev {
			t.Errorf("ask %d waits %s, shorter than the ask before's %s", again, wait, prev)
		}
		prev = wait
	}
	h := http.Header{"Retry-After": {"5"}}
	if wait, ok := r.asksAgain(429, h, limited, 4, func(n int) (time.Duration, bool) { return passing(429, h, limited, n) }); !ok || wait < 4*time.Second {
		t.Errorf("a 429's Retry-After of 5s past magpie's asks: %s %v", wait, ok)
	}
	h = http.Header{"Retry-After": {"60"}}
	if _, ok := r.asksAgain(503, h, []byte(busy502), 0, func(n int) (time.Duration, bool) { return passing(503, h, []byte(busy502), n) }); ok {
		t.Error("a minute's Retry-After asked again in place")
	}
	// a plan used up is no 429 to ask again, whatever the count
	spent := []byte(`{"error":{"message":"You exceeded your current quota, please check your plan and billing details."}}`)
	if _, ok := r.asksAgain(429, http.Header{}, spent, 0, func(n int) (time.Duration, bool) { return passing(429, http.Header{}, spent, n) }); ok {
		t.Error("a used-up quota's 429 asked again")
	}
}

func TestParseCodes(t *testing.T) {
	spans, err := settings.ParseCodes(" 429，500-503; 529 ")
	if err != nil || !settings.CodesHave(spans, 429) || !settings.CodesHave(spans, 502) || settings.CodesHave(spans, 504) || !settings.CodesHave(spans, 529) {
		t.Errorf("%v %v", spans, err)
	}
	for _, bad := range []string{"200", "600", "503-500", "5xx", "429-"} {
		if _, err := settings.ParseCodes(bad); err == nil {
			t.Errorf("%q read as codes", bad)
		}
	}
}

// A status the user's list leaves out isn't asked again by a group's
// patience either: each member is asked once and the agent is told.
// Listed, the same group's members are asked again in the rounds.
func TestLeftOutCodesTakeNoPatienceRound(t *testing.T) {
	for _, x := range []struct {
		retry string
		asks  int
	}{{"429", 1}, {"429, 503", 2}} {
		fresh(t)
		fastPauses(t)
		retryRulesSet(t, -1, x.retry, "")
		busy503 := reply{503, "", busy502}
		a := &scripted{replies: []reply{busy503}}
		b := &scripted{replies: []reply{busy503}}
		scriptedOn(t, "a", provider.Chat, a)
		scriptedOn(t, "b", provider.Chat, b)
		if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered, Patience: 1}); err != nil {
			t.Fatal(err)
		}
		code, out := postAs(t, New(), "", `{"model":"group/g","messages":[{"role":"user","content":"hi"}]}`)
		if code != 503 || (x.asks == 1 && (a.n != 1 || b.n != 1)) || (x.asks > 1 && (a.n < x.asks || b.n < x.asks)) {
			t.Errorf("retry on %q: %d (a asked %d times, b %d), want each %d: %s", x.retry, code, a.n, b.n, x.asks, out)
		}
	}
}
