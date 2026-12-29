package gateway

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/memdistill"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// gaubeebangeel on X (Open Design's plugin in a group): "Open Design: an
// empty reply (the model answered nothing; try again) — cut at its length,
// the whole output spent on reasoning (the request's limit was 8192
// tokens: …)", a 502 the group handed on, and a conversation held to that
// provider for its cache got it turn after turn. #7098 (juliasadler) and
// #10538 have the same from other agents and vendors. A reply cut void at
// the limit its request named is asked for once more with the room the
// model has (void_more.go).

// spender is a Chat vendor whose model spends a reply limit under needs on
// reasoning alone, and answers at one with room. It records the limit each
// request named.
type spender struct {
	mu    sync.Mutex
	asked []int64
	needs int64
	// spent is what a void counts, 0 for the whole limit it was asked at
	spent int64
	// refuse turns a request for n away; 0 for one it takes
	refuse func(n int64) (status int, body string)
}

const spenderSays = "here is the page"

func (v *spender) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	n := gjson.GetBytes(b, "max_tokens").Int()
	if n == 0 {
		n = gjson.GetBytes(b, "max_completion_tokens").Int()
	}
	v.mu.Lock()
	v.asked = append(v.asked, n)
	needs, spent, refuse := v.needs, v.spent, v.refuse
	v.mu.Unlock()
	if refuse != nil {
		if status, body := refuse(n); status > 0 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			io.WriteString(w, body)
			return
		}
	}
	if spent == 0 {
		spent = n
	}
	thought := fmt.Sprintf("thinking within %d. ", n)
	say, end, out, reasoned := "", "length", spent, spent
	if n >= needs {
		say, end, out, reasoned = spenderSays, "stop", 12000, 11900
	}
	used := fmt.Sprintf(`"usage":{"prompt_tokens":1000,"completion_tokens":%d,"completion_tokens_details":{"reasoning_tokens":%d}}`, out, reasoned)
	if !gjson.GetBytes(b, "stream").Bool() {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":"c1","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":%q,"reasoning_content":%q},"finish_reason":%q}],%s}`, say, thought, end, used)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	lines := []string{fmt.Sprintf(`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","reasoning_content":%q}}]}`, thought)}
	if say != "" {
		lines = append(lines, fmt.Sprintf(`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":%q}}]}`, say))
	}
	lines = append(lines, fmt.Sprintf(`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":%q}],%s}`, end, used), `data: [DONE]`)
	io.WriteString(w, sse(lines...))
}

// take is the limits asked for since the last take.
func (v *spender) take() []int64 {
	v.mu.Lock()
	defer v.mu.Unlock()
	a := v.asked
	v.asked = nil
	return a
}

func (v *spender) set(f func()) {
	v.mu.Lock()
	defer v.mu.Unlock()
	f()
}

// spenderAt saves v as the provider id, with model.
func spenderAt(t *testing.T, id, model string, v *spender, also ...func(*provider.Provider)) provider.Provider {
	t.Helper()
	srv := httptest.NewServer(v)
	t.Cleanup(srv.Close)
	p := provider.Provider{ID: id, Name: strings.ToUpper(id), Key: "k", Models: []string{model}, Chat: srv.URL + "/v1"}
	for _, f := range also {
		f(&p)
	}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	return p
}

// voidPath is one of the four protocols an agent asks in, streamed or not.
type voidPath struct {
	name   string
	stream bool
	path   func(model string) string
	body   func(model string, limit int) string
	// once are what a stream that ended well says, once each
	once []string
}

func voidPaths() []voidPath {
	at := func(p string) func(string) string { return func(string) string { return p } }
	var out []voidPath
	for _, stream := range []bool{true, false} {
		kind, verb := " whole", ":generateContent"
		if stream {
			kind, verb = " streamed", ":streamGenerateContent?alt=sse"
		}
		out = append(out,
			voidPath{"chat" + kind, stream, at("/v1/chat/completions"), func(m string, n int) string {
				return fmt.Sprintf(`{"model":%q,"stream":%v,"max_tokens":%d,"messages":[{"role":"user","content":"draw the page"}]}`, m, stream, n)
			}, []string{"data: [DONE]"}},
			voidPath{"messages" + kind, stream, at("/v1/messages"), func(m string, n int) string {
				return fmt.Sprintf(`{"model":%q,"stream":%v,"max_tokens":%d,"messages":[{"role":"user","content":"draw the page"}]}`, m, stream, n)
			}, []string{"event: message_start", "event: message_stop"}},
			voidPath{"responses" + kind, stream, at("/v1/responses"), func(m string, n int) string {
				return fmt.Sprintf(`{"model":%q,"stream":%v,"max_output_tokens":%d,"input":"draw the page"}`, m, stream, n)
			}, []string{"event: response.created", "event: response.completed"}},
			voidPath{"gemini" + kind, stream, func(m string) string { return "/v1beta/models/" + m + verb }, func(m string, n int) string {
				return fmt.Sprintf(`{"generationConfig":{"maxOutputTokens":%d},"contents":[{"role":"user","parts":[{"text":"draw the page"}]}]}`, n)
			}, []string{`"finishReason":"STOP"`}},
		)
	}
	return out
}

// askTurn sends a request of session's.
func askTurn(s *Server, session, path, body string) (int, string) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	req.Header.Set("x-session-id", session)
	s.Handler().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func askTurnChat(s *Server, session, model string, limit int) (int, string) {
	return askTurn(s, session, "/v1/chat/completions",
		fmt.Sprintf(`{"model":%q,"stream":true,"max_tokens":%d,"messages":[{"role":"user","content":"draw the page"}]}`, model, limit))
}

// ledgerOut is the output tokens written to the ledger once it has want of
// them, or after a while without.
func ledgerOut(want int) (got int) {
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		got = 0
		for _, r := range usage.Load(time.Time{}) {
			got += r.Output
		}
		if got == want || time.Now().After(end) {
			return got
		}
	}
}

