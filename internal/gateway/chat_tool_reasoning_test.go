package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/provider"
)

// deepseekRefuseToolTurns answers as DeepSeek's Chat API does in thinking
// mode (checked against api.deepseek.com, October 2026): a tool call made
// since the user's last message that comes back without reasoning_content
// turns the whole request away, as does a reply to a tool result without
// it, while an empty one, another reply's, or one
// from before the user's last message missing are taken.
func deepseekRefuseToolTurns(body []byte) (int, string) {
	var q struct {
		Messages []map[string]json.RawMessage `json:"messages"`
	}
	json.Unmarshal(body, &q)
	last := -1
	for i, m := range q.Messages {
		if string(m["role"]) == `"user"` {
			last = i
		}
	}
	afterTool := false
	for _, m := range q.Messages[last+1:] {
		// a reply to a tool result too (checked 2026-10-12, #1822)
		if string(m["role"]) == `"assistant"` && (len(m["tool_calls"]) > 0 || afterTool) && m["reasoning_content"] == nil {
			return 400, `{"error":{"message":"The ` + "`reasoning_content`" + ` in the thinking mode must be passed back to the API. (request_id: 06048513-d7c7-4cdf-9998-47bfc20484e6)","type":"invalid_request_error","param":null,"code":"invalid_request_error"}}`
		}
		afterTool = string(m["role"]) == `"tool"`
	}
	return 0, ""
}

const timeCall = `{"id":"call_1","type":"function","function":{"name":"get_time","arguments":"{}"}}`

// the issue's request: OpenCode continuing a turn whose tool calls it has
// no thinking for (one another model made), and one that has its own
const toolTurnsNoReasoning = `{"model":"%s","stream":false,"tools":[{"type":"function","function":{"name":"get_time","parameters":{"type":"object","properties":{}}}}],"messages":[
	{"role":"user","content":"hi"},
	{"role":"assistant","content":"Hello!"},
	{"role":"user","content":"what time is it? twice"},
	{"role":"assistant","content":null,"tool_calls":[` + timeCall + `]},
	{"role":"tool","tool_call_id":"call_1","content":"12:00"},
	{"role":"assistant","content":null,"tool_calls":[{"id":"call_2","type":"function","function":{"name":"get_time","arguments":"{}"}}],"reasoning_content":"Once more."},
	{"role":"tool","tool_call_id":"call_2","content":"12:01"},
	{"role":"assistant","content":null,"tool_calls":[{"id":"call_3","type":"function","function":{"name":"get_time","arguments":"{}"}}],"reasoning":"OpenRouter's field."},
	{"role":"tool","tool_call_id":"call_3","content":"12:02"}]}`

func chatProvider(t *testing.T, up string, p provider.Provider) {
	t.Helper()
	p.Name, p.Key, p.Chat = p.ID, "k", up+"/v1"
	if err := provider.Save(p); err != nil {
		t.Fatal(err)
	}
}

