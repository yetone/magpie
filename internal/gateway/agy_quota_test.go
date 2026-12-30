package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
)

// @Airan_FS on X (11-17): an agy-cli account out of its quota answered
// "⚠ Individual quota reached. Please upgrade your subscription to
// increase your limits. Resets in …" as the model's reply, and the next
// account was never asked. The agy-cli plugin (plugins packages/agy-cli,
// 0.1.87) now ends such a turn with a rate_limit_error in these words,
// after the message_start it has already streamed; the reset is Google's,
// written as Go prints a duration ("Resets in 1h18m40s.", the words a
// user quoted on discuss.ai.google.dev). The account rests until then and
// the next member is asked.
const agyQuotaNotice = "Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 1h18m40s."

func agyQuotaStream(text string) string {
	lines := []string{
		"event: message_start\ndata: " + `{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"m","content":[],"stop_reason":null,"usage":{"input_tokens":0,"output_tokens":0}}}`,
	}
	if text != "" {
		lines = append(lines,
			"event: content_block_start\ndata: "+`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			"event: content_block_delta\ndata: "+`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"`+text+`"}}`,
			"event: content_block_stop\ndata: "+`{"type":"content_block_stop","index":0}`)
	}
	return sse(append(lines, "event: error\ndata: "+`{"type":"error","error":{"type":"rate_limit_error","message":"agy bridge: Antigravity quota reached: `+agyQuotaNotice+`"}}`)...)
}

func TestAgyCLIQuotaNoticeRestsUntilItsResetAndFallsOver(t *testing.T) {
	fresh(t)
	a := &scripted{replies: []reply{{200, "text/event-stream", agyQuotaStream("")}}}
	b := &scripted{replies: []reply{{200, "", chatOK}}}
	scriptedOn(t, "a", provider.Anthropic, a)
	scriptedOn(t, "b", provider.Chat, b)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m", "b/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	code, body := postAs(t, s, "", `{"model":"group/g","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "hello") || strings.Contains(body, "quota") || a.n != 1 || b.n != 1 {
		t.Fatalf("%d %s (a %d, b %d)", code, body, a.n, b.n)
	}
	r := lastRoute(s)
	if len(r.Tries) != 2 || r.Tries[0].Fail != failQuota || r.Tries[0].Rest == nil {
		t.Fatalf("the used-up try: %+v", r.Tries)
	}
	want := time.Hour + 18*time.Minute + 40*time.Second
	if d := time.Until(r.Tries[0].Rest.Until); r.Tries[0].Rest.By != "resets" || d < want-time.Minute || d > want {
		t.Fatalf("a rests %v by %q, not the %v its quota resets in", d, r.Tries[0].Rest.By, want)
	}
	// the next turn goes to b without asking a
	if code, _ := postAs(t, s, "", `{"model":"group/g","messages":[{"role":"user","content":"again"}]}`); code != 200 || a.n != 1 || b.n != 2 {
		t.Fatalf("next turn %d (a %d, b %d)", code, a.n, b.n)
	}
}

