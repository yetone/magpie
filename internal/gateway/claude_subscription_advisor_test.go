package gateway

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// Claude Code's /advisor through a Claude subscription (recih on X,
// #6804, #6813): the run's Claude Code is offered magpie's tools only, so
// the advisor, Anthropic's server tool, was left out of the request and
// its instructions said to be void. magpie now runs it as it does for a
// vendor's model: it is read as the model's own advisor, its instructions
// kept as Claude Code wrote them, and an advisor magpie doesn't serve is
// still left out.
func TestBridgeRequestKeepsTheAdvisor(t *testing.T) {
	advisedSetup(t)
	r := httptest.NewRequest("POST", "/v1/messages", nil)
	req, err := bridgeRequest(r, provider.Anthropic, "Claude Code", []byte(advisorTurn("claude/claude-sonnet-5-5", "adv/adv-pro")))
	if err != nil {
		t.Fatal(err)
	}
	if req.Advisor != "adv/adv-pro" {
		t.Fatalf("the advisor is %q", req.Advisor)
	}
	if words := allText(req); !strings.Contains(words, advisorNote) || strings.Contains(words, advisorGone) {
		t.Fatalf("the advisor's instructions were changed:\n%s", words)
	}
	for _, c := range []struct{ name, advisor string }{
		{"Claude Desktop", "adv/adv-pro"},
		{"Claude Code", "nobody/x"},
	} {
		req, err := bridgeRequest(r, provider.Anthropic, c.name, []byte(advisorTurn("claude/claude-sonnet-5-5", c.advisor)))
		if err != nil {
			t.Fatal(err)
		}
		if req.Advisor != "" {
			t.Fatalf("%s, advisor %s: advised by %q", c.name, c.advisor, req.Advisor)
		}
	}
}

// allText is every text part of req's messages.
func allText(req *Request) string {
	var b strings.Builder
	for _, m := range req.Messages {
		for _, p := range m.Parts {
			if p.Kind == Text {
				b.WriteString(p.Text)
				b.WriteString("\n")
			}
		}
	}
	return b.String()
}

// The run's Claude Code calls magpie's advisor tool: magpie asks the
// advisor model, hands the advice back to the run, and tells the client
// as Anthropic's server does, a server_tool_use and an
// advisor_tool_result with the advice, never a call of a tool of its own.
// The advisor sees what the reply said before the call; a reply's fourth
// call is answered max_uses_exceeded without asking.
func TestClaudeTUIAdvisorAnsweredHere(t *testing.T) {
	u := advisedSetup(t)
	c := newTUICalls(t)
	q, err := bridgeRequest(httptest.NewRequest("POST", "/v1/messages", nil), provider.Anthropic, "Claude Code", []byte(advisorTurn("claude/claude-sonnet-5-5", "adv/adv-pro")))
	if err != nil {
		t.Fatal(err)
	}
	c.run.adviseOn(context.Background(), q, New().adviceRound)
	first := c.run.segment
	// a message's blocks are each a row of their own, by its id
	c.write(tuiRow("msg_a0", `{"type":"text","text":"Let me ask."}`, "tool_use", 4))
	var res []mcpToolResult
	for i := range advisorUses + 1 {
		id := "toolu_adv" + itoa(i)
		c.write(tuiRow("msg_a"+itoa(i), `{"type":"tool_use","id":"`+id+`","name":"mcp__magpie__advisor","input":{}}`, "tool_use", 2))
		res = append(res, c.adviceCall(id))
	}
	c.write(tuiRow("msg_end", `{"type":"text","text":"Done."}`, "end_turn", 2), tuiDone)
	text, calls, stop, _, raw := c.reply(first)
	if len(calls) != 0 || stop != "end_turn" || !strings.Contains(text, "Done.") {
		t.Fatalf("the reply %q %v %q:\n%s", text, calls, stop, raw)
	}
	for i, r := range res[:advisorUses] {
		if r.IsError || r.Content[0]["text"] != "Check the tests first." {
			t.Fatalf("call %d was answered %+v", i, r)
		}
	}
	if last := res[advisorUses]; !last.IsError || !strings.Contains(last.Content[0]["text"].(string), "max_uses_exceeded") {
		t.Fatalf("a call past the limit was answered %+v", last)
	}
	u.mu.Lock()
	asked := append([]string(nil), u.advisor...)
	u.mu.Unlock()
	if len(asked) != advisorUses || !strings.Contains(asked[0], "Let me ask.") {
		t.Fatalf("the advisor model was asked %d times: %v", len(asked), asked)
	}
	if strings.Contains(asked[0], "You have access to an `advisor` tool") || strings.Contains(asked[0], advisorGone) {
		t.Fatalf("the advisor was told of itself: %s", asked[0])
	}
	var uses, results, advice int
	for _, l := range strings.Split(raw, "\n") {
		data, ok := strings.CutPrefix(l, "data: ")
		if !ok {
			continue
		}
		b := gjson.Get(data, "content_block")
		switch {
		case b.Get("type").String() == "server_tool_use" && b.Get("name").String() == advisorTool:
			uses++
		case b.Get("type").String() == "advisor_tool_result":
			results++
			if b.Get("content.text").String() == "Check the tests first." {
				advice++
			}
		case b.Get("type").String() == "tool_use":
			t.Fatalf("the client was told a call of its own:\n%s", raw)
		}
	}
	if uses != advisorUses+1 || results != advisorUses+1 || advice != advisorUses {
		t.Fatalf("told %d uses, %d results, %d with the advice:\n%s", uses, results, advice, raw)
	}
}