// A void at the limit the request named is asked again once, at once, of
// the same model, with more room: on every protocol, streamed or not,
// whether the vendor's reasoning went to the agent as it came (Kimi's) or
// was held back (DeepSeek's). The next conversation doesn't pay for the
// same void again.
func TestVoidAtNamedLimitAsksForMore(t *testing.T) {
	for _, model := range []string{"kimi-k9-lab", "deepseek-v9-lab"} {
		for _, a := range voidPaths() {
			t.Run(model+" "+a.name, func(t *testing.T) {
				fresh(t)
				v := &spender{needs: 32768}
				spenderAt(t, "od", model, v)
				s := New()
				id := "od/" + model
				code, body := askTurn(s, "one", a.path(id), a.body(id, 8192))
				asked := v.take()
				if code != 200 || !strings.Contains(body, spenderSays) || strings.Contains(body, "an empty reply") || strings.Contains(body, `"error":{`) {
					t.Errorf("after asks %v: %d, not answered: %s", asked, code, body)
				}
				if !slices.Equal(asked, []int64{8192, 32768}) {
					t.Errorf("asked for %v, want [8192 32768]: the limit named, then more, once", asked)
				}
				if a.stream {
					for _, w := range a.once {
						if n := strings.Count(body, w); n != 1 {
							t.Errorf("%q is in the stream %d times, not once: %s", w, n, body)
						}
					}
				}
				r := lastRoute(s)
				if len(r.Tries) != 2 || r.Status != 200 {
					t.Fatalf("the route: %d, tries %+v", r.Status, r.Tries)
				}
				if f := r.Tries[0]; f.Fail != failRoom || f.Status != 502 || !f.Done || f.Rest != nil || !strings.Contains(f.Error, "limit was 8192 tokens") {
					t.Errorf("the void's try: %+v", f)
				}
				if l := r.Tries[1]; l.Fail != "" || l.Status != 200 || !l.Done || l.Error != "" || l.Start.Before(r.Tries[0].Start) || l.Model != model {
					t.Errorf("the answer's try: %+v", l)
				}
				if s.resting("od") {
					t.Error("the void rested the provider")
				}
				if out := ledgerOut(8192 + 12000); out != 8192+12000 {
					t.Errorf("the ledger has %d output tokens, want both asks', %d", out, 8192+12000)
				}

				// another conversation, asking for as much, has the room at
				// once
				code, body = askTurn(s, "two", a.path(id), a.body(id, 8192))
				asked = v.take()
				if code != 200 || !strings.Contains(body, spenderSays) || !slices.Equal(asked, []int64{32768}) {
					t.Errorf("the next conversation: %d after asks %v, want [32768]: %s", code, asked, body)
				}
				if r := lastRoute(s); len(r.Tries) != 1 {
					t.Errorf("the next conversation's tries: %+v", r.Tries)
				}
			})
		}
	}
}

