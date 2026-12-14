package gateway

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/sessions"
	"github.com/yetone/magpie/internal/usage"
)

// The Sessions page's "Only what I typed" (choco9527 on Discord): every
// request shape the gateway records is searched for the user's own words
// only. Each session below holds a word in its system prompt, in history
// sent again, in the model's reply, in a tool's result, in what the agent
// put in beside the user's words and in a call the agent made for itself,
// and the whole search finds every one of them; only what the user typed
// is found when it searches typed.
func TestTypedSearchFindsOnlyWhatTheUserTyped(t *testing.T) {
	fresh(t)
	if err := sessions.SetGatewayRecording(true, false); err != nil {
		t.Fatal(err)
	}
	record := func(proto provider.Protocol, path, ua, session string, headers map[string]string, body, reply string) {
		t.Helper()
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.Header.Set("User-Agent", ua)
		r.Header.Set(SessionHeader, session)
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		sink, done := recordConversation(httptest.NewRecorder(), r, proto, []byte(body))
		sink.Write([]byte(reply))
		done()
	}
	const tools = `"tools":[{"name":"Bash","description":"run","input_schema":{"type":"object"}}]`

	// Claude Code, Messages
	claude := "claude-cli/2.1.0 (external, cli)"
	record(provider.Anthropic, "/v1/messages", claude, "c1", nil,
		`{"model":"m","system":"sysword rules",`+tools+`,"messages":[{"role":"user","content":"first ask kiwi"}]}`,
		`{"content":[{"type":"text","text":"replyword"}]}`)
	record(provider.Anthropic, "/v1/messages", claude, "c1", nil,
		`{"model":"m","system":"sysword rules",`+tools+`,"messages":[{"role":"user","content":"first ask kiwi"},{"role":"assistant","content":"replyword"},`+
			`{"role":"user","content":[{"type":"text","text":"<system-reminder>reminderword</system-reminder>"},{"type":"text","text":"giraffe please"}]}]}`,
		`{"content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls"}}]}`)
	// the tool's result carries the turn on: the user asked nothing
	record(provider.Anthropic, "/v1/messages", claude, "c1", nil,
		`{"model":"m","system":"sysword rules",`+tools+`,"messages":[{"role":"user","content":"giraffe please"},{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{}}]},`+
			`{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"toolword"}]}]}`,
		`{"content":[{"type":"text","text":"done"}]}`)
	// a subagent's task, written by the model
	record(provider.Anthropic, "/v1/messages", claude, "c1", map[string]string{"X-Claude-Code-Agent-Id": "a1"},
		`{"model":"m","system":"sysword",`+tools+`,"messages":[{"role":"user","content":"subagentword task"}]}`,
		`{"content":[{"type":"text","text":"ok"}]}`)
	// a title, with no tools
	record(provider.Anthropic, "/v1/messages", claude, "c1", nil,
		`{"model":"m","max_tokens":512,"system":"Generate a title","messages":[{"role":"user","content":"titleword for giraffe please"}]}`,
		`{"content":[{"type":"text","text":"Giraffe"}]}`)
	// what Claude Code says on going on after a compaction
	record(provider.Anthropic, "/v1/messages", claude, "c1", nil,
		`{"model":"m","system":"sysword",`+tools+`,"messages":[{"role":"user","content":"This session is being continued from a previous conversation. summaryword"}]}`,
		`{"content":[{"type":"text","text":"ok"}]}`)

	// Codex, Responses
	codex := "codex_cli_rs/0.171.0"
	codexBody := func(last string) string {
		return `{"model":"gpt-5.5","instructions":"sysword","tools":[{"type":"function","name":"shell","parameters":{}}],"input":[` +
			`{"type":"message","role":"developer","content":[{"type":"input_text","text":"developerword"}]},` +
			`{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>envword</environment_context>"}]},` +
			`{"type":"message","role":"user","content":[{"type":"input_text","text":"earlier lion"}]},` +
			`{"type":"message","role":"assistant","content":[{"type":"output_text","text":"replyword"}]},` + last + `]}`
	}
	codexReply := `{"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"replyword"}]}]}`
	record(provider.Responses, "/v1/responses", codex, "x1", nil,
		codexBody(`{"type":"message","role":"user","content":[{"type":"input_text","text":"codex tiger"}]}`), codexReply)
	record(provider.Responses, "/v1/responses", codex, "x1", nil,
		codexBody(`{"type":"function_call","call_id":"c","name":"shell","arguments":"{}"},{"type":"function_call_output","call_id":"c","output":"toolword"}`), codexReply)
	record(provider.Responses, "/v1/responses", codex, "x1", map[string]string{"X-Openai-Subagent": "thread_title"},
		codexBody(`{"type":"message","role":"user","content":[{"type":"input_text","text":"titleword"}]}`), codexReply)
	record(provider.Responses, "/v1/responses", codex, "x1", map[string]string{"X-Openai-Subagent": "guardian"},
		codexBody(`{"type":"message","role":"user","content":[{"type":"input_text","text":"guardianword"}]}`), codexReply)

	// Gemini CLI
	record(provider.Gemini, "/v1beta/models/m:generateContent", "GeminiCLI/0.30.0", "g1", nil,
		`{"systemInstruction":{"parts":[{"text":"sysword"}]},"contents":[{"role":"user","parts":[{"text":"earlier lion"}]},{"role":"model","parts":[{"text":"replyword"}]},`+
			`{"role":"user","parts":[{"text":"gemini otter"}]}]}`,
		`{"candidates":[{"content":{"role":"model","parts":[{"text":"replyword"}]}}]}`)
	record(provider.Gemini, "/v1beta/models/m:generateContent", "GeminiCLI/0.30.0", "g1", nil,
		`{"systemInstruction":{"parts":[{"text":"sysword"}]},"contents":[{"role":"user","parts":[{"text":"gemini otter"}]},{"role":"model","parts":[{"functionCall":{"name":"ls","args":{}}}]},`+
			`{"role":"user","parts":[{"functionResponse":{"name":"ls","response":{"out":"toolword"}}}]}]}`,
		`{"candidates":[{"content":{"role":"model","parts":[{"text":"done"}]}}]}`)

	// an OpenAI Chat client
	record(provider.Chat, "/v1/chat/completions", "review-client/1", "o1", nil,
		`{"model":"m","messages":[{"role":"system","content":"sysword"},{"role":"user","content":"earlier lion"},{"role":"assistant","content":"replyword"},{"role":"user","content":"chat panda"}]}`,
		`{"choices":[{"message":{"role":"assistant","content":"replyword"}}]}`)
	record(provider.Chat, "/v1/chat/completions", "review-client/1", "o1", nil,
		`{"model":"m","messages":[{"role":"system","content":"sysword"},{"role":"user","content":"chat panda"},{"role":"assistant","tool_calls":[{"id":"t","type":"function","function":{"name":"ls","arguments":"{}"}}]},{"role":"tool","tool_call_id":"t","content":"toolword"}]}`,
		`{"choices":[{"message":{"role":"assistant","content":"done"}}]}`)

	// turns recorded before a turn said its kind: a Claude Code title with
	// no tools, and a turn of the user's
	legacy := func(input ...sessions.Part) {
		turn := sessions.GatewayTurn{Agent: "claude", Session: "l1", Time: time.Now(), Model: "m", Status: 200, Input: input,
			Output: []sessions.Part{{Role: "assistant", Kind: "text", Text: "replyword"}}}
		if err := sessions.SaveGatewayTurnGeneration(turn, sessions.GatewayRecordingGeneration()); err != nil {
			t.Fatal(err)
		}
	}
	legacy(sessions.Part{Role: "system", Kind: "context", Name: "System prompt", Text: "Generate a title"},
		sessions.Part{Role: "user", Kind: "text", Text: "titleword"})
	legacy(sessions.Part{Role: "system", Kind: "context", Name: "System prompt", Text: "sysword"},
		sessions.Part{Role: "system", Kind: "context", Name: "Tools", Text: "Bash"},
		sessions.Part{Role: "user", Kind: "text", Text: "legacy heron"})

	ctx := context.Background()
	for _, tc := range []struct {
		agent, id string
		typed     []string // found
		// found by the whole search only; lion is only in history sent
		// again, its own turn never recorded
		not []string
	}{
		{usage.AgentOf(claude), "c1", []string{"kiwi", "giraffe"}, []string{"sysword", "replyword", "reminderword", "toolword", "subagentword", "titleword", "summaryword"}},
		{usage.AgentOf(codex), "x1", []string{"tiger"}, []string{"lion", "sysword", "developerword", "envword", "replyword", "toolword", "titleword", "guardianword"}},
		{usage.AgentOf("GeminiCLI/0.30.0"), "g1", []string{"otter"}, []string{"lion", "sysword", "replyword", "toolword"}},
		{"review-client", "o1", []string{"panda"}, []string{"lion", "sysword", "replyword", "toolword"}},
		{"claude", "l1", []string{"heron"}, []string{"sysword", "titleword", "replyword"}},
	} {
		for _, w := range tc.typed {
			if _, ok, err := sessions.SearchGatewayTyped(ctx, tc.agent, tc.id, w); !ok || err != nil {
				t.Errorf("%s %s: %q, typed by the user, not found: %v", tc.agent, tc.id, w, err)
			}
		}
		for _, w := range tc.not {
			if _, ok, err := sessions.SearchGatewayTyped(ctx, tc.agent, tc.id, w); ok || err != nil {
				t.Errorf("%s %s: %q, not typed by the user, found: %v", tc.agent, tc.id, w, err)
			}
			// the whole search still finds it, so the word was recorded
			if tc.id == "l1" || w == "sysword" || w == "reminderword" || w == "envword" || w == "developerword" {
				continue // shown apart from the transcript's words
			}
			if _, ok, err := sessions.SearchGateway(ctx, tc.agent, tc.id, w); !ok || err != nil {
				t.Errorf("%s %s: %q not recorded: %v", tc.agent, tc.id, w, err)
			}
		}
	}
}
