package gateway

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// deepseekToolLoop plays DeepSeek's Chat API in thinking mode on a tool
// loop: a request whose turn has a call or a reply to a tool result
// without reasoning_content is refused as DeepSeek refuses it
// (deepseekRefuseToolTurns); one ending in a user message is answered
// with thinking and a call (id from next), one ending in a tool result
// with text. Streamed or whole, as asked.
type deepseekToolLoop struct {
	mu    sync.Mutex
	got   [][]byte
	n     int
	think string
	id    string // every call's, one of its own each when empty
}

func (u *deepseekToolLoop) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	u.mu.Lock()
	u.got = append(u.got, body)
	u.n++
	id := cmp.Or(u.id, fmt.Sprintf("call_00_Ab3x%d", u.n))
	u.mu.Unlock()
	if code, reply := deepseekRefuseToolTurns(body); code != 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		io.WriteString(w, reply)
		return
	}
	var q struct {
		Stream   bool             `json:"stream"`
		Messages []map[string]any `json:"messages"`
	}
	json.Unmarshal(body, &q)
	last, _ := q.Messages[len(q.Messages)-1]["role"].(string)
	half := len(u.think) / 2
	if !q.Stream {
		w.Header().Set("Content-Type", "application/json")
		if last == "tool" {
			io.WriteString(w, `{"id":"x","object":"chat.completion","model":"deepseek-v4.1-flash","choices":[{"index":0,"message":{"role":"assistant","content":"It is in main.go.","reasoning_content":"Found it."},"finish_reason":"stop"}],"usage":{"prompt_tokens":9,"completion_tokens":3}}`)
			return
		}
		think, _ := json.Marshal(u.think)
		io.WriteString(w, `{"id":"x","object":"chat.completion","model":"deepseek-v4.1-flash","choices":[{"index":0,"message":{"role":"assistant","content":"","reasoning_content":`+string(think)+`,"tool_calls":[{"id":"`+id+`","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"main.go\"}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":9,"completion_tokens":3}}`)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	chunk := func(delta, finish string) string {
		return `data: {"id":"x","object":"chat.completion.chunk","model":"deepseek-v4.1-flash","choices":[{"index":0,"delta":` + delta + `,"finish_reason":` + finish + `}]}` + "\n\n"
	}
	if last == "tool" {
		io.WriteString(w, chunk(`{"role":"assistant","content":null,"reasoning_content":"Found it."}`, "null")+
			chunk(`{"content":"It is in main.go."}`, `"stop"`)+"data: [DONE]\n\n")
		return
	}
	a, _ := json.Marshal(u.think[:half])
	b, _ := json.Marshal(u.think[half:])
	io.WriteString(w, chunk(`{"role":"assistant","content":null,"reasoning_content":`+string(a)+`}`, "null")+
		chunk(`{"reasoning_content":`+string(b)+`}`, "null")+
		chunk(`{"content":null,"reasoning_content":null,"tool_calls":[{"index":0,"id":"`+id+`","type":"function","function":{"name":"read_file","arguments":""}}]}`, "null")+
		chunk(`{"tool_calls":[{"index":0,"function":{"arguments":"{\"path\":\"main.go\"}"}}]}`, "null")+
		chunk(`{}`, `"tool_calls"`)+"data: [DONE]\n\n")
}

func (u *deepseekToolLoop) last() []byte {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.got[len(u.got)-1]
}