// What a second ask is for: the model's own limit where known, else more
// than was named, and never over the user's Max output, the group's, or
// what the window leaves; none where that isn't worth asking.
func TestVoidMoreIsBounded(t *testing.T) {
	listed := func(context, output int) func(*testing.T, provider.Provider) {
		return func(t *testing.T, p provider.Provider) {
			t.Helper()
			if err := catalog.SaveLive(p.ID, p.Chat, []catalog.Model{{ID: "kimi-k9-lab", Name: "K9", Context: context, Output: output}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	mine := func(n int) func(*testing.T, provider.Provider) {
		return func(t *testing.T, p provider.Provider) {
			t.Helper()
			if err := provider.SetModelOutput(p.ID+"/kimi-k9-lab", n); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, c := range []struct {
		name  string
		setup func(*testing.T, provider.Provider)
		group int // the group's Max output
		named int
		want  []int64
	}{
		{"nothing known", nil, 0, 8192, []int64{8192, 32768}},
		{"nothing known, 32000 named (Claude Code's)", nil, 0, 32000, []int64{32000, 64000}},
		{"nothing known, 100000 named", nil, 0, 100000, []int64{100000, voidMoreMost}},
		{"nothing known, 120000 named", nil, 0, 120000, []int64{120000}},
		{"the model's own", listed(262144, 24000), 0, 8192, []int64{8192, 24000}},
		{"the model's own is what was named", listed(262144, 8192), 0, 8192, []int64{8192}},
		{"the model's own is hardly more", listed(262144, 9000), 0, 8192, []int64{8192}},
		{"the user's Max output cut it", mine(8192), 0, 20000, []int64{8192}},
		{"the user's Max output is the limit named", mine(8192), 0, 8192, []int64{8192}},
		{"the user's Max output leaves more", mine(16384), 0, 8192, []int64{8192, 16384}},
		{"the group's Max output", nil, 12000, 8192, []int64{8192, 12000}},
		{"the group's Max output cut it", nil, 8192, 8192, []int64{8192}},
		// the prompt is 1000 tokens, as the void counted it
		{"what the window leaves", listed(22000, 64000), 0, 8192, []int64{8192, 22000 - 1000 - 1024}},
		{"no more left in the window", listed(12000, 64000), 0, 8192, []int64{8192}},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			most := c.want[len(c.want)-1]
			v := &spender{needs: most}
			if len(c.want) == 1 {
				v.needs = 1 << 30
			}
			p := spenderAt(t, "od", "kimi-k9-lab", v)
			if c.setup != nil {
				c.setup(t, p)
			}
			id := "od/kimi-k9-lab"
			if c.group > 0 {
				id = "group/g"
				if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"od/kimi-k9-lab"}, Routing: provider.Ordered, Output: c.group}); err != nil {
					t.Fatal(err)
				}
			}
			_, body := askTurnChat(New(), "one", id, c.named)
			if asked := v.take(); !slices.Equal(asked, c.want) {
				t.Errorf("asked for %v, want %v: %s", asked, c.want, body)
			}
			if len(c.want) == 2 && !strings.Contains(body, spenderSays) {
				t.Errorf("not answered: %s", body)
			}
			if len(c.want) == 1 && !strings.Contains(body, fmt.Sprintf("limit was %d tokens: raise max_tokens", c.want[0])) {
				t.Errorf("a void asked once doesn't say its limit: %s", body)
			}
		})
	}
}

// A reply cut well short of the limit it named was cut by the vendor's
// own, which more asked for doesn't move: it fails at once, as before.
func TestVoidCutShortOfItsLimitIsNotRaised(t *testing.T) {
	fresh(t)
	v := &spender{needs: 1 << 30, spent: 4096}
	spenderAt(t, "od", "kimi-k9-lab", v)
	_, body := askTurnChat(New(), "one", "od/kimi-k9-lab", 8192)
	if asked := v.take(); !slices.Equal(asked, []int64{8192}) || !strings.Contains(body, "an empty reply") {
		t.Errorf("cut at 4096 of 8192, asked for %v: %s", asked, body)
	}
}

// The larger limit turned away, whatever way the vendor says it: the
// request fails as the void it was, or goes to the group's next member;
// nobody rests for a limit magpie asked for, and none asks it again for a
// while. A figure misread from the refusal isn't kept as the most the
// model takes.
func TestVoidMoreRefused(t *testing.T) {
	for _, c := range []struct {
		name   string
		status int
		body   string
	}{
		{"no figure", 400, `{"error":{"message":"max_tokens is more than this model takes","type":"invalid_request_error"}}`},
		{"a figure no larger than was named", 400, `{"error":{"message":"max_tokens must be at most 8192","type":"invalid_request_error"}}`},
		{"in no words of a limit", 400, `{"error":{"message":"Invalid request","type":"invalid_request_error"}}`},
		{"more than the balance affords", 402, openRouterAfford},
	} {
		for _, a := range voidPaths() {
			t.Run(c.name+" "+a.name, func(t *testing.T) {
				fresh(t)
				v := &spender{needs: 32768}
				v.refuse = func(n int64) (int, string) {
					if n > 20000 {
						return c.status, c.body
					}
					return 0, ""
				}
				spenderAt(t, "od", "kimi-k9-lab", v)
				s := New()
				id := "od/kimi-k9-lab"
				code, body := askTurn(s, "one", a.path(id), a.body(id, 8192))
				if asked := v.take(); !slices.Equal(asked, []int64{8192, 32768}) {
					t.Errorf("asked for %v, want [8192 32768]", asked)
				}
				if !strings.Contains(body, "an empty reply") || !strings.Contains(body, "limit was 8192 tokens, and the provider turned a larger one away") {
					t.Errorf("%d, not the void with why more wasn't had: %s", code, body)
				}
				if !a.stream && code != 502 {
					t.Errorf("a void answered whole is a %d, not a 502", code)
				}
				if s.resting("od") {
					t.Error("the larger limit's refusal rested the provider")
				}
				if n := s.outputCaps.of("od", "kimi-k9-lab"); n != 0 {
					t.Errorf("%d was kept as the most the model takes", n)
				}
				// not asked for more again
				_, body = askTurn(s, "two", a.path(id), a.body(id, 8192))
				if asked := v.take(); !slices.Equal(asked, []int64{8192}) || !strings.Contains(body, "the provider turned a larger one away") {
					t.Errorf("after the refusal, asked for %v, want [8192]: %s", asked, body)
				}
			})
		}
	}
}

// A refusal naming a larger figure than the request's own is asked within
// (refitOverOutput), and answered there.
func TestVoidMoreRefusedIsAskedWithinIt(t *testing.T) {
	fresh(t)
	v := &spender{needs: 16384}
	v.refuse = func(n int64) (int, string) {
		if n > 16384 {
			return 400, `{"error":{"message":"max_tokens must be at most 16384","type":"invalid_request_error"}}`
		}
		return 0, ""
	}
	spenderAt(t, "od", "kimi-k9-lab", v)
	s := New()
	_, body := askTurnChat(s, "one", "od/kimi-k9-lab", 8192)
	if asked := v.take(); !slices.Equal(asked, []int64{8192, 32768, 16384}) || !strings.Contains(body, spenderSays) {
		t.Errorf("asked for %v, want [8192 32768 16384]: %s", asked, body)
	}
	_, body = askTurnChat(s, "two", "od/kimi-k9-lab", 8192)
	if asked := v.take(); !slices.Equal(asked, []int64{16384}) || !strings.Contains(body, spenderSays) {
		t.Errorf("the next conversation asked for %v, want [16384]: %s", asked, body)
	}
}

// The most the vendor said it takes, from a refusal of an earlier request's
// own limit, is no limit to ask again for: a void there is asked once.
func TestVoidMoreIsNoneOverTheVendorsMost(t *testing.T) {
	fresh(t)
	v := &spender{needs: 1 << 30}
	v.refuse = func(n int64) (int, string) {
		if n > 8192 {
			return 400, `{"error":{"message":"max_tokens must be at most 8192","type":"invalid_request_error"}}`
		}
		return 0, ""
	}
	spenderAt(t, "od", "kimi-k9-lab", v)
	s := New()
	for _, c := range []struct {
		named int
		want  []int64
	}{{32000, []int64{32000, 8192}}, {8192, []int64{8192}}} {
		_, body := askTurnChat(s, "one", "od/kimi-k9-lab", c.named)
		if asked := v.take(); !slices.Equal(asked, c.want) || !strings.Contains(body, "an empty reply") {
			t.Errorf("a request for %d asked for %v, want %v: %s", c.named, asked, c.want, body)
		}
	}
}

// A conversation asked for more from the start, whose vendor turns that
// away now (its balance ran down), is asked again as it was, at once: the
// agent has its answer, not a refusal of a limit it never named.
func TestVoidMoreFromTheStartIsUndone(t *testing.T) {
	for _, a := range voidPaths() {
		t.Run(a.name, func(t *testing.T) {
			fresh(t)
			v := &spender{needs: 32768}
			spenderAt(t, "od", "kimi-k9-lab", v)
			s := New()
			id := "od/kimi-k9-lab"
			askTurn(s, "one", a.path(id), a.body(id, 8192))
			v.take()
			v.set(func() {
				v.needs = 0
				v.refuse = func(n int64) (int, string) {
					if n > 12000 {
						return 402, openRouterAfford
					}
					return 0, ""
				}
			})
			for i, want := range [][]int64{{32768, 8192}, {8192}} {
				code, body := askTurn(s, fmt.Sprint("later", i), a.path(id), a.body(id, 8192))
				if asked := v.take(); !slices.Equal(asked, want) || code != 200 || !strings.Contains(body, spenderSays) || strings.Contains(body, "can only afford") {
					t.Errorf("conversation %d: %d after asks %v, want %v: %s", i, code, asked, want, body)
				}
			}
			if s.resting("od") {
				t.Error("the larger limit's refusal rested the provider")
			}
		})
	}
}

// The larger limit refused on the last try a busy vendor is given, whose
// reply isn't held for another: still asked at the request's own limit, the
// refusal not the agent's.
func TestVoidMoreRefusedOnTheLastTry(t *testing.T) {
	pause := retryPause
	retryPause = time.Millisecond
	t.Cleanup(func() { retryPause = pause })
	retries := rateRetries + 1
	for _, a := range voidPaths() {
		t.Run(a.name, func(t *testing.T) {
			fresh(t)
			v := &spender{needs: 32768}
			spenderAt(t, "od", "kimi-k9-lab", v, func(p *provider.Provider) {
				p.Patience, p.RetryCount = provider.PatienceOff, &retries
			})
			s := New()
			id := "od/kimi-k9-lab"
			askTurn(s, "one", a.path(id), a.body(id, 8192))
			v.take()
			busy := 0
			v.set(func() {
				v.needs = 0
				v.refuse = func(n int64) (int, string) {
					if n <= 12000 {
						return 0, ""
					}
					if busy++; busy <= retries {
						return 503, `{"error":{"message":"busy, try again"}}`
					}
					return 402, openRouterAfford
				}
			})
			code, body := askTurn(s, "later", a.path(id), a.body(id, 8192))
			asked := v.take()
			if code != 200 || !strings.Contains(body, spenderSays) || strings.Contains(body, "can only afford") || len(asked) == 0 || asked[len(asked)-1] != 8192 {
				t.Errorf("%d after asks %v, want an answer at 8192: %s", code, asked, body)
			}
			if busy <= retries {
				t.Errorf("the vendor was asked %v, never as far as its last try", asked)
			}
		})
	}
}

// The larger ask void too: one extra ask for the request, then the failure
// with both limits; the conversation's agent, sending the turn again, is
// asked at its own limit alone, not made to spend the larger one each time.
func TestVoidTwiceIsNotAskedAgain(t *testing.T) {
	for _, model := range []string{"kimi-k9-lab", "deepseek-v9-lab"} {
		for _, a := range voidPaths() {
			t.Run(model+" "+a.name, func(t *testing.T) {
				fresh(t)
				v := &spender{needs: 1 << 30}
				spenderAt(t, "od", model, v)
				s := New()
				id := "od/" + model
				_, body := askTurn(s, "one", a.path(id), a.body(id, 8192))
				if asked := v.take(); !slices.Equal(asked, []int64{8192, 32768}) {
					t.Errorf("asked for %v, want [8192 32768]", asked)
				}
				if !strings.Contains(body, "limit was 8192 tokens, and 32768 were asked for in its place") || strings.Contains(body, "raise max_tokens") {
					t.Errorf("not the void's error with both limits: %s", body)
				}
				for range 2 {
					_, body = askTurn(s, "one", a.path(id), a.body(id, 8192))
					if asked := v.take(); !slices.Equal(asked, []int64{8192}) || !strings.Contains(body, "an empty reply") {
						t.Errorf("the turn sent again asked for %v, want [8192]: %s", asked, body)
					}
				}
				if s.resting("od") {
					t.Error("the voids rested the provider")
				}
			})
		}
	}
}

// In a group: a member void at both limits, or one whose vendor turns the
// larger one away, hands the request on, and a member of the same model
// after it isn't asked for what was found too little; one of another model
// has the same chance.
func TestVoidMoreInAGroup(t *testing.T) {
	refuses := func(n int64) (int, string) {
		if n > 20000 {
			return 400, `{"error":{"message":"max_tokens is more than this model takes"}}`
		}
		return 0, ""
	}
	for _, c := range []struct {
		name          string
		a             *spender
		second        string // the second member's model
		b             *spender
		asksA, asksB  []int64
		says, saysNot string
	}{
		{"void twice, the next answers", &spender{needs: 1 << 30}, "glm-9-lab", &spender{}, []int64{8192, 32768}, []int64{8192}, spenderSays, "an empty reply"},
		{"refused, the next answers", &spender{needs: 32768, refuse: refuses}, "glm-9-lab", &spender{}, []int64{8192, 32768}, []int64{8192}, spenderSays, "an empty reply"},
		{"refused, the next of the same model has room", &spender{needs: 32768, refuse: refuses}, "kimi-k9-lab", &spender{needs: 32768}, []int64{8192, 32768}, []int64{32768}, spenderSays, "an empty reply"},
		{"void twice, the next of the same model is asked once", &spender{needs: 1 << 30}, "kimi-k9-lab", &spender{needs: 1 << 30}, []int64{8192, 32768}, []int64{8192}, "an empty reply", spenderSays},
		{"another model is asked for more too", &spender{needs: 1 << 30}, "glm-9-lab", &spender{needs: 32768}, []int64{8192, 32768}, []int64{8192, 32768}, spenderSays, "an empty reply"},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			spenderAt(t, "a", "kimi-k9-lab", c.a)
			spenderAt(t, "b", c.second, c.b)
			if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/kimi-k9-lab", "b/" + c.second}, Routing: provider.Ordered}); err != nil {
				t.Fatal(err)
			}
			s := New()
			code, body := askTurn(s, "one", "/v1/chat/completions", `{"model":"group/g","max_tokens":8192,"messages":[{"role":"user","content":"draw the page"}]}`)
			if a, b := c.a.take(), c.b.take(); !slices.Equal(a, c.asksA) || !slices.Equal(b, c.asksB) {
				t.Errorf("a was asked for %v, want %v; b for %v, want %v", a, c.asksA, b, c.asksB)
			}
			if !strings.Contains(body, c.says) || strings.Contains(body, c.saysNot) {
				t.Errorf("%d %s", code, body)
			}
			if s.resting("a") || s.resting("b") {
				t.Error("a member rests for a void")
			}
		})
	}
}

