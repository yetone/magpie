package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// ruleUp is a Chat vendor that answers as its key, streaming when asked,
// and counts the prompt as 3000 tokens, 2500 of them read from its cache.
type ruleUp struct {
	mu    sync.Mutex
	key   string
	fail  int
	calls []string // "stream" or "json"
	seen  int      // requests that carried an image
	last  string   // the last request's body
}

func (u *ruleUp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	stream := strings.Contains(string(b), `"stream":true`)
	u.mu.Lock()
	u.calls = append(u.calls, map[bool]string{true: "stream", false: "json"}[stream])
	u.last = string(b)
	if strings.Contains(string(b), "image_url") {
		u.seen++
	}
	fail := u.fail
	u.mu.Unlock()
	if fail != 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(fail)
		io.WriteString(w, `{"error":{"message":"down"}}`)
		return
	}
	if stream {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, sse(
			`data: {"id":"x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":"from `+u.key+`"}}]}`,
			`data: {"id":"x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
			`data: {"id":"x","object":"chat.completion.chunk","choices":[],"usage":{"prompt_tokens":3000,"completion_tokens":5,"prompt_tokens_details":{"cached_tokens":2500}}}`,
			`data: [DONE]`,
		))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	io.WriteString(w, `{"id":"x","choices":[{"index":0,"message":{"role":"assistant","content":"from `+u.key+`"},"finish_reason":"stop"}],`+
		`"usage":{"prompt_tokens":3000,"completion_tokens":5,"prompt_tokens_details":{"cached_tokens":2500}}}`)
}

func (u *ruleUp) n() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.calls)
}

// ruled sets up a group of a small model (a/small, 64k, text only) and a
// big one (b/big, 1M, images) with the rules given, a/small first.
func ruled(t *testing.T, rules ...provider.Rule) (*Server, *ruleUp, *ruleUp) {
	t.Helper()
	fresh(t)
	a, b := &ruleUp{key: "ka"}, &ruleUp{key: "kb"}
	no, yes := false, true
	for _, x := range []struct {
		id, model string
		up        *ruleUp
		m         catalog.Model
	}{
		{"a", "small", a, catalog.Model{ID: "small", Context: 64000, ImageInput: &no}},
		{"b", "big", b, catalog.Model{ID: "big", Context: 1000000, Images: true, ImageInput: &yes}},
	} {
		srv := httptest.NewServer(x.up)
		t.Cleanup(srv.Close)
		if err := provider.Save(provider.Provider{ID: x.id, Name: strings.ToUpper(x.id), Key: "k" + x.id, Models: []string{x.model}, Chat: srv.URL + "/v1"}); err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive(x.id, srv.URL+"/v1", []catalog.Model{x.m}); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{Name: "R", Members: []string{"a/small", "b/big"}, Routing: provider.Ordered, Rules: rules}); err != nil {
		t.Fatal(err)
	}
	return New(), a, b
}

// chat builds a Chat conversation: the user's words, each after the first
// answered by a tool call and its result when tools is set.
func chat(first string, turns []string, toolsAfter int, extra string) string {
	var ms []string
	for i, w := range append([]string{first}, turns...) {
		if i > 0 {
			ms = append(ms, `{"role":"assistant","content":"done"}`)
		}
		ms = append(ms, `{"role":"user","content":`+quote(w)+`}`)
	}
	for i := range toolsAfter {
		id := fmt.Sprintf("c%d", i)
		ms = append(ms, `{"role":"assistant","content":null,"tool_calls":[{"id":"`+id+`","type":"function","function":{"name":"ls","arguments":"{}"}}]}`,
			`{"role":"tool","tool_call_id":"`+id+`","content":"file.txt"}`)
	}
	return `{"model":"group/r"` + extra + `,"messages":[` + strings.Join(ms, ",") + `]}`
}

func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func lastRoute(s *Server) Route {
	s.trace.mu.Lock()
	defer s.trace.mu.Unlock()
	return *s.trace.routes[len(s.trace.routes)-1]
}

func long(tokens int) string { return strings.Repeat("abcd", tokens) }

// A rule is looked at as a user's turn begins, and holds for every tool
// round of the turn, however long it grows meanwhile.
func TestRuleDecidesAtTurnStartAndHolds(t *testing.T) {
	s, a, b := ruled(t, provider.Rule{Use: "b/big", Tokens: 20000})
	post := func(body string) (string, Route) {
		t.Helper()
		code, out := postAs(t, s, "sess", body)
		if code != 200 {
			t.Fatalf("%d %s", code, out)
		}
		return out, lastRoute(s)
	}
	// turn 1, short: no rule, the group's order
	out, r := post(chat("hello", nil, 0, ""))
	if !strings.Contains(out, "from ka") || r.Rule == nil || r.Rule.N != 0 || r.Rule.Held || r.Rule.Turn != 1 {
		t.Fatalf("turn 1: %s %+v", out, r.Rule)
	}
	// its tool rounds grow past the rule's length: they stay
	grown := long(30000)
	out, r = post(chat("hello", nil, 1, "")[:0] + strings.Replace(chat("hello", nil, 1, ""), `"file.txt"`, quote(grown), 1))
	if !strings.Contains(out, "from ka") || !r.Rule.Held || r.Rule.N != 0 || r.Rule.Tokens < 20000 {
		t.Fatalf("turn 1 tool round: %s %+v", out, r.Rule)
	}
	// turn 2 begins long: the rule sends it to b, over the conversation
	// having been on a
	out, r = post(chat("hello", []string{long(25000)}, 0, ""))
	if !strings.Contains(out, "from kb") || r.Rule.N != 1 || r.Rule.Use != "b/big" || r.Rule.Held || r.Rule.Unready {
		t.Fatalf("turn 2: %s %+v", out, r.Rule)
	}
	if r.Affinity == nil || r.Affinity.Kept || r.Affinity.Why != "rule" {
		t.Fatalf("turn 2 affinity: %+v", r.Affinity)
	}
	if r.Order[0].Provider != "b" || r.Order[1].Provider != "a" {
		t.Fatalf("turn 2 order: %+v", r.Order)
	}
	// its tool rounds stay on b
	for n := 1; n <= 3; n++ {
		out, r = post(chat("hello", []string{long(25000)}, n, ""))
		if !strings.Contains(out, "from kb") || !r.Rule.Held || r.Rule.N != 1 || !r.Affinity.Kept {
			t.Fatalf("turn 2 round %d: %s %+v %+v", n, out, r.Rule, r.Affinity)
		}
	}
	if a.n() != 2 || b.n() != 4 {
		t.Fatalf("a %d b %d", a.n(), b.n())
	}
}

// What the vendor counted the conversation's last request as is a floor
// on how long the next is taken to be: a short new turn of a long
// conversation is still a long request.
func TestRuleTokensFloorFromUsage(t *testing.T) {
	s, _, _ := ruled(t, provider.Rule{Use: "b/big", Tokens: 2000})
	if code, out := postAs(t, s, "sess", chat("hi", nil, 0, "")); code != 200 || !strings.Contains(out, "from ka") {
		t.Fatalf("%d %s", code, out)
	}
	// the vendor said 3000 tokens (500 new, 2500 read from its cache)
	code, out := postAs(t, s, "sess", chat("hi", []string{"more"}, 0, ""))
	r := lastRoute(s)
	if code != 200 || !strings.Contains(out, "from kb") || r.Rule.N != 1 || r.Rule.Tokens != 3000 {
		t.Fatalf("%d %s %+v", code, out, r.Rule)
	}
	// another conversation starts short
	if code, out := postAs(t, s, "other", chat("hi", nil, 0, "")); code != 200 || !strings.Contains(out, "from ka") {
		t.Fatalf("other: %d %s", code, out)
	}
}

// A turn magpie didn't see begin, of a conversation one of the group's
// models has been answering (the rules were turned on in the middle of
// it), isn't moved by them; the next turn is looked at.
func TestRuleWaitsForATurnItDidNotSeeBegin(t *testing.T) {
	s, a, b := ruled(t)
	if code, out := postAs(t, s, "sess", chat(long(25000), nil, 1, "")); code != 200 || !strings.Contains(out, "from ka") {
		t.Fatalf("%d %s", code, out)
	}
	g, _, _ := provider.FindGroup("group/r")
	g.Rules = []provider.Rule{{Use: "b/big", Tokens: 20000}}
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	code, out := postAs(t, s, "sess", chat(long(25000), nil, 2, ""))
	r := lastRoute(s)
	if code != 200 || !strings.Contains(out, "from ka") || !r.Rule.Waits || r.Rule.N != 0 {
		t.Fatalf("%d %s %+v", code, out, r.Rule)
	}
	code, out = postAs(t, s, "sess", chat(long(25000), []string{"next"}, 0, ""))
	if r = lastRoute(s); code != 200 || !strings.Contains(out, "from kb") || r.Rule.N != 1 || r.Rule.Waits {
		t.Fatalf("%d %s %+v", code, out, r.Rule)
	}
	// the rule's member changed within the turn: it waits again
	g, _, _ = provider.FindGroup("group/r")
	g.Rules[0].Use = "a/small"
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	postAs(t, s, "sess", chat(long(25000), []string{"next"}, 1, ""))
	if r = lastRoute(s); !r.Rule.Waits || r.Rule.Use != "" {
		t.Fatalf("changed rule: %+v", r.Rule)
	}
	if a.n() != 2 || b.n() != 2 {
		t.Fatalf("a %d b %d", a.n(), b.n())
	}
}

// A subagent shares its agent's session but not its first words: its turn
// is its own, and where it goes doesn't move the main conversation.
func TestRuleSubagentHasItsOwnTurn(t *testing.T) {
	s, a, b := ruled(t, provider.Rule{Use: "b/big", Tokens: 20000})
	step := func(name, body, want string, n int, held bool) {
		t.Helper()
		_, out := postAs(t, s, "sess", body)
		r := lastRoute(s)
		if !strings.Contains(out, "from "+want) || r.Rule.N != n || r.Rule.Held != held || r.Rule.Waits {
			t.Fatalf("%s: %s %+v %+v", name, out, r.Rule, r.Affinity)
		}
	}
	step("main begins, short", chat("main task", nil, 0, ""), "ka", 0, false)
	step("subagent begins, long", chat("explore "+long(25000), nil, 0, ""), "kb", 1, false)
	step("main round", chat("main task", nil, 1, ""), "ka", 0, true)
	step("subagent round", chat("explore "+long(25000), nil, 1, ""), "kb", 1, true)
	step("main round again", chat("main task", nil, 2, ""), "ka", 0, true)
	step("a short subagent", chat("find tests", nil, 0, ""), "ka", 0, false)
	if a.n() != 4 || b.n() != 2 {
		t.Fatalf("a %d b %d", a.n(), b.n())
	}
}

// A turn that outgrows the model it is on moves to a rule's member with
// more room — the one time a turn moves.
func TestRuleTurnOutgrowsItsModel(t *testing.T) {
	s, _, _ := ruled(t, provider.Rule{Use: "b/big", Tokens: 50000})
	if _, out := postAs(t, s, "sess", chat("hi", nil, 0, "")); !strings.Contains(out, "from ka") {
		t.Fatal(out)
	}
	// just short of 95% of a's 64k: it stays
	body := strings.Replace(chat("hi", nil, 1, ""), `"file.txt"`, quote(long(60000)), 1)
	if _, out := postAs(t, s, "sess", body); !strings.Contains(out, "from ka") || !lastRoute(s).Rule.Held {
		t.Fatalf("%s %+v", out, lastRoute(s).Rule)
	}
	// at 95%: to b
	body = strings.Replace(chat("hi", nil, 2, ""), `"file.txt"`, quote(long(61000)), 1)
	_, out := postAs(t, s, "sess", body)
	r := lastRoute(s)
	if !strings.Contains(out, "from kb") || !r.Rule.Grown || r.Rule.N != 1 || r.Rule.Held {
		t.Fatalf("%s %+v", out, r.Rule)
	}
	// and the turn's later rounds stay there
	body = strings.Replace(chat("hi", nil, 3, ""), `"file.txt"`, quote(long(61000)), 1)
	_, out = postAs(t, s, "sess", body)
	if r = lastRoute(s); !strings.Contains(out, "from kb") || !r.Rule.Held || r.Rule.N != 1 {
		t.Fatalf("%s %+v", out, r.Rule)
	}
}

// When the rule's member fails, the group's others take over, and the
// turn stays with who took over rather than trying the failed one again.
func TestRuleFailover(t *testing.T) {
	s, a, b := ruled(t, provider.Rule{Use: "b/big", Tokens: 20000})
	b.fail = 500
	code, out := postAs(t, s, "sess", chat(long(25000), nil, 0, ""))
	r := lastRoute(s)
	if code != 200 || !strings.Contains(out, "from ka") || r.Rule.N != 1 || len(r.Tries) != 2 {
		t.Fatalf("%d %s %+v %d", code, out, r.Rule, len(r.Tries))
	}
	b.fail = 0
	code, out = postAs(t, s, "sess", chat(long(25000), nil, 1, ""))
	r = lastRoute(s)
	if code != 200 || !strings.Contains(out, "from ka") || !r.Rule.Held || len(r.Tries) != 1 {
		t.Fatalf("round: %d %s %+v %d", code, out, r.Rule, len(r.Tries))
	}
	if a.n() != 2 || b.n() != 1 {
		t.Fatalf("a %d b %d", a.n(), b.n())
	}
}

// A rule whose member is resting leaves the request to the group's order,
// and says so.
func TestRuleUnreadyMember(t *testing.T) {
	s, a, b := ruled(t, provider.Rule{Use: "b/big", Tokens: 20000})
	b.fail = 429
	postAs(t, s, "one", chat(long(25000), nil, 0, "")) // b rests now
	b.fail = 0
	code, out := postAs(t, s, "two", chat(long(25000), nil, 0, ""))
	r := lastRoute(s)
	if code != 200 || !strings.Contains(out, "from ka") || r.Rule.N != 1 || !r.Rule.Unready {
		t.Fatalf("%d %s %+v", code, out, r.Rule)
	}
	if b.n() != 1 || a.n() != 2 {
		t.Fatalf("a %d b %d", a.n(), b.n())
	}
	// and so do the turn's tool rounds, which stay where they are: the
	// turn whose first request b failed too
	for _, session := range []string{"two", "one"} {
		code, out = postAs(t, s, session, chat(long(25000), nil, 1, ""))
		r = lastRoute(s)
		if code != 200 || !strings.Contains(out, "from ka") || !r.Rule.Held || r.Rule.Use != "b/big" || !r.Rule.Unready || r.Rule.Instead != "" {
			t.Fatalf("%s, tool round: %d %s %+v", session, code, out, r.Rule)
		}
	}
	// b's rest over, the turn goes back to it, and the rule is as it was
	s.UnrestAll("b")
	code, out = postAs(t, s, "two", chat(long(25000), nil, 2, ""))
	r = lastRoute(s)
	if code != 200 || !strings.Contains(out, "from kb") || !r.Rule.Held || r.Rule.Unready {
		t.Fatalf("tool round after the rest: %d %s %+v", code, out, r.Rule)
	}
}

// A rule for images sends them where they are seen; without one, they go
// to a member that sees too, past a text-only one first in line (#756).
func TestRuleImages(t *testing.T) {
	img := `{"model":"group/r","messages":[{"role":"user","content":[{"type":"text","text":"look"},{"type":"image_url","image_url":{"url":"data:image/png;base64,aGVsbG8="}}]}]}`
	s, _, b := ruled(t)
	noVision(t)
	if code, out := postAs(t, s, "x", img); code != 200 || !strings.Contains(out, "from kb") || b.n() != 1 {
		t.Fatalf("no rules: %d %s, b %d", code, out, b.n())
	}
	s, a, b := ruled(t, provider.Rule{Use: "b/big", Images: true})
	code, out := postAs(t, s, "x", img)
	if r := lastRoute(s); code != 200 || !strings.Contains(out, "from kb") || r.Rule.N != 1 || !r.Rule.Images {
		t.Fatalf("%d %s %+v", code, out, r.Rule)
	}
	if code, out := postAs(t, s, "y", chat("words only", nil, 0, "")); code != 200 || !strings.Contains(out, "from ka") {
		t.Fatalf("%d %s", code, out)
	}
	if a.n() != 1 || b.n() != 1 {
		t.Fatalf("a %d b %d", a.n(), b.n())
	}
	for _, e := range provider.Catalog() {
		if e.ID == "group/r" && (!e.Images || e.Context != 1000000) {
			t.Fatalf("catalog: %+v", e)
		}
	}
}

// An image is one however it came: attached as a file, or given back by a
// tool, in the turn or before it. A file that is no image, and a tool's
// words, are none (#10133: a conversation of screenshots an agent read never
// matched the rule).
func TestRuleImagesAttachedAndToolRead(t *testing.T) {
	const png = "data:image/png;base64,aGVsbG8="
	user := func(parts string) string {
		return `{"model":"group/r","messages":[{"role":"user","content":[{"type":"text","text":"look"},` + parts + `]}]}`
	}
	for _, tc := range []struct {
		name, path, body string
		n                int
	}{
		{"chat file", "/v1/chat/completions", user(`{"type":"file","file":{"filename":"shot.png","file_data":"` + png + `"}}`), 1},
		{"chat file, bare base64", "/v1/chat/completions", user(`{"type":"file","file":{"filename":"shot.PNG","file_data":"aGVsbG8="}}`), 1},
		{"chat pdf", "/v1/chat/completions", user(`{"type":"file","file":{"filename":"a.pdf","file_data":"data:application/pdf;base64,aGVsbG8="}}`), 0},
		{"responses file", "/v1/responses", `{"model":"group/r","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"look"},{"type":"input_file","filename":"shot.png","file_data":"` + png + `"}]}]}`, 1},
		{"chat tool", "/v1/chat/completions", `{"model":"group/r","messages":[{"role":"user","content":"look"},` +
			`{"role":"assistant","content":null,"tool_calls":[{"id":"c1","type":"function","function":{"name":"Read","arguments":"{}"}}]},` +
			`{"role":"tool","tool_call_id":"c1","content":[{"type":"text","text":"shot.png"},{"type":"image_url","image_url":{"url":"` + png + `"}}]},` +
			`{"role":"assistant","content":"a cat"},{"role":"user","content":"go on"}]}`, 1},
		{"chat tool, words", "/v1/chat/completions", `{"model":"group/r","messages":[{"role":"user","content":"look"},` +
			`{"role":"assistant","content":null,"tool_calls":[{"id":"c1","type":"function","function":{"name":"Read","arguments":"{}"}}]},` +
			`{"role":"tool","tool_call_id":"c1","content":[{"type":"text","text":"shot.png"}]},` +
			`{"role":"assistant","content":"a cat"},{"role":"user","content":"go on"}]}`, 0},
		{"messages tool", "/v1/messages", `{"model":"group/r","max_tokens":64,"messages":[{"role":"user","content":"look"},` +
			`{"role":"assistant","content":[{"type":"tool_use","id":"c1","name":"Read","input":{}}]},` +
			`{"role":"user","content":[{"type":"tool_result","tool_use_id":"c1","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"aGVsbG8="}}]}]},` +
			`{"role":"assistant","content":"a cat"},{"role":"user","content":"go on"}]}`, 1},
		{"responses tool", "/v1/responses", `{"model":"group/r","input":[{"type":"message","role":"user","content":"look"},` +
			`{"type":"function_call","call_id":"c1","name":"view","arguments":"{}"},` +
			`{"type":"function_call_output","call_id":"c1","output":[{"type":"input_image","image_url":"` + png + `"}]},` +
			`{"type":"message","role":"assistant","content":[{"type":"output_text","text":"a cat"}]},{"type":"message","role":"user","content":"go on"}]}`, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, _, _ := ruled(t, provider.Rule{Use: "b/big", Images: true})
			noVision(t)
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body)))
			want := "from ka"
			if tc.n == 1 {
				want = "from kb"
			}
			if r := lastRoute(s); w.Code != 200 || !strings.Contains(w.Body.String(), want) || r.Rule == nil || r.Rule.N != tc.n || r.Rule.Images != (tc.n == 1) {
				t.Fatalf("%d %s %+v", w.Code, w.Body.String(), r.Rule)
			}
		})
	}
}