// A reply that had begun before the quota ran out can't be taken back: the
// client keeps its words and is told why it stopped, and the model rests
// until its reset all the same.
func TestAgyCLIQuotaNoticeMidReplyStillRests(t *testing.T) {
	fresh(t)
	a := &scripted{replies: []reply{{200, "text/event-stream", agyQuotaStream("PARTIAL answer")}}}
	scriptedOn(t, "a", provider.Anthropic, a)
	s := New()
	_, body := postAs(t, s, "", `{"model":"a/m","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	if !strings.Contains(body, "PARTIAL answer") || !strings.Contains(body, "Individual quota reached") {
		t.Fatalf("the client got %s", body)
	}
	// a key passing the agy-cli plugin's refusal on rests the model on it
	// (TestRelayAgyQuotaRestsTheModelOnTheKey)
	rest, ok := restOf("a/m")
	want := time.Hour + 18*time.Minute + 40*time.Second
	if !ok || rest.By != "resets" {
		t.Fatalf("a rests %+v (%v)", rest, ok)
	}
	if d := time.Until(rest.Until); d < want-time.Minute || d > want {
		t.Fatalf("a rests %v, not %v", d, want)
	}
}

// The reset as agy's notice writes it, as Go prints a duration.
func TestAgyQuotaNoticeResetIsRead(t *testing.T) {
	for _, c := range []struct {
		body string
		want time.Duration
	}{
		{agyQuotaNotice, time.Hour + 18*time.Minute + 40*time.Second},
		{"Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 45m2s.", 45*time.Minute + 2*time.Second},
		{"Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 26s.", 26 * time.Second},
		{"Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 120h5m0s.", 120*time.Hour + 5*time.Minute},
		{"Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 4h.", 4 * time.Hour},
		{"Individual quota reached. Please upgrade your subscription to increase your limits.", 0},
	} {
		if got := resetsAfter([]byte(c.body)); got != c.want {
			t.Errorf("%s: %v, want %v", c.body, got, c.want)
		}
	}
}

// BruceLu73129013 on X (magpie 0.1.4342, agy-cli 0.1.87): Opus's quota used
// up, Gemini 4 Carbon on the same account, its quota left, was answered the
// same 429 from magpie's rest (timedHeld on agy-cli@<account>). Antigravity
// counts quota per pool of models (Claude and GPT, Gemini apart), so its
// refusal rests the model it was for, and the account's other models are
// still asked. agy-cli's usage windows are display only (aside), so no
// reading narrows the rest for it.
func TestAgyCLIQuotaRestsTheModelNotTheAccount(t *testing.T) {
	for _, said := range []string{
		"agy bridge: Antigravity quota reached: " + agyQuotaNotice,
		// Code Assist's words for the same, through any route
		"You have exhausted your capacity on this model. Your quota will reset after 1h18m40s.",
	} {
		t.Run(said[:20], func(t *testing.T) {
			fresh(t)
			acct := func(model string) candidate {
				return candidate{p: provider.PluginForTest("agy-cli", "agy-cli"), model: model, rest: "agy-cli"}
			}
			opus, carbon := acct("claude-opus-5-5"), acct("gemini-4-carbon")
			s := &Server{}
			r := s.restAfter(&opus, http.StatusTooManyRequests, http.Header{}, []byte(`{"type":"error","error":{"type":"rate_limit_error","message":"`+said+`"}}`))
			if r.Why != failQuota || r.By != "resets" || r.Key != opus.restID() || r.Model != opus.model {
				t.Fatalf("rest: %+v", r)
			}
			if _, _, held := timedHeld([]candidate{opus}); !held {
				t.Fatal("Opus, refused until its reset, is asked again")
			}
			if r, ok := restingOf(carbon); ok {
				t.Fatalf("Gemini 4 Carbon rests with Opus: %+v", r)
			}
			if _, _, held := timedHeld([]candidate{carbon}); held {
				t.Fatal("Gemini 4 Carbon is answered Opus's 429 from the rest")
			}
		})
	}
	// a quota refusal in other words, which tells no pool, still rests the
	// account it came from; and so do Antigravity's words from another
	// vendor, which has no pools
	for _, c := range []struct {
		p    provider.Provider
		said string
	}{
		{provider.PluginForTest("agy-cli", "agy-cli"), "Quota exceeded. Resets in 1h."},
		{provider.PluginForTest("other", "other"), agyQuotaNotice},
	} {
		fresh(t)
		other := candidate{p: c.p, model: "m", rest: c.p.ID}
		if r := (&Server{}).restAfter(&other, http.StatusTooManyRequests, http.Header{}, []byte(`{"type":"error","error":{"type":"rate_limit_error","message":"`+c.said+`"}}`)); r.Key != other.restKey() {
			t.Fatalf("%s %q rested %+v, want the account", c.p.ID, c.said, r)
		}
	}
}

// Through the gateway and the plugin host: the agy-cli plugin's Claude
// model refused with agy's notice, the next request for its other model on
// the same account goes to it and is answered.
func TestAgyCLIQuotaLeavesTheOtherPoolAsked(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	// no model of it free, as agy-cli lists none: a paid model beside a
	// free one rests alone anyway (PaidBesideFree)
	t.Setenv("FAKE_NO_FREE", "1")
	pid := besideFake(t, "agy-cli", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/messages") {
			w.WriteHeader(http.StatusTooManyRequests)
			io.WriteString(w, `{"type":"error","error":{"type":"rate_limit_error","message":"agy bridge: Antigravity quota reached: `+agyQuotaNotice+`"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(`data: {"choices":[{"delta":{"content":"hello"}}]}`,
			`data: {"choices":[{"delta":{},"finish_reason":"stop"}]}`, `data: [DONE]`))
	}))
	s := New()
	if code, body := postAs(t, s, "", `{"model":"`+pid+`/fake-claude","messages":[{"role":"user","content":"hi"}]}`); code != http.StatusTooManyRequests {
		t.Fatalf("the Claude model answered %d %s", code, body)
	}
	code, body := postAs(t, s, "", `{"model":"`+pid+`/fake-1","messages":[{"role":"user","content":"hi"}]}`)
	mu.Lock()
	defer mu.Unlock()
	if code != 200 || !strings.Contains(body, "hello") {
		t.Fatalf("the other pool's model: %d %s (vendor asked %v)", code, body, paths)
	}
}

