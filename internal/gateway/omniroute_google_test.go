package gateway

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// poeGoogleRefusal is Poe's 400 for a body with Gemini's google field in
// it, behind OmniRoute, as #7821's reporter got it.
const poeGoogleRefusal = `[400]: This bot does not support these request fields: google`

// omniRoute is a local multi-backend router (OmniRoute on the LAN, #7935)
// serving poe/gemini-4-hydrogen, a Gemini-looking id on a private host
// that geminiCompat takes for Gemini's own, and g4h, an alias of the same
// Poe model. A request that hasn't had a tool result yet is answered with
// a web_search call, one after it with text. A body with extra_body (the
// thinking_config) gets Poe's 400. One with a tool call's extra_content
// gets nested's reply: a 500 "Internal server error" as the reporter saw,
// which magpie can't learn from, or Poe's 400 again. Only the full id is
// refused: OmniRoute is told the alias's backend another way, which is
// what the reporter saw (g4h answered).
type omniRoute struct {
	mu     sync.Mutex
	bodies []map[string]any
	nested func(w http.ResponseWriter)
	// gemini is a LAN proxy in front of Gemini 3 instead: it takes no
	// extra_body, and a replayed call must carry its signature
	gemini bool
}

func (o *omniRoute) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var b map[string]any
	json.Unmarshal(raw, &b)
	o.mu.Lock()
	o.bodies = append(o.bodies, b)
	o.mu.Unlock()
	model, _ := b["model"].(string)
	msgs, _ := b["messages"].([]any)
	afterTool := false
	if len(msgs) > 0 {
		last, _ := msgs[len(msgs)-1].(map[string]any)
		afterTool = last["role"] == "tool"
	}
	switch {
	case o.gemini && b["extra_body"] != nil:
		w.WriteHeader(400)
		io.WriteString(w, `{"error":{"message":"Unrecognized request argument supplied: extra_body","type":"invalid_request_error"}}`)
		return
	case o.gemini && afterTool && !bytes.Contains(raw, []byte(`"thought_signature"`)):
		w.WriteHeader(400)
		io.WriteString(w, `{"error":{"code":400,"message":"Function call is missing a thought_signature in functionCall parts. This is required for tools to work correctly.","status":"INVALID_ARGUMENT"}}`)
		return
	case !o.gemini && model == "poe/gemini-4-hydrogen" && b["extra_body"] != nil:
		w.WriteHeader(400)
		io.WriteString(w, poeGoogleRefusal)
		return
	case !o.gemini && model == "poe/gemini-4-hydrogen" && bytes.Contains(raw, []byte(`"extra_content"`)):
		o.nested(w)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	if !afterTool {
		io.WriteString(w, sse(
			`data: {"id":"c","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"web_search","arguments":"{\"query\":\"IANA example domains\"}"}}]}}]}`,
			`data: {"id":"c","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":30,"completion_tokens":7}}`,
			`data: [DONE]`))
		return
	}
	io.WriteString(w, sse(
		`data: {"id":"d","choices":[{"index":0,"delta":{"role":"assistant","content":"example.com is reserved by IANA."}}]}`,
		`data: {"id":"d","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`,
		`data: [DONE]`))
}

// afterSearch is every body sent after a tool result, oldest first.
func (o *omniRoute) afterSearch() []map[string]any {
	o.mu.Lock()
	defer o.mu.Unlock()
	var out []map[string]any
	for _, b := range o.bodies {
		msgs, _ := b["messages"].([]any)
		if len(msgs) == 0 {
			continue
		}
		if last, _ := msgs[len(msgs)-1].(map[string]any); last["role"] == "tool" {
			out = append(out, b)
		}
	}
	return out
}

// callExtra is the extra_content of the body's assistant tool calls, "" for
// none.
func callExtra(b map[string]any) string {
	msgs, _ := b["messages"].([]any)
	for _, m := range msgs {
		mm, _ := m.(map[string]any)
		calls, _ := mm["tool_calls"].([]any)
		for _, c := range calls {
			if x, ok := c.(map[string]any)["extra_content"]; ok {
				j, _ := json.Marshal(x)
				return string(j)
			}
		}
	}
	return ""
}

