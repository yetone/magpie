package gateway

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// The thread's tools as Codex sends them on a title turn: the two #9096's
// reporter replayed (exec, update_plan), and exec_command, which #6910's
// models called.
const (
	threadToolExec       = `{"type":"function","name":"exec_command","description":"Run a command","parameters":{"type":"object","properties":{"cmd":{"type":"string"}},"required":["cmd"]}}`
	threadToolUpdatePlan = `{"type":"function","name":"update_plan","description":"Update the plan","parameters":{"type":"object","properties":{"plan":{"type":"array","items":{"type":"string"}}},"required":["plan"]}}`
	titleHookTool        = `{"type":"function","name":"set_thread_title","description":"Set the thread's title","parameters":{"type":"object","properties":{"title":{"type":"string"}},"required":["title"]}}`
	titleSchema          = `{"type":"object","properties":{"title":{"type":"string","maxLength":36}},"required":["title"],"additionalProperties":false}`
)

// sideTurnBody is one of Codex's hidden side turns on a model of magpie's,
// offering the thread's tools: in tools (lite false), or as Responses Lite
// sends them, in an additional_tools input item under the "functions"
// namespace (lite true), the shape fromLite lifts back into tools.
func sideTurnBody(lite bool, schema string, tools ...string) string {
	list := "[" + strings.Join(tools, ",") + "]"
	user := `{"type":"message","role":"user","content":[{"type":"input_text","text":"Generate a concise title. User prompt:\nfix the login bug"}]}`
	input, top := "["+user+"]", `"tools":`+list+`,`
	if lite {
		input = `[{"type":"additional_tools","tools":[{"type":"namespace","name":"functions","description":"","tools":` + list + `}]},` + user + `]`
		top = `"tools":[],`
	}
	return `{"model":"fake/m1","stream":true,"input":` + input + `,` + top +
		`"tool_choice":"auto","parallel_tool_calls":true,` +
		`"text":{"format":{"type":"json_schema","name":"codex_output_schema","strict":true,"schema":` + schema + `}}}`
}

// askSide sends body to magpie's Responses API as Codex's side turn of
// source ("" for a turn of the conversation itself).
func askSide(t *testing.T, s *Server, source, body string, lite bool, h http.Header) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v1/responses", strings.NewReader(body))
	if source != "" {
		req.Header.Set("x-codex-turn-metadata", `{"thread_source":"`+source+`","parent_thread_id":"main-chat"}`)
	}
	if lite {
		req.Header.Set(liteHeader, "true")
	}
	for k, vs := range h {
		req.Header[k] = vs
	}
	s.Handler().ServeHTTP(rec, req)
	return rec
}

// sideOffered is the names of the tools a Chat or Responses request
// offers, in tools and in any additional_tools item, namespaces opened.
func sideOffered(t *testing.T, body []byte) []string {
	t.Helper()
	var q struct {
		Tools []json.RawMessage `json:"tools"`
		Input json.RawMessage   `json:"input"`
	}
	if err := json.Unmarshal(body, &q); err != nil {
		t.Fatalf("upstream body: %v: %s", err, body)
	}
	var names []string
	var add func(raw []json.RawMessage)
	add = func(raw []json.RawMessage) {
		for _, r := range raw {
			var tool struct {
				Type     string            `json:"type"`
				Name     string            `json:"name"`
				Tools    []json.RawMessage `json:"tools"`
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			}
			json.Unmarshal(r, &tool)
			switch {
			case tool.Type == "namespace":
				add(tool.Tools)
			case tool.Name != "":
				names = append(names, tool.Name)
			case tool.Function.Name != "":
				names = append(names, tool.Function.Name)
			}
		}
	}
	add(q.Tools)
	var items []struct {
		Type  string            `json:"type"`
		Tools []json.RawMessage `json:"tools"`
	}
	json.Unmarshal(q.Input, &items)
	for _, it := range items {
		if it.Type == additionalToolsItem {
			add(it.Tools)
		}
	}
	return names
}