// A Chat request relayed as it came to a DeepSeek model, here behind
// OpenCode Go whose host doesn't say DeepSeek, gives every tool call
// without reasoning_content one, so DeepSeek takes it (#1462). The
// thinking a turn has keeps it, one sent in reasoning goes there instead,
// and every other message goes as it was sent.
func TestChatToolTurnWithoutReasoningRelayed(t *testing.T) {
	f := &fake{t: t, reply: chatWholeOK, ctype: "application/json", refuse: deepseekRefuseToolTurns}
	up := setup(t, provider.Chat, f)
	chatProvider(t, up.URL, provider.Provider{ID: "go", Models: []string{"deepseek-v4.1-flash", "glm-5.2"}})
	srv := New()
	for _, model := range []string{"go/deepseek-v4.1-flash", "group/flash"} {
		if model == "group/flash" {
			if err := provider.SaveGroup(provider.Group{ID: "flash", Name: "Flash", Members: []string{"go/deepseek-v4.1-flash"}, Routing: provider.Ordered}); err != nil {
				t.Fatal(err)
			}
		}
		f.calls = 0
		code, body := postTo(t, srv, "/v1/chat/completions", strings.Replace(toolTurnsNoReasoning, "%s", model, 1))
		if code != 200 || f.calls != 1 {
			t.Fatalf("%s: %d after %d calls: %s", model, code, f.calls, body)
		}
		ms := sentMessages(t, f.got)
		sameJSON(t, ms[1], `{"role":"assistant","content":"Hello!"}`)
		sameJSON(t, ms[3], `{"role":"assistant","content":null,"tool_calls":[`+timeCall+`],"reasoning_content":" "}`)
		sameJSON(t, ms[5], `{"role":"assistant","content":null,"tool_calls":[{"id":"call_2","type":"function","function":{"name":"get_time","arguments":"{}"}}],"reasoning_content":"Once more."}`)
		sameJSON(t, ms[7], `{"role":"assistant","content":null,"tool_calls":[{"id":"call_3","type":"function","function":{"name":"get_time","arguments":"{}"}}],"reasoning_content":"OpenRouter's field."}`)
		sameJSON(t, ms[4], `{"role":"tool","tool_call_id":"call_1","content":"12:00"}`)
	}

	// another model on the same relay is sent the messages as they came
	f.refuse = nil
	code, body := postTo(t, srv, "/v1/chat/completions", strings.Replace(toolTurnsNoReasoning, "%s", "go/glm-5.2", 1))
	if code != 200 {
		t.Fatalf("glm: %d: %s", code, body)
	}
	if strings.Contains(string(f.got), `"reasoning_content":" "`) || strings.Count(string(f.got), "reasoning_content") != 1 {
		t.Errorf("glm was given reasoning: %s", f.got)
	}
}

// Mistral, which turns reasoning_content away (#494), is given none for a
// tool call without thinking.
func TestChatToolTurnWithoutReasoningNotForMistral(t *testing.T) {
	f := &fake{t: t, reply: chatWholeOK, ctype: "application/json", refuse: mistralRefuseMessages}
	up := setup(t, provider.Chat, f)
	chatProvider(t, up.URL, provider.Provider{ID: "mistral", Preset: "mistral", Models: []string{"mistral-medium-3.5"}})
	code, body := postTo(t, New(), "/v1/chat/completions", `{"model":"mistral/mistral-medium-3.5","stream":false,"messages":[
		{"role":"user","content":"what time is it?"},
		{"role":"assistant","content":null,"tool_calls":[`+timeCall+`]},
		{"role":"tool","tool_call_id":"call_1","content":"12:00"}]}`)
	if code != 200 || f.calls != 1 {
		t.Fatalf("%d after %d calls: %s", code, f.calls, body)
	}
	sameJSON(t, sentMessages(t, f.got)[1], `{"role":"assistant","content":null,"tool_calls":[`+timeCall+`]}`)
}

// Translated to Chat (Codex on Responses, here a turn whose call came with
// no reasoning item: another model's), a DeepSeek model's tool call goes
// with reasoning_content all the same (#1462); a reply with no tool calls
// goes without.
func TestTranslatedToolTurnWithoutReasoning(t *testing.T) {
	f := &fake{t: t, refuse: deepseekRefuseToolTurns, reply: `data: {"id":"c1","object":"chat.completion.chunk","model":"m1","choices":[{"index":0,"delta":{"role":"assistant","content":"It is 12:00."},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":2}}` + "\n\ndata: [DONE]\n\n"}
	up := setup(t, provider.Chat, f)
	chatProvider(t, up.URL, provider.Provider{ID: "ds", Models: []string{"deepseek-v4.1-flash"}})
	code, body := postTo(t, New(), "/v1/responses", `{"model":"ds/deepseek-v4.1-flash","stream":false,"tools":[{"type":"function","name":"get_time","parameters":{"type":"object","properties":{}}}],"input":[
		{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]},
		{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Hello!"}]},
		{"type":"message","role":"user","content":[{"type":"input_text","text":"what time is it?"}]},
		{"type":"function_call","call_id":"call_1","name":"get_time","arguments":"{}"},
		{"type":"function_call_output","call_id":"call_1","output":"12:00"}]}`)
	if code != 200 || f.calls != 1 {
		t.Fatalf("%d after %d calls: %s", code, f.calls, body)
	}
	ms := sentMessages(t, f.got)
	var reply, call map[string]any
	for _, raw := range ms {
		var m map[string]any
		json.Unmarshal(raw, &m)
		if m["role"] != "assistant" {
			continue
		}
		if m["tool_calls"] != nil {
			call = m
		} else {
			reply = m
		}
	}
	if call == nil || call["reasoning_content"] != " " {
		t.Errorf("the tool call went without reasoning: %s", f.got)
	}
	if _, ok := reply["reasoning_content"]; reply == nil || ok {
		t.Errorf("the reply was given reasoning: %s", f.got)
	}
}