// Rules for reasoning and for agents.
func TestRuleEffortAndAgent(t *testing.T) {
	s, _, _ := ruled(t,
		provider.Rule{Use: "b/big", Effort: "high"},
		provider.Rule{Use: "b/big", Agents: []string{"ruletester"}},
	)
	for _, tc := range []struct {
		extra, ua, want string
		n               int
	}{
		{"", "", "ka", 0},
		{`,"reasoning_effort":"medium"`, "", "ka", 0},
		{`,"reasoning_effort":"high"`, "", "kb", 1},
		{`,"reasoning_effort":"xhigh"`, "", "kb", 1},
		{"", "RuleTester/1.0", "kb", 2},
		{"", "other/1.0", "ka", 0},
	} {
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(chat("hi "+tc.extra+tc.ua, nil, 0, tc.extra)))
		if tc.ua != "" {
			req.Header.Set("User-Agent", tc.ua)
		}
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		r := lastRoute(s)
		if rec.Code != 200 || !strings.Contains(rec.Body.String(), "from "+tc.want) || r.Rule.N != tc.n {
			t.Errorf("%q %q: %d %s %+v", tc.extra, tc.ua, rec.Code, rec.Body.String(), r.Rule)
		}
	}
}

// Group rules use the caller's agent when another magpie passes a request on.
// The direct sender is magpie, while the usage row and caller metadata keep
// the original agent (Claude Code).
func TestRulePauseUsesPassedOnCallerAgent(t *testing.T) {
	whenNotClaude := provider.Cond{Field: "agent", Op: "not", Value: "claude"}
	s, a, b := ruled(t, provider.Rule{Use: "a/small", Pause: true, Where: []provider.Cond{whenNotClaude}})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(chat("hello", nil, 0, "")))
	req.Header.Set("User-Agent", "magpie/0.1.0")
	req.Header.Set(AgentHeader, "claude")
	req.Header.Set(ViaHeader, "laptop")
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "from ka") {
		t.Fatalf("%d %s; want the caller's Claude agent to bypass the pause", rec.Code, rec.Body)
	}
	if a.n() != 1 || b.n() != 0 {
		t.Fatalf("upstream calls a=%d b=%d; want a=1 b=0", a.n(), b.n())
	}
}