// threadToolsUp is an upstream that answers as #6910's and #9096's models
// did: offered any of the thread's tools, with answer(true); offered none
// (or the title hook's alone), with answer(false). It keeps each body it
// was sent.
type threadToolsUp struct {
	t      *testing.T
	answer func(tools bool) string
	mu     sync.Mutex
	got    [][]byte
}

func (u *threadToolsUp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	u.mu.Lock()
	u.got = append(u.got, b)
	u.mu.Unlock()
	threadTools := slices.ContainsFunc(sideOffered(u.t, b), func(n string) bool { return n != codexTitleTool })
	w.Header().Set("Content-Type", "text/event-stream")
	io.WriteString(w, u.answer(threadTools))
}

func (u *threadToolsUp) last() []byte {
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.got) == 0 {
		u.t.Fatal("the upstream was never asked")
	}
	return u.got[len(u.got)-1]
}

// sideUpstream points the test provider "fake", speaking proto, at u.
func sideUpstream(t *testing.T, proto provider.Protocol, u *threadToolsUp) {
	t.Helper()
	setup(t, proto, &fake{t: t})
	up := httptest.NewServer(u)
	t.Cleanup(up.Close)
	p, err := provider.Find("fake")
	if err != nil {
		t.Fatal(err)
	}
	switch proto {
	case provider.Chat:
		p.Chat = up.URL + "/v1"
	case provider.Responses:
		p.Responses = up.URL + "/v1"
	}
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
}

// lastSideRecord is the ledger's newest call.
func lastSideRecord(t *testing.T) usage.Record {
	t.Helper()
	var last usage.Record
	for _, u := range usage.Load(time.Time{}) {
		last = u
	}
	return last
}

// #6910 (LiamLopezDev, on qwen-token-plan and workbuddy): offered the
// thread's tools, the title model answered with one of them, stop
// tool_calls, and Codex got no title. Now the title turn offers none of
// them, plain or Lite, and the model's text comes back as the title.
func TestCodexTitleToolCallAnswer(t *testing.T) {
	for _, lite := range []bool{false, true} {
		u := &threadToolsUp{t: t, answer: func(tools bool) string {
			if tools {
				return sse(
					`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"exec_command","arguments":"{\"cmd\":\"git log --oneline -5\"}"}}]}}]}`,
					`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":4210,"completion_tokens":21}}`,
					`data: [DONE]`)
			}
			return sse(
				`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":"Fix login bug"}}]}`,
				`data: {"id":"c1","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":120,"completion_tokens":4}}`,
				`data: [DONE]`)
		}}
		sideUpstream(t, provider.Chat, u)
		s := New()
		rec := askSide(t, s, "thread_title", sideTurnBody(lite, titleSchema, threadToolExec, threadToolUpdatePlan), lite, nil)
		if text, _ := outputText(t, rec.Body.String()); rec.Code != 200 || text != `{"title":"Fix login bug"}` {
			t.Fatalf("lite %v: %d %q, upstream got %s", lite, rec.Code, rec.Body.String(), u.last())
		}
		if names := sideOffered(t, u.last()); len(names) != 0 {
			t.Errorf("lite %v: the title offered %v", lite, names)
		}
		if r := lastSideRecord(t); r.Kind != "thread_title" || r.Error != "" {
			t.Errorf("lite %v: the ledger has %q %q", lite, r.Kind, r.Error)
		}
	}
}