// Pi's cache keep-alive asks for 1 token on Chat and Messages and 16 on
// Responses, a probe or a title for as few: what comes back from a model
// that always thinks is a void, and is what they came for. They go to the
// vendor once, at the limit they named, also where the vendor counts more
// than it was allowed, and where a conversation's void has the same model
// asked for more from the start.
func TestVoidMoreLeavesSmallLimits(t *testing.T) {
	for _, a := range voidPaths() {
		for _, limit := range []int{1, 16, 128, probeTokens} {
			t.Run(fmt.Sprint(a.name, " ", limit), func(t *testing.T) {
				fresh(t)
				v := &spender{needs: 32768, spent: 2000}
				spenderAt(t, "od", "kimi-k9-lab", v)
				s := New()
				id := "od/kimi-k9-lab"
				for range 2 {
					askTurn(s, "pi", a.path(id), a.body(id, limit))
					if asked := v.take(); !slices.Equal(asked, []int64{int64(limit)}) {
						t.Fatalf("a request for %d tokens asked the vendor for %v", limit, asked)
					}
				}
				// the conversation's own turn has the model remembered as
				// one to ask for more
				v.set(func() { v.spent = 0 })
				askTurn(s, "pi", a.path(id), a.body(id, 8192))
				if asked := v.take(); !slices.Equal(asked, []int64{8192, 32768}) {
					t.Fatalf("the turn asked for %v", asked)
				}
				v.set(func() { v.spent = 2000 })
				for _, session := range []string{"pi", "another"} {
					askTurn(s, session, a.path(id), a.body(id, limit))
					if asked := v.take(); !slices.Equal(asked, []int64{int64(limit)}) {
						t.Fatalf("%s, once the model is asked for more: a request for %d tokens asked the vendor for %v", session, limit, asked)
					}
				}
			})
		}
	}
}