// @Airan_FS on X (11-23): with an Antigravity account's Claude quota used
// up, agy ends the turn "⚠ Third-party quota reached. Please switch to
// Gemini models or upgrade your subscription to increase your limits.
// Resets in 3h22m19s." The quota is of the Claude and GPT-OSS pool, not
// the account: Gemini's is still there. The agy-cli plugin (0.1.114)
// relays it as a rate_limit_error in agy's words.
const agyThirdPartyNotice = "Third-party quota reached. Please switch to Gemini models or upgrade your subscription to increase your limits. Resets in 3h22m19s."

const agyThirdPartyReset = 3*time.Hour + 22*time.Minute + 19*time.Second

// The model rests until the reset the notice says, not quotaRest's quarter
// of an hour, and the account's Gemini model isn't rested with it.
func TestAgyThirdPartyQuotaRestsTheModelUntilItsReset(t *testing.T) {
	if got := resetsAfter([]byte(agyThirdPartyNotice)); got != agyThirdPartyReset {
		t.Fatalf("the notice's reset reads %v, want %v", got, agyThirdPartyReset)
	}
	for _, said := range []string{
		"agy bridge: Antigravity quota reached: " + agyThirdPartyNotice,
		agyThirdPartyNotice,
	} {
		fresh(t)
		acct := func(model string) candidate {
			return candidate{p: provider.PluginForTest("agy-cli", "agy-cli"), model: model, rest: "agy-cli"}
		}
		opus, gemini := acct("claude-opus-5-5"), acct("gemini-4-carbon")
		r := (&Server{}).restAfter(&opus, http.StatusTooManyRequests, http.Header{}, []byte(`{"type":"error","error":{"type":"rate_limit_error","message":"`+said+`"}}`))
		if r.Why != failQuota || r.Key != opus.restID() || r.Model != opus.model {
			t.Fatalf("%q rested %+v, want the model %s", said, r, opus.restID())
		}
		if d := time.Until(r.Until); r.By != "resets" || d < agyThirdPartyReset-time.Minute || d > agyThirdPartyReset {
			t.Fatalf("%q: Opus rests %v by %q, not the %v the notice says", said, d, r.By, agyThirdPartyReset)
		}
		if r, ok := restingOf(gemini); ok {
			t.Fatalf("Gemini rests with Claude's pool: %+v", r)
		}
		if _, _, held := timedHeld([]candidate{gemini}); held {
			t.Fatal("Gemini is answered Claude's 429 from the rest")
		}
	}
}

