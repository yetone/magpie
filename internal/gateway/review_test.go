package gateway

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/provider"
)

// reviewUp is a group member's vendor: it answers a turn with its words,
// or a tool call, and a review with its verdict.
type reviewUp struct {
	mu      sync.Mutex
	key     string
	verdict string // what it says when asked to review
	failAsk int    // the status it answers a review with, 0 for none
	tool    bool   // it answers a turn with a tool call
	gate    chan struct{}
	answers int
	asks    []string // the reviews it was asked, whole
}

func (u *reviewUp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	asked := strings.Contains(string(b), "Before the assistant's last answer") || strings.Contains(string(b), "The assistant has taken many steps")
	stream := strings.Contains(string(b), `"stream":true`)
	u.mu.Lock()
	if asked {
		u.asks = append(u.asks, string(b))
	} else {
		u.answers++
	}
	verdict, failAsk, tool, gate := u.verdict, u.failAsk, u.tool, u.gate
	u.mu.Unlock()
	if asked && failAsk != 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(failAsk)
		io.WriteString(w, `{"error":{"message":"down"}}`)
		return
	}
	said := "from " + u.key
	if asked {
		said = verdict
	}
	if !stream {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"id":"x","choices":[{"index":0,"message":{"role":"assistant","content":`+quote(said)+`},"finish_reason":"stop"}],"usage":{"prompt_tokens":30,"completion_tokens":5}}`)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	fl := w.(http.Flusher)
	if tool && !asked {
		io.WriteString(w, sse(`data: {"id":"x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":null,"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"ls","arguments":""}}]}}]}`))
		fl.Flush()
		if gate != nil {
			select {
			case <-gate:
			case <-r.Context().Done():
				return
			}
		}
		io.WriteString(w, sse(
			`data: {"id":"x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{}"}}]}}]}`,
			`data: {"id":"x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
			`data: [DONE]`,
		))
		return
	}
	io.WriteString(w, sse(
		`data: {"id":"x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":`+quote(said)+`}}]}`,
		`data: {"id":"x","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		`data: [DONE]`,
	))
}

func (u *reviewUp) counts() (answers, asks int) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.answers, len(u.asks)
}