// mymissbook on X (Freefall): its steps ask for 600 and 800 tokens, and a
// model that thinks first spent them all on that, which reached the agent as
// a reply with nothing in it. An agent's small limit is asked again with
// more room as a large one is.
func TestVoidMoreAsksSmallLimitsAgain(t *testing.T) {
	for _, a := range voidPaths() {
		for _, limit := range []int{probeTokens + 1, 600, 800, cutVoidTokens} {
			t.Run(fmt.Sprint(a.name, " ", limit), func(t *testing.T) {
				fresh(t)
				v := &spender{needs: 32768}
				spenderAt(t, "od", "kimi-k9-lab", v)
				s := New()
				id := "od/kimi-k9-lab"
				for i, want := range [][]int64{{int64(limit), 32768}, {32768}} {
					// the next conversation doesn't pay for the same void
					code, body := askTurn(s, fmt.Sprint("step", i), a.path(id), a.body(id, limit))
					if code != 200 || strings.Count(body, spenderSays) == 0 {
						t.Errorf("a request for %d tokens got %d without an answer: %s", limit, code, body)
					}
					for _, o := range a.once {
						if n := strings.Count(body, o); a.stream && n != 1 {
							t.Errorf("%q came %d times: %s", o, n, body)
						}
					}
					if asked := v.take(); !slices.Equal(asked, want) {
						t.Errorf("a request for %d tokens asked the vendor for %v, want %v", limit, asked, want)
					}
				}
			})
		}
	}
}