// Through the gateway and the plugin host: the Claude model refused with
// agy's third-party notice is answered a 429 whose Retry-After is the
// notice's reset, is not asked again before it, and the account's other
// model is asked and answers.
func TestAgyThirdPartyQuotaThroughThePlugin(t *testing.T) {
	var mu sync.Mutex
	var claude, other int
	t.Setenv("FAKE_NO_FREE", "1")
	pid := besideFake(t, "agy-cli", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		if strings.HasSuffix(r.URL.Path, "/messages") {
			claude++
			w.WriteHeader(http.StatusTooManyRequests)
			io.WriteString(w, `{"type":"error","error":{"type":"rate_limit_error","message":"agy bridge: Antigravity quota reached: `+agyThirdPartyNotice+`"}}`)
			return
		}
		other++
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(`data: {"choices":[{"delta":{"content":"hello"}}]}`,
			`data: {"choices":[{"delta":{},"finish_reason":"stop"}]}`, `data: [DONE]`))
	}))
	s := New()
	post := func(model string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"`+pid+`/`+model+`","messages":[{"role":"user","content":"hi"}]}`)))
		return rec
	}
	for i := range 2 {
		rec := post("fake-claude")
		if rec.Code != http.StatusTooManyRequests || strings.Contains(rec.Body.String(), `"content":"`) {
			t.Fatalf("the Claude model, ask %d: %d %s", i+1, rec.Code, rec.Body.String())
		}
		ra, _ := strconv.Atoi(rec.Header().Get("Retry-After"))
		if d := time.Duration(ra) * time.Second; d < agyThirdPartyReset-time.Minute || d > agyThirdPartyReset+time.Second {
			t.Fatalf("ask %d: Retry-After %q, want the notice's %v", i+1, rec.Header().Get("Retry-After"), agyThirdPartyReset)
		}
	}
	rec := post("fake-1")
	mu.Lock()
	defer mu.Unlock()
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "hello") {
		t.Fatalf("the other pool's model: %d %s", rec.Code, rec.Body.String())
	}
	if claude != 1 || other != 1 {
		t.Fatalf("the vendor was asked for Claude %d times and the other model %d, want once each", claude, other)
	}
}

// plugins#2093 (evan-hakuya, 12-07): through the agy-tui plugin (0.1.40 and
// later), Opus 5.5 was refused with agy's "Third-party quota reached", and
// magpie held the whole account until the reset: the next request for
// agy-tui/gemini-4-neon on the same account was answered the stored 429 in
// about 10 ms, while its Gemini pool had 97.57% left. agy-tui words the
// notice as agy-cli does, behind its own "agy-tui:" (sinsoul's agy 1.5.25
// screen, in plugins#2093), so the Claude & GPT pool rests and Gemini is
// still asked.
const agyTUIThirdParty = "agy-tui: Antigravity quota reached: Third-party quota reached. Please switch to Gemini models or upgrade your subscription to increase your limits. Resets in 4h41m53s."

const agyTUIThirdPartyReset = 4*time.Hour + 41*time.Minute + 53*time.Second