// selfHostedRefuseDuplicate answers as the reporter's self-hosted DeepSeek
// server does: it reads reasoning and reasoning_content as one field, so a
// message carrying both is turned away, and DeepSeek's own rule that a
// tool turn needs its thinking back holds too.
func selfHostedRefuseDuplicate(body []byte) (int, string) {
	var q struct {
		Messages []map[string]json.RawMessage `json:"messages"`
	}
	json.Unmarshal(body, &q)
	for i, m := range q.Messages {
		if m["reasoning"] != nil && m["reasoning_content"] != nil {
			return 400, fmt.Sprintf(`{"error":{"message":"Failed to deserialize the JSON body into the target type: messages[%d]: duplicate field `+"`reasoning`"+`","type":"invalid_request_error"}}`, i)
		}
	}
	return deepseekRefuseToolTurns(body)
}

// ArvinCharl on X (v0.1.1560): pi on a self-hosted DeepSeek through the
// Chat path keeps the thinking the server gave in reasoning and sends it
// back there. magpie gave the tool turn reasoning_content with the same
// text and left reasoning in, and the server refused "duplicate field
// reasoning". The thinking goes once, in reasoning_content; a message with
// no tool turn to mend keeps its reasoning, and a body with no tool calls
// goes byte for byte.
func TestSelfHostedDeepSeekGetsReasoningOnce(t *testing.T) {
	f := &fake{t: t, reply: chatWholeOK, ctype: "application/json", refuse: selfHostedRefuseDuplicate}
	up := setup(t, provider.Chat, f)
	chatProvider(t, up.URL, provider.Provider{ID: "ds-local", Models: []string{"deepseek-v4"}})
	srv := New()
	code, body := postTo(t, srv, "/v1/chat/completions", `{"model":"ds-local/deepseek-v4","stream":false,"tools":[{"type":"function","function":{"name":"read","parameters":{"type":"object","properties":{}}}}],"messages":[
		{"role":"user","content":"Read note.txt."},
		{"role":"assistant","content":"","reasoning":"I should read the file first.","tool_calls":[{"id":"call_1","type":"function","function":{"name":"read","arguments":"{\"path\":\"note.txt\"}"}}]},
		{"role":"tool","tool_call_id":"call_1","content":"hello"},
		{"role":"assistant","content":"It says hello.","reasoning":"The file says hello.","reasoning_details":[{"type":"reasoning.encrypted","data":"gAAAA"}]},
		{"role":"user","content":"Thanks."}]}`)
	if code != 200 || f.calls != 1 {
		t.Fatalf("%d after %d calls, sent %s: %s", code, f.calls, f.got, body)
	}
	ms := sentMessages(t, f.got)
	sameJSON(t, ms[1], `{"role":"assistant","content":"","reasoning_content":"I should read the file first.","tool_calls":[{"id":"call_1","type":"function","function":{"name":"read","arguments":"{\"path\":\"note.txt\"}"}}]}`)
	// a reply to a tool result is given it as well (#1822); its
	// reasoning_details, not another name for the text, stays
	sameJSON(t, ms[3], `{"role":"assistant","content":"It says hello.","reasoning_content":"The file says hello.","reasoning_details":[{"type":"reasoning.encrypted","data":"gAAAA"}]}`)

	// with no tool calls, the body goes as it was sent, reasoning and all
	f.refuse, f.calls = nil, 0
	plain := `{"model":"deepseek-v4","stream":false,"messages":[{"role":"user","content":"hi"},{"role":"assistant","content":"Hello!","reasoning":"Greet back."},{"role":"user","content":"bye"}]}`
	if got := withReasoningOnToolTurns([]byte(plain)); string(got) != plain {
		t.Errorf("a body with no tool calls changed:\n%s", got)
	}
}