// Where a small limit's void isn't asked again, or is no use asking again,
// the reply goes to the agent as it always did, cut at its length: told as
// an error, a small call that never minded would be tried over and over.
func TestVoidMoreSmallLimitGoesAsItCame(t *testing.T) {
	cut := map[string]string{"chat": `"finish_reason":"length"`, "messages": `"stop_reason":"max_tokens"`, "responses": `"reason":"max_output_tokens"`, "gemini": `"finishReason":"MAX_TOKENS"`}
	asItCame := func(t *testing.T, a voidPath, code int, body string) {
		t.Helper()
		kind, _, _ := strings.Cut(a.name, " ")
		if code != 200 || !strings.Contains(body, cut[kind]) || strings.Contains(body, cutVoidWords) {
			t.Errorf("got %d, want the reply cut at its length as it came: %s", code, body)
		}
	}
	for _, a := range voidPaths() {
		id := "od/kimi-k9-lab"
		t.Run(a.name+" refused", func(t *testing.T) {
			fresh(t)
			v := &spender{needs: 32768}
			v.refuse = func(n int64) (int, string) {
				if n > 4096 {
					return 400, `{"error":{"message":"max_tokens is more than this model takes","type":"invalid_request_error"}}`
				}
				return 0, ""
			}
			spenderAt(t, "od", "kimi-k9-lab", v)
			s := New()
			askTurn(s, "one", a.path(id), a.body(id, 600))
			if asked := v.take(); !slices.Equal(asked, []int64{600, 32768}) {
				t.Errorf("asked the vendor for %v, want [600 32768]", asked)
			}
			for _, session := range []string{"one", "two"} {
				code, body := askTurn(s, session, a.path(id), a.body(id, 600))
				asItCame(t, a, code, body)
				if asked := v.take(); !slices.Equal(asked, []int64{600}) {
					t.Errorf("after the refusal asked the vendor for %v, want [600]", asked)
				}
			}
		})
		t.Run(a.name+" no room", func(t *testing.T) {
			// the group's Max output, or the model's own, leaves none
			fresh(t)
			v := &spender{needs: 32768}
			spenderAt(t, "od", "kimi-k9-lab", v)
			s := New()
			s.outputCaps.learn("od", "kimi-k9-lab", 700)
			code, body := askTurn(s, "one", a.path(id), a.body(id, 600))
			asItCame(t, a, code, body)
			if asked := v.take(); !slices.Equal(asked, []int64{600}) {
				t.Errorf("asked the vendor for %v, want [600]", asked)
			}
		})
		t.Run(a.name+" void again", func(t *testing.T) {
			// the larger ask thought itself out too: said once, and the
			// agent's next goes as it came
			fresh(t)
			v := &spender{needs: 1 << 30}
			spenderAt(t, "od", "kimi-k9-lab", v)
			s := New()
			code, body := askTurn(s, "one", a.path(id), a.body(id, 600))
			if !strings.Contains(body, cutVoidWords) {
				t.Errorf("a void at the larger limit too came as %d without saying so: %s", code, body)
			}
			if asked := v.take(); !slices.Equal(asked, []int64{600, 32768}) {
				t.Errorf("asked the vendor for %v, want [600 32768]", asked)
			}
			code, body = askTurn(s, "one", a.path(id), a.body(id, 600))
			asItCame(t, a, code, body)
			if asked := v.take(); !slices.Equal(asked, []int64{600}) {
				t.Errorf("the next asked the vendor for %v, want [600]", asked)
			}
		})
	}
}

// A small limit magpie itself gives room to think in (withThinkingRoom) is
// still the client's small limit: asked once, whatever comes back.
func TestVoidMoreLeavesSmallLimitsGivenRoom(t *testing.T) {
	fresh(t)
	v := &spender{needs: 1 << 30}
	srv := httptest.NewServer(v)
	t.Cleanup(srv.Close)
	p := provider.Provider{ID: "tencent", Name: "Tencent", Key: "k", Models: []string{"deepseek/deepseek-flash"}, Chat: "http://tokenhub.tencentmaas.com/plan/v3"}
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
	if !thinksByDefault(p, "deepseek/deepseek-flash") {
		t.Fatal("Tencent's DeepSeek doesn't think by default here: the test needs a model that does")
	}
	s := New()
	addr := strings.TrimPrefix(srv.URL, "http://")
	s.client = &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}}}
	for range 2 {
		_, body := askTurnChat(s, "probe", "tencent/deepseek/deepseek-flash", 1000)
		if asked := v.take(); len(asked) != 1 || asked[0] <= cutVoidTokens {
			t.Errorf("a request for 1000 tokens asked for %v, want one ask with room to think: %s", asked, body)
		}
	}
}