func TestAgyTUIQuotaRestsTheModelNotTheAccount(t *testing.T) {
	for _, said := range []string{
		agyTUIThirdParty,
		"agy-tui: Antigravity quota reached: Individual quota reached. Please upgrade your subscription to increase your limits. Resets in 4h41m53s.",
	} {
		t.Run(said[36:58], func(t *testing.T) {
			fresh(t)
			acct := func(model string) candidate {
				return candidate{p: provider.PluginForTest("agy-tui", "agy-tui"), model: model, rest: "agy-tui"}
			}
			opus, neon := acct("claude-opus-5-5"), acct("gemini-4-neon")
			r := (&Server{}).restAfter(&opus, http.StatusTooManyRequests, http.Header{"Retry-After": {"16913"}}, []byte(`{"type":"error","error":{"type":"rate_limit_error","message":"`+said+`"}}`))
			if r.Why != failQuota || r.Key != opus.restID() || r.Model != opus.model {
				t.Fatalf("rest: %+v, want the model %s", r, opus.restID())
			}
			if d := time.Until(r.Until); r.By != "resets" || d < agyTUIThirdPartyReset-time.Minute || d > agyTUIThirdPartyReset {
				t.Fatalf("Opus rests %v by %q, not the %v the notice says", d, r.By, agyTUIThirdPartyReset)
			}
			if _, _, held := timedHeld([]candidate{opus}); !held {
				t.Fatal("Opus, refused until its reset, is asked again")
			}
			if r, ok := restingOf(neon); ok {
				t.Fatalf("Gemini 4 Neon rests with Opus's pool: %+v", r)
			}
			if _, _, held := timedHeld([]candidate{neon}); held {
				t.Fatal("Gemini 4 Neon is answered Opus's 429 from the rest")
			}
		})
	}
}

// #11935: agy-tui can put a pool notice under the same code as an
// account out of credit.
func TestAgyTUIInsufficientQuota(t *testing.T) {
	fresh(t)
	opus := candidate{p: provider.PluginForTest("agy-tui", "agy-tui"), model: "claude-opus-5-5", rest: "agy-tui"}
	neon := opus
	neon.model = "gemini-4-neon"
	until := time.Now().Add(72 * time.Hour).Unix()
	body := []byte(`{"code":"insufficient_quota","message":"agy-tui: Antigravity quota reached: You've reached your Google AI Pro quota limit. (individual quota reached)","resets_at":` + strconv.FormatInt(until, 10) + `}`)
	r := (&Server{}).restAfter(&opus, 429, nil, body)
	if r.Why != failQuota || r.Key != opus.restID() || r.Model != opus.model || r.By != "resets" || r.Until.Unix() != until {
		t.Errorf("Opus rest: %+v, want its own quota until %d", r, until)
	}
	if r, ok := restingOf(neon); ok {
		t.Errorf("Gemini rests with Opus: %+v", r)
	}
	if got := failureOf(&opus, 429, []byte(`{"code":"insufficient_quota","message":"Credits exhausted"}`)); got != failCredit {
		t.Errorf("credits exhausted: %s", got)
	}
	// a relay of the account, behind a key, passes the plugin's words on
	relay := candidate{p: provider.Provider{ID: "relay"}, model: opus.model, rest: "relay"}
	r = (&Server{}).restAfter(&relay, 429, nil, body)
	if r.Why != failQuota || r.Model != relay.model || r.Until.Unix() != until {
		t.Errorf("the relay's rest: %+v, want the model's alone until %d", r, until)
	}
	// another vendor's code says nothing of pools
	plain := []byte(`{"error":{"code":"insufficient_quota","message":"You exceeded your current quota (individual quota reached)"}}`)
	if got := failureOf(&relay, 429, plain); got != failCredit {
		t.Errorf("another vendor's code: %s", got)
	}
}

