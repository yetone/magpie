package gateway

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// What the turn before's two texts (turnBefore) never carry: the system
// prompt, thinking, a tool call's arguments and a tool's result. The last
// two reach the classifier only as priorTools' cut pairs, never these
// texts; the first two never reach it at all.
var priorSecrets = []string{"SYSPROMPT_sk-live-9f8e7d", "THINK_sk-live-6c5b4a", "ARGS_sk-live-3a2b1c", "RESULT_sk-live-0z9y8x"}

// One conversation in each API: the user asked, the assistant thought and
// called a tool, read its result, then thought again, answered and called
// one more tool in the same message, and the user followed up with 继续
// after that tool's result.
var priorTurns = map[provider.Protocol]string{
	provider.Anthropic: `{"model":"m","system":"You are X. SYSPROMPT_sk-live-9f8e7d","messages":[
		{"role":"user","content":"add a cache to the parser"},
		{"role":"assistant","content":[{"type":"thinking","thinking":"THINK_sk-live-6c5b4a","signature":"s"},{"type":"tool_use","id":"t1","name":"bash","input":{"cmd":"echo ARGS_sk-live-3a2b1c"}}]},
		{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"RESULT_sk-live-0z9y8x"}]},
		{"role":"assistant","content":[{"type":"thinking","thinking":"THINK_sk-live-6c5b4a again","signature":"s"},{"type":"text","text":"Cache added in parser.go. Want tests?"},{"type":"tool_use","id":"t2","name":"bash","input":{"cmd":"echo ARGS_sk-live-3a2b1c again"}}]},
		{"role":"user","content":[{"type":"tool_result","tool_use_id":"t2","content":"RESULT_sk-live-0z9y8x again"}]},
		{"role":"user","content":[{"type":"text","text":"<system-reminder>\nnudge\n</system-reminder>"},{"type":"text","text":"继续"}]}]}`,
	provider.Chat: `{"model":"m","messages":[
		{"role":"system","content":"You are X. SYSPROMPT_sk-live-9f8e7d"},
		{"role":"user","content":"add a cache to the parser"},
		{"role":"assistant","content":null,"reasoning_content":"THINK_sk-live-6c5b4a","tool_calls":[{"id":"t1","type":"function","function":{"name":"bash","arguments":"{\"cmd\":\"echo ARGS_sk-live-3a2b1c\"}"}}]},
		{"role":"tool","tool_call_id":"t1","content":"RESULT_sk-live-0z9y8x"},
		{"role":"assistant","content":"Cache added in parser.go. Want tests?","reasoning_content":"THINK_sk-live-6c5b4a again","tool_calls":[{"id":"t2","type":"function","function":{"name":"bash","arguments":"{\"cmd\":\"echo ARGS_sk-live-3a2b1c again\"}"}}]},
		{"role":"tool","tool_call_id":"t2","content":"RESULT_sk-live-0z9y8x again"},
		{"role":"user","content":"继续"}]}`,
	provider.Responses: `{"model":"m","instructions":"You are X. SYSPROMPT_sk-live-9f8e7d","input":[
		{"type":"message","role":"developer","content":[{"type":"input_text","text":"SYSPROMPT_sk-live-9f8e7d"}]},
		{"type":"message","role":"user","content":[{"type":"input_text","text":"add a cache to the parser"}]},
		{"type":"reasoning","id":"r1","summary":[{"type":"summary_text","text":"THINK_sk-live-6c5b4a"}]},
		{"type":"function_call","call_id":"t1","name":"bash","arguments":"{\"cmd\":\"echo ARGS_sk-live-3a2b1c\"}"},
		{"type":"function_call_output","call_id":"t1","output":"RESULT_sk-live-0z9y8x"},
		{"type":"reasoning","id":"r2","summary":[{"type":"summary_text","text":"THINK_sk-live-6c5b4a again"}]},
		{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Cache added in parser.go. Want tests?"}]},
		{"type":"function_call","call_id":"t2","name":"bash","arguments":"{\"cmd\":\"echo ARGS_sk-live-3a2b1c again\"}"},
		{"type":"function_call_output","call_id":"t2","output":"RESULT_sk-live-0z9y8x again"},
		{"type":"message","role":"user","content":[{"type":"input_text","text":"继续"}]}]}`,
	provider.Gemini: `{"systemInstruction":{"parts":[{"text":"You are X. SYSPROMPT_sk-live-9f8e7d"}]},"contents":[
		{"role":"user","parts":[{"text":"add a cache to the parser"}]},
		{"role":"model","parts":[{"text":"THINK_sk-live-6c5b4a","thought":true},{"functionCall":{"name":"bash","args":{"cmd":"echo ARGS_sk-live-3a2b1c"}}}]},
		{"role":"user","parts":[{"functionResponse":{"name":"bash","response":{"output":"RESULT_sk-live-0z9y8x"}}}]},
		{"role":"model","parts":[{"text":"THINK_sk-live-6c5b4a again","thought":true},{"text":"Cache added in parser.go. Want tests?"},{"functionCall":{"name":"bash","args":{"cmd":"echo ARGS_sk-live-3a2b1c again"}}}]},
		{"role":"user","parts":[{"functionResponse":{"name":"bash","response":{"output":"RESULT_sk-live-0z9y8x again"}}},{"text":"继续"}]}]}`,
}