// #9096 (Crazybiaobiao on X, opencode-go/deepseek-v4.1-flash): offered
// exec and update_plan with tool_choice auto, the title model reasoned and
// finished with "output": [] — no message, no call — while the same
// request with "tools": [] was answered {"title": …}. Now the title turn
// is sent that way, plain or Lite.
func TestCodexTitleEmptyCompletedAnswer(t *testing.T) {
	for _, lite := range []bool{false, true} {
		u := &threadToolsUp{t: t, answer: func(tools bool) string {
			if tools {
				return sse(
					`data: {"type":"response.created","response":{"id":"resp_t1","object":"response","status":"in_progress","model":"deepseek-v4.1-flash","output":[]}}`,
					`data: {"type":"response.completed","response":{"id":"resp_t1","object":"response","status":"completed","model":"deepseek-v4.1-flash","output":[],"usage":{"input_tokens":1834,"output_tokens":96,"output_tokens_details":{"reasoning_tokens":96},"total_tokens":1930}}}`)
			}
			return sse(
				`data: {"type":"response.created","response":{"id":"resp_t1","object":"response","status":"in_progress","model":"deepseek-v4.1-flash","output":[]}}`,
				`data: {"type":"response.completed","response":{"id":"resp_t1","object":"response","status":"completed","model":"deepseek-v4.1-flash","output":[{"type":"message","id":"msg_1","role":"assistant","status":"completed","content":[{"type":"output_text","text":"{\"title\":\"Fix login bug\"}","annotations":[]}]}],"usage":{"input_tokens":310,"output_tokens":12,"total_tokens":322}}}`)
		}}
		sideUpstream(t, provider.Responses, u)
		s := New()
		rec := askSide(t, s, "thread_title", sideTurnBody(lite, titleSchema, threadToolExec, threadToolUpdatePlan), lite, nil)
		if text, _ := outputText(t, rec.Body.String()); rec.Code != 200 || text != `{"title":"Fix login bug"}` {
			t.Fatalf("lite %v: %d %q, upstream got %s", lite, rec.Code, rec.Body.String(), u.last())
		}
		got := u.last()
		if names := sideOffered(t, got); len(names) != 0 {
			t.Errorf("lite %v: the title offered %v", lite, names)
		}
		var sent struct {
			Tools  json.RawMessage `json:"tools"`
			Choice string          `json:"tool_choice"`
		}
		json.Unmarshal(got, &sent)
		if string(sent.Tools) != "[]" || sent.Choice != "auto" {
			t.Errorf("lite %v: tools %s, tool_choice %q; want [] and auto, as a compaction's (#1511, #292)", lite, sent.Tools, sent.Choice)
		}
		if r := lastSideRecord(t); r.Kind != "thread_title" || r.Error != "" {
			t.Errorf("lite %v: the ledger has %q %q", lite, r.Kind, r.Error)
		}
	}
}

// A title hook that offers set_thread_title (#4942) keeps it: the request
// offers it alone, and the model's call of it goes back to Codex as a
// normal turn's function_call item, the turn no failed title. A call of a
// thread tool the model wasn't offered is no title and isn't handed on.
func TestCodexTitleKeepsTheHooksTool(t *testing.T) {
	call := func(name string) string {
		return sse(
			`data: {"id":"c1","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"`+name+`","arguments":"{\"title\":\"Fix login bug\"}"}}]}}]}`,
			`data: {"id":"c1","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":30,"completion_tokens":4}}`,
			`data: [DONE]`)
	}
	name := codexTitleTool
	u := &threadToolsUp{t: t, answer: func(bool) string { return call(name) }}
	sideUpstream(t, provider.Chat, u)
	s := New()
	completed := func(rec *httptest.ResponseRecorder) []any {
		t.Helper()
		for _, ev := range events(rec.Body.String()) {
			if ev["type"] == "response.completed" {
				resp, _ := ev["response"].(map[string]any)
				out, _ := resp["output"].([]any)
				return out
			}
		}
		t.Fatalf("no response.completed in %s", rec.Body.String())
		return nil
	}
	for _, lite := range []bool{false, true} {
		name = codexTitleTool
		rec := askSide(t, s, "thread_title", sideTurnBody(lite, titleSchema, threadToolExec, titleHookTool), lite, nil)
		if names := sideOffered(t, u.last()); !slices.Equal(names, []string{codexTitleTool}) {
			t.Fatalf("lite %v: tools %v, want only %s: %s", lite, names, codexTitleTool, u.last())
		}
		out := completed(rec)
		if len(out) != 1 {
			t.Fatalf("lite %v: output %#v, want the one function_call", lite, out)
		}
		item, _ := out[0].(map[string]any)
		if item["type"] != "function_call" || item["call_id"] != "call_1" || item["name"] != codexTitleTool || item["arguments"] != `{"title":"Fix login bug"}` {
			t.Fatalf("lite %v: the call went back as %#v", lite, item)
		}
		if id, _ := item["id"].(string); !strings.HasPrefix(id, "fc_") {
			t.Errorf("lite %v: item id %q, want fc_ as a normal turn's", lite, id)
		}
		if r := lastSideRecord(t); r.Kind != "thread_title" || r.Error != "" {
			t.Errorf("lite %v: the ledger has %q %q", lite, r.Kind, r.Error)
		}
	}

	name = "exec_command"
	rec := askSide(t, s, "thread_title", sideTurnBody(false, titleSchema, threadToolExec, titleHookTool), false, nil)
	if out := completed(rec); len(out) != 0 {
		t.Fatalf("a call of a tool not offered went to Codex: %#v", out)
	}
	if r := lastSideRecord(t); !strings.Contains(r.Error, "no text") {
		t.Errorf("a call of another tool is no title; the ledger has %q", r.Error)
	}
}

