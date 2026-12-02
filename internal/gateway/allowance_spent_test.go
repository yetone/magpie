package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// tokenHarborSpent is Token Harbor's refusal of a free model whose
// allowance is used up, as Boss_Xiaoyin's routing log showed it, byte for
// byte under OpenAI's error object.
const tokenHarborSpent = `{"error":{"message":"You've used this period's free allowance. Your next rolling 7-day period starts on 8 Dec 2026 at 12:56 UTC. Use the paid model 'deepseek-v4.1-flash' to keep going, or subscribe to a Token Harbor Pass for a recurring included allowance across more models. https://tokenharbor.ai/pricing"}}`

// tokenHarborSpentAt is the same refusal with its period starting at t,
// written as Token Harbor writes it.
func tokenHarborSpentAt(t time.Time) string {
	return strings.Replace(tokenHarborSpent, "8 Dec 2026 at 12:56", t.UTC().Format("2 Jan 2006 at 15:04"), 1)
}

// A 429 that says an allowance is used up is out of quota, not a minute's
// rate limit (Boss_Xiaoyin on X: Token Harbor's free allowance used up
// read as 限流, a minute's rest, and the key was asked again each minute
// for a week). A per-minute allowance is still a rate limit, and the word
// in passing is no refusal.
func TestAllowanceUsedUpIsQuota(t *testing.T) {
	for _, c := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"Token Harbor's", 429, tokenHarborSpent, failQuota},
		{"no reset named", 429, `{"error":{"message":"You have used up your free allowance for this model."}}`, failQuota},
		{"allowance first", 429, `{"error":{"message":"Daily request allowance exhausted."}}`, failQuota},
		{"a reset date alone", 429, `{"error":{"message":"Too many requests. Your window resets on December 8, 2026 at 12:56 UTC."}}`, failQuota},
		{"a 403 so worded", 403, `{"error":{"message":"You've used this period's free allowance."}}`, failQuota},
		{"per minute", 429, `{"error":{"message":"You exceeded your allowance of 60 requests per minute."}}`, failRate},
		{"in passing", 429, `{"error":{"message":"Too many requests; your plan's allowance includes more models."}}`, failRate},
	} {
		if got := failure(c.status, []byte(c.body)); got != c.want {
			t.Errorf("%s: failure %q, want %q", c.name, got, c.want)
		}
	}
}

// The time a refusal writes in words as a date and a UTC time is when its
// key is back: Token Harbor's "starts on 8 Dec 2026 at 12:56 UTC", and the
// other ways a date is written. One that can't be read, or is no reset,
// is nothing, for the rest to be what it would have been without it.
func TestAllowanceResetWrittenAsDate(t *testing.T) {
	now := time.Date(2026, 12, 2, 13, 30, 0, 0, time.UTC)
	back := time.Date(2026, 12, 8, 12, 56, 0, 0, time.UTC)
	wrap := func(s string) []byte { return []byte(`{"error":{"message":"` + s + `"}}`) }
	for _, c := range []struct {
		name string
		body []byte
		want time.Time
	}{
		{"Token Harbor's", []byte(tokenHarborSpent), back},
		{"month first", wrap("Free allowance used. It resets on December 8, 2026 at 12:56 UTC."), back},
		{"digits", wrap("Allowance exhausted; it renews on 2026-12-08 12:56 UTC."), back},
		{"a weekday and seconds", wrap("Quota used up. Resets on Tue, 8 Dec 2026 12:56:00 GMT."), back},
		{"an offset", wrap("Allowance used. Your window resets on 8 Dec 2026 at 20:56 UTC+8."), back},
		{"Z", wrap("Allowance used. Next period starts on 2026-12-08T12:56Z."), back},
	} {
		if got := resetsAt(c.body, now); !now.Add(got).Equal(c.want) {
			t.Errorf("%s: back at %v, want %v", c.name, now.Add(got), c.want)
		}
	}
	for _, c := range []struct {
		name string
		body []byte
	}{
		{"no zone", wrap("Your next rolling 7-day period starts on 8 Dec 2026 at 12:56.")},
		{"no such day", wrap("Your next rolling 7-day period starts on 31 Feb 2027 at 12:56 UTC.")},
		{"no such month", wrap("Your next rolling 7-day period starts on 8 Smarch 2026 at 12:56 UTC.")},
		{"past", wrap("Your next rolling 7-day period starts on 1 Dec 2026 at 12:56 UTC.")},
		{"past the longest believed", wrap("Your next rolling 7-day period starts on 8 Mar 2027 at 12:56 UTC.")},
		{"no word for coming back", wrap("Maintenance starts on 8 Dec 2026 at 12:56 UTC.")},
		// cut short after the zone or in its offset: never read as UTC
		{"cut after UTC", []byte("You've used this period's free allowance. Your next rolling 7-day period starts on 8 Dec 2026 at 20:56 UTC")},
		{"cut after UTC+", []byte("You've used this period's free allowance. Your next rolling 7-day period starts on 8 Dec 2026 at 20:56 UTC+")},
		{"cut after UTC+8", []byte("You've used this period's free allowance. Your next rolling 7-day period starts on 8 Dec 2026 at 20:56 UTC+8")},
		{"cut in the offset", []byte("You've used this period's free allowance. Your next rolling 7-day period starts on 8 Dec 2026 at 20:56 UTC+08:")},
	} {
		if got := resetsAt(c.body, now); got != 0 {
			t.Errorf("%s: read as back in %v, want unread", c.name, got)
		}
	}
}

// spentKeys answers OpenAI chat completions, refusing the keys in spent
// with body at 429 for a free model; their paid models still answer.
type spentKeys struct {
	mu    sync.Mutex
	spent map[string]bool
	body  string
	asked []string
}