// reviewGroup is a group of a weak member, a, first and a strong one, b, that
// reviews a's answers.
func reviewGroup(t *testing.T) (*Server, *reviewUp, *reviewUp) {
	t.Helper()
	fresh(t)
	reviewedTurns.Lock()
	reviewedTurns.m = map[string]reviewedTurn{}
	reviewedTurns.Unlock()
	a, b := &reviewUp{key: "ka"}, &reviewUp{key: "kb", verdict: "APPROVE"}
	for _, x := range []struct {
		id, model string
		up        *reviewUp
	}{{"a", "small", a}, {"b", "big", b}} {
		srv := httptest.NewServer(x.up)
		t.Cleanup(srv.Close)
		if err := provider.Save(provider.Provider{ID: x.id, Name: strings.ToUpper(x.id), Key: "k" + x.id, Models: []string{x.model}, Chat: srv.URL + "/v1"}); err != nil {
			t.Fatal(err)
		}
		if err := catalog.SaveLive(x.id, srv.URL+"/v1", []catalog.Model{{ID: x.model, Context: 64000}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := provider.SaveGroup(provider.Group{Name: "R", Members: []string{"a/small", "b/big"}, Routing: provider.Ordered, Review: "b/big"}); err != nil {
		t.Fatal(err)
	}
	if g, _, _ := provider.FindGroup("group/r"); g.Review != "b/big" {
		t.Fatalf("review kept as %q", g.Review)
	}
	return New(), a, b
}

// groupRoute is the last route of a request to the group, past the
// reviews magpie asked for it.
func groupRoute(t *testing.T, s *Server) Route {
	t.Helper()
	s.trace.mu.Lock()
	defer s.trace.mu.Unlock()
	for i := len(s.trace.routes) - 1; i >= 0; i-- {
		if s.trace.routes[i].Model == "group/r" {
			return *s.trace.routes[i]
		}
	}
	t.Fatal("no route to the group")
	return Route{}
}

// A weak member's answer is read by the group's reviewer before the agent
// has it, with the conversation; approved, it goes as it was, whole or
// streamed.
func TestReviewApprovedGoesOn(t *testing.T) {
	s, a, b := reviewGroup(t)
	for i, extra := range []string{"", `,"stream":true`} {
		code, out := postAs(t, s, fmt.Sprintf("s%d", i), chat("what is 2+2", nil, reviewLeast, extra))
		if code != 200 || !strings.Contains(out, "from ka") {
			t.Fatalf("%q: %d %s", extra, code, out)
		}
		r := groupRoute(t, s)
		if len(r.Tries) != 1 || r.Tries[0].Reviewed != "approved" {
			t.Fatalf("%q: %+v", extra, r.Tries)
		}
	}
	if answers, asks := b.counts(); answers != 0 || asks != 2 {
		t.Fatalf("reviewer answered %d, reviewed %d", answers, asks)
	}
	ask := b.asks[0]
	if !strings.Contains(ask, "what is 2+2") || !strings.Contains(ask, "from ka") || !strings.Contains(ask, `"model":"big"`) {
		t.Fatalf("the review asked: %s", ask)
	}
	for _, name := range []string{"magpie", "Magpie"} {
		if strings.Contains(ask[strings.Index(ask, "Before the assistant"):], name) {
			t.Fatalf("the ask names %s: %s", name, ask)
		}
	}
	if answers, _ := a.counts(); answers != 2 {
		t.Fatalf("a answered %d", answers)
	}
}

// An answer the reviewer sends back is answered by the reviewer instead,
// nobody rested; the rest of that turn goes to the reviewer first, and
// the next turn begins on the group's order again.
func TestReviewRedoGoesToTheReviewer(t *testing.T) {
	s, a, b := reviewGroup(t)
	// a third member between them: the reviewer answers before it
	c := &reviewUp{key: "kc"}
	srv := httptest.NewServer(c)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "c", Name: "C", Key: "kc", Models: []string{"mid"}, Chat: srv.URL + "/v1"}); err != nil {
		t.Fatal(err)
	}
	if err := catalog.SaveLive("c", srv.URL+"/v1", []catalog.Model{{ID: "mid", Context: 64000}}); err != nil {
		t.Fatal(err)
	}
	g, _, _ := provider.FindGroup("group/r")
	// and no affinity, which would keep the turn where it was answered
	// anyway
	g.Members, g.Affinity = []string{"a/small", "c/mid", "b/big"}, provider.AffinityOff
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	b.verdict = "**REDO:** the answer says 5."
	code, out := postAs(t, s, "s1", chat("what is 2+2", nil, reviewLeast, `,"stream":true`))
	if code != 200 || !strings.Contains(out, "from kb") || strings.Contains(out, "from ka") {
		t.Fatalf("%d %s", code, out)
	}
	r := groupRoute(t, s)
	if len(r.Tries) != 2 || r.Tries[0].Reviewed != "redo" || !strings.Contains(r.Tries[0].Error, reviewRedo+": the answer says 5.") ||
		r.Tries[0].Fail != failOther || r.Tries[0].Rest != nil || r.Tries[1].Reviewed != "" {
		t.Fatalf("%+v", r.Tries)
	}
	if answers, asks := b.counts(); answers != 1 || asks != 1 {
		t.Fatalf("reviewer answered %d, reviewed %d", answers, asks)
	}
	// the turn's tool round: the reviewer first, nothing reviewed
	if code, out := postAs(t, s, "s1", chat("what is 2+2", nil, reviewLeast+1, "")); code != 200 || !strings.Contains(out, "from kb") {
		t.Fatalf("tool round: %d %s", code, out)
	}
	if answers, _ := a.counts(); answers != 1 {
		t.Fatalf("a asked again within the turn: %d", answers)
	}
	if answers, asks := c.counts(); answers != 0 || asks != 0 {
		t.Fatalf("c answered %d, reviewed %d", answers, asks)
	}
	// another conversation isn't moved
	b.verdict = "APPROVE"
	if code, out := postAs(t, s, "s2", chat("what is 3+3", nil, 0, "")); code != 200 || !strings.Contains(out, "from ka") {
		t.Fatalf("another conversation: %d %s", code, out)
	}
	// the next turn is the group's order again
	if code, out := postAs(t, s, "s1", chat("what is 2+2", []string{"and 3+3?"}, reviewLeast, "")); code != 200 || !strings.Contains(out, "from ka") {
		t.Fatalf("next turn: %d %s", code, out)
	}
	if r := groupRoute(t, s); r.Tries[0].Reviewed != "approved" {
		t.Fatalf("next turn: %+v", r.Tries)
	}
}

// A reply that calls a tool isn't held for review: its first call reaches
// the agent while the vendor is still sending, and nobody is asked.
func TestReviewLetsToolCallsGo(t *testing.T) {
	s, a, b := reviewGroup(t)
	a.tool, a.gate = true, make(chan struct{})
	released := false
	release := func() {
		if !released {
			released = true
			close(a.gate)
		}
	}
	t.Cleanup(release)
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	req, _ := http.NewRequest("POST", srv.URL+"/v1/chat/completions", strings.NewReader(chat("list the files", nil, reviewLeast, `,"stream":true`)))
	req.Header.Set("x-session-id", "s1")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	first := make(chan string, 1)
	go func() {
		rd := bufio.NewReader(res.Body)
		for {
			ln, err := rd.ReadString('\n')
			// past the keepalives a held reply is sent while it waits
			if err != nil || strings.HasPrefix(ln, "data:") {
				first <- ln
				return
			}
		}
	}()
	select {
	case ln := <-first:
		if !strings.Contains(ln, "tool_calls") {
			t.Fatalf("first line: %q", ln)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the tool call was held for review")
	}
	release()
	io.Copy(io.Discard, res.Body)
	if _, asks := b.counts(); asks != 0 {
		t.Fatalf("reviewed %d", asks)
	}
	if r := groupRoute(t, s); len(r.Tries) != 1 || r.Tries[0].Reviewed != "" {
		t.Fatalf("%+v", r.Tries)
	}
}

// A reviewer that can't be asked lets the answer go as it was.
func TestReviewFailsOpen(t *testing.T) {
	s, a, b := reviewGroup(t)
	b.failAsk = http.StatusBadRequest
	if code, out := postAs(t, s, "s1", chat("what is 2+2", nil, reviewLeast, "")); code != 200 || !strings.Contains(out, "from ka") {
		t.Fatalf("%d %s", code, out)
	}
	if r := groupRoute(t, s); len(r.Tries) != 1 || r.Tries[0].Reviewed != "unreviewed" {
		t.Fatalf("%+v", r.Tries)
	}
	if answers, asks := b.counts(); answers != 0 || asks == 0 {
		t.Fatalf("reviewer answered %d, reviewed %d", answers, asks)
	}
	if answers, _ := a.counts(); answers != 1 {
		t.Fatalf("a answered %d", answers)
	}
}

// The reviewer's own answers, and a group with no reviewer, aren't held.
func TestReviewOnlyOthersAnswers(t *testing.T) {
	s, a, b := reviewGroup(t)
	g, _, _ := provider.FindGroup("group/r")
	g.Members = []string{"b/big", "a/small"}
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	if code, out := postAs(t, s, "s1", chat("what is 2+2", nil, reviewLeast, "")); code != 200 || !strings.Contains(out, "from kb") {
		t.Fatalf("%d %s", code, out)
	}
	g.Members, g.Review = []string{"a/small", "b/big"}, ""
	if err := provider.SaveGroup(g); err != nil {
		t.Fatal(err)
	}
	if code, out := postAs(t, s, "s2", chat("what is 2+2", nil, reviewLeast, "")); code != 200 || !strings.Contains(out, "from ka") {
		t.Fatalf("%d %s", code, out)
	}
	if _, asks := b.counts(); asks != 0 {
		t.Fatalf("reviewed %d", asks)
	}
	if answers, _ := a.counts(); answers != 1 {
		t.Fatalf("a answered %d", answers)
	}
}

func TestReviewVerdict(t *testing.T) {
	for said, want := range map[string]string{
		"APPROVE":                      "",
		"Approve.":                     "",
		"":                             "",
		"looks fine":                   "",
		"REDO: misses the second part": "misses the second part",
		"**REDO** — wrong file":        "wrong file",
		"\n\n> redo: 4, not 5":         "4, not 5",
		"REDO":                         "no reason given",
		"REDO：答案错了":                    "答案错了",
	} {
		redo, why := reviewVerdict(said)
		if redo != (want != "") || why != want {
			t.Errorf("%q: %v %q, want %q", said, redo, why, want)
		}
	}
}

func TestCallBegins(t *testing.T) {
	for ev, want := range map[string]bool{
		`event: content_block_start` + "\n" + `data: {"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"t","name":"Read","input":{}}}`:   true,
		`event: content_block_start` + "\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"server_tool_use","id":"t","name":"web_search"}}`: false,
		`event: content_block_start` + "\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":"call the tool"}}`:                  false,
		`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"c","function":{"name":"ls"}}]}}]}`:                                                       true,
		`data: {"choices":[{"index":0,"delta":{"content":"no tool_calls here"}}]}`:                                                                                     false,
		`event: response.output_item.added` + "\n" + `data: {"type":"response.output_item.added","item":{"type":"function_call","name":"shell"}}`:                      true,
		`event: response.output_item.added` + "\n" + `data: {"type":"response.output_item.added","item":{"type":"custom_tool_call","name":"apply_patch"}}`:             true,
		`event: response.output_item.added` + "\n" + `data: {"type":"response.output_item.added","item":{"type":"web_search_call"}}`:                                   false,
		`event: response.output_item.added` + "\n" + `data: {"type":"response.output_item.added","item":{"type":"message"}}`:                                           false,
	} {
		if got := callBegins([]byte(ev + "\n\n")); got != want {
			t.Errorf("%s: %v", ev, got)
		}
	}
}

// The answer read back from a held reply in each protocol the review
// reads; none for a tool call or a cut stream.
func TestFinalAnswer(t *testing.T) {
	for _, c := range []struct {
		proto provider.Protocol
		held  string
		want  string
		ok    bool
	}{
		{provider.Chat, `{"choices":[{"message":{"role":"assistant","content":"four"},"finish_reason":"stop"}]}`, "four", true},
		{provider.Chat, `{"choices":[{"message":{"role":"assistant","content":null,"tool_calls":[{"id":"c","type":"function","function":{"name":"ls","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`, "", false},
		{provider.Anthropic, `{"type":"message","role":"assistant","content":[{"type":"thinking","thinking":"hm"},{"type":"text","text":"four"}],"stop_reason":"end_turn"}`, "four", true},
		{provider.Anthropic, `{"type":"message","role":"assistant","content":[{"type":"text","text":"let me look"},{"type":"tool_use","id":"t","name":"Read","input":{}}],"stop_reason":"tool_use"}`, "", false},
		{provider.Responses, `{"object":"response","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"four"}]}]}`, "four", true},
		{provider.Responses, `{"object":"response","status":"completed","output":[{"type":"function_call","call_id":"c","name":"shell","arguments":"{}"}]}`, "", false},
		{provider.Chat, sse(`data: {"choices":[{"index":0,"delta":{"content":"fo"}}]}`), "", false}, // cut: no end
	} {
		got, ok := finalAnswer(c.proto, []byte(c.held))
		if got != c.want || ok != c.ok {
			t.Errorf("%s %s: %q %v", c.proto, c.held, got, ok)
		}
	}
}

func TestReviewerFirst(t *testing.T) {
	cs := []candidate{{member: "a/x"}, {member: "b/y"}, {member: "c/z"}, {member: "b/y"}}
	names := func(cs []candidate) string {
		var n []string
		for _, c := range cs {
			n = append(n, c.member)
		}
		return strings.Join(n, " ")
	}
	if got := names(reviewerFirst(cs, 1, "b/y")); got != "a/x b/y b/y c/z" {
		t.Fatal(got)
	}
	if got := names(reviewerFirst(cs, 0, "c/z")); got != "c/z a/x b/y b/y" {
		t.Fatal(got)
	}
	if !reviewsAfter(cs, 0, "b/y") || reviewsAfter(cs, 1, "b/y") || !reviewsAfter(cs, 2, "b/y") || reviewsAfter(cs, 3, "c/z") || reviewsAfter(cs, 0, "") {
		t.Fatal("reviewsAfter")
	}
	if reviews(provider.Gemini) || !reviews(provider.Responses) {
		t.Fatal("reviews")
	}
}

// Only a turn of work is reviewed: an answer after fewer than reviewLeast
// tool results in its turn goes as it comes, streamed, and results of an
// earlier turn don't count.
func TestReviewOnlyTurnsOfWork(t *testing.T) {
	s, _, b := reviewGroup(t)
	for i, body := range []string{
		chat("what is 2+2", nil, 0, `,"stream":true`),
		chat("what is 2+2", nil, reviewLeast-1, `,"stream":true`),
		// five results, all before the user's latest words
		strings.TrimSuffix(chat("what is 2+2", nil, 5, ""), "]}") + `,{"role":"assistant","content":"done"},{"role":"user","content":"thanks"}]}`,
	} {
		code, out := postAs(t, s, fmt.Sprintf("s%d", i), body)
		if code != 200 || !strings.Contains(out, "from ka") {
			t.Fatalf("%d: %d %s", i, code, out)
		}
		if r := groupRoute(t, s); len(r.Tries) != 1 || r.Tries[0].Reviewed != "" {
			t.Fatalf("%d: %+v", i, r.Tries)
		}
	}
	if _, asks := b.counts(); asks != 0 {
		t.Fatalf("reviewed %d", asks)
	}
	if code, _ := postAs(t, s, "s9", chat("what is 2+2", nil, reviewLeast, "")); code != 200 || groupRoute(t, s).Tries[0].Reviewed != "approved" {
		t.Fatalf("a turn of work: %d %+v", code, groupRoute(t, s).Tries)
	}
}

// A turn is reviewed once: its next answer goes unreviewed. A review that
// failed isn't counted, and the next turn is reviewed again.
func TestReviewOnceATurn(t *testing.T) {
	s, _, b := reviewGroup(t)
	b.failAsk = http.StatusBadRequest
	post := func(body, want string) {
		t.Helper()
		if code, out := postAs(t, s, "s1", body); code != 200 || !strings.Contains(out, "from ka") {
			t.Fatalf("%d %s", code, out)
		}
		if got := groupRoute(t, s).Tries[0].Reviewed; got != want {
			t.Fatalf("reviewed %q, want %q", got, want)
		}
	}
	post(chat("fix the bug", nil, reviewLeast, ""), "unreviewed")
	b.failAsk = 0
	post(chat("fix the bug", nil, reviewLeast+1, ""), "approved")
	post(chat("fix the bug", nil, reviewLeast+2, ""), "")
	if _, asks := b.counts(); asks != 2 {
		t.Fatalf("reviewed %d", asks)
	}
	post(chat("fix the bug", []string{"and the other one"}, reviewLeast, ""), "approved")
}

// A conversation past what the reviewer is shown is cut in the middle:
// the task and the latest work are kept, every result kept has its call,
// and the answer and the ask are there whatever they take.
func TestReviewCut(t *testing.T) {
	q := &Request{System: "be brief", Messages: []Message{
		{Role: "user", Parts: []Part{{Kind: Text, Text: "<env>linux</env>"}}},
		// room past its end: a cut must not write into the agent's own parts
		{Role: "user", Parts: append(make([]Part, 0, 4), Part{Kind: Text, Text: "THE TASK: fix the parser"})},
	}}
	for i := range 40 {
		id := fmt.Sprintf("c%d", i)
		q.Messages = append(q.Messages,
			Message{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: id, Name: "read", Args: []byte(`{"path":"` + long(i%4*150) + `"}`)}}},
			Message{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: id, Text: fmt.Sprintf("result %d ", i) + long(500+i%3*700)}}})
	}
	if c := reviewFor(q, "done", 1<<20); len(c.Messages) != len(q.Messages)+2 {
		t.Fatalf("cut a conversation that fits: %d messages", len(c.Messages))
	}
	text := func(m Message) string {
		var b strings.Builder
		for _, p := range m.Parts {
			b.WriteString(p.Text)
		}
		return b.String()
	}
	// every room, so a cut lands next to a call and next to a result
	for most := 6000; most <= 14000; most += 250 {
		c := reviewFor(q, "done", most)
		if n := estimate(c); n > most {
			t.Fatalf("%d: %d tokens", most, n)
		}
		ms := c.Messages
		if text(ms[0]) != "<env>linux</env>" || !strings.HasPrefix(text(ms[1]), "THE TASK") || !strings.HasSuffix(text(ms[1]), reviewCutNote) || ms[2].Role != "assistant" {
			t.Fatalf("%d: head %q %q %s", most, text(ms[0]), text(ms[1]), ms[2].Role)
		}
		if !strings.Contains(text(ms[len(ms)-3]), "result 39 ") || text(ms[len(ms)-2]) != "done" || !strings.Contains(text(ms[len(ms)-1]), "Before the assistant's last answer") {
			t.Fatalf("%d: tail %q", most, text(ms[len(ms)-2]))
		}
		if len(ms) < 6 || len(ms) > 40 {
			t.Fatalf("%d: %d messages kept", most, len(ms))
		}
		calls := map[string]bool{}
		for _, m := range ms {
			for _, p := range m.Parts {
				switch p.Kind {
				case ToolCall:
					calls[p.ID] = true
				case ToolResult:
					if !calls[p.CallID] {
						t.Fatalf("%d: result %s kept without its call", most, p.CallID)
					}
				}
			}
		}
	}
	if c := reviewCut(q, 8000, true); c == q || !strings.HasSuffix(text(c.Messages[1]), reviewCutNote) {
		t.Fatal("not cut")
	}
	if ps := q.Messages[1].Parts; len(ps) != 1 || ps[:2][1].Text != "" {
		t.Fatal("the agent's request was changed")
	}
	// an answer too long for the room is kept, and nothing else is cut
	if c := reviewFor(q, long(20000), 10000); text(c.Messages[len(c.Messages)-2]) != long(20000) || !strings.Contains(text(c.Messages[1]), reviewCutNote) {
		t.Fatal("a long answer")
	}
}

// The reviewer is shown reviewMost tokens at most, less when its
// candidates' least window is known.
func TestReviewRoom(t *testing.T) {
	reviewGroup(t) // a and b, of 64000 tokens each
	pb, err := provider.Find("b")
	if err != nil {
		t.Fatal(err)
	}
	pa, _ := provider.Find("a")
	cs := []candidate{{member: "a/small", p: *pa, model: "small"}, {member: "b/big", p: *pb, model: "big"}}
	if got := reviewRoom(cs, "b/big"); got != 64000*6/10-reviewMaxTokens {
		t.Fatalf("room %d", got)
	}
	if got := reviewRoom(cs[:1], "b/big"); got != reviewMost {
		t.Fatalf("unknown window: %d", got)
	}
}

// work is a conversation of first and steps tool calls since, each its
// own: the same call again and again is a loop magpie stops itself.
func work(first string, steps int, extra string) string {
	ms := []string{`{"role":"user","content":` + quote(first) + `}`}
	for i := range steps {
		id := fmt.Sprintf("c%d", i)
		ms = append(ms, `{"role":"assistant","content":null,"tool_calls":[{"id":"`+id+`","type":"function","function":{"name":"read","arguments":`+quote(fmt.Sprintf(`{"path":"f%d.go"}`, i))+`}}]}`,
			`{"role":"tool","tool_call_id":"`+id+`","content":`+quote(fmt.Sprintf("file %d", i))+`}`)
	}
	return `{"model":"group/r"` + extra + `,"messages":[` + strings.Join(ms, ",") + `]}`
}

// A turn of many steps is checked once for a stall: its next reply is held
// whole, tool calls and all, and the reviewer reads it as the next step.
// Approved, the step goes as it was; the turn's next steps stream again,
// and its answer is still reviewed.
func TestReviewStallChecksTheStep(t *testing.T) {
	s, a, b := reviewGroup(t)
	a.tool = true
	code, out := postAs(t, s, "s1", work("fix the parser", reviewStall, `,"stream":true`))
	if code != 200 || !strings.Contains(out, "tool_calls") || !strings.Contains(out, `"arguments":"{}"`) {
		t.Fatalf("%d %s", code, out)
	}
	if r := groupRoute(t, s); len(r.Tries) != 1 || r.Tries[0].Reviewed != "approved" {
		t.Fatalf("%+v", r.Tries)
	}
	if _, asks := b.counts(); asks != 1 {
		t.Fatalf("reviewed %d", asks)
	}
	ask := b.asks[0]
	at := strings.Index(ask, "The assistant has taken many steps")
	if at < 0 || !strings.Contains(ask, "[calls ls: {}]") || !strings.Contains(ask, "fix the parser") {
		t.Fatalf("the stall check asked: %s", ask)
	}
	for _, name := range []string{"magpie", "Magpie"} {
		if strings.Contains(ask[at:], name) {
			t.Fatalf("the ask names %s: %s", name, ask[at:])
		}
	}
	// checked once: the turn's next step goes as it comes
	if code, out := postAs(t, s, "s1", work("fix the parser", reviewStall+1, `,"stream":true`)); code != 200 || !strings.Contains(out, "tool_calls") {
		t.Fatalf("next step: %d %s", code, out)
	}
	if r := groupRoute(t, s); r.Tries[0].Reviewed != "" {
		t.Fatalf("next step: %+v", r.Tries)
	}
	// and the turn's answer is reviewed as any
	a.tool = false
	if code, out := postAs(t, s, "s1", work("fix the parser", reviewStall+2, "")); code != 200 || !strings.Contains(out, "from ka") {
		t.Fatalf("answer: %d %s", code, out)
	}
	if r := groupRoute(t, s); r.Tries[0].Reviewed != "approved" {
		t.Fatalf("answer: %+v", r.Tries)
	}
	if _, asks := b.counts(); asks != 2 || !strings.Contains(b.asks[1], "Before the assistant's last answer") {
		t.Fatalf("reviewed %d", asks)
	}
	// a turn short of reviewStall steps isn't checked
	a.tool = true
	if code, _ := postAs(t, s, "s2", work("fix the lexer", reviewStall-1, `,"stream":true`)); code != 200 || groupRoute(t, s).Tries[0].Reviewed != "" {
		t.Fatalf("a short turn: %+v", groupRoute(t, s).Tries)
	}
}

// A step the reviewer finds stuck is taken by the reviewer instead, nobody
// rested, and the rest of the turn goes to it first.
func TestReviewStallRedo(t *testing.T) {
	s, a, b := reviewGroup(t)
	a.tool = true
	b.verdict = "REDO: it lists the same folder again and again."
	code, out := postAs(t, s, "s1", work("fix the parser", reviewStall, `,"stream":true`))
	if code != 200 || !strings.Contains(out, "from kb") || strings.Contains(out, "tool_calls") {
		t.Fatalf("%d %s", code, out)
	}
	r := groupRoute(t, s)
	if len(r.Tries) != 2 || r.Tries[0].Reviewed != "redo" || !strings.Contains(r.Tries[0].Error, reviewStuck+": it lists the same folder") ||
		r.Tries[0].Fail != failOther || r.Tries[0].Rest != nil {
		t.Fatalf("%+v", r.Tries)
	}
	if code, out := postAs(t, s, "s1", work("fix the parser", reviewStall+1, "")); code != 200 || !strings.Contains(out, "from kb") {
		t.Fatalf("next step: %d %s", code, out)
	}
	if answers, _ := a.counts(); answers != 1 {
		t.Fatalf("a asked again within the turn: %d", answers)
	}
}

// A conversation the agent compacted counts its turns afresh: a turn of
// the number of one reviewed before, begun with other words, is another
// turn, and is reviewed.
func TestReviewTurnAfterCompaction(t *testing.T) {
	s, _, b := reviewGroup(t)
	if code, _ := postAs(t, s, "s1", chat("fix the bug", []string{"and the other one"}, reviewLeast, "")); code != 200 || groupRoute(t, s).Tries[0].Reviewed != "approved" {
		t.Fatalf("%+v", groupRoute(t, s).Tries)
	}
	// the same turn, a step on: reviewed already
	if code, _ := postAs(t, s, "s1", chat("fix the bug", []string{"and the other one"}, reviewLeast+1, "")); code != 200 || groupRoute(t, s).Tries[0].Reviewed != "" {
		t.Fatalf("the same turn: %+v", groupRoute(t, s).Tries)
	}
	// compacted: its second turn is now another one
	if code, _ := postAs(t, s, "s1", chat("fix the bug", []string{"now write the docs"}, reviewLeast, "")); code != 200 || groupRoute(t, s).Tries[0].Reviewed != "approved" {
		t.Fatalf("after compaction: %+v", groupRoute(t, s).Tries)
	}
	if _, asks := b.counts(); asks != 2 {
		t.Fatalf("reviewed %d", asks)
	}
}

// One part too big for the reviewer, beside the answer, is cut in its
// middle: the rest of the conversation keeps its room, the answer and the
// ask are whole, and the agent's request is left as it was.
func TestReviewCutsAHugePart(t *testing.T) {
	big := "HEAD " + long(30000) + " TAIL"
	args := `{"path":"a.go","content":"` + long(30000) + `"}`
	q := &Request{Messages: []Message{
		{Role: "user", Parts: []Part{{Kind: Text, Text: "THE TASK: fix the parser"}}},
		{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: "w", Name: "write", Args: []byte(args)}}},
		{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: "w", Text: "ok"}}},
		{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: "r", Name: "read", Args: []byte(`{"path":"a.go"}`)}}},
		{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: "r", Text: big}}},
	}}
	const most = 10000
	c := reviewFor(q, "done", most)
	if n := estimate(c); n > most {
		t.Fatalf("%d tokens", n)
	}
	ms := c.Messages
	if len(ms) != len(q.Messages)+2 {
		t.Fatalf("%d messages", len(ms))
	}
	res := ms[4].Parts[0].Text
	if !strings.HasPrefix(res, "HEAD ") || !strings.HasSuffix(res, " TAIL") || !strings.Contains(res, reviewPartNote) || tokensOf(res) > most/4 {
		t.Fatalf("the result: %d tokens", tokensOf(res))
	}
	var in map[string]string
	if err := json.Unmarshal(ms[1].Parts[0].Args, &in); err != nil || !strings.HasPrefix(in["input"], `{"path":"a.go"`) {
		t.Fatalf("the call's input: %v %.80s", err, ms[1].Parts[0].Args)
	}
	if ms[5].Role != "assistant" || ms[5].Parts[0].Text != "done" {
		t.Fatalf("the answer: %+v", ms[5])
	}
	if q.Messages[4].Parts[0].Text != big || string(q.Messages[1].Parts[0].Args) != args {
		t.Fatal("the agent's request was changed")
	}
	// an answer too long for the room is kept whole
	if c := reviewFor(q, big, most); c.Messages[len(c.Messages)-2].Parts[0].Text != big {
		t.Fatal("the answer was cut")
	}
	// a step under a stall check is cut to stepMost; the ask keeps it
	c = stallFor(q, "[calls read: {}]", most)
	last := c.Messages[len(c.Messages)-1]
	if ask := last.Parts[len(last.Parts)-1].Text; !strings.Contains(ask, "<next_step>\n[calls read: {}]\n</next_step>") {
		t.Fatalf("the ask: %s", ask)
	}
	if n := estimate(c); n > most {
		t.Fatalf("stall: %d tokens", n)
	}
}