// Official Moonshot and Kimi API hosts get a turn's reasoning back in
// reasoning_content, as DeepSeek's host does. One of api.moonshot.ai,
// api.moonshot.cn, api.kimi.com or api.kimi.ai, whatever its case or
// port, replays the thinking a turn kept and sends a space on a tool
// turn that kept none. A lookalike host, or a model whose name contains
// kimi served from any other host, is sent neither.
func TestOfficialKimiHostReplaysReasoning(t *testing.T) {
	r := &Request{Messages: []Message{
		{Role: "user", Parts: []Part{{Kind: Text, Text: "go"}}},
		{Role: "assistant", Parts: []Part{{Kind: Thinking, Text: "first"}, {Kind: ToolCall, ID: "c1", Name: "Bash", Args: json.RawMessage(`{}`)}}},
		{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: "c1", Text: "ok"}}},
		{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: "c2", Name: "Bash", Args: json.RawMessage(`{}`)}}},
		{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: "c2", Text: "ok"}}},
	}}
	reasoning := func(host, model string) []any {
		t.Helper()
		var m struct{ Messages []map[string]any }
		if err := json.Unmarshal(buildChat(r, model, host, false), &m); err != nil {
			t.Fatal(err)
		}
		var out []any
		for _, msg := range m.Messages {
			if msg["role"] == "assistant" {
				out = append(out, msg["reasoning_content"])
			}
		}
		return out
	}
	for _, host := range []string{"api.moonshot.cn", "api.moonshot.ai:443", "api.kimi.com", "api.kimi.ai", "api.kimi.com:443", "API.MOONSHOT.CN"} {
		if got := reasoning(host, "kimi-k2.6"); !jsonEqual(got, []any{"first", noReasoning}) {
			t.Errorf("%s: reasoning_content %v, want the turn's and a space", host, got)
		}
	}
	for _, c := range []struct{ host, model string }{
		{"api.openai.com", "gpt-5"},
		{"relay.example", "kimi-k2.6"},
		{"openrouter.ai", "moonshotai/kimi-k2.6"},
		{"kimi.example", "kimi-k3"},
		{"moonshot-relay.example", "kimi-k3"},
		{"api.moonshot.cn.example", "kimi-k3"},
		{"api.kimi.com.example", "kimi-k3"},
		{"api.moonshot.cn:notaport", "kimi-k3"},
		{"api.moonshot.cn:65536", "kimi-k3"},
	} {
		if got := reasoning(c.host, c.model); !jsonEqual(got, []any{nil, nil}) {
			t.Errorf("%s %s: reasoning_content %v, want none", c.host, c.model, got)
		}
	}
}