// A provider set to pass errors on as they come, and a title, whose cut
// reply goes back as it is (#1466), are asked once.
func TestVoidMoreLeavesPassedErrorsAndTitles(t *testing.T) {
	t.Run("errors passed on", func(t *testing.T) {
		fresh(t)
		v := &spender{needs: 32768}
		spenderAt(t, "od", "kimi-k9-lab", v, func(p *provider.Provider) { p.PassErrors = true })
		s := New()
		for _, a := range voidPaths() {
			askTurn(s, "one", a.path("od/kimi-k9-lab"), a.body("od/kimi-k9-lab", 8192))
			if asked := v.take(); !slices.Equal(asked, []int64{8192}) {
				t.Errorf("%s: asked for %v, want [8192]", a.name, asked)
			}
		}
	})
	t.Run("a title", func(t *testing.T) {
		fresh(t)
		v := &spender{needs: 32768}
		spenderAt(t, "od", "kimi-k9-lab", v)
		s := New()
		// not even when a request naming that limit voided there lately
		askTurnChat(s, "one", "od/kimi-k9-lab", 8192)
		if asked := v.take(); !slices.Equal(asked, []int64{8192, 32768}) {
			t.Fatalf("the request before asked for %v", asked)
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"od/kimi-k9-lab","stream":true,"max_output_tokens":8192,"input":[{"role":"user","content":[{"type":"input_text","text":"Generate a concise title and description for: a page. Return the required JSON object."}]}],`+
			`"text":{"format":{"type":"json_schema","name":"codex_output_schema","strict":true,"schema":{"type":"object","properties":{"title":{"type":"string","maxLength":36},"description":{"type":"string","minLength":1}},"required":["title","description"],"additionalProperties":false}}}}`))
		req.Header.Set("x-openai-subagent", "thread_title")
		s.Handler().ServeHTTP(rec, req)
		if asked := v.take(); !slices.Equal(asked, []int64{8192}) {
			t.Errorf("a title asked for %v, want [8192]: %s", asked, rec.Body)
		}
	})
}

// A request of magpie's own is asked once, at its own limit, whichever way
// it is known, and though an agent's request naming that limit voided there
// lately: memory and image recognition read the void and ask that model
// with less thinking (#8874, #8878). An agent's is asked for more, one
// another computer's magpie passed on too.
func TestVoidMoreLeavesOwnCalls(t *testing.T) {
	for _, c := range []struct {
		name   string
		header http.Header
		own    bool
	}{
		{"a classifier", http.Header{"User-Agent": {RouterAgent}}, true},
		{"image recognition", http.Header{"User-Agent": {VisionAgent}}, true},
		{"web search", http.Header{"User-Agent": {SearchAgent}}, true},
		{"a review", http.Header{"User-Agent": {ReviewAgent}}, true},
		{"the advisor", http.Header{"User-Agent": {AdvisorAgent}}, true},
		{"memory", http.Header{"Authorization": {"Bearer " + TokenFor(memdistill.Agent)}}, true},
		{"memory, over Messages", http.Header{"X-Api-Key": {TokenFor(memdistill.Agent)}}, true},
		{"a translation", http.Header{"Authorization": {"Bearer " + TokenFor(OwnAgent)}, "User-Agent": {TranslateAgent}}, true},
		{"a group's draft", http.Header{"Authorization": {"Bearer " + TokenFor(OwnAgent)}, "User-Agent": {GroupDraftAgent}}, true},
		{"memory of another computer", http.Header{"User-Agent": {"magpie/0.1.7164"}, AgentHeader: {memdistill.Agent}, ViaHeader: {"studio"}}, true},
		{"pi", http.Header{"User-Agent": {"pi/1.0"}}, false},
		{"pi of another computer", http.Header{"User-Agent": {"magpie/0.1.7164"}, AgentHeader: {"pi"}, ViaHeader: {"studio"}}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			fresh(t)
			v := &spender{needs: 32768}
			spenderAt(t, "od", "kimi-k9-lab", v)
			s := New()
			ask := func(session string) (int, []int64) {
				rec := httptest.NewRecorder()
				req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"od/kimi-k9-lab","max_tokens":4096,"messages":[{"role":"user","content":"tidy this"}]}`))
				for k, vs := range c.header {
					req.Header[http.CanonicalHeaderKey(k)] = vs
				}
				req.Header.Set("x-session-id", session)
				s.Handler().ServeHTTP(rec, req)
				return rec.Code, v.take()
			}
			first, status := []int64{4096}, http.StatusBadGateway
			if !c.own {
				first, status = []int64{4096, 32768}, http.StatusOK
			}
			if code, asked := ask("one"); code != status || !slices.Equal(asked, first) {
				t.Fatalf("%d, asked for %v; want %d, %v", code, asked, status, first)
			}
			askTurnChat(s, "two", "od/kimi-k9-lab", 4096)
			v.take()
			if code, asked := ask("three"); code != status || !slices.Equal(asked, first[len(first)-1:]) {
				t.Fatalf("after an agent's void: %d, asked for %v; want %d, %v", code, asked, status, first[len(first)-1:])
			}
		})
	}
}

// The ask made after a void failing for another reason: the reply an agent
// has begun ends as the void it was, and one it has nothing of fails as any
// does, over to the group's next member.
func TestVoidMoreFailingOtherwise(t *testing.T) {
	for _, a := range voidPaths() {
		t.Run(a.name, func(t *testing.T) {
			fresh(t)
			v := &spender{needs: 32768}
			v.refuse = func(n int64) (int, string) {
				if n > 8192 {
					return 503, `{"error":{"message":"upstream is down for maintenance"}}`
				}
				return 0, ""
			}
			b := &spender{}
			spenderAt(t, "a", "kimi-k9-lab", v)
			spenderAt(t, "b", "glm-9-lab", b)
			if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/kimi-k9-lab", "b/glm-9-lab"}, Routing: provider.Ordered}); err != nil {
				t.Fatal(err)
			}
			s := New()
			_, body := askTurn(s, "one", a.path("group/g"), a.body("group/g", 8192))
			if asked := v.take(); len(asked) < 2 || asked[0] != 8192 || slices.Contains(asked[1:], 8192) {
				t.Errorf("asked for %v", asked)
			}
			if !strings.Contains(body, spenderSays) && !strings.Contains(body, "an empty reply") && !strings.Contains(body, "maintenance") {
				t.Errorf("neither an answer nor an error: %s", body)
			}
			for _, w := range a.once {
				if strings.Count(body, w) > 1 {
					t.Errorf("%q is in the stream twice: %s", w, body)
				}
			}
			if !a.stream && (!strings.Contains(body, spenderSays) || len(b.take()) != 1) {
				t.Errorf("the next member didn't answer: %s", body)
			}
		})
	}
}