func (u *spentKeys) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	k := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	u.mu.Lock()
	u.asked = append(u.asked, k)
	spent := u.spent[k] && strings.Contains(string(b), ":free")
	u.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if spent {
		w.WriteHeader(http.StatusTooManyRequests)
		io.WriteString(w, u.body)
		return
	}
	io.WriteString(w, `{"id":"ok","model":"deepseek-v4.1-flash:free","choices":[{"message":{"role":"assistant","content":"from `+k+`"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":2}}`)
}

func (u *spentKeys) took() []string {
	u.mu.Lock()
	defer u.mu.Unlock()
	out := u.asked
	u.asked = nil
	return out
}

// A key whose allowance Token Harbor says is used up rests until the
// period it names starts, and the request goes on to the group's next key
// (Boss_Xiaoyin on X). Asked again while it rests, the next request isn't
// sent to it. The last key left rests so too. The paid model the refusal
// points to is the same key's, and still answers: the free model alone
// rests.
func TestAllowanceUsedUpRestsTillItsReset(t *testing.T) {
	for _, keys := range [][]string{{"k-a", "k-b"}, {"k-a"}} {
		fresh(t)
		back := time.Now().Add(3 * 24 * time.Hour).Truncate(time.Minute)
		up := &spentKeys{spent: map[string]bool{"k-a": true}, body: tokenHarborSpentAt(back)}
		srv := httptest.NewServer(up)
		t.Cleanup(srv.Close)
		p := provider.Provider{ID: "th", Name: "Token Harbor", Chat: srv.URL + "/v1", Models: []string{"deepseek-v4.1-flash:free", "deepseek-v4.1-flash"}, Key: keys[0]}
		for _, k := range keys[1:] {
			p.Keys = append(p.Keys, provider.KeyAccount{Key: k})
		}
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		if err := provider.SaveGroup(provider.Group{Name: "Flash", Members: []string{"th/deepseek-v4.1-flash:free"}}); err != nil {
			t.Fatal(err)
		}
		s := New()
		postTo := func(model string) (int, string) {
			rec := httptest.NewRecorder()
			s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"`+model+`","messages":[{"role":"user","content":"hi"}]}`)))
			return rec.Code, rec.Body.String()
		}
		post := func() (int, string) { return postTo("group/flash") }
		code, body := post()
		if len(keys) > 1 && (code != 200 || !strings.Contains(body, "from k-b")) {
			t.Fatalf("%d keys: %d %s, want k-b's answer", len(keys), code, body)
		}
		if len(keys) == 1 && code != http.StatusTooManyRequests {
			t.Fatalf("one key: %d %s, want the 429", code, body)
		}
		routes := s.trace.routes
		try := routes[len(routes)-1].Tries[0]
		if try.Fail != failQuota || try.Rest == nil || try.Rest.By != "resets" {
			t.Fatalf("%d keys: k-a failed %q, rest %+v; want quota, resting till its reset", len(keys), try.Fail, try.Rest)
		}
		if d := try.Rest.Until.Sub(back); d < -time.Second || d > time.Second {
			t.Fatalf("%d keys: k-a rests till %v, want %v", len(keys), try.Rest.Until, back)
		}
		if try.Rest.Model != "deepseek-v4.1-flash:free" {
			t.Fatalf("%d keys: rest is %q's, want the free model's alone", len(keys), try.Rest.Model)
		}
		up.took()
		if code, body := postTo("th/deepseek-v4.1-flash"); code != 200 || !strings.Contains(body, "from k-a") {
			t.Fatalf("%d keys: the paid model: %d %s, want k-a's answer", len(keys), code, body)
		}
		if len(keys) > 1 {
			up.took()
			if code, body := post(); code != 200 || !strings.Contains(body, "from k-b") {
				t.Fatalf("next request: %d %s, want k-b's answer", code, body)
			}
			if asked := up.took(); len(asked) != 1 || asked[0] != "k-b" {
				t.Fatalf("next request asked %v, want k-b alone", asked)
			}
		}
	}
}

// A provider whose Errors is set to Pass through (errors=pass) hands its
// key's error to the agent with keys left, and the try says so (Passed),
// for the Routing page to name the setting rather than call it an error
// another key wouldn't fix (Boss_Xiaoyin on X). Handled by magpie, the
// same refusal goes on to the next key, and nothing is passed.
func TestPassedErrorIsMarked(t *testing.T) {
	for _, pass := range []bool{true, false} {
		fresh(t)
		up := &spentKeys{spent: map[string]bool{"k-a": true}, body: tokenHarborSpent}
		srv := httptest.NewServer(up)
		t.Cleanup(srv.Close)
		if err := provider.Save(provider.Provider{ID: "th", Name: "Token Harbor", Chat: srv.URL + "/v1", Models: []string{"deepseek-v4.1-flash:free"}, Key: "k-a", Keys: []provider.KeyAccount{{Key: "k-b"}}, PassErrors: pass}); err != nil {
			t.Fatal(err)
		}
		if err := provider.SaveGroup(provider.Group{Name: "Flash", Members: []string{"th/deepseek-v4.1-flash:free"}}); err != nil {
			t.Fatal(err)
		}
		s := New()
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"group/flash","messages":[{"role":"user","content":"hi"}]}`)))
		routes := s.trace.routes
		tries := routes[len(routes)-1].Tries
		if pass {
			if rec.Code != http.StatusTooManyRequests || len(tries) != 1 || !tries[0].Passed {
				t.Fatalf("passed through: %d, tries %+v; want the 429, one try marked passed", rec.Code, tries)
			}
			continue
		}
		if rec.Code != 200 || len(tries) != 2 || tries[0].Passed {
			t.Fatalf("handled: %d, tries %+v; want k-b's answer, nothing passed", rec.Code, tries)
		}
	}
}