// adviceCall makes Claude Code's call of the advisor tool and returns
// what the MCP helper is told.
func (c *tuiCalls) adviceCall(id string) mcpToolResult {
	c.t.Helper()
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"tool_call_id":"`+id+`","name":"advisor","arguments":{}}`))
	r.SetPathValue("token", "run")
	rec := httptest.NewRecorder()
	c.bridge.mcpCall(rec, r)
	var res mcpToolResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		c.t.Fatalf("the advisor tool said %q: %v", rec.Body.String(), err)
	}
	return res
}

// The advisor a Claude subscription's run calls is asked as the client's
// request, held to its gateway key, never as the run's own MCP call from
// this computer, which carries no key. A key held to the subscription's
// model alone that names another model as its advisor is not given that
// model through the advisor: the call fails, and the advisor's provider
// is never asked.
func TestClaudeTUIAdvisorHeldToTheCallersKey(t *testing.T) {
	u := advisedSetup(t)
	c := newTUICalls(t)
	q, err := bridgeRequest(httptest.NewRequest("POST", "/v1/messages", nil), provider.Anthropic, "Claude Code", []byte(advisorTurn("claude/claude-sonnet-5-5", "adv/adv-pro")))
	if err != nil {
		t.Fatal(err)
	}
	if q.Advisor != "adv/adv-pro" {
		t.Fatalf("the advisor is %q", q.Advisor)
	}
	held := access.WithIdentity(context.Background(), access.Identity{KeyID: "friend", KeyName: "Friend", Models: []string{"claude/claude-sonnet-5-5"}})
	c.run.adviseOn(held, q, New().adviceRound)
	c.write(tuiRow("msg_a0", `{"type":"text","text":"Let me ask."}`, "tool_use", 4))
	c.write(tuiRow("msg_a1", `{"type":"tool_use","id":"toolu_adv0","name":"mcp__magpie__advisor","input":{}}`, "tool_use", 2))
	res := c.adviceCall("toolu_adv0")
	c.write(tuiRow("msg_end", `{"type":"text","text":"Done."}`, "end_turn", 2), tuiDone)
	if !res.IsError || res.Content[0]["text"] == "Check the tests first." {
		t.Fatalf("a key held to the subscription's model was advised by adv/adv-pro: %+v", res)
	}
	u.mu.Lock()
	asked := len(u.advisor)
	u.mu.Unlock()
	if asked != 0 {
		t.Fatalf("the advisor's provider was asked %d times for a key that doesn't list it", asked)
	}
}

// The run's web search is asked as the client's request too: the
// searcher's spend counts against the client's gateway key and its limits
// hold it, never as the run's own MCP call, which carries no key.
func TestClaudeRunSearchAskedAsTheCaller(t *testing.T) {
	var asked []access.Identity
	run := &subscriptionRun{pending: map[string]chan mcpToolResult{}, searchName: "web_search"}
	run.search = func(ctx context.Context, query string) (string, []Hit, error) {
		asked = append(asked, access.Caller(ctx))
		return "found", nil, nil
	}
	b := &subscriptionBridge{runs: map[string]*subscriptionRun{"run": run}, calls: map[string]*subscriptionRun{}}
	friend := access.Identity{KeyID: "friend", KeyName: "Friend", Limit: &access.Limit{Period: "day", Tokens: 700}}
	q := &Request{Model: "claude/claude-sonnet-5-5"}
	run.adviseOn(access.WithIdentity(context.Background(), friend), q, New().adviceRound)
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"tool_call_id":"toolu_s","name":"web_search","arguments":{"query":"magpie"}}`))
	r.SetPathValue("token", "run")
	rec := httptest.NewRecorder()
	b.mcpCall(rec, r)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "found") {
		t.Fatalf("the search call was answered %d %s", rec.Code, rec.Body)
	}
	if len(asked) != 1 || asked[0].KeyID != "friend" || asked[0].Limit == nil {
		t.Fatalf("the search was asked as %+v, not the client's key", asked)
	}
}