// A Chat request relayed as it came, and one translated from Responses,
// gives an official Moonshot or Kimi host every tool turn's
// reasoning_content. The thinking a turn has keeps it, one sent in
// reasoning goes there instead, and a model whose name contains kimi on
// another host is sent the messages as they came.
func TestOfficialKimiHostToolTurnsRelayedAndTranslated(t *testing.T) {
	noRests()
	t.Cleanup(noRests)
	appdir.UseExecutable("")
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	for _, p := range []provider.Provider{
		{ID: "moon", Name: "Moon", Key: "k", Chat: "https://api.moonshot.cn/v1", Models: []string{"kimi-k2.6"}},
		{ID: "code", Name: "Code", Key: "k", Chat: "https://api.kimi.com/coding/v1", Models: []string{"kimi-for-coding"}},
		{ID: "relay", Name: "Relay", Key: "k", Chat: "https://relay.example/v1", Models: []string{"kimi-k2.6"}},
	} {
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	var got []byte
	var host string
	s := New()
	s.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		got, host = append([]byte(nil), b...), r.URL.Host
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(chatWholeOK))}, nil
	})}
	checkToolTurns := func(model, wantHost string, filled bool) {
		t.Helper()
		got, host = nil, ""
		code, body := postTo(t, s, "/v1/chat/completions", strings.Replace(toolTurnsNoReasoning, "%s", model, 1))
		if code != 200 {
			t.Fatalf("%s: %d: %s", model, code, body)
		}
		if host != wantHost {
			t.Fatalf("%s went to %s, want %s", model, host, wantHost)
		}
		ms := sentMessages(t, got)
		if filled {
			sameJSON(t, ms[1], `{"role":"assistant","content":"Hello!"}`)
			sameJSON(t, ms[3], `{"role":"assistant","content":null,"tool_calls":[`+timeCall+`],"reasoning_content":" "}`)
			sameJSON(t, ms[5], `{"role":"assistant","content":null,"tool_calls":[{"id":"call_2","type":"function","function":{"name":"get_time","arguments":"{}"}}],"reasoning_content":"Once more."}`)
			sameJSON(t, ms[7], `{"role":"assistant","content":null,"tool_calls":[{"id":"call_3","type":"function","function":{"name":"get_time","arguments":"{}"}}],"reasoning_content":"OpenRouter's field."}`)
			return
		}
		if strings.Contains(string(got), `"reasoning_content":" "`) || strings.Count(string(got), "reasoning_content") != 1 {
			t.Errorf("%s was given reasoning: %s", model, got)
		}
	}
	checkToolTurns("moon/kimi-k2.6", "api.moonshot.cn", true)
	checkToolTurns("code/kimi-for-coding", "api.kimi.com", true)
	checkToolTurns("relay/kimi-k2.6", "relay.example", false)

	got, host = nil, ""
	code, body := postTo(t, s, "/v1/responses", `{"model":"moon/kimi-k2.6","stream":false,"tools":[{"type":"function","name":"get_time","parameters":{"type":"object","properties":{}}}],"input":[
		{"type":"message","role":"user","content":[{"type":"input_text","text":"hi"}]},
		{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Hello!"}]},
		{"type":"message","role":"user","content":[{"type":"input_text","text":"what time is it?"}]},
		{"type":"function_call","call_id":"call_1","name":"get_time","arguments":"{}"},
		{"type":"function_call_output","call_id":"call_1","output":"12:00"}]}`)
	if code != 200 {
		t.Fatalf("translated: %d: %s", code, body)
	}
	if host != "api.moonshot.cn" {
		t.Fatalf("translated request went to %s", host)
	}
	var call, reply map[string]any
	for _, raw := range sentMessages(t, got) {
		var m map[string]any
		json.Unmarshal(raw, &m)
		if m["role"] != "assistant" {
			continue
		}
		if m["tool_calls"] != nil {
			call = m
		} else if m["content"] == "Hello!" {
			reply = m
		}
	}
	if call == nil || call["reasoning_content"] != " " {
		t.Errorf("the translated tool call went without reasoning: %s", got)
	}
	if reply == nil {
		t.Errorf("the translated reply was missing: %s", got)
	} else if _, ok := reply["reasoning_content"]; ok {
		t.Errorf("the translated reply was given reasoning: %s", got)
	}
}

// Kimi, given reasoning_details' thinking as reasoning_content (#1765),
// is not also sent the message's reasoning with the same text.
func TestKimiReasoningDetailsWithReasoningGoOnce(t *testing.T) {
	m := `{"messages":[{"role":"assistant","content":"91 = 7 x 13.","reasoning":"7*13=91.","reasoning_details":[{"type":"reasoning.text","text":"7*13=91.","index":0}]}]}`
	sameJSON(t, sentMessages(t, reasoningDetailsAsContent([]byte(m)))[0], `{"role":"assistant","content":"91 = 7 x 13.","reasoning_content":"7*13=91."}`)
}