// Each API's conversation gives the classifier the user's message before
// the follow-up and the assistant's text reply to it, and none of the
// system prompt, thinking, tool arguments or tool results, in Jev's call
// or a chat classifier's.
func TestTurnBeforeEachProtocol(t *testing.T) {
	for proto, body := range priorTurns {
		req, err := parse(proto, []byte(body))
		if err != nil {
			t.Fatalf("%s: %v", proto, err)
		}
		user, reply := turnBefore(req)
		if user != "add a cache to the parser" || reply != "Cache added in parser.go. Want tests?" || userText(req) != "继续" {
			t.Errorf("%s: user %q reply %q message %q", proto, user, reply, userText(req))
		}
		prev := before{Intent: "complex task", Effort: "high", User: user, Reply: reply}
		for name, b := range map[string][]byte{
			"jev":    jevBody("jev-latest", []string{"simple task", "complex task"}, nil, prev, true, userText(req)),
			"intent": classifyBody("m", "", []string{"simple task", "complex task"}, prev, userText(req)),
			"effort": effortBody("m", "", prev, userText(req)),
		} {
			for _, s := range priorSecrets {
				if strings.Contains(string(b), s) {
					t.Errorf("%s %s: %s sent: %s", proto, name, s, b)
				}
			}
		}
	}
}

// What came before is cut as the message is, smaller: the user's message
// keeps its start and end, the reply its end; a reply that only called
// tools is none, and a reply to an older message isn't taken for one.
func TestTurnBeforeCuts(t *testing.T) {
	long := strings.Repeat("a", 750) + strings.Repeat("m", 4000) + strings.Repeat("z", 250)
	reply := strings.Repeat("r", 3000) + "END"
	user, got := turnBefore(&Request{Messages: []Message{
		userMsg(long),
		{Role: "assistant", Parts: []Part{{Kind: Text, Text: reply}}},
		userMsg("go on"),
	}})
	if user != strings.Repeat("a", 750)+"\n…\n"+strings.Repeat("z", 250) {
		t.Errorf("user cut to %d runes: %.40q…", len([]rune(user)), user)
	}
	if want := "…" + reply[len(reply)-priorCap:]; got != want || !strings.HasSuffix(got, "END") {
		t.Errorf("reply cut to %d runes", len([]rune(got)))
	}
	if n := len([]rune(user)) + len([]rune(got)); n > 2*priorCap+4 {
		t.Errorf("%d runes of context", n)
	}
	// a first message has nothing before it
	if u, r := turnBefore(&Request{Messages: []Message{userMsg("hi")}}); u != "" || r != "" {
		t.Errorf("first: %q %q", u, r)
	}
	// only tool calls answered the message before: no reply; the text
	// answering the one before that is not this one's
	u, r := turnBefore(&Request{Messages: []Message{
		userMsg("old ask"),
		{Role: "assistant", Parts: []Part{{Kind: Text, Text: "old answer"}}},
		userMsg("run the tests"),
		{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: "c", Name: "bash", Args: json.RawMessage(`{"cmd":"ARGS_sk-live-3a2b1c"}`)}}},
		{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: "c", Text: "RESULT_sk-live-0z9y8x"}}},
		userMsg("继续"),
	}})
	if u != "run the tests" || r != "" {
		t.Errorf("tool-only reply: %q %q", u, r)
	}
}