// Every side turn magpie answers by its own model and rebuilds from the
// model's text — description, summary, commit message and pull request
// text, prediction — is sent with none of the thread's tools, plain or Lite.
func TestCodexSideTurnsOfferNoThreadTools(t *testing.T) {
	u := &threadToolsUp{t: t, answer: func(tools bool) string {
		if tools {
			return sse(
				`data: {"id":"c1","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"exec_command","arguments":"{\"cmd\":\"ls\"}"}}]}}]}`,
				`data: {"id":"c1","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":30,"completion_tokens":4}}`,
				`data: [DONE]`)
		}
		return sse(
			`data: {"id":"c1","choices":[{"index":0,"delta":{"content":"Fixed the login bug"}}]}`,
			`data: {"id":"c1","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":30,"completion_tokens":4}}`,
			`data: [DONE]`)
	}}
	sideUpstream(t, provider.Chat, u)
	s := New()
	for _, c := range []struct{ source, schema, want string }{
		{"thread_description", sideDescriptionSchema, `"description":"Fixed the login bug"`},
		{"thread_summary", sideSummarySchema, `"summary":"Fixed the login bug"`},
		{"commit_message", `{"type":"object","properties":{"message":{"type":"string"}},"required":["message"],"additionalProperties":false}`, `"message":"Fixed the login bug"`},
		{"pull_request_message", `{"type":"object","properties":{"title":{"type":"string"},"body":{"type":"string"}},"required":["title","body"],"additionalProperties":false}`, `Fixed the login bug`},
		{"composer_predictions", `{"type":"object","properties":{"suggestion":{"type":["string","null"]}},"required":["suggestion"],"additionalProperties":false}`, `"suggestion"`},
	} {
		for _, lite := range []bool{false, true} {
			rec := askSide(t, s, c.source, sideTurnBody(lite, c.schema, threadToolExec, threadToolUpdatePlan), lite, nil)
			if rec.Code != 200 {
				t.Fatalf("%s lite %v: %d %s", c.source, lite, rec.Code, rec.Body.String())
			}
			if names := sideOffered(t, u.last()); len(names) != 0 {
				t.Errorf("%s lite %v offered %v", c.source, lite, names)
			}
			if text, _ := outputText(t, rec.Body.String()); !strings.Contains(text, c.want) {
				t.Errorf("%s lite %v: answer %q, want %s", c.source, lite, text, c.want)
			}
		}
	}
}