// Through the gateway and the plugin host, as evan-hakuya's group had it:
// the agy-tui account's Claude model refused with the notice, the next
// request for its Gemini model on the same account is asked and answers,
// and the Claude model isn't asked again before its reset.
func TestAgyTUIQuotaThroughThePlugin(t *testing.T) {
	var mu sync.Mutex
	var claude, other int
	t.Setenv("FAKE_NO_FREE", "1")
	pid := besideFake(t, "agy-tui", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		if strings.HasSuffix(r.URL.Path, "/messages") {
			claude++
			w.Header().Set("Retry-After", "16913")
			w.WriteHeader(http.StatusTooManyRequests)
			io.WriteString(w, `{"type":"error","error":{"type":"rate_limit_error","message":"`+agyTUIThirdParty+`"}}`)
			return
		}
		other++
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(`data: {"choices":[{"delta":{"content":"hello"}}]}`,
			`data: {"choices":[{"delta":{},"finish_reason":"stop"}]}`, `data: [DONE]`))
	}))
	s := New()
	for i := range 2 {
		if code, body := postAs(t, s, "", `{"model":"`+pid+`/fake-claude","messages":[{"role":"user","content":"hi"}]}`); code != http.StatusTooManyRequests {
			t.Fatalf("the Claude model, ask %d: %d %s", i+1, code, body)
		}
	}
	code, body := postAs(t, s, "", `{"model":"`+pid+`/fake-1","messages":[{"role":"user","content":"hi"}]}`)
	mu.Lock()
	defer mu.Unlock()
	if code != 200 || !strings.Contains(body, "hello") {
		t.Fatalf("the Gemini pool's model: %d %s", code, body)
	}
	if claude != 1 || other != 1 {
		t.Fatalf("the vendor was asked for Claude %d times and the other model %d, want once each", claude, other)
	}
}

// CNYellowMaster on X (magpie 0.1.6650, agy-tui 0.1.86): the 首选账号's
// Gemini pool at 0%, Claude and GPT at 86%. agy's 429 for Gemini came out
// of the agy-tui plugin as "Antigravity quota or rate limit reached:
// RESOURCE_EXHAUSTED (code 429): …", words that named no pool, so it rested
// the whole account. Each agy plugin's 429 of a model, in each of its
// framings, rests that model on the account (its pool upstream), and the
// account's other models are still asked; the AI credits refusal, the one
// of the whole account, still rests the account.
const agyTUIExhausted = "agy-tui: Antigravity quota or rate limit reached: RESOURCE_EXHAUSTED (code 429): Resource has been exhausted (e.g. check quota)."

func TestAgyPluginRateLimitRestsTheModel(t *testing.T) {
	for _, c := range []struct {
		plugin, said string
	}{
		{"agy-tui", agyTUIExhausted},
		{"agy-tui", "agy-tui: Antigravity quota reached: 5-hour third-party usage limit reached. Switch to Gemini models or wait for your limit to reset. Resets in 4h46m34s."},
		{"agy-tui", "agy-tui: Antigravity quota reached: Usage limit reached. Resets in 2h."},
		{"agy-cli", "agy bridge: Antigravity quota or rate limit reached (429)"},
		{"agy-cli", "agy bridge: Antigravity quota or rate limit reached: RESOURCE_EXHAUSTED (code 429): Resource has been exhausted (e.g. check quota)."},
		// a relay passing an agy plugin's refusal on, behind a key
		{"relay", agyTUIExhausted},
		{"relay", "agy bridge: Antigravity quota or rate limit reached (429)"},
	} {
		t.Run(c.plugin+" "+c.said[strings.Index(c.said, ":")+2:][:40], func(t *testing.T) {
			fresh(t)
			acct := func(model string) candidate {
				return candidate{p: provider.PluginForTest(c.plugin, c.plugin), model: model, rest: c.plugin}
			}
			gemini, claude := acct("gemini-3.5-flash"), acct("claude-sonnet-5")
			r := (&Server{}).restAfter(&gemini, http.StatusTooManyRequests, http.Header{}, []byte(`{"type":"error","error":{"type":"rate_limit_error","message":"`+c.said+`"}}`))
			if r.Key != gemini.restID() || r.Model != gemini.model {
				t.Fatalf("rest: %+v, want the model %s, not the account", r, gemini.restID())
			}
			if _, ok := restingOf(gemini); !ok {
				t.Fatal("Gemini, refused, doesn't rest")
			}
			if r, ok := restingOf(claude); ok {
				t.Fatalf("Claude rests with Gemini's pool: %+v", r)
			}
			if _, _, held := timedHeld([]candidate{claude}); held {
				t.Fatal("Claude is answered Gemini's 429 from the rest")
			}
		})
	}
	for _, said := range []string{
		"agy-tui: Antigravity AI credits balance is too low to continue: Your AI credits balance is too low to continue.",
		"agy bridge: Antigravity AI credits balance is too low to continue",
	} {
		fresh(t)
		c := candidate{p: provider.PluginForTest("agy-tui", "agy-tui"), model: "gemini-3.5-flash", rest: "agy-tui"}
		if r := (&Server{}).restAfter(&c, http.StatusTooManyRequests, http.Header{}, []byte(`{"type":"error","error":{"type":"rate_limit_error","message":"`+said+`"}}`)); r.Key != c.restKey() {
			t.Fatalf("%q rested %+v, want the account", said, r)
		}
	}
}