// TestChatReplayReasoningProviderFlag checks that a provider's switch
// replays a translated turn's thinking on a Chat upstream whose host and
// model aren't known to want it, without changing chatWantsReasoning's
// placeholder on a tool turn that has no thinking.
func TestChatReplayReasoningProviderFlag(t *testing.T) {
	r, err := parseResponses([]byte(`{"model":"swift-qwen4-35b-a3b","input":[
		{"type":"message","role":"user","content":"hi"},
		{"type":"reasoning","summary":[{"type":"summary_text","text":"plan"}]},
		{"type":"function_call","call_id":"c1","name":"probe","arguments":"{}"},
		{"type":"function_call_output","call_id":"c1","output":"ok"},
		{"type":"function_call","call_id":"c2","name":"probe","arguments":"{}"},
		{"type":"function_call_output","call_id":"c2","output":"ok"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	check := func(name string, replay bool, model string, wantFirst, wantSecond any) {
		t.Helper()
		p := provider.Provider{ID: "flyx", Chat: "http://127.0.0.1:18080/v1", Models: []string{model}, ReplayReasoning: replay}
		out, err := buildFor(p, provider.Chat, r, model)
		if err != nil {
			t.Fatal(err)
		}
		var q struct{ Messages []map[string]any }
		if err := json.Unmarshal(out, &q); err != nil {
			t.Fatal(err)
		}
		var assistants []map[string]any
		for _, m := range q.Messages {
			if m["role"] == "assistant" {
				assistants = append(assistants, m)
			}
		}
		if len(assistants) != 2 {
			t.Fatalf("%s: assistant messages %v in %s", name, assistants, out)
		}
		if got, ok := assistants[0]["reasoning_content"]; wantFirst == nil {
			if ok {
				t.Errorf("%s: first assistant got reasoning_content %v, want none", name, got)
			}
		} else if got != wantFirst {
			t.Errorf("%s: first assistant reasoning_content %v, want %v", name, got, wantFirst)
		}
		if got, ok := assistants[1]["reasoning_content"]; wantSecond == nil {
			if ok {
				t.Errorf("%s: a turn with no thinking got reasoning_content %v", name, got)
			}
		} else if got != wantSecond {
			t.Errorf("%s: second assistant reasoning_content %v, want %v", name, got, wantSecond)
		}
	}
	check("flag off", false, "swift-qwen4-35b-a3b", nil, nil)
	check("flag on", true, "swift-qwen4-35b-a3b", "plan", nil)
	check("known host off", false, "deepseek-v4", "plan", noReasoning)
	check("known host on", true, "deepseek-v4", "plan", noReasoning)
}

// replayUpstream plays a flyx Chat upstream in a multi-turn Responses
// conversation: each answer has a reasoning_content delta and a tool call,
// except skipThought's turn, which has the call alone.
type replayUpstream struct {
	mu          sync.Mutex
	bodies      [][]byte
	skipThought int
}

func (u *replayUpstream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	u.mu.Lock()
	turn := len(u.bodies)
	u.bodies = append(u.bodies, body)
	u.mu.Unlock()
	if r.URL.Path != "/v1/chat/completions" {
		http.NotFound(w, r)
		return
	}
	thought := fmt.Sprintf("thought-%d", turn)
	if turn == u.skipThought {
		thought = ""
	}
	args := fmt.Sprintf(`{"round":%d}`, turn)
	w.Header().Set("Content-Type", "text/event-stream")
	lines := []string{
		`data: {"id":"c` + fmt.Sprint(turn) + `","object":"chat.completion.chunk","model":"swift-qwen4-35b-a3b","choices":[{"index":0,"delta":{"role":"assistant"},"finish_reason":null}]}`,
	}
	if thought != "" {
		lines = append(lines, `data: {"id":"c`+fmt.Sprint(turn)+`","choices":[{"index":0,"delta":{"reasoning_content":`+jsonStr(thought)+`},"finish_reason":null}]}`)
	}
	lines = append(lines,
		`data: {"id":"c`+fmt.Sprint(turn)+`","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_`+fmt.Sprint(turn)+`","type":"function","function":{"name":"probe","arguments":""}}]},"finish_reason":null}]}`,
		`data: {"id":"c`+fmt.Sprint(turn)+`","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":`+jsonStr(args)+`}}]},"finish_reason":null}]}`,
		`data: {"id":"c`+fmt.Sprint(turn)+`","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`,
		`data: [DONE]`)
	io.WriteString(w, sse(lines...))
}