// grokBuildAsks posts a Chat request as Grok Build 2.0's agent host does:
// on magpie's key for Grok Build, with Cursor's runtime User-Agent
// (TestGrokAgentHostIsGrok).
func grokBuildAsks(t *testing.T, srv *Server, key, body string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("User-Agent", "Cursor-CLI/unknown")
	srv.Handler().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

const grokTools = `"tools":[{"type":"function","function":{"name":"read_file","parameters":{"type":"object","properties":{"path":{"type":"string"}}}}}]`

// calledBack is the tool loop's next request as the AI SDK's OpenAI chat
// provider, which Grok Build 2.0's agent host (Cursor's local runtime)
// converts its history with, writes it: the assistant message keeps its
// text ("" for none) and its calls, and no reasoning.
func calledBack(stream bool, id, name, extra string) string {
	return fmt.Sprintf(`{"model":"ds/deepseek-v4.1-flash","stream":%t,%s,"messages":[
		{"role":"system","content":"You are Grok Build."},
		{"role":"user","content":"where is the login bug?"},
		{"role":"assistant","content":"","tool_calls":[{"id":%q,"type":"function","function":{"name":%q,"arguments":"{\"path\":\"main.go\"}"}}]%s},
		{"role":"tool","tool_call_id":%q,"content":"package main"}]}`, stream, grokTools, id, name, extra, id)
}

// reasoningSent is the reasoning_content of the request's assistant
// message with calls.
func reasoningSent(t *testing.T, body []byte) any {
	t.Helper()
	for _, raw := range sentMessages(t, body) {
		var m map[string]any
		json.Unmarshal(raw, &m)
		if m["role"] == "assistant" && m["tool_calls"] != nil {
			return m["reasoning_content"]
		}
	}
	t.Fatalf("no assistant message with calls in %s", body)
	return nil
}

// toolCallID is the id of the call a Chat reply, streamed or whole, made.
func toolCallID(t *testing.T, reply string) string {
	t.Helper()
	if i := strings.Index(reply, `"id":"call_`); i >= 0 {
		rest := reply[i+len(`"id":"`):]
		return rest[:strings.IndexByte(rest, '"')]
	}
	t.Fatalf("no call in %s", reply)
	return ""
}

// uk.jent on Discord: Grok Build 2.0 on a DeepSeek model through magpie's
// Chat endpoint doesn't send a reply's reasoning_content back, so magpie
// gave each call a space and DeepSeek went on without its own thinking at
// every step of a tool loop ("降智变成大话痨"). The reasoning DeepSeek gave
// with the calls goes back with them now, streamed or whole; a client
// with its own reasoning keeps it, and another client, or a call of
// another name under the same id, gets the space as before.
func TestGrokBuildGetsItsReasoningBack(t *testing.T) {
	setup(t, provider.Chat, &fake{})
	up := &deepseekToolLoop{think: "The user wants the login bug. main.go has the handler; read it first."}
	us := httptest.NewServer(up)
	defer us.Close()
	chatProvider(t, us.URL, provider.Provider{ID: "ds", Models: []string{"deepseek-v4.1-flash"}})
	srv := New()
	grok := TokenFor("grok")
	for _, stream := range []bool{true, false} {
		code, reply := grokBuildAsks(t, srv, grok, fmt.Sprintf(`{"model":"ds/deepseek-v4.1-flash","stream":%t,%s,"messages":[
			{"role":"system","content":"You are Grok Build."},
			{"role":"user","content":"where is the login bug?"}]}`, stream, grokTools))
		if code != 200 {
			t.Fatalf("stream %t, first ask: %d %s", stream, code, reply)
		}
		id := toolCallID(t, reply)
		if !strings.Contains(reply, "login bug") {
			t.Fatalf("stream %t: the reply lost its reasoning: %s", stream, reply)
		}

		// the next step, the call sent back without its reasoning
		code, reply = grokBuildAsks(t, srv, grok, calledBack(stream, id, "read_file", ""))
		if code != 200 {
			t.Fatalf("stream %t, the call sent back: %d %s", stream, code, reply)
		}
		if got := reasoningSent(t, up.last()); got != up.think {
			t.Errorf("stream %t: reasoning_content sent back = %q, want DeepSeek's own %q", stream, got, up.think)
		}

		// a client that kept it sends its own, which goes as it was
		code, reply = grokBuildAsks(t, srv, grok, calledBack(stream, id, "read_file", `,"reasoning_content":"my own words"`))
		if code != 200 || reasoningSent(t, up.last()) != "my own words" {
			t.Errorf("stream %t: a client's own reasoning: %d, sent %s", stream, code, up.last())
		}
		code, _ = grokBuildAsks(t, srv, grok, calledBack(stream, id, "read_file", `,"reasoning":"OpenRouter's field"`))
		if code != 200 || reasoningSent(t, up.last()) != "OpenRouter's field" {
			t.Errorf("stream %t: a client's own reasoning field: %d, sent %s", stream, code, up.last())
		}

		// another agent's key, and an unkeyed client, sending the same id
		// are given none of it
		for _, key := range []string{TokenFor("opencode"), Token} {
			code, reply = grokBuildAsks(t, srv, key, calledBack(stream, id, "read_file", ""))
			if code != 200 {
				t.Fatalf("stream %t, %s: %d %s", stream, key, code, reply)
			}
			if got := reasoningSent(t, up.last()); got != noReasoning {
				t.Errorf("stream %t: another client was given %q", stream, got)
			}
		}
		// a call of another name under the id isn't the one remembered
		grokBuildAsks(t, srv, grok, calledBack(stream, id, "write_file", ""))
		if got := reasoningSent(t, up.last()); got != noReasoning {
			t.Errorf("stream %t: a call of another name was given %q", stream, got)
		}
	}
}

// Translated, the same: a Messages client that kept no thinking block
// (Grok Build 2.0's agent host speaks Messages to a model listed so) on a
// DeepSeek model served on Chat alone gets the reasoning back on its
// tool_use.
func TestRecalledReasoningTranslated(t *testing.T) {
	setup(t, provider.Chat, &fake{})
	up := &deepseekToolLoop{think: "Read main.go before answering."}
	us := httptest.NewServer(up)
	defer us.Close()
	chatProvider(t, us.URL, provider.Provider{ID: "ds", Models: []string{"deepseek-v4.1-flash"}})
	srv := New()
	ask := func(body string) (int, string) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/v1/messages", strings.NewReader(body))
		req.Header.Set("x-api-key", TokenFor("grok"))
		req.Header.Set("User-Agent", "Cursor-CLI/unknown")
		req.Header.Set("anthropic-version", "2023-06-01")
		srv.Handler().ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	tools := `"tools":[{"name":"read_file","input_schema":{"type":"object","properties":{"path":{"type":"string"}}}}]`
	code, reply := ask(`{"model":"ds/deepseek-v4.1-flash","max_tokens":1000,"stream":true,` + tools + `,"messages":[{"role":"user","content":"where is the login bug?"}]}`)
	if code != 200 {
		t.Fatalf("first ask: %d %s", code, reply)
	}
	id := toolCallID(t, reply)
	code, reply = ask(`{"model":"ds/deepseek-v4.1-flash","max_tokens":1000,"stream":true,` + tools + `,"messages":[
		{"role":"user","content":"where is the login bug?"},
		{"role":"assistant","content":[{"type":"tool_use","id":"` + id + `","name":"read_file","input":{"path":"main.go"}}]},
		{"role":"user","content":[{"type":"tool_result","tool_use_id":"` + id + `","content":"package main"}]}]}`)
	if code != 200 {
		t.Fatalf("the call sent back: %d %s", code, reply)
	}
	if got := reasoningSent(t, up.last()); got != up.think {
		t.Errorf("reasoning_content sent back = %q, want %q", got, up.think)
	}
}

// TestRecallReasoningProviderFlag checks that a provider's ReplayReasoning
// switch brings its Chat upstream under reasoningRecall. A local flyx
// model's host and model are neither replayed to nor known to have asked
// for reasoning back (chatReplaysReasoning, thinkingBackNeeded), so without
// the switch its reply's thinking is forgotten and the client's call goes
// back without it; with it the thinking is remembered as the reply goes by
// (tapReasoning) and given back on the call (recalledReasoning). A reply
// that thought nothing leaves the turn without reasoning_content: the
// switch leaves chatWantsReasoning's space alone.
func TestRecallReasoningProviderFlag(t *testing.T) {
	// turns asks a local flyx Chat upstream twice as a client that keeps
	// no reasoning_content does: the second request sends the first
	// reply's call back without it. It returns the requests the upstream
	// got.
	turns := func(t *testing.T, replay bool, skipThought int) [][]byte {
		t.Helper()
		fresh(t)
		up := &replayUpstream{skipThought: skipThought}
		us := httptest.NewServer(up)
		t.Cleanup(us.Close)
		chatProvider(t, us.URL, provider.Provider{ID: "flyx", Models: []string{"swift-qwen4-35b-a3b"}, ReplayReasoning: replay})
		srv := New()
		p, _, ok := provider.Resolve("flyx/swift-qwen4-35b-a3b")
		if !ok {
			t.Fatal("flyx/swift-qwen4-35b-a3b not resolved")
		}
		ask := func(messages string) {
			t.Helper()
			body := `{"model":"flyx/swift-qwen4-35b-a3b","stream":true,"messages":[` + messages + `]}`
			if got := srv.recallsReasoning(p, provider.Chat, "swift-qwen4-35b-a3b", []byte(body)); got != replay {
				t.Errorf("recallsReasoning = %v, want %v", got, replay)
			}
			if code, reply := postTo(t, srv, "/v1/chat/completions", body); code != 200 {
				t.Fatalf("%d %s", code, reply)
			}
		}
		ask(`{"role":"user","content":"where is the login bug?"}`)
		ask(`{"role":"user","content":"where is the login bug?"},` +
			`{"role":"assistant","content":"","tool_calls":[{"id":"call_0","type":"function","function":{"name":"probe","arguments":"{\"round\":0}"}}]},` +
			`{"role":"tool","tool_call_id":"call_0","content":"ok"}`)
		bodies := up.Bodies()
		if len(bodies) != 2 {
			t.Fatalf("upstream calls %d, want 2", len(bodies))
		}
		return bodies
	}
	t.Run("off", func(t *testing.T) {
		if got := reasoningSent(t, turns(t, false, -1)[1]); got != nil {
			t.Errorf("a provider without ReplayReasoning was sent reasoning_content %v", got)
		}
	})
	t.Run("on", func(t *testing.T) {
		if got := reasoningSent(t, turns(t, true, -1)[1]); got != "thought-0" {
			t.Errorf("the call went back with reasoning_content %v, want the reply's own %q", got, "thought-0")
		}
	})
	t.Run("no thinking turn", func(t *testing.T) {
		if got := reasoningSent(t, turns(t, true, 0)[1]); got != nil {
			t.Errorf("a tool turn with no thinking was sent reasoning_content %v", got)
		}
	})
}

// What is remembered is bounded: it goes after recallTTL, the oldest
// first past recallEntries or recallBytes, and a reply that thought more
// than recallOne isn't kept.
func TestReasoningRecallBounds(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	rr := &reasoningRecall{now: func() time.Time { return now }}
	one := []recallCall{{"call_1", "read_file"}}
	rr.remember("a", "thinking", one)
	if _, ok := rr.recall("a", "call_1", "read_file"); !ok {
		t.Fatal("not remembered")
	}
	if _, ok := rr.recall("b", "call_1", "read_file"); ok {
		t.Error("read from another scope")
	}
	now = now.Add(recallTTL - time.Second)
	if !rr.has("a") {
		t.Error("gone before its time")
	}
	now = now.Add(time.Second)
	if rr.has("a") {
		t.Error("kept past recallTTL")
	}

	for i := range recallEntries + 10 {
		rr.remember("a", "t", []recallCall{{fmt.Sprintf("call_%d", i), "f"}})
	}
	if n := rr.order.Len(); n != recallEntries {
		t.Errorf("%d entries kept, want %d", n, recallEntries)
	}
	if _, ok := rr.recall("a", "call_0", "f"); ok {
		t.Error("the oldest kept past recallEntries")
	}
	if _, ok := rr.recall("a", fmt.Sprintf("call_%d", recallEntries+9), "f"); !ok {
		t.Error("the newest dropped")
	}

	rr = &reasoningRecall{}
	big := strings.Repeat("x", recallOne)
	for i := range recallBytes/recallOne + 2 {
		rr.remember("a", big, []recallCall{{fmt.Sprintf("big_%d", i), "f"}})
	}
	if rr.size > recallBytes {
		t.Errorf("%d bytes kept, over %d", rr.size, recallBytes)
	}
	if _, ok := rr.recall("a", "big_0", "f"); ok {
		t.Error("the oldest kept past recallBytes")
	}
	rr.remember("a", big+"x", []recallCall{{"huge", "f"}})
	if _, ok := rr.recall("a", "huge", "f"); ok {
		t.Error("a reply over recallOne was kept")
	}

	// a call id answered again (a retried reply) is the newest's alone
	rr = &reasoningRecall{}
	rr.remember("a", "first", one)
	rr.remember("a", "second", one)
	if e, _ := rr.recall("a", "call_1", "read_file"); e == nil || e.think != "second" || rr.order.Len() != 1 {
		t.Errorf("an id remembered twice: %+v, %d entries", e, rr.order.Len())
	}
}

// A body nothing is remembered for goes byte for byte: no scope, nothing
// in it, or no call of the body's remembered.
func TestRecallLeavesBodyAlone(t *testing.T) {
	setup(t, provider.Chat, &fake{})
	chatProvider(t, "http://127.0.0.1:1", provider.Provider{ID: "ds", Models: []string{"deepseek-v4.1-flash"}})
	p, _, _ := provider.Resolve("ds/deepseek-v4.1-flash")
	s := New()
	body := []byte(calledBack(true, "call_9", "read_file", ""))
	ctx := context.WithValue(context.Background(), recallScopeKey{}, "k/grok")
	same := func(name string, got []byte) {
		t.Helper()
		if &got[0] != &body[0] || len(got) != len(body) {
			t.Errorf("%s: the body was rewritten: %s", name, got)
		}
	}
	same("nothing remembered", s.recalledReasoning(ctx, p, provider.Chat, "deepseek-v4.1-flash", body))
	s.recall.remember("k/grok", "thinking", []recallCall{{"call_1", "read_file"}})
	same("no scope", s.recalledReasoning(context.Background(), p, provider.Chat, "deepseek-v4.1-flash", body))
	same("another call", s.recalledReasoning(ctx, p, provider.Chat, "deepseek-v4.1-flash", body))
	same("not Chat", s.recalledReasoning(ctx, p, provider.Anthropic, "deepseek-v4.1-flash", body))
	s.recall.remember("k/grok", "thinking", []recallCall{{"call_9", "read_file"}})
	if got := s.recalledReasoning(ctx, p, provider.Chat, "deepseek-v4.1-flash", body); reasoningSent(t, got) != "thinking" {
		t.Errorf("remembered, not given back: %s", got)
	}

	// an upstream that neither wants reasoning back nor replays it is
	// sent none, and its replies aren't read
	chatProvider(t, "http://127.0.0.1:1", provider.Provider{ID: "glm", Models: []string{"glm-5.2"}})
	q, _, _ := provider.Resolve("glm/glm-5.2")
	glm := []byte(strings.Replace(string(body), "ds/deepseek-v4.1-flash", "glm-5.2", 1))
	if got := s.recalledReasoning(ctx, q, provider.Chat, "glm-5.2", glm); &got[0] != &glm[0] {
		t.Errorf("glm was given reasoning: %s", got)
	}
}

// mistralToolLoop plays Mistral's Chat API with a reasoning model on a
// tool loop: a message with a field Mistral doesn't take is refused as
// Mistral refuses it (mistralRefuseMessages, #494); one ending in a user
// message is answered with thinking, as the typed part Mistral sends it
// in (#483), and a call (id from next); one ending in a tool result with
// text. Streamed or whole, as asked.
type mistralToolLoop struct {
	mu    sync.Mutex
	got   [][]byte
	n     int
	think string
}

func (u *mistralToolLoop) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	u.mu.Lock()
	u.got = append(u.got, body)
	u.n++
	id := fmt.Sprintf("Mx7q%dAbc", u.n)
	u.mu.Unlock()
	if code, reply := mistralRefuseMessages(body); code != 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		io.WriteString(w, reply)
		return
	}
	var q struct {
		Stream   bool             `json:"stream"`
		Messages []map[string]any `json:"messages"`
	}
	json.Unmarshal(body, &q)
	last, _ := q.Messages[len(q.Messages)-1]["role"].(string)
	part := func(s string) string {
		b, _ := json.Marshal(s)
		return `{"type":"thinking","thinking":[{"type":"text","text":` + string(b) + `}]}`
	}
	call := `{"id":"` + id + `","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"main.go\"}"},"index":0}`
	if !q.Stream {
		w.Header().Set("Content-Type", "application/json")
		if last == "tool" {
			io.WriteString(w, `{"id":"x","object":"chat.completion","model":"mistral-medium-3.5","choices":[{"index":0,"message":{"role":"assistant","content":[`+part("Found it.")+`,{"type":"text","text":"It is in main.go."}]},"finish_reason":"stop"}]}`)
			return
		}
		io.WriteString(w, `{"id":"x","object":"chat.completion","model":"mistral-medium-3.5","choices":[{"index":0,"message":{"role":"assistant","content":[`+part(u.think)+`],"tool_calls":[`+call+`]},"finish_reason":"tool_calls"}]}`)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	chunk := func(delta, finish string) string {
		return `data: {"id":"x","object":"chat.completion.chunk","model":"mistral-medium-3.5","choices":[{"index":0,"delta":` + delta + `,"finish_reason":` + finish + `}]}` + "\n\n"
	}
	if last == "tool" {
		io.WriteString(w, chunk(`{"role":"assistant","content":[`+part("Found it.")+`]}`, "null")+
			chunk(`{"content":"It is in main.go."}`, `"stop"`)+"data: [DONE]\n\n")
		return
	}
	half := len(u.think) / 2
	io.WriteString(w, chunk(`{"role":"assistant","content":[`+part(u.think[:half])+`]}`, "null")+
		chunk(`{"content":[`+part(u.think[half:])+`]}`, "null")+
		chunk(`{"content":"","tool_calls":[`+call+`]}`, `"tool_calls"`)+"data: [DONE]\n\n")
}