// The reporter's own: Open Design's plugin first in a group, a streamed
// request naming 8192 tokens, all of them reasoned away. It is answered,
// and the conversation's next turn, held to Open Design for its cache, is
// answered there in one ask.
func TestOpenDesignVoidInAGroupIsAskedForMore(t *testing.T) {
	t.Setenv("FAKE_KIMI_WORK", "1")
	v, next := &spender{needs: 32768}, &spender{}
	pid := besideFake(t, "opendesign", v)
	spenderAt(t, "next", "glm-9-lab", next)
	if err := provider.SaveGroup(provider.Group{Name: "Design", Members: []string{pid + "/k3d1-agent", "next/glm-9-lab"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New()
	first := `{"role":"user","content":"draw the page"}`
	turns := []string{first, first + `,{"role":"assistant","content":"` + spenderSays + `"},{"role":"user","content":"now make it blue"}`}
	for i, want := range [][]int64{{8192, 32768}, {32768}} {
		code, body := askTurn(s, "design", "/v1/chat/completions", `{"model":"group/design","stream":true,"max_tokens":8192,"messages":[`+turns[i]+`]}`)
		asked := v.take()
		if code != 200 || !strings.Contains(body, spenderSays) || strings.Contains(body, "an empty reply") {
			t.Errorf("turn %d: %d after asks %v: %s", i+1, code, asked, body)
		}
		if !slices.Equal(asked, want) {
			t.Errorf("turn %d asked Open Design for %v, want %v", i+1, asked, want)
		}
		if got := next.take(); len(got) != 0 {
			t.Errorf("turn %d went on to the next member, asked for %v", i+1, got)
		}
	}
}

// A try let go for its void writes no more: held, the agent has none of it,
// and what comes of the try after it is let go reaches no one.
func TestLetGoVoidWritesNoMore(t *testing.T) {
	rec := httptest.NewRecorder()
	h := newHoldWriter(rec, true)
	h.Header().Set("Content-Type", "text/event-stream")
	h.Write([]byte(`data: {"choices":[{"index":0,"delta":{"role":"assistant"}}]}` + "\n\n"))
	if !h.letGoVoid(nil, "a void") {
		t.Fatal("a held try's void wasn't let go")
	}
	if _, err := h.Write([]byte(`data: {"choices":[{"index":0,"delta":{"content":"late"}}]}` + "\n\n")); err == nil {
		t.Error("a try let go still took a write")
	}
	if rec.Body.Len() != 0 {
		t.Errorf("the agent was sent %q of a try let go", rec.Body)
	}
	if h.letGoVoid(nil, "again") {
		t.Error("let go twice")
	}
	// what an agent of another protocol has begun can't go on with the
	// next try's
	for proto, want := range map[provider.Protocol]bool{provider.Chat: true, provider.Anthropic: false, provider.Responses: false} {
		h := newHoldWriter(httptest.NewRecorder(), true)
		h.alive, h.passing = &keptAlive{proto: proto}, true
		if got := h.letGoVoid(nil, "a void"); got != want {
			t.Errorf("a passing %s stream let go: %v, want %v", proto, got, want)
		}
	}
}

// A void of another model asked on the way to the request's own (a picture
// read for one that can't see) is no reason to ask that one for more.
func TestVoidMoreIsForItsOwnModel(t *testing.T) {
	s := New()
	p, other := provider.Provider{ID: "od", Name: "Open Design"}, provider.Provider{ID: "eyes", Name: "Eyes"}
	body := []byte(`{"model":"kimi-k9-lab","max_tokens":8192}`)
	a, _ := s.voidTurnOf(httptest.NewRequest("POST", "/v1/chat/completions", nil), provider.Chat, body, "one", 0).ask(p, "kimi-k9-lab", "od", provider.Chat, body)
	ctx := withVoidAsk(t.Context(), a)
	void := Usage{Output: 8192, Reasoning: 8192}
	for _, c := range []struct {
		p     provider.Provider
		model string
		more  bool
	}{{other, "kimi-k9-lab", false}, {p, "seer-v9-lab", false}, {p, "kimi-k9-lab", true}} {
		if msg, more := s.voided(ctx, c.p, c.model, 8192, void); more > 0 != c.more || !strings.Contains(msg, c.p.Name) {
			t.Errorf("a void of %s/%s: asked for %d more, want any: %v (%s)", c.p.ID, c.model, more, c.more, msg)
		}
	}
}

// voidMores is bounded, forgets on time, and drops what ends first.
func TestVoidMoresIsBounded(t *testing.T) {
	var v voidMores
	v.set("soon", time.Minute)
	for i := range voidMoresMost - 1 {
		v.set(fmt.Sprint(i), time.Hour)
	}
	if !v.has("soon") {
		t.Fatal("dropped before it was full")
	}
	v.set("one more", time.Hour)
	if v.has("soon") || !v.has("one more") || !v.has("0") || len(v.until) > voidMoresMost {
		t.Errorf("full: soon %v, one more %v, 0 %v, %d kept", v.has("soon"), v.has("one more"), v.has("0"), len(v.until))
	}
	v.set("over", -time.Second)
	if v.has("over") {
		t.Error("one whose time is over still holds")
	}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for j := range 200 {
				v.set(fmt.Sprint(i, j), time.Hour)
				v.has(fmt.Sprint(j))
			}
		})
	}
	wg.Wait()
	if len(v.until) > voidMoresMost {
		t.Errorf("%d kept, over %d", len(v.until), voidMoresMost)
	}
}

// withMoreOutput raises every name a request gives its limit, and no other
// field.
func TestWithMoreOutput(t *testing.T) {
	for _, c := range []struct {
		proto      provider.Protocol
		body, want string
		ok         bool
	}{
		{provider.Chat, `{"max_tokens":100,"max_completion_tokens":100,"n":1}`, `{"max_tokens":500,"max_completion_tokens":500,"n":1}`, true},
		{provider.Chat, `{"max_tokens":900}`, `{"max_tokens":900}`, false},
		{provider.Responses, `{"max_output_tokens":100,"input":"hi"}`, `{"max_output_tokens":500,"input":"hi"}`, true},
		{provider.Anthropic, `{"max_tokens":100,"thinking":{"type":"enabled","budget_tokens":64}}`, `{"max_tokens":500,"thinking":{"type":"enabled","budget_tokens":64}}`, true},
		{provider.Gemini, `{"generationConfig":{"maxOutputTokens":100,"temperature":0.10}}`, `{"generationConfig":{"maxOutputTokens":500,"temperature":0.10}}`, true},
		{provider.Gemini, `{"generationConfig":{"temperature":1}}`, `{"generationConfig":{"temperature":1}}`, false},
	} {
		got, ok := withMoreOutput(c.proto, []byte(c.body), 500)
		if ok != c.ok || gjson.ParseBytes(got).Get("@ugly|@pretty:{\"sortKeys\":true}").String() != gjson.Parse(c.want).Get("@ugly|@pretty:{\"sortKeys\":true}").String() {
			t.Errorf("%v %s: %v %s, want %s", c.proto, c.body, ok, got, c.want)
		}
	}
}