func (u *replayUpstream) Bodies() [][]byte {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([][]byte(nil), u.bodies...)
}

// replayConversation runs turns Responses requests against a flyx Chat
// upstream, sending each reply's reasoning item, function_call and its
// output back in the next input, as a Responses client does.
func replayConversation(t *testing.T, replay bool, turns, skipThought int) [][]byte {
	t.Helper()
	fresh(t)
	up := &replayUpstream{skipThought: skipThought}
	srv := httptest.NewServer(up)
	t.Cleanup(srv.Close)
	if err := provider.Save(provider.Provider{ID: "flyx", Name: "flyx", Key: "k", Chat: srv.URL + "/v1", Models: []string{"swift-qwen4-35b-a3b"}, ReplayReasoning: replay}); err != nil {
		t.Fatal(err)
	}
	s := New()
	input := []any{map[string]any{"type": "message", "role": "user", "content": []any{map[string]any{"type": "input_text", "text": "inspect the project"}}}}
	for turn := 0; turn < turns; turn++ {
		req := map[string]any{
			"model": "flyx/swift-qwen4-35b-a3b", "stream": true, "store": false,
			"tools": []any{map[string]any{"type": "function", "name": "probe", "parameters": map[string]any{"type": "object", "properties": map[string]any{"round": map[string]any{"type": "integer"}}}}},
			"input": input,
		}
		body, _ := json.Marshal(req)
		code, reply := postTo(t, s, "/v1/responses", string(body))
		if code != http.StatusOK {
			t.Fatalf("turn %d: %d %s", turn, code, reply)
		}
		var done []map[string]any
		var thought string
		var call map[string]any
		for _, ev := range events(reply) {
			if ev["type"] != "response.output_item.done" {
				continue
			}
			it, _ := ev["item"].(map[string]any)
			done = append(done, it)
			switch it["type"] {
			case "reasoning":
				if ss, _ := it["summary"].([]any); len(ss) == 1 {
					if sm, _ := ss[0].(map[string]any); sm["type"] == "summary_text" {
						thought, _ = sm["text"].(string)
					}
				}
			case "function_call":
				call = it
			}
		}
		wantThought := fmt.Sprintf("thought-%d", turn)
		if turn == skipThought {
			wantThought = ""
		}
		if thought != wantThought {
			t.Fatalf("turn %d: reasoning item %q, want %q: %s", turn, thought, wantThought, reply)
		}
		if call == nil || call["call_id"] != fmt.Sprintf("call_%d", turn) {
			t.Fatalf("turn %d: function_call %v: %s", turn, call, reply)
		}
		input = append(input, anySlice(done)...)
		input = append(input, map[string]any{"type": "function_call_output", "call_id": call["call_id"], "output": fmt.Sprintf("result-%d", turn)})
	}
	return up.Bodies()
}

func anySlice(ms []map[string]any) []any {
	out := make([]any, len(ms))
	for i, m := range ms {
		out[i] = m
	}
	return out
}

func assistantMessages(t *testing.T, body []byte) []map[string]any {
	t.Helper()
	var q struct{ Messages []map[string]any }
	if err := json.Unmarshal(body, &q); err != nil {
		t.Fatalf("upstream body %s: %v", body, err)
	}
	var out []map[string]any
	for _, m := range q.Messages {
		if m["role"] == "assistant" {
			out = append(out, m)
		}
	}
	return out
}