// serveOmniRoute saves the OmniRoute provider and a search API, and gives
// a Codex-shaped web search turn on model.
func serveOmniRoute(t *testing.T, o *omniRoute) func(model, reasoning string) (int, string) {
	t.Helper()
	fresh(t)
	up := httptest.NewServer(o)
	t.Cleanup(up.Close)
	apis := newSearchAPIs(t)
	// a LAN address as the reporter's: 127.0.0.1 takes geminiCompat's
	// same branch (loopback or private)
	if err := provider.Save(provider.Provider{ID: "home-c", Name: "OmniRoute", Key: "k",
		Models: []string{"poe/gemini-4-hydrogen", "g4h"}, Chat: up.URL}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetSearchAPI(apis.api("tavily", "tvly-k")); err != nil {
		t.Fatal(err)
	}
	s := New()
	return func(model, reasoning string) (int, string) {
		return postTo(t, s, "/v1/responses", `{"model":"home-c/`+model+`","stream":true,`+reasoning+`
			"input":[{"role":"user","content":"Use built-in web search once for IANA example domains, then give me one sourced fact."}],
			"tools":[{"type":"web_search"}]}`)
	}
}

const codexReasoning = `"reasoning":{"effort":"high","summary":"auto"},`

func searchedTurnDone(t *testing.T, what string, code int, out string) {
	t.Helper()
	if code != 200 || !strings.Contains(out, "response.web_search_call.completed") || !strings.Contains(out, "example.com is reserved by IANA.") ||
		!strings.Contains(out, "response.completed") || strings.Contains(out, "response.failed") {
		t.Fatalf("%s: the searched turn didn't finish: %d %s", what, code, out)
	}
}

// #7935: Codex on a Gemini-named OmniRoute model (Poe behind it). The
// first ask's thinking_config got Poe's 400 and was dropped (#7821), but
// the web_search call replayed after the search still carried
// extra_content.google.thought_signature, and the turn ended in
// response.failed server_error "Internal server error" after
// response.web_search_call.completed. Poe's refusal said it takes no
// google field, so the replayed call goes without one; g4h, with no
// gemini in it, never had one.
func TestWebSearchAfterGoogleRefused(t *testing.T) {
	o := &omniRoute{nested: func(w http.ResponseWriter) {
		w.WriteHeader(500)
		io.WriteString(w, `{"error":{"message":"Internal server error","type":"server_error"}}`)
	}}
	ask := serveOmniRoute(t, o)
	for _, model := range []string{"poe/gemini-4-hydrogen", "g4h"} {
		code, out := ask(model, codexReasoning)
		searchedTurnDone(t, model, code, out)
		after := o.afterSearch()
		if len(after) == 0 {
			t.Fatalf("%s: nothing was asked after the search", model)
		}
		for _, b := range after {
			if x := callExtra(b); x != "" {
				t.Fatalf("%s: the replayed search call went out with extra_content %s", model, x)
			}
			if b["extra_body"] != nil {
				t.Fatalf("%s: the ask after the search went out with extra_body", model)
			}
		}
	}
}

// A turn that asks for no thinking sends no thinking_config to learn the
// refusal from: the replayed call's extra_content.google is the one Poe
// turns away, and that refusal is learned instead, asked again once
// without, and not sent again for the model.
func TestWebSearchGoogleRefusedWithoutThinking(t *testing.T) {
	o := &omniRoute{nested: func(w http.ResponseWriter) {
		w.WriteHeader(400)
		io.WriteString(w, poeGoogleRefusal)
	}}
	ask := serveOmniRoute(t, o)
	code, out := ask("poe/gemini-4-hydrogen", "")
	searchedTurnDone(t, "first turn", code, out)
	after := o.afterSearch()
	if len(after) != 2 || callExtra(after[0]) == "" || callExtra(after[1]) != "" {
		t.Fatalf("want the replayed call once with its signature, refused, then once without; got %d asks after the search: %v", len(after), after)
	}
	code, out = ask("poe/gemini-4-hydrogen", "")
	searchedTurnDone(t, "second turn", code, out)
	if after = o.afterSearch(); len(after) != 3 || callExtra(after[2]) != "" {
		t.Fatalf("the second turn's replayed call: %d asks after the search: %v", len(after), after[len(after)-1])
	}
}

// A proxy on the LAN in front of Gemini 3 that turns thinking_config
// away for its own reasons is still Gemini behind: the replayed call keeps
// its thought signature, which Gemini 3 turns the round away without.
// Only a refusal saying there is no google field at all drops it.
func TestWebSearchSignatureKeptWhereOnlyThinkingConfigRefused(t *testing.T) {
	o := &omniRoute{gemini: true}
	ask := serveOmniRoute(t, o)
	code, out := ask("poe/gemini-4-hydrogen", codexReasoning)
	searchedTurnDone(t, "gemini proxy", code, out)
	after := o.afterSearch()
	if len(after) != 1 || !strings.Contains(callExtra(after[0]), skipSignature) {
		t.Fatalf("the replayed call lost its signature: %v", after)
	}
}

// A Chat client's own history on the same route (passthrough): magpie
// gives its unsigned call Gemini's skip signature, which Poe turns away.
// Asked again once without, and from then on sent without.
func TestChatCallsAfterGoogleRefused(t *testing.T) {
	o := &omniRoute{nested: func(w http.ResponseWriter) {
		w.WriteHeader(400)
		io.WriteString(w, poeGoogleRefusal)
	}}
	fresh(t)
	up := httptest.NewServer(o)
	t.Cleanup(up.Close)
	if err := provider.Save(provider.Provider{ID: "home-c", Name: "OmniRoute", Key: "k",
		Models: []string{"poe/gemini-4-hydrogen"}, Chat: up.URL}); err != nil {
		t.Fatal(err)
	}
	s := New()
	body := `{"model":"home-c/poe/gemini-4-hydrogen","stream":true,"messages":[
		{"role":"user","content":"Search IANA example domains."},
		{"role":"assistant","content":null,"tool_calls":[{"id":"call_1","type":"function","function":{"name":"web_search","arguments":"{\"query\":\"IANA example domains\"}"}}]},
		{"role":"tool","tool_call_id":"call_1","content":"example.com is reserved by IANA."}],
		"tools":[{"type":"function","function":{"name":"web_search","parameters":{"type":"object"}}}]}`
	for turn := 1; turn <= 2; turn++ {
		code, out := postTo(t, s, "/v1/chat/completions", body)
		if code != 200 || !strings.Contains(out, "example.com is reserved by IANA.") {
			t.Fatalf("turn %d: %d %s", turn, code, out)
		}
	}
	after := o.afterSearch()
	if len(after) != 3 || callExtra(after[0]) == "" || callExtra(after[1]) != "" || callExtra(after[2]) != "" {
		t.Fatalf("want one ask with the signature, refused, then each without; got %d: %v", len(after), after)
	}
}

// Only a refusal of the google field itself is read as the backend taking
// none; Google's own errors, and a refusal of thinking_config alone,
// aren't.
func TestRefusesGoogleFields(t *testing.T) {
	for _, c := range []struct {
		name   string
		status int
		body   string
		want   bool
	}{
		{"poe plain", 400, poeGoogleRefusal, true},
		{"poe behind omniroute", 400, `OmniRoute: 400 Bad Request: ` + poeGoogleRefusal, true},
		{"poe json", 400, `{"error":{"message":"` + poeGoogleRefusal + `"}}`, true},
		{"poe as 500", 500, poeGoogleRefusal, false},
		{"reporter's 500", 500, `{"error":{"message":"Internal server error","type":"server_error"}}`, false},
		{"extra_body", 400, `{"error":{"message":"Unrecognized request argument supplied: extra_body"}}`, false},
		{"gemini missing signature", 400, `{"error":{"code":400,"message":"Function call is missing a thought_signature in functionCall parts.","status":"INVALID_ARGUMENT"}}`, false},
		{"gemini bad signature", 400, `{"error":{"code":400,"message":"Thought signature is not valid.","status":"INVALID_ARGUMENT"}}`, false},
		{"gemini nested name", 400, `{"error":{"code":400,"message":"Invalid JSON payload received. Unknown name \"google\" at 'messages[1].tool_calls[0].extra_content': Cannot find field.","status":"INVALID_ARGUMENT"}}`, false},
		{"google link", 400, `{"error":{"message":"Invalid argument. See https://ai.google.dev/gemini-api/docs"}}`, false},
		{"empty", 400, ``, false},
		{"cut short", 400, `{"error":{"message":"This bot does not supp`, false},
	} {
		if got := refusesGoogleFields(c.status, []byte(c.body)); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