// agy-tui 0.1.92 (plugins#2702) words a bare RESOURCE_EXHAUSTED, one with
// no reset, without "quota", so magpie reads it as a rate limit's short
// rest and not a quota's 15 minutes. The words matched neither
// antigravityPoolQuota nor agyBridgeQuota, so the short rest was the whole
// account's: Claude and GPT rested with Gemini's pool, as CNYellowMaster's
// had (#10633). It rests the model, on a Google sign-in and through a
// relay; the same words without the plugin's framing, from a key, still
// rest the key.
const agyTUIBareRate = "agy-tui: Antigravity rate limited (RESOURCE_EXHAUSTED, no reset given)"

func TestAgyPluginBareRateLimitRestsTheModel(t *testing.T) {
	for _, c := range []struct {
		plugin, said string
	}{
		{"agy-tui", agyTUIBareRate},
		{"agy-tui", agyTUIBareRate + " (after 3 tries)"},
		{"agy-cli", "agy bridge: Antigravity rate limited (RESOURCE_EXHAUSTED, no reset given)"},
		// a relay passing the plugin's refusal on, behind a key
		{"relay", agyTUIBareRate},
		{"relay", "agy bridge: Antigravity rate limited (RESOURCE_EXHAUSTED, no reset given)"},
	} {
		t.Run(c.plugin+" "+c.said, func(t *testing.T) {
			fresh(t)
			acct := func(model string) candidate {
				return candidate{p: provider.PluginForTest(c.plugin, c.plugin), model: model, rest: c.plugin}
			}
			gemini, claude := acct("gemini-3.5-flash"), acct("claude-sonnet-5")
			body := []byte(`{"type":"error","error":{"type":"rate_limit_error","message":"` + c.said + `"}}`)
			if why := failure(http.StatusTooManyRequests, body); why != failRate {
				t.Fatalf("failure = %q, want %q", why, failRate)
			}
			r := (&Server{}).restAfter(&gemini, http.StatusTooManyRequests, http.Header{}, body)
			if r.Why != failRate || r.Key != gemini.restID() || r.Model != gemini.model {
				t.Fatalf("rest: %+v, want a rate limit's rest of the model %s, not the account", r, gemini.restID())
			}
			if d := time.Until(r.Until); d <= 0 || d > fallbackCooldown {
				t.Fatalf("Gemini rests %v, want a rate limit's short rest", d)
			}
			if _, ok := restingOf(gemini); !ok {
				t.Fatal("Gemini, rate limited, doesn't rest")
			}
			if r, ok := restingOf(claude); ok {
				t.Fatalf("Claude rests with Gemini's pool: %+v", r)
			}
		})
	}
	fresh(t)
	key := candidate{p: provider.PluginForTest("relay", "relay"), model: "gemini-3.5-flash", rest: "relay"}
	body := []byte(`{"error":{"type":"rate_limit_error","message":"Antigravity rate limited (RESOURCE_EXHAUSTED, no reset given)"}}`)
	if r := (&Server{}).restAfter(&key, http.StatusTooManyRequests, http.Header{}, body); r.Key != key.restKey() {
		t.Fatalf("a key's own unframed words rested %+v, want the key", r)
	}
}