// TestResponsesReplayReasoningAcrossToolTurns runs eight Responses tool
// turns against a flyx Chat upstream. With the switch off the history's
// reasoning is not sent; with it on every prior turn's reasoning_content
// comes back whole, and a turn without thinking gets no space.
func TestResponsesReplayReasoningAcrossToolTurns(t *testing.T) {
	for _, tc := range []struct {
		name   string
		replay bool
	}{{"off", false}, {"on", true}} {
		t.Run(tc.name, func(t *testing.T) {
			bodies := replayConversation(t, tc.replay, 8, -1)
			if len(bodies) != 8 {
				t.Fatalf("upstream calls %d, want 8", len(bodies))
			}
			for turn, body := range bodies {
				assistants := assistantMessages(t, body)
				if len(assistants) != turn {
					t.Fatalf("turn %d: %d assistant turns, want %d: %s", turn, len(assistants), turn, body)
				}
				for j, m := range assistants {
					got, ok := m["reasoning_content"]
					if got == " " {
						t.Errorf("turn %d assistant %d got a space placeholder: %s", turn, j, body)
					}
					if tc.replay {
						want := fmt.Sprintf("thought-%d", j)
						if !ok || got != want {
							t.Errorf("turn %d assistant %d reasoning_content %v, want %q: %s", turn, j, got, want, body)
						}
					} else if ok {
						t.Errorf("turn %d assistant %d was sent reasoning_content %v with the switch off: %s", turn, j, got, body)
					}
				}
			}
		})
	}
	t.Run("no thinking turn", func(t *testing.T) {
		bodies := replayConversation(t, true, 2, 0)
		assistants := assistantMessages(t, bodies[1])
		if len(assistants) != 1 {
			t.Fatalf("second turn: %d assistant turns: %s", len(assistants), bodies[1])
		}
		if got, ok := assistants[0]["reasoning_content"]; ok {
			t.Errorf("a tool turn with no thinking got reasoning_content %v: %s", got, bodies[1])
		}
	})
}

// TestAnthropicToChatReplayReasoning checks #10472's Anthropic Messages ->
// local Chat upstream path (e.g. ZCode -> local Qwen4): assistant thinking
// blocks from prior tool turns are replayed as reasoning_content when
// ReplayReasoning is on, omitted when off, and turns without thinking never
// receive a space placeholder.
func TestAnthropicToChatReplayReasoning(t *testing.T) {
	reqBody := `{"model":"local/qwen4-35b-a3b","max_tokens":1024,"stream":true,` +
		`"tools":[{"name":"probe","input_schema":{"type":"object","properties":{"n":{"type":"integer"}}}}],` +
		`"messages":[` +
		`{"role":"user","content":"inspect"},` +
		`{"role":"assistant","content":[{"type":"thinking","thinking":"first thought"},{"type":"tool_use","id":"tu_1","name":"probe","input":{"n":1}}]},` +
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"tu_1","content":"ok-1"}]},` +
		`{"role":"assistant","content":[{"type":"tool_use","id":"tu_2","name":"probe","input":{"n":2}}]},` +
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"tu_2","content":"ok-2"}]}` +
		`]}`
	for _, tc := range []struct {
		name   string
		replay bool
	}{{"off", false}, {"on", true}} {
		t.Run(tc.name, func(t *testing.T) {
			fresh(t)
			up := &replayUpstream{skipThought: -1}
			srv := httptest.NewServer(up)
			t.Cleanup(srv.Close)
			if err := provider.Save(provider.Provider{ID: "local", Name: "Local", Key: "k", Chat: srv.URL + "/v1", Models: []string{"qwen4-35b-a3b"}, ReplayReasoning: tc.replay}); err != nil {
				t.Fatal(err)
			}
			s := New()
			code, reply := postTo(t, s, "/v1/messages", reqBody)
			if code != http.StatusOK {
				t.Fatalf("%d %s", code, reply)
			}
			bodies := up.Bodies()
			if len(bodies) != 1 {
				t.Fatalf("upstream calls %d, want 1", len(bodies))
			}
			assistants := assistantMessages(t, bodies[0])
			if len(assistants) != 2 {
				t.Fatalf("assistant turns %d, want 2: %s", len(assistants), bodies[0])
			}
			got0, ok0 := assistants[0]["reasoning_content"]
			if tc.replay {
				if !ok0 || got0 != "first thought" {
					t.Errorf("first assistant reasoning_content %v (ok=%v), want %q: %s", got0, ok0, "first thought", bodies[0])
				}
			} else if ok0 {
				t.Errorf("first assistant got reasoning_content %v with ReplayReasoning off: %s", got0, bodies[0])
			}
			if got1, ok1 := assistants[1]["reasoning_content"]; ok1 {
				t.Errorf("assistant turn without thinking got reasoning_content %v: %s", got1, bodies[0])
			}
		})
	}
}