// A request no magpie passed on is matched by the agent that sent it, as
// before #8885: magpie's own User-Agent with no caller named is magpie,
// an agent's own is that agent, and an agent's headers naming a caller
// are not taken. A send-to rule by agent takes a passed-on request's
// agent too.
func TestRuleDirectSenderStillMatches(t *testing.T) {
	whenNotClaude := provider.Cond{Field: "agent", Op: "not", Value: "claude"}
	pause, _, _ := ruled(t, provider.Rule{Use: "a/small", Pause: true, Where: []provider.Cond{whenNotClaude}})
	type ask struct{ name, ua, agent, via, want, key string }
	run := func(s *Server, cases []ask) {
		for _, tc := range cases {
			req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(chat("hello "+tc.name, nil, 0, "")))
			req.Header.Set("User-Agent", tc.ua)
			if tc.key != "" {
				req.Header.Set("Authorization", "Bearer "+tc.key)
			}
			if tc.agent != "" {
				req.Header.Set(AgentHeader, tc.agent)
			}
			if tc.via != "" {
				req.Header.Set(ViaHeader, tc.via)
			}
			rec := httptest.NewRecorder()
			s.Handler().ServeHTTP(rec, req)
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), "from "+tc.want) {
				t.Errorf("%s: %d %s; want from %s", tc.name, rec.Code, rec.Body.String(), tc.want)
			}
		}
	}
	run(pause, []ask{
		{"claude code directly", "claude-cli/2.1.0 (external, cli)", "", "", "ka", TokenFor("claude")},
		{"another agent directly", "other/1.0", "", "", "kb", ""},
		{"magpie naming no caller", "magpie/0.1.0", "", "", "kb", ""},
		{"an agent's headers naming claude", "other/1.0", "claude", "laptop", "kb", ""},
	})
	sendTo, _, _ := ruled(t, provider.Rule{Use: "b/big", Agents: []string{"ruletester"}})
	run(sendTo, []ask{
		{"passed on for the agent the rule names", "magpie/0.1.0", "ruletester", "laptop", "kb", ""},
		{"passed on for another agent", "magpie/0.1.0", "other", "laptop", "ka", ""},
		{"the agent the rule names directly", "RuleTester/1.0", "", "", "kb", ""},
	})
}