// Only the side turns magpie answers change: a turn of the conversation
// itself goes with every tool it offered, and a side turn to a relay set to
// take Codex's requests as sent (#1758) goes with Codex's tools as Codex
// sent them, as one to a ChatGPT account or OpenAI's API does
// (sideToolsKept): Codex's own title turn carries them there.
func TestCodexSideToolsOnlyOnMagpiesSideTurns(t *testing.T) {
	u := &threadToolsUp{t: t, answer: func(bool) string {
		return sse(
			`data: {"type":"response.completed","response":{"id":"r1","status":"completed","output":[{"type":"message","id":"msg_1","role":"assistant","status":"completed","content":[{"type":"output_text","text":"{\"title\":\"Fix login bug\"}","annotations":[]}]}],"usage":{"input_tokens":30,"output_tokens":4}}}`)
	}}
	sideUpstream(t, provider.Responses, u)
	s := New()

	askSide(t, s, "", sideTurnBody(false, titleSchema, threadToolExec, threadToolUpdatePlan), false, nil)
	if names := sideOffered(t, u.last()); !slices.Equal(names, []string{"exec_command", "update_plan"}) {
		t.Fatalf("a conversation's turn offered %v: %s", names, u.last())
	}

	p, err := provider.Find("fake")
	if err != nil {
		t.Fatal(err)
	}
	p.CodexAsSent = true
	if err := provider.Save(*p); err != nil {
		t.Fatal(err)
	}
	codex := http.Header{"User-Agent": {"codex_cli_rs/0.174.0 (Mac OS 26.2.0; arm64)"}, "Originator": {"codex_cli_rs"}}
	for _, lite := range []bool{false, true} {
		body := sideTurnBody(lite, titleSchema, threadToolExec, threadToolUpdatePlan)
		rec := askSide(t, s, "thread_title", body, lite, codex)
		if text, _ := outputText(t, rec.Body.String()); text != `{"title":"Fix login bug"}` {
			t.Fatalf("as sent, lite %v: %q", lite, rec.Body.String())
		}
		got := u.last()
		if names := sideOffered(t, got); !slices.Equal(names, []string{"exec_command", "update_plan"}) {
			t.Errorf("as sent, lite %v: tools %v", lite, names)
		}
		if lite != bytes.Contains(got, []byte(`"additional_tools"`)) {
			t.Errorf("as sent, lite %v: the Lite item kept %v: %s", lite, !lite, got)
		}
	}

	in := http.Header{"User-Agent": {"codex_cli_rs/0.174.0"}}
	for _, c := range []struct {
		p    provider.Provider
		kept bool
	}{
		{codexAccount(), true},
		{provider.Provider{ID: "openai", Key: "k", Responses: "https://api.openai.com/v1"}, true},
		{provider.Provider{ID: "relay", Key: "k", Responses: "https://relay.example/v1", CodexAsSent: true}, true},
		{provider.Provider{ID: "opencode-go", Key: "k", Responses: "https://opencode.ai/zen/go/v1"}, false},
	} {
		if got := sideToolsKept(c.p, in, "m"); got != c.kept {
			t.Errorf("%s: kept %v, want %v", c.p.ID, got, c.kept)
		}
	}
}

// codexSideBody keeps the hook's tool wherever Codex put it, as a plain
// function, and leaves a body offering no tool byte for byte.
func TestCodexSideBody(t *testing.T) {
	bare := `{"model":"m","input":[{"type":"message","role":"user","content":"hi"}],"text":{"format":{"type":"text"}}}`
	if got := codexSideBody([]byte(bare), codexTitleTool); string(got) != bare {
		t.Errorf("a body offering no tool changed: %s", got)
	}
	nested := `{"model":"m","input":[{"type":"additional_tools","tools":[{"type":"namespace","name":"functions","tools":[` + threadToolExec + `,` + titleHookTool + `]},{"type":"namespace","name":"codex_app","tools":[` + titleHookTool + `]}]},{"type":"message","role":"user","content":"hi"}],"tools":[]}`
	got := codexSideBody([]byte(nested), codexTitleTool)
	var q struct {
		Tools []map[string]any `json:"tools"`
		Input []map[string]any `json:"input"`
	}
	if err := json.Unmarshal(got, &q); err != nil {
		t.Fatal(err)
	}
	if len(q.Tools) != 1 || q.Tools[0]["name"] != codexTitleTool || q.Tools[0]["type"] != "function" {
		t.Errorf("tools %v, want set_thread_title alone, a plain function", q.Tools)
	}
	if len(q.Input) != 1 || q.Input[0]["type"] != "message" {
		t.Errorf("input %v, want the message alone", q.Input)
	}
}