// The advisor a Claude subscription's run calls is recorded in the
// session of the client's request too, not in the run's own MCP call's,
// which names none (JohnRee97129809 on X).
func TestClaudeTUIAdvisorInTheCallersSession(t *testing.T) {
	advisedSetup(t)
	c := newTUICalls(t)
	const session = "5b0c2f9e-7f1a-4c3e-9d2b-8a6e4f1c0d37"
	in := httptest.NewRequest("POST", "/v1/messages", nil)
	in.Header.Set("X-Claude-Code-Session-Id", session)
	q, err := bridgeRequest(in, provider.Anthropic, "Claude Code", []byte(advisorTurn("claude/claude-sonnet-5-5", "adv/adv-pro")))
	if err != nil {
		t.Fatal(err)
	}
	s := New()
	c.run.adviseOn(withAdviseFor(in.Context(), in.Header), q, s.adviceRound)
	c.write(tuiRow("msg_a0", `{"type":"text","text":"Let me ask."}`, "tool_use", 4))
	c.write(tuiRow("msg_a1", `{"type":"tool_use","id":"toolu_adv0","name":"mcp__magpie__advisor","input":{}}`, "tool_use", 2))
	res := c.adviceCall("toolu_adv0")
	c.write(tuiRow("msg_end", `{"type":"text","text":"Done."}`, "end_turn", 2), tuiDone)
	if res.IsError {
		t.Fatalf("the advisor call was answered %+v", res)
	}
	adv := lastRoute(s)
	if adv.Model != "adv/adv-pro" || adv.Session != session || adv.Kind != usage.KindAdvisor {
		t.Fatalf("the advisor's route: model %q, session %q, kind %q", adv.Model, adv.Session, adv.Kind)
	}
}

// A Claude subscription bridge advisor call is not cut off at 55 seconds:
// Claude Code's MCP client has no 60s default cutoff, and reasoning or
// interactive advisor models routinely take longer than a minute.
func TestClaudeTUIAdvisorBudgetExceedsOneMinute(t *testing.T) {
	c := newTUICalls(t)
	var hasDeadline bool
	var remaining time.Duration
	c.run.adviseOn(context.Background(), &Request{Model: "claude/claude-sonnet-5-5", Advisor: "adv/adv-pro"},
		func(ctx context.Context, q *Request, said []Part, call Part, n int) (Part, Event) {
			if dl, ok := ctx.Deadline(); ok {
				hasDeadline = true
				remaining = time.Until(dl)
			}
			return Part{Kind: ToolResult, CallID: call.ID, Text: "ok"}, Event{Kind: KAdvice, ID: adviceOutID(call.ID), Text: "ok"}
		})
	res := c.adviceCall("toolu_adv_budget")
	c.write(tuiRow("msg_end", `{"type":"text","text":"Done."}`, "end_turn", 2), tuiDone)
	if res.IsError {
		t.Fatalf("advisor call failed: %+v", res)
	}
	if hasDeadline && remaining <= time.Minute {
		t.Fatalf("bridge advisor context capped at %s (<= 1m); slow reasoning advisors would be killed mid-reply", remaining.Round(time.Millisecond))
	}
}