// magpie's own ask made for a passed-on request (search, vision, the
// router) keeps that request's context, and is matched as magpie's own
// ask, as before #8885, not as the agent it was made for.
func TestRuleOwnAskForPassedOnRequest(t *testing.T) {
	for _, ua := range []string{SearchAgent, VisionAgent, RouterAgent} {
		r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
		r.Header.Set("User-Agent", ua)
		r = r.WithContext(context.WithValue(r.Context(), callerCtx{}, caller{agent: "claude", via: "laptop"}))
		if got, want := ruleAgentOf(r), agentOf(r); got != want {
			t.Errorf("%s: rules match %q, want %q", ua, got, want)
		}
	}
}

// Every protocol an agent speaks, streaming or not, goes by the rules.
func TestRuleEveryProtocol(t *testing.T) {
	s, a, b := ruled(t, provider.Rule{Use: "b/big", Tokens: 20000})
	for _, short := range []bool{true, false} {
		text := long(25000)
		want := "kb"
		if short {
			text, want = "hi", "ka"
		}
		for _, stream := range []bool{false, true} {
			st := map[bool]string{true: `,"stream":true`, false: ""}[stream]
			for _, tc := range []struct{ path, body string }{
				{"/v1/chat/completions", `{"model":"group/r"` + st + `,"messages":[{"role":"user","content":` + quote(text) + `}]}`},
				{"/v1/responses", `{"model":"group/r"` + st + `,"input":[{"role":"user","content":[{"type":"input_text","text":` + quote(text) + `}]}]}`},
				{"/v1/messages", `{"model":"group/r","max_tokens":16` + st + `,"messages":[{"role":"user","content":` + quote(text) + `}]}`},
				{map[bool]string{true: "/v1beta/models/group/r:streamGenerateContent?alt=sse", false: "/v1beta/models/group/r:generateContent"}[stream],
					`{"contents":[{"role":"user","parts":[{"text":` + quote(text) + `}]}]}`},
			} {
				name := fmt.Sprintf("%s stream=%v short=%v", tc.path, stream, short)
				na, nb := a.n(), b.n()
				rec := httptest.NewRecorder()
				req := httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body))
				req.Header.Set("x-session-id", name)
				s.Handler().ServeHTTP(rec, req)
				r := lastRoute(s)
				if rec.Code != 200 || !strings.Contains(rec.Body.String(), "from "+want) {
					t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
					continue
				}
				if r.Rule == nil || (r.Rule.N == 1) == short || r.Rule.Turn != 1 {
					t.Errorf("%s: %+v", name, r.Rule)
				}
				// magpie streams from the vendor for any agent not speaking Chat
				up := map[string]*ruleUp{"ka": a, "kb": b}[want]
				if a.n()+b.n() != na+nb+1 || up.n() == 0 || tc.path == "/v1/chat/completions" && up.calls[len(up.calls)-1] != map[bool]string{true: "stream", false: "json"}[stream] {
					t.Errorf("%s: upstream calls a %v b %v", name, a.calls, b.calls)
				}
			}
		}
	}
}