func (u *mistralToolLoop) last() []byte {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.got[len(u.got)-1]
}

// callTurnSent is the request's assistant message with calls, raw.
func callTurnSent(t *testing.T, body []byte) json.RawMessage {
	t.Helper()
	for _, raw := range sentMessages(t, body) {
		var m map[string]any
		json.Unmarshal(raw, &m)
		if m["role"] == "assistant" && m["tool_calls"] != nil {
			return raw
		}
	}
	t.Fatalf("no assistant message with calls in %s", body)
	return nil
}

// uk.jent on Discord: on Mistral's API a reasoning model thinks again on
// a tool turn only when the turn before has its thinking. Their request
// from the time of the report had 0 reasoning tokens 3 times of 3 without
// it, and reasoning 3 of 3 with it put back by hand. A client that keeps
// no reasoning (Grok Build 2.0) is given the thinking Mistral sent with
// the calls back, as the typed thinking part Mistral takes, never in
// reasoning_content, which it turns away (#494). A client's own thinking,
// in either shape, goes as it would have; another client gets none.
func TestMistralGetsItsThinkingBack(t *testing.T) {
	setup(t, provider.Chat, &fake{})
	up := &mistralToolLoop{think: "The user wants the login bug. main.go has the handler; read it first."}
	us := httptest.NewServer(up)
	defer us.Close()
	chatProvider(t, us.URL, provider.Provider{ID: "mi", Preset: "mistral", Models: []string{"mistral-medium-3.5"}})
	srv := New()
	grok := TokenFor("grok")
	calls := func(id string) string {
		return `[{"id":"` + id + `","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"main.go\"}"}}]`
	}
	thinking := func(s string) string {
		b, _ := json.Marshal(s)
		return `{"type":"thinking","thinking":[{"type":"text","text":` + string(b) + `}]}`
	}
	for _, stream := range []bool{true, false} {
		ask := func(key, extra, id string) (int, string) {
			body := strings.Replace(calledBack(stream, id, "read_file", extra), "ds/deepseek-v4.1-flash", "mi/mistral-medium-3.5", 1)
			return grokBuildAsks(t, srv, key, body)
		}
		code, reply := grokBuildAsks(t, srv, grok, fmt.Sprintf(`{"model":"mi/mistral-medium-3.5","stream":%t,%s,"messages":[
			{"role":"system","content":"You are Grok Build."},
			{"role":"user","content":"where is the login bug?"}]}`, stream, grokTools))
		if code != 200 {
			t.Fatalf("stream %t, first ask: %d %s", stream, code, reply)
		}
		i := strings.Index(reply, `"id":"Mx7q`)
		if i < 0 {
			t.Fatalf("stream %t: no call in %s", stream, reply)
		}
		id := reply[i+6:]
		id = id[:strings.IndexByte(id, '"')]

		code, reply = ask(grok, "", id)
		if code != 200 {
			t.Fatalf("stream %t, the call sent back: %d %s", stream, code, reply)
		}
		sameJSON(t, callTurnSent(t, up.last()), `{"role":"assistant","content":[`+thinking(up.think)+`],"tool_calls":`+calls(id)+`}`)

		// a client that kept it in reasoning_content: its own, once
		if code, reply = ask(grok, `,"reasoning_content":"my own words"`, id); code != 200 {
			t.Fatalf("stream %t, own reasoning: %d %s", stream, code, reply)
		}
		sameJSON(t, callTurnSent(t, up.last()), `{"role":"assistant","content":[`+thinking("my own words")+`],"tool_calls":`+calls(id)+`}`)
		// and as Mistral's own part
		body := strings.Replace(calledBack(stream, id, "read_file", ""), `"content":"","tool_calls"`, `"content":[`+thinking("kept as a part")+`],"tool_calls"`, 1)
		body = strings.Replace(body, "ds/deepseek-v4.1-flash", "mi/mistral-medium-3.5", 1)
		if code, reply = grokBuildAsks(t, srv, grok, body); code != 200 {
			t.Fatalf("stream %t, own part: %d %s", stream, code, reply)
		}
		sameJSON(t, callTurnSent(t, up.last()), `{"role":"assistant","content":[`+thinking("kept as a part")+`],"tool_calls":`+calls(id)+`}`)

		// another agent's key sending the same id is given none of it
		if code, reply = ask(TokenFor("opencode"), "", id); code != 200 {
			t.Fatalf("stream %t, another client: %d %s", stream, code, reply)
		}
		if turn := callTurnSent(t, up.last()); strings.Contains(string(turn), "thinking") {
			t.Errorf("stream %t: another client was given the thinking: %s", stream, turn)
		}
	}
}