// A Claude subscription bridge web_search call is not cut off at 55 seconds
// either: modelSearch already bounds each try at searchTimeout (2m) and the
// whole search at searchWaitMost (5m).
func TestClaudeRunSearchBudgetExceedsOneMinute(t *testing.T) {
	var hasDeadline bool
	var remaining time.Duration
	run := &subscriptionRun{pending: map[string]chan mcpToolResult{}, searchName: "web_search"}
	run.search = func(ctx context.Context, query string) (string, []Hit, error) {
		if dl, ok := ctx.Deadline(); ok {
			hasDeadline = true
			remaining = time.Until(dl)
		}
		return "found", nil, nil
	}
	b := &subscriptionBridge{runs: map[string]*subscriptionRun{"run": run}, calls: map[string]*subscriptionRun{}}
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"tool_call_id":"toolu_s_budget","name":"web_search","arguments":{"query":"magpie"}}`))
	r.SetPathValue("token", "run")
	rec := httptest.NewRecorder()
	b.mcpCall(rec, r)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "found") {
		t.Fatalf("the search call was answered %d %s", rec.Code, rec.Body)
	}
	if hasDeadline && remaining <= time.Minute {
		t.Fatalf("bridge search context capped at %s (<= 1m), shorter than searchTimeout/searchWaitMost", remaining.Round(time.Millisecond))
	}
}

// Bridge advisor timeouts use sideDeadline: an advisor that answers within
// bridgeAdvisorTimeout succeeds, while one that stalls past it returns
// execution_time_exceeded and records magpie's own advisor timeout rather
// than a false "the agent canceled the request".
func TestClaudeTUIAdvisorTimeoutUsesSideDeadline(t *testing.T) {
	if bridgeAdvisorTimeout < 2*time.Minute || bridgeAdvisorWaitMost < bridgeAdvisorTimeout {
		t.Fatalf("default bridge advisor timeouts too short: try=%s whole=%s", bridgeAdvisorTimeout, bridgeAdvisorWaitMost)
	}
	fresh(t)
	var hang atomic.Bool
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if hang.Load() {
			select {
			case <-r.Context().Done():
			case <-done:
			}
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, chatSSE("Check the tests first.", "", ""))
	}))
	t.Cleanup(func() {
		close(done)
		srv.Close()
	})
	if err := provider.Save(provider.Provider{
		ID: "adv", Name: "Adv", Key: "k", Chat: srv.URL + "/v1", Models: []string{"adv-pro"},
	}); err != nil {
		t.Fatal(err)
	}

	c := newTUICalls(t)
	s := New()
	q, err := bridgeRequest(httptest.NewRequest("POST", "/v1/messages", nil), provider.Anthropic, "Claude Code", []byte(advisorTurn("claude/claude-sonnet-5-5", "adv/adv-pro")))
	if err != nil {
		t.Fatal(err)
	}
	c.run.adviseOn(context.Background(), q, s.adviceRound)
	first := c.run.segment

	// Call 1: advisor replies promptly and succeeds under the real defaults.
	c.write(tuiRow("msg_a0", `{"type":"tool_use","id":"toolu_adv_ok","name":"mcp__magpie__advisor","input":{}}`, "tool_use", 2))
	okRes := c.adviceCall("toolu_adv_ok")
	if okRes.IsError || okRes.Content[0]["text"] != "Check the tests first." {
		t.Fatalf("prompt advisor call failed: %+v", okRes)
	}

	// Call 2: advisor stalls past bridgeAdvisorTimeout -> sideDeadline cuts it
	// off cleanly as execution_time_exceeded, not as an agent cancel.
	oldTry, oldWhole := bridgeAdvisorTimeout, bridgeAdvisorWaitMost
	bridgeAdvisorTimeout, bridgeAdvisorWaitMost = 150*time.Millisecond, 500*time.Millisecond
	t.Cleanup(func() { bridgeAdvisorTimeout, bridgeAdvisorWaitMost = oldTry, oldWhole })
	hang.Store(true)
	logs := catchLog(t)
	c.write(tuiRow("msg_a1", `{"type":"tool_use","id":"toolu_adv_hang","name":"mcp__magpie__advisor","input":{}}`, "tool_use", 2))
	slowRes := c.adviceCall("toolu_adv_hang")
	c.write(tuiRow("msg_end", `{"type":"text","text":"Done."}`, "end_turn", 2), tuiDone)
	_, _, _, _, raw := c.reply(first)

	if !slowRes.IsError || !strings.Contains(slowRes.Content[0]["text"].(string), "execution_time_exceeded") {
		t.Fatalf("stalled advisor answered %+v, want execution_time_exceeded error", slowRes)
	}
	if !strings.Contains(raw, `"error_code":"execution_time_exceeded"`) {
		t.Fatalf("client stream missing execution_time_exceeded error block:\n%s", raw)
	}
	adv := lastRoute(s)
	if adv.Status != usage.StatusCanceled || !strings.Contains(adv.Error, "magpie stopped waiting: its advisor had no answer in") {
		t.Fatalf("stalled advisor route = status %d error %q, want sideDeadline timeout (not agent canceled)", adv.Status, adv.Error)
	}
	if usage.CanceledBy(adv.Status, adv.Error) {
		t.Fatalf("stalled advisor route was misclassified as canceled by agent: %q", adv.Error)
	}
	if got := logs.String(); !strings.Contains(got, `"execution_time_exceeded"`) || !strings.Contains(got, "no answer in") {
		t.Fatalf("advisor timeout log missing sideDeadline cause:\n%s", got)
	}
}

// An advisor call under way when the client gives up on the turn ends as
// the turn is taken back (#7559). Claude Code's MCP helper keeps its call
// to mcpCall open through the rewind, so the advisor, given minutes now
// rather than 55s, went on spending the client's key for a reply no one
// would read.
func TestClaudeAdvisorEndsWithATurnTakenBack(t *testing.T) {
	h := newRewindHarness(t, "ok")
	first := h.ask(`[` + rmsg("user", "hi") + `]`)
	body := h.body(`[` + rmsg("user", "hi") + `,` + rmsg("assistant", first) + `,` + rmsg("user", "SLOW, ask the advisor") + `]`)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		var u Usage
		h.s.serveClaudeSubscription(httptest.NewRecorder(), httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body)).WithContext(ctx), provider.Anthropic, h.p, "claude-sonnet-5", []byte(body), &u)
	}()
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(h.read(), "SLOW") {
		if time.Now().After(deadline) {
			t.Fatalf("Claude Code was never told the turn:\n%s", h.read())
		}
		time.Sleep(10 * time.Millisecond)
	}
	b := h.s.subscription
	b.mu.Lock()
	var run *subscriptionRun
	for _, r := range b.runs {
		run = r
	}
	b.mu.Unlock()
	if run == nil {
		t.Fatal("no run answers the turn")
	}
	asked, ended := make(chan struct{}), make(chan error, 1)
	run.mu.Lock()
	run.adviceReq = &Request{Model: "claude-sonnet-5", Advisor: "adv/adv-pro"}
	run.advice = func(ctx context.Context, q *Request, said []Part, c Part, n int) (Part, Event) {
		close(asked)
		<-ctx.Done()
		ended <- ctx.Err()
		return Part{Kind: ToolResult, CallID: c.ID, Text: "late", IsError: true}, Event{Kind: KAdvice, ID: adviceOutID(c.ID), Text: "late"}
	}
	run.mu.Unlock()
	go func() {
		r := httptest.NewRequest("POST", "/", strings.NewReader(`{"tool_call_id":"toolu_adv_back","name":"advisor","arguments":{}}`))
		r.SetPathValue("token", run.token)
		b.mcpCall(httptest.NewRecorder(), r)
	}()
	select {
	case <-asked:
	case <-time.After(10 * time.Second):
		t.Fatal("the advisor was never asked")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the request given up on never returned")
	}
	h.rewindAsked()
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the advisor call went on after the turn it was asked for was taken back")
	}
}

// A run that ends ends the web search it was asking for: nothing waits
// for its answer.
func TestClaudeRunSearchEndsWithTheRun(t *testing.T) {
	asked, ended := make(chan struct{}), make(chan error, 1)
	run := &subscriptionRun{pending: map[string]chan mcpToolResult{}, searchName: "web_search", token: "run"}
	run.search = func(ctx context.Context, query string) (string, []Hit, error) {
		close(asked)
		<-ctx.Done()
		ended <- ctx.Err()
		return "", nil, ctx.Err()
	}
	b := &subscriptionBridge{runs: map[string]*subscriptionRun{"run": run}, calls: map[string]*subscriptionRun{}}
	run.bridge = b
	answered := make(chan struct{})
	go func() {
		defer close(answered)
		r := httptest.NewRequest("POST", "/", strings.NewReader(`{"tool_call_id":"toolu_s_end","name":"web_search","arguments":{"query":"magpie"}}`))
		r.SetPathValue("token", "run")
		b.mcpCall(httptest.NewRecorder(), r)
	}()
	select {
	case <-asked:
	case <-time.After(10 * time.Second):
		t.Fatal("the search was never asked")
	}
	run.finish()
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the search went on after its run ended")
	}
	<-answered
}