// A held reply read back as a step: its words and its calls, one line
// each, each cut to its share.
func TestStepOf(t *testing.T) {
	held := sse(
		`data: {"choices":[{"index":0,"delta":{"role":"assistant","content":"Let me look again."}}]}`,
		`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"ls","arguments":"{\"path\":\"src\"}"}}]}}]}`,
		`data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
		`data: [DONE]`,
	)
	step, ok := stepOf(provider.Chat, []byte(held))
	if !ok || step != "Let me look again.\n[calls ls: {\"path\":\"src\"}]" {
		t.Fatalf("%v %q", ok, step)
	}
	if _, ok := stepOf(provider.Chat, []byte(sse(`data: {"choices":[{"index":0,"delta":{"content":"fo"}}]}`))); ok {
		t.Fatal("a cut reply read as a step")
	}
	huge := `{"choices":[{"message":{"role":"assistant","content":null,"tool_calls":[{"id":"c","type":"function","function":{"name":"write","arguments":` + quote(`{"content":"`+long(5000)+`"}`) + `}}]},"finish_reason":"tool_calls"}]}`
	if step, ok := stepOf(provider.Chat, []byte(huge)); !ok || len([]rune(step)) > stepCallMost+40 {
		t.Fatalf("%v %d", ok, len(step))
	}
	// the other two protocols a group reviews read the same way
	anth := sse(
		`event: message_start`+"\n"+`data: {"type":"message_start","message":{"id":"m","type":"message","role":"assistant","content":[],"model":"x","usage":{"input_tokens":1,"output_tokens":0}}}`,
		`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Let me look again."}}`,
		`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":0}`,
		`event: content_block_start`+"\n"+`data: {"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"t1","name":"ls","input":{}}}`,
		`event: content_block_delta`+"\n"+`data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"path\":\"src\"}"}}`,
		`event: content_block_stop`+"\n"+`data: {"type":"content_block_stop","index":1}`,
		`event: message_delta`+"\n"+`data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":9}}`,
		`event: message_stop`+"\n"+`data: {"type":"message_stop"}`,
	)
	if step, ok := stepOf(provider.Anthropic, []byte(anth)); !ok || !strings.Contains(step, "Let me look again.") || !strings.Contains(step, `[calls ls: {"path":"src"}]`) {
		t.Fatalf("anthropic: %v %q", ok, step)
	}
	resp := `{"id":"r","object":"response","status":"completed","output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Let me look again."}]},{"type":"function_call","call_id":"c1","name":"ls","arguments":"{\"path\":\"src\"}"}]}`
	if step, ok := stepOf(provider.Responses, []byte(resp)); !ok || !strings.Contains(step, "Let me look again.") || !strings.Contains(step, `[calls ls: {"path":"src"}]`) {
		t.Fatalf("responses: %v %q", ok, step)
	}
}