// A group without rules routes as it did: no rule in its trace, and the
// conversation kept where it was.
func TestNoRulesUnchanged(t *testing.T) {
	s, a, b := ruled(t)
	for i, body := range []string{chat("hi", nil, 0, ""), chat("hi", []string{long(30000)}, 0, ""), chat("hi", []string{long(30000)}, 1, "")} {
		code, out := postAs(t, s, "sess", body)
		if r := lastRoute(s); code != 200 || !strings.Contains(out, "from ka") || r.Rule != nil {
			t.Fatalf("%d: %d %s %+v", i, code, out, r.Rule)
		}
	}
	if a.n() != 3 || b.n() != 0 {
		t.Fatalf("a %d b %d", a.n(), b.n())
	}
	turnRules.Lock()
	defer turnRules.Unlock()
	if len(turnRules.m) != 0 {
		t.Fatalf("kept %v", turnRules.m)
	}
}

func TestRuleFirstAndOfMember(t *testing.T) {
	a, b := provider.Provider{ID: "a"}, provider.Provider{ID: "ab"}
	cs := []candidate{
		{p: a, model: "m", rest: "a"},
		{p: b, model: "m", rest: "ab"},
		{p: b, model: "x", rest: "ab#k2"},
		{p: b, model: "m", rest: "ab#k2"},
		{p: b, model: "m", rest: "ab@me"},
	}
	var pl planned
	for _, c := range cs {
		pl.order = append(pl.order, Weighed{ID: c.rest, Model: c.model})
	}
	pl.order[3].Rest = &Rest{}
	got, gp, lead := ruleFirst([]provider.Member{{Provider: b, Model: "m"}}, cs, pl, 1, nil)
	ok := lead == 0
	var ids []string
	for i, c := range got {
		ids = append(ids, c.rest+"/"+c.model)
		if gp.order[i].ID != c.rest || gp.order[i].Model != c.model {
			t.Fatalf("order out of step at %d: %+v", i, gp.order)
		}
	}
	if !ok || strings.Join(ids, " ") != "ab/m ab@me/m a/m ab#k2/x ab#k2/m" {
		t.Fatalf("%v %v", ok, ids)
	}
	// a later rule's member follows the first's, before everyone else (#112)
	got, _, lead = ruleFirst([]provider.Member{{Provider: provider.Provider{ID: "c"}, Model: "m"}, {Provider: a, Model: "m"}, {Provider: b, Model: "m"}}, cs, pl, 1, nil)
	ids = nil
	for _, c := range got {
		ids = append(ids, c.rest+"/"+c.model)
	}
	if lead != 1 || strings.Join(ids, " ") != "a/m ab/m ab@me/m ab#k2/x ab#k2/m" {
		t.Fatalf("%d %v", lead, ids)
	}
	if _, _, lead := ruleFirst([]provider.Member{{Provider: provider.Provider{ID: "c"}, Model: "m"}}, cs, pl, 1, nil); lead >= 0 {
		t.Fatal("no candidates of c")
	}
	// "a" is not "ab"'s
	if ofMember(&cs[1], provider.Member{Provider: a, Model: "m"}) {
		t.Fatal("prefix taken for the provider")
	}
}