// The same through the gateway and the plugin host, with two agy-tui
// accounts, the 首选账号 first: its Gemini model answers agy's 429 (a
// quota's framing, or the bare 429's rate limit, #10633), the
// request goes on to the second account at once and is answered, the next
// Gemini request goes to the second account without asking the first
// again, and a Claude request is still served by the 首选账号.
func TestAgyTUIGeminiPoolOutKeepsClaudeOnTheAccount(t *testing.T) {
	for _, said := range []string{agyTUIExhausted, agyTUIBareRate} {
		t.Run(said[9:44], func(t *testing.T) { geminiPoolOutKeepsClaude(t, said) })
	}
}

func geminiPoolOutKeepsClaude(t *testing.T, said string) {
	var mu sync.Mutex
	var asked []string
	t.Setenv("FAKE_NO_FREE", "1")
	pid := besideFake(t, "agy-tui", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.ReadAll(r.Body)
		who := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		claude := strings.HasSuffix(r.URL.Path, "/messages")
		mu.Lock()
		asked = append(asked, who+map[bool]string{true: " claude", false: " gemini"}[claude])
		mu.Unlock()
		if claude {
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, sse(`event: message_start
data: {"type":"message_start","message":{"id":"m","type":"message","role":"assistant","model":"fake-claude","content":[],"usage":{"input_tokens":1,"output_tokens":0}}}`,
				`event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
				`event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"claude from `+who+`"}}`,
				`event: content_block_stop
data: {"type":"content_block_stop","index":0}`,
				`event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":3}}`,
				`event: message_stop
data: {"type":"message_stop"}`))
			return
		}
		if who == "k1" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			io.WriteString(w, `{"type":"error","error":{"type":"rate_limit_error","message":"`+said+`"}}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(`data: {"choices":[{"delta":{"content":"gemini from `+who+`"}}]}`,
			`data: {"choices":[{"delta":{},"finish_reason":"stop"}]}`, `data: [DONE]`))
	}))
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := plugin.APIKey(ctx, "agy-tui", 0, nil, "k2", plugin.NewAccount); err != nil {
		t.Fatal(err)
	}
	plugin.WaitListed(ctx)
	ls := provider.Logins(pid)
	if len(ls) != 2 || !ls[0].Active || !ls[1].On {
		t.Fatalf("accounts %+v, want the first in use and a second on beside it", ls)
	}
	s := New()
	took := func() func() time.Duration { at := time.Now(); return func() time.Duration { return time.Since(at) } }
	reset := func() []string {
		mu.Lock()
		defer mu.Unlock()
		was := asked
		asked = nil
		return was
	}

	since := took()
	code, body := postAs(t, s, "", `{"model":"`+pid+`/fake-1","messages":[{"role":"user","content":"hi"}]}`)
	if code != 200 || !strings.Contains(body, "gemini from k2") {
		t.Fatalf("Gemini with the 首选账号's pool out: %d %s (asked %v)", code, body, reset())
	}
	// the fake answers at once: the next account is asked as soon as the
	// 429 is in, long before any client gives up
	if d := since(); d > 20*time.Second {
		t.Fatalf("Gemini went on to the next account after %v", d)
	}
	if got := strings.Join(reset(), ","); got != "k1 gemini,k2 gemini" {
		t.Fatalf("asked %s, want the 首选账号 then the second", got)
	}
	code, body = postAs(t, s, "", `{"model":"`+pid+`/fake-1","messages":[{"role":"user","content":"hi"}]}`)
	if got := strings.Join(reset(), ","); code != 200 || got != "k2 gemini" {
		t.Fatalf("Gemini again: %d %s, asked %s; want the second account alone", code, body, got)
	}
	code, body = postAs(t, s, "", `{"model":"`+pid+`/fake-claude","messages":[{"role":"user","content":"hi"}]}`)
	if got := strings.Join(reset(), ","); code != 200 || !strings.Contains(body, "claude from k1") || got != "k1 claude" {
		t.Fatalf("Claude after Gemini's pool ran out: %d %s, asked %s; want the 首选账号", code, body, got)
	}
}