// Jev is told what came before the message, and asked to judge a short
// follow-up with it, naming only the keys it has.
func TestJevIsToldWhatCameBefore(t *testing.T) {
	type body struct {
		State     map[string]string `json:"state"`
		Questions map[string]struct {
			Instructions string `json:"instructions"`
		} `json:"questions"`
	}
	read := func(prev before) body {
		var got body
		if err := json.Unmarshal(jevBody("jev-latest", []string{"simple task", "complex task"}, nil, prev, true, "继续"), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	got := read(before{User: "add a cache to the parser", Reply: "Cache added. Want tests?"})
	if got.State["message"] != "继续" || got.State["previous_user_message"] != "add a cache to the parser" || got.State["previous_assistant_reply"] != "Cache added. Want tests?" {
		t.Errorf("state = %v", got.State)
	}
	for _, q := range []string{"intent", "level", "effort"} {
		in := got.Questions[q].Instructions
		if !strings.Contains(in, "`previous_user_message`") || !strings.Contains(in, "`previous_assistant_reply`") {
			t.Errorf("%s: %q", q, in)
		}
	}
	got = read(before{User: "add a cache to the parser"})
	if _, ok := got.State["previous_assistant_reply"]; ok || strings.Contains(got.Questions["intent"].Instructions, "previous_assistant_reply") ||
		!strings.Contains(got.Questions["intent"].Instructions, "previous_user_message") {
		t.Errorf("no reply: %v %q", got.State, got.Questions["intent"].Instructions)
	}
	got = read(before{})
	if len(got.State) != 1 || strings.Contains(got.Questions["effort"].Instructions, "previous_") {
		t.Errorf("nothing before: %v %q", got.State, got.Questions["effort"].Instructions)
	}
}

// A classifier asked in words is told the same, only when there is any.
func TestChatClassifierIsToldWhatCameBefore(t *testing.T) {
	prev := before{User: "add a cache to the parser", Reply: "Cache added. Want tests?"}
	for name, b := range map[string][]byte{
		"intent": classifyBody("m", "", []string{"x", "y"}, prev, "继续"),
		"effort": effortBody("m", "", prev, "继续"),
	} {
		var req struct {
			Messages []struct{ Content string } `json:"messages"`
		}
		if err := json.Unmarshal(b, &req); err != nil || len(req.Messages) != 2 {
			t.Fatalf("%s: %v %s", name, err, b)
		}
		s := req.Messages[1].Content
		if !strings.Contains(s, "<previous_user_message>\nadd a cache to the parser\n</previous_user_message>") ||
			!strings.Contains(s, "<previous_assistant_reply>\nCache added. Want tests?\n</previous_assistant_reply>") ||
			!strings.Contains(s, "<message>\n继续\n</message>") {
			t.Errorf("%s: %s", name, s)
		}
	}
	for name, b := range map[string][]byte{
		"intent": classifyBody("m", "", []string{"x", "y"}, before{}, "继续"),
		"effort": effortBody("m", "", before{}, "继续"),
	} {
		if strings.Contains(string(b), "previous_") {
			t.Errorf("%s with nothing before: %s", name, b)
		}
	}
}

// An answer is kept for the message with what came before it: 继续 after
// one request is not 继续 after another.
func TestClassifyKeepsAnAnswerPerTurnBefore(t *testing.T) {
	resetClassified(t)
	n := 0
	ask := func(_ access.Identity, _ string, _ []string, prev before, _ bool, _ string) (verdict, error) {
		n++
		return verdict{Intent: prev.User}, nil
	}
	for _, c := range []struct {
		prev   before
		cached bool
	}{
		{before{User: "rename a variable"}, false},
		{before{User: "rename a variable"}, true},
		{before{User: "design the sync protocol"}, false},
		{before{User: "design the sync protocol", Reply: "Here is a plan."}, false},
	} {
		v, cached, err := classify(ask, access.Identity{}, t.Name(), []string{"rename a variable", "design the sync protocol"}, c.prev, false, "继续")
		if err != nil || cached != c.cached || v.Intent != c.prev.User {
			t.Fatalf("%+v: %+v cached %v %v", c.prev, v, cached, err)
		}
	}
	if n != 3 {
		t.Fatalf("asked %d times", n)
	}
}

// Through the gateway: Jev's state carries the turn before from the
// request the rules read, masked as the message is when Privacy masks.
func TestJevSeesTheTurnBefore(t *testing.T) {
	s, _, _, j := jevved(t, "", provider.Rule{Use: "b/big", Intent: "debugging"})
	if err := settings.Save(settings.Settings{Redact: true, RedactPersonal: true}); err != nil {
		t.Fatal(err)
	}
	postOK(t, s, "s1", chat("mail moon.shard@proton.me why the parser crashes", []string{"继续"}, 0, ""))
	turns := j.turns()
	st := turns[len(turns)-1]["state"].(map[string]any)
	if st["message"] != "继续" || st["previous_assistant_reply"] != "done" {
		t.Fatalf("state %v", st)
	}
	u, _ := st["previous_user_message"].(string)
	if !strings.Contains(u, "why the parser crashes") || strings.Contains(u, "moon.shard@proton.me") {
		t.Fatalf("previous_user_message %q", u)
	}
}

// A group whose every member the user set to go unmasked hands its rules
// the body as the agent wrote it; Jev, which isn't one of them, is still
// told the turn masked.
func TestJevIsToldTheTurnMaskedWhenTheGroupGoesUnmasked(t *testing.T) {
	s, _, _, j := jevved(t, "", provider.Rule{Use: "b/big", Intent: "debugging"})
	if err := settings.Save(settings.Settings{Redact: true, RedactPersonal: true}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a/small", "b/big"} {
		p, _, ok := provider.Resolve(id)
		if !ok {
			t.Fatalf("no %s", id)
		}
		p.Unredacted = true
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
		if p, _, _ := provider.Resolve(id); !p.SkipsRedaction() {
			t.Fatalf("%s doesn't skip redaction", id)
		}
	}
	postOK(t, s, "s1", chat("mail moon.shard@proton.me why the parser crashes", []string{"tell sun.ray@proton.me 继续"}, 0, ""))
	turns := j.turns()
	st := turns[len(turns)-1]["state"].(map[string]any)
	for k, v := range st {
		if s, _ := v.(string); strings.Contains(s, "@proton.me") {
			t.Fatalf("%s went to Jev unmasked: %q", k, s)
		}
	}
	if u, _ := st["previous_user_message"].(string); !strings.Contains(u, "why the parser crashes") {
		t.Fatalf("state %v", st)
	}
}

// The latest tool calls and what they gave back are told to Jev masked
// too, when the group's members go unmasked: a command's output is the
// agent's, as the message is.
func TestJevIsToldTheToolResultsMaskedWhenTheGroupGoesUnmasked(t *testing.T) {
	s, _, _, j := jevved(t, "", provider.Rule{Use: "b/big", Intent: "debugging"})
	if err := settings.Save(settings.Settings{Redact: true, RedactPersonal: true}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a/small", "b/big"} {
		p, _, ok := provider.Resolve(id)
		if !ok {
			t.Fatalf("no %s", id)
		}
		p.Unredacted = true
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	body := `{"model":"group/r","messages":[
		{"role":"user","content":"make the parser tests pass"},
		{"role":"assistant","content":null,"tool_calls":[{"id":"c0","type":"function","function":{"name":"Bash","arguments":"{\"command\":\"go test ./...\"}"}}]},
		{"role":"tool","tool_call_id":"c0","content":"--- FAIL: TestParse\nmail moon.shard@proton.me the log\nFAIL"},
		{"role":"assistant","content":"The parser test fails."},
		{"role":"user","content":"fix it"}]}`
	postOK(t, s, "s1", body)
	turns := j.turns()
	st := turns[len(turns)-1]["state"].(map[string]any)
	tools, _ := st["recent_tool_results"].(string)
	if !strings.Contains(tools, "--- FAIL: TestParse") {
		t.Fatalf("state %v", st)
	}
	if strings.Contains(tools, "@proton.me") {
		t.Fatalf("recent_tool_results went to Jev unmasked: %q", tools)
	}
}

// The task a conversation began with is told to the classifier once the
// two latest messages no longer hold it, cut as the message is, smaller;
// never when it is the message itself or the one before it.
func TestOpeningTaskAnchorsALongSession(t *testing.T) {
	task := strings.Repeat("a", 1500) + strings.Repeat("m", 4000) + strings.Repeat("z", 500)
	got := openingTask(&Request{Messages: []Message{
		{Role: "user", Parts: []Part{{Kind: Text, Text: "<system-reminder>\nnudge\n</system-reminder>"}}},
		userMsg(task),
		{Role: "assistant", Parts: []Part{{Kind: Text, Text: "done"}}},
		userMsg("now the tests"),
		{Role: "assistant", Parts: []Part{{Kind: Text, Text: "done"}}},
		userMsg("继续"),
	}})
	if want := strings.Repeat("a", 1500) + "\n…\n" + strings.Repeat("z", 500); got != want {
		t.Errorf("opening cut to %d runes: %.40q…", len([]rune(got)), got)
	}
	for name, ms := range map[string][]Message{
		"first message":  {userMsg("add a cache")},
		"the one before": {userMsg("add a cache"), {Role: "assistant", Parts: []Part{{Kind: Text, Text: "done"}}}, userMsg("继续")},
		"no words":       {{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: "c", Text: "x"}}}},
	} {
		if got := openingTask(&Request{Messages: ms}); got != "" {
			t.Errorf("%s: %q", name, got)
		}
	}
	// each API's conversation: the task is the message before 继续, so
	// it goes as previous_user_message only
	for proto, body := range priorTurns {
		req, err := parse(proto, []byte(body))
		if err != nil {
			t.Fatal(err)
		}
		if got := openingTask(req); got != "" {
			t.Errorf("%s: %q", proto, got)
		}
	}
}

// Jev and a classifier asked in words are told the opening task, and an
// answer is kept per task: 继续 in one session is not 继续 in another.
func TestClassifierIsToldTheOpeningTask(t *testing.T) {
	prev := before{Task: "port the sync engine to Rust", User: "now the tests", Reply: "Tests added."}
	var jev struct {
		State     map[string]string `json:"state"`
		Questions map[string]struct {
			Instructions string `json:"instructions"`
		} `json:"questions"`
	}
	if err := json.Unmarshal(jevBody("jev-latest", []string{"simple task", "complex task"}, nil, prev, true, "继续"), &jev); err != nil {
		t.Fatal(err)
	}
	if jev.State["opening_task"] != prev.Task {
		t.Errorf("state %v", jev.State)
	}
	for _, q := range []string{"intent", "level", "effort"} {
		if !strings.Contains(jev.Questions[q].Instructions, "`opening_task`") {
			t.Errorf("%s: %q", q, jev.Questions[q].Instructions)
		}
	}
	for name, b := range map[string][]byte{
		"intent": classifyBody("m", "", []string{"x", "y"}, prev, "继续"),
		"effort": effortBody("m", "", prev, "继续"),
	} {
		var req struct {
			Messages []struct{ Content string } `json:"messages"`
		}
		if err := json.Unmarshal(b, &req); err != nil || len(req.Messages) != 2 ||
			!strings.Contains(req.Messages[1].Content, "<opening_task>\nport the sync engine to Rust\n</opening_task>") {
			t.Errorf("%s: %v %s", name, err, b)
		}
	}
	if b := classifyBody("m", "", []string{"x", "y"}, before{User: "now the tests"}, "继续"); strings.Contains(string(b), "opening_task") {
		t.Errorf("no task: %s", b)
	}
	resetClassified(t)
	n := 0
	ask := func(_ access.Identity, _ string, _ []string, prev before, _ bool, _ string) (verdict, error) {
		n++
		return verdict{Intent: prev.Task}, nil
	}
	for _, task := range []string{"rename a variable", "design the sync protocol"} {
		v, _, err := classify(ask, access.Identity{}, t.Name(), []string{"rename a variable", "design the sync protocol"}, before{Task: task, User: "now the tests"}, false, "继续")
		if err != nil || v.Intent != task {
			t.Fatalf("%s: %+v %v", task, v, err)
		}
	}
	if n != 2 {
		t.Fatalf("asked %d times", n)
	}
}

// Through the gateway, with the group's members unmasked: Jev is told the
// opening task from the request, masked.
func TestJevIsToldTheOpeningTaskMasked(t *testing.T) {
	s, _, _, j := jevved(t, "", provider.Rule{Use: "b/big", Intent: "debugging"})
	if err := settings.Save(settings.Settings{Redact: true, RedactPersonal: true}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a/small", "b/big"} {
		p, _, ok := provider.Resolve(id)
		if !ok {
			t.Fatalf("no %s", id)
		}
		p.Unredacted = true
		if err := provider.Save(p); err != nil {
			t.Fatal(err)
		}
	}
	postOK(t, s, "s1", chat("mail moon.shard@proton.me why the parser crashes", []string{"now the tests", "继续"}, 0, ""))
	turns := j.turns()
	st := turns[len(turns)-1]["state"].(map[string]any)
	task, _ := st["opening_task"].(string)
	if !strings.Contains(task, "why the parser crashes") || st["previous_user_message"] != "now the tests" {
		t.Fatalf("state %v", st)
	}
	if strings.Contains(task, "@proton.me") {
		t.Fatalf("opening_task went to Jev unmasked: %q", task)
	}
}

// The classifier is told how many images the user's message comes with,
// never the images: its words alone ("what's wrong here") read as easy.
// None, nothing is said; the count is part of the question asked, so an
// answer kept for the words without images isn't reused for them with.
func TestClassifierIsToldTheMessagesImages(t *testing.T) {
	for _, c := range []struct {
		n    int
		said string
	}{{0, ""}, {1, "comes with an image, not shown"}, {3, "comes with 3 images, not shown"}} {
		prev := before{Images: c.n}
		for name, b := range map[string][]byte{
			"intent": classifyBody("m", "", []string{"x", "y"}, prev, "what's wrong here"),
			"effort": effortBody("m", "", prev, "what's wrong here"),
		} {
			got := strings.Contains(string(b), "comes with")
			if c.said == "" && got || c.said != "" && !strings.Contains(string(b), c.said) {
				t.Errorf("%d images, %s: %s", c.n, name, b)
			}
		}
		var jev struct {
			State     map[string]string `json:"state"`
			Questions map[string]struct {
				Instructions string `json:"instructions"`
			} `json:"questions"`
		}
		if err := json.Unmarshal(jevBody("jev-latest", []string{"simple task", "complex task"}, nil, prev, true, "what's wrong here"), &jev); err != nil {
			t.Fatal(err)
		}
		if want := map[int]string{0: "", 1: "1", 3: "3"}[c.n]; jev.State["message_images"] != want {
			t.Errorf("%d images: state %v", c.n, jev.State)
		}
		for _, q := range []string{"intent", "level", "effort"} {
			if told := strings.Contains(jev.Questions[q].Instructions, "`message_images`"); told != (c.n > 0) {
				t.Errorf("%d images, %s: %q", c.n, q, jev.Questions[q].Instructions)
			}
		}
	}
	resetClassified(t)
	n := 0
	ask := func(_ access.Identity, _ string, _ []string, prev before, _ bool, _ string) (verdict, error) {
		n++
		return verdict{Intent: map[bool]string{false: "x", true: "y"}[prev.Images > 0]}, nil
	}
	for _, imgs := range []int{0, 2} {
		v, cached, err := classify(ask, access.Identity{}, t.Name(), []string{"x", "y"}, before{Images: imgs}, false, "what's wrong here")
		if err != nil || cached || v.Intent != map[bool]string{false: "x", true: "y"}[imgs > 0] {
			t.Fatalf("%d images: %+v cached %v %v", imgs, v, cached, err)
		}
	}
}

// Through the gateway: the images counted are the user's message's own,
// not a tool's result's or an earlier message's, and their bytes never
// reach Jev.
func TestJevIsToldHowManyImagesTheMessageHas(t *testing.T) {
	s, _, _, j := jevved(t, "", provider.Rule{Use: "b/big", Intent: "debugging"})
	img := func(c string) string {
		return `{"type":"image_url","image_url":{"url":"data:image/png;base64,` + c + `"}}`
	}
	body := `{"model":"group/r","messages":[` +
		`{"role":"user","content":[{"type":"text","text":"look at this"},` + img("QUFBQQ==") + `]},` +
		`{"role":"assistant","content":"done"},` +
		`{"role":"user","content":[{"type":"text","text":"what's wrong in these two"},` + img("QkJCQg==") + `,` + img("Q0NDQw==") + `]}]}`
	postOK(t, s, "s1", body)
	turns := j.turns()
	st := turns[len(turns)-1]["state"].(map[string]any)
	if st["message_images"] != "2" {
		t.Fatalf("state %v", st)
	}
	for _, turn := range turns {
		if b, _ := json.Marshal(turn); strings.Contains(string(b), "QkJCQg") || strings.Contains(string(b), "base64") {
			t.Fatalf("an image went to Jev: %s", b)
		}
	}
}