// Claude Code puts a system message after its tool results: the turn
// still goes on.
func TestTurnInPastTrailingSystem(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		turn       int
		within     bool
	}{
		{"begins", `{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"read it"}]},{"role":"system","content":"note"}]}`, 1, false},
		{"tool round", `{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"read it"}]},{"role":"system","content":"note"},` +
			`{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Read","input":{}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"x"}]},` +
			`{"role":"system","content":[{"type":"text","text":"reminder"}]}]}`, 1, true},
		{"next turn", `{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"read it"}]},` +
			`{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Read","input":{}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"x"}]},` +
			`{"role":"assistant","content":"done"},{"role":"user","content":"more"},{"role":"system","content":"note"}]}`, 2, false},
	} {
		turn, within := turnOf(provider.Anthropic, []byte(tc.body))
		if turn != tc.turn || within != tc.within {
			t.Errorf("%s: turn %d within %v", tc.name, turn, within)
		}
	}
}

// An unlisted provider is still served through a group. Its context must
// count when a long tool turn needs the group's larger model.
func TestRuleTurnOutgrowsUnlistedMember(t *testing.T) {
	s, _, _ := ruled(t, provider.Rule{Use: "b/big", Tokens: 50000})
	p, err := provider.Find("a")
	if err != nil {
		t.Fatal(err)
	}
	p.Unlisted = true
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	if _, out := postAs(t, s, "sess", chat("hi", nil, 0, "")); !strings.Contains(out, "from ka") {
		t.Fatal(out)
	}
	body := strings.Replace(chat("hi", nil, 1, ""), `"file.txt"`, quote(long(61000)), 1)
	_, out := postAs(t, s, "sess", body)
	r := lastRoute(s)
	if !strings.Contains(out, "from kb") || !r.Rule.Grown {
		t.Fatalf("unlisted member failed to grow: %s %+v", out, r.Rule)
	}
}

// A window the user gave a member is the one a turn outgrows: the 95% is
// taken of the number the user set, not of the catalogue's. A turn that
// fitted nothing over the catalogue's window stays on the member once the
// user has raised it — the price of overstating a window, which is why the
// CLI has to say which number it is reporting.
func TestRuleTurnOutgrowsAnOverriddenWindow(t *testing.T) {
	s, _, _ := ruled(t, provider.Rule{Use: "b/big", Tokens: 50000})
	p, err := provider.Find("a")
	if err != nil {
		t.Fatal(err)
	}
	if err := provider.SetContext(*p, "small", 128000); err != nil {
		t.Fatal(err)
	}
	if _, out := postAs(t, s, "sess", chat("hi", nil, 0, "")); !strings.Contains(out, "from ka") {
		t.Fatal(out)
	}
	// a 100k turn is over the 60.8k the catalogue's own 64k window moves a
	// turn at, and under the 121.6k the 128k the user set does: it stays
	body := strings.Replace(chat("hi", nil, 1, ""), `"file.txt"`, quote(long(100000)), 1)
	if _, out := postAs(t, s, "sess", body); !strings.Contains(out, "from ka") || !lastRoute(s).Rule.Held {
		t.Fatalf("a 100k turn moved on a 128k window: %s %+v", out, lastRoute(s).Rule)
	}
	// and at 95% of the window the user did set, to b
	body = strings.Replace(chat("hi", nil, 2, ""), `"file.txt"`, quote(long(130000)), 1)
	_, out := postAs(t, s, "sess", body)
	if r := lastRoute(s); !strings.Contains(out, "from kb") || !r.Rule.Grown {
		t.Fatalf("a 130k turn stayed on a 128k window: %s %+v", out, r.Rule)
	}
}

// A turn moves a little over 95% of its model's window, not only once the
// whole window is used: 122k is past the 121.6k that 95% of the 128k a
// user set is, and under the 128k itself. A turn that only moved at the
// window's own end would carry a sixth of a window past it first.
func TestRuleTurnOutgrowsNinetyFivePercentOfAnOverriddenWindow(t *testing.T) {
	s, _, _ := ruled(t, provider.Rule{Use: "b/big", Tokens: 50000})
	p, err := provider.Find("a")
	if err != nil {
		t.Fatal(err)
	}
	if err := provider.SetContext(*p, "small", 128000); err != nil {
		t.Fatal(err)
	}
	if _, out := postAs(t, s, "sess", chat("hi", nil, 0, "")); !strings.Contains(out, "from ka") {
		t.Fatal(out)
	}
	// a 121k turn is under the 121.6k 95% of the window the user did set
	// is: it stays
	body := strings.Replace(chat("hi", nil, 1, ""), `"file.txt"`, quote(long(121000)), 1)
	if _, out := postAs(t, s, "sess", body); !strings.Contains(out, "from ka") || !lastRoute(s).Rule.Held {
		t.Fatalf("a 121k turn moved on a 128k window: %s %+v", out, lastRoute(s).Rule)
	}
	// and at 122k, over the 95% though under the window: to b
	body = strings.Replace(chat("hi", nil, 2, ""), `"file.txt"`, quote(long(122000)), 1)
	_, out := postAs(t, s, "sess", body)
	if r := lastRoute(s); !strings.Contains(out, "from kb") || !r.Rule.Grown {
		t.Fatalf("a 122k turn stayed on a 128k window: %s %+v", out, r.Rule)
	}
}

// An unlisted text-only member is passed over for an image as well.
func TestRuleImagesUnlistedMember(t *testing.T) {
	img := `{"model":"group/r","messages":[{"role":"user","content":[{"type":"text","text":"look"},{"type":"image_url","image_url":{"url":"data:image/png;base64,aGVsbG8="}}]}]}`
	s, a, b := ruled(t)
	noVision(t)
	p, err := provider.Find("a")
	if err != nil {
		t.Fatal(err)
	}
	p.Unlisted = true
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	if code, out := postAs(t, s, "x", img); code != 200 || a.n() != 0 || b.n() != 1 {
		t.Fatalf("%d %s, a %d b %d", code, out, a.n(), b.n())
	}
}

// A vision rule cannot fall back to a text-only member with the image still
// attached when the vision provider fails.
func TestImageRuleDoesNotLeakImageToTextOnlyFallback(t *testing.T) {
	s, a, b := ruled(t, provider.Rule{Use: "b/big", Images: true})
	noVision(t)
	b.mu.Lock()
	b.fail = 503
	b.mu.Unlock()
	img := `{"model":"group/r","messages":[{"role":"user","content":[{"type":"text","text":"look"},{"type":"image_url","image_url":{"url":"data:image/png;base64,aGVsbG8="}}]}]}`
	code, _ := postAs(t, s, "image-fallback", img)
	if code != 503 {
		t.Fatalf("vision provider failed with status %d, want 503", code)
	}
	if a.n() != 0 {
		t.Fatalf("image was sent to text-only fallback %d times", a.n())
	}
}

// With the vision member down, nothing is left to describe the image: the
// text-only fallback isn't sent it, or a turn without it.
func TestImageRuleFallbackCantHaveTheImageDescribedByTheFailedMember(t *testing.T) {
	s, a, b := ruled(t, provider.Rule{Use: "b/big", Images: true})
	b.mu.Lock()
	b.fail = 503
	b.mu.Unlock()
	img := `{"model":"group/r","messages":[{"role":"user","content":[{"type":"text","text":"look"},{"type":"image_url","image_url":{"url":"data:image/png;base64,aGVsbG8="}}]}]}`
	code, out := postAs(t, s, "image-fallback", img)
	if code != 502 || !strings.Contains(out, "couldn't describe the image") || a.n() != 0 {
		t.Fatalf("%d %s, a %d", code, out, a.n())
	}
}

// When the vision member of a rule for images fails, a text-only member
// answers a turn whose image is in an earlier message, without the image.
func TestImageRuleFallbackOmitsOlderImages(t *testing.T) {
	s, a, b := ruled(t, provider.Rule{Use: "b/big", Images: true})
	b.mu.Lock()
	b.fail = 503
	b.mu.Unlock()
	body := `{"model":"group/r","messages":[{"role":"user","content":[{"type":"text","text":"look"},{"type":"image_url","image_url":{"url":"data:image/png;base64,aGVsbG8="}}]},` +
		`{"role":"assistant","content":"a cat"},{"role":"user","content":"and its name?"}]}`
	code, out := postAs(t, s, "older-image", body)
	if code != 200 || !strings.Contains(out, "from ka") || b.n() == 0 {
		t.Fatalf("%d %s, b %d", code, out, b.n())
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.seen != 0 {
		t.Fatalf("the text-only member was sent the image %d times", a.seen)
	}
}

// A group may have two of its models on one account (Opus and Sonnet on
// one Claude sign-in): the turn a rule sent to one stays on that one for
// its tool rounds, not on the account's first member.
func TestRuleTurnHoldsItsModelOnASharedAccount(t *testing.T) {
	fresh(t)
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Model string `json:"model"`
		}
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &q)
		mu.Lock()
		got = append(got, q.Model)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"x","choices":[{"index":0,"message":{"role":"assistant","content":"from `+q.Model+`"},"finish_reason":"stop"}],`+
			`"usage":{"prompt_tokens":3000,"completion_tokens":5,"prompt_tokens_details":{"cached_tokens":2500}}}`)
	}))
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "c", Name: "C", Key: "kc", Models: []string{"small", "big"}, Chat: srv.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{Name: "R", Members: []string{"c/small", "c/big"}, Routing: provider.Ordered,
		Rules: []provider.Rule{{Use: "c/big", Tokens: 20000}}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	if code, out := postAs(t, s, "sess", chat("hello", nil, 0, "")); code != 200 || !strings.Contains(out, "from small") {
		t.Fatalf("turn 1: %d %s", code, out)
	}
	if code, out := postAs(t, s, "sess", chat("hello", []string{long(25000)}, 0, "")); code != 200 || !strings.Contains(out, "from big") {
		t.Fatalf("turn 2: %d %s", code, out)
	}
	for n := 1; n <= 2; n++ {
		code, out := postAs(t, s, "sess", chat("hello", []string{long(25000)}, n, ""))
		if r := lastRoute(s); code != 200 || !strings.Contains(out, "from big") || !r.Rule.Held || !r.Affinity.Kept {
			t.Fatalf("turn 2 round %d: %d %s %+v %+v", n, code, out, r.Rule, r.Affinity)
		}
	}
	if strings.Join(got, ",") != "small,big,big,big" {
		t.Fatalf("asked %v", got)
	}
}

// #112: two rules for images, the first's member out of quota. The
// request fails over to the second rule's member, not to the group's
// text-only first; and once the first rests, the second's goes first.
func TestRuleFailsOverToTheNextRule(t *testing.T) {
	_, a, b := ruled(t)
	noVision(t)
	c := &ruleUp{key: "kc"}
	srv := httptest.NewServer(c)
	t.Cleanup(srv.Close)
	yes := true
	if err := provider.Save(provider.Provider{ID: "c", Name: "C", Key: "kc", Models: []string{"flash"}, Chat: srv.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("c", srv.URL+"/v1", []catalog.Model{{ID: "flash", Context: 128000, Images: true, ImageInput: &yes}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SaveGroup(provider.Group{ID: "r", Name: "R", Members: []string{"a/small", "b/big", "c/flash"}, Routing: provider.Ordered,
		Rules: []provider.Rule{{Use: "b/big", Images: true}, {Use: "c/flash", Images: true}}}); err != nil {
		t.Fatal(err)
	}
	s := New()
	b.mu.Lock()
	b.fail = 429
	b.mu.Unlock()
	// the image is an earlier message's, as in a turn's tool rounds: the
	// text-only member could take the request, the image left out
	img := `{"model":"group/r","messages":[{"role":"user","content":[{"type":"text","text":"look"},{"type":"image_url","image_url":{"url":"data:image/png;base64,aGVsbG8="}}]},` +
		`{"role":"assistant","content":"a cat"},{"role":"user","content":"and its name?"}]}`
	code, out := postAs(t, s, "one", img)
	r := lastRoute(s)
	if code != 200 || !strings.Contains(out, "from kc") || r.Rule.N != 1 || !slices.Equal(r.Rule.Then, []string{"c/flash"}) {
		t.Fatalf("%d %s %+v", code, out, r.Rule)
	}
	code, out = postAs(t, s, "two", strings.Replace(img, "look", "again", 1))
	r = lastRoute(s)
	if code != 200 || !strings.Contains(out, "from kc") || !r.Rule.Unready || r.Rule.Instead != "c/flash" {
		t.Fatalf("resting: %d %s %+v", code, out, r.Rule)
	}
	if a.n() != 0 || b.n() != 1 || c.n() != 2 {
		t.Fatalf("a %d b %d c %d", a.n(), b.n(), c.n())
	}
}
