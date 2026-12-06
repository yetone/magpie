package gateway

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Each API's conversation tells the classifier the two tool calls since
// the user's message before the follow-up, each beside its result, and
// still none of the system prompt or the thinking.
func TestPriorToolsEachProtocol(t *testing.T) {
	// make, not the fixture's echo: a command that only reads or prints
	// is said to have read, and here what it gave back is to be told
	want := "1. bash make ARGS_sk-live-3a2b1c → RESULT_sk-live-0z9y8x\n" +
		"2. bash make ARGS_sk-live-3a2b1c again → RESULT_sk-live-0z9y8x again"
	for proto, body := range priorTurns {
		req, err := parse(proto, []byte(strings.ReplaceAll(body, "echo ARGS", "make ARGS")))
		if err != nil {
			t.Fatalf("%s: %v", proto, err)
		}
		got, n := priorTools(req)
		if proto == provider.Gemini {
			// a functionResponse says what it gave back as JSON
			got = strings.NewReplacer(`{"output":"`, "", `"}`, "").Replace(got)
		}
		if got != want || n != 2 {
			t.Errorf("%s: %d %q", proto, n, got)
		}
		user, reply := turnBefore(req)
		prev := before{User: user, Reply: reply, Tools: got}
		for name, b := range map[string][]byte{
			"jev":    jevBody("jev-latest", []string{"simple task", "complex task"}, nil, prev, true, userText(req)),
			"intent": classifyBody("m", "", []string{"simple task", "complex task"}, prev, userText(req)),
			"effort": effortBody("m", "", prev, userText(req)),
		} {
			for _, s := range priorSecrets[:2] { // the system prompt, thinking
				if strings.Contains(string(b), s) {
					t.Errorf("%s %s: %s sent: %s", proto, name, s, b)
				}
			}
		}
	}
}

// Only whole pairs, the latest priorToolsKept of them, since the user's
// message before the one classified: a call still waiting for its
// result, a result whose call is older than that message, and the
// rounds before it are left out. A read says it read, not what; a
// failure says why, its text's head and end; long commands are cut.
func TestPriorToolsPairsAndCuts(t *testing.T) {
	call := func(id, name, args string) Part {
		return Part{Kind: ToolCall, ID: id, Name: name, Args: json.RawMessage(args)}
	}
	result := func(id, text string, failed bool) Part {
		return Part{Kind: ToolResult, CallID: id, Text: text, IsError: failed}
	}
	trace := "Traceback (most recent call last):\n" + strings.Repeat("  File \"a.py\", line 3\n", 200) + "ValueError: bad header"
	cmd := "go test ./internal/parser/... -run 'TestParse|TestLex' -count=1 -timeout 10m -v " + strings.Repeat("-tags x ", 20) + "END"
	req := &Request{Messages: []Message{
		userMsg("first ask"),
		{Role: "assistant", Parts: []Part{call("old", "Bash", `{"command":"make OLD_ROUND"}`)}},
		{Role: "user", Parts: []Part{result("old", "OLD_RESULT", false)}},
		userMsg("make the parser tests pass"),
		{Role: "assistant", Parts: []Part{call("r1", "Read", `{"file_path":"/src/parser.go"}`), call("w", "Bash", `{"command":"sleep 99"}`)}},
		{Role: "user", Parts: []Part{result("r1", "package parser\nFILE_CONTENT", false), result("ghost", "NO_CALL", false)}},
		{Role: "assistant", Parts: []Part{call("e1", "Edit", `{"file_path":"/src/parser.go","old_string":"a","new_string":"b"}`)}},
		{Role: "user", Parts: []Part{result("e1", "The file /src/parser.go has been updated.", false)}},
		{Role: "assistant", Parts: []Part{call("t1", "Bash", `{"command":`+quote(cmd)+`}`)}},
		{Role: "user", Parts: []Part{result("t1", trace, true)}},
		{Role: "assistant", Parts: []Part{call("t2", "Bash", `{"command":"go vet ./..."}`)}},
		{Role: "user", Parts: []Part{result("t2", "", false)}},
		{Role: "assistant", Parts: []Part{{Kind: Text, Text: "The tests still fail."}}},
		userMsg("还是不行"),
	}}
	got, n := priorTools(req)
	lines := strings.Split(got, "\n")
	if n != 3 || len(lines) != 3 {
		t.Fatalf("%d pairs: %q", n, got)
	}
	if lines[0] != "1. Edit /src/parser.go → The file /src/parser.go has been updated." {
		t.Errorf("edit: %q", lines[0])
	}
	if !strings.HasPrefix(lines[1], "2. Bash go test ./internal/parser/... -run") || !strings.Contains(lines[1], " … ") ||
		!strings.Contains(lines[1], "END → failed: Traceback (most recent call last):") || !strings.HasSuffix(lines[1], "ValueError: bad header") {
		t.Errorf("failure: %q", lines[1])
	}
	if lines[2] != "3. Bash go vet ./... → no output" {
		t.Errorf("no output: %q", lines[2])
	}
	if r := len([]rune(lines[1])); r > priorCallCap+priorResultCap+40 {
		t.Errorf("a pair of %d runes", r)
	}
	for _, s := range []string{"OLD_", "NO_CALL", "sleep 99", "\n  File"} {
		if strings.Contains(got, s) {
			t.Errorf("%q told: %q", s, got)
		}
	}
	// the read, once the window reaches it, says it read and not what
	req.Messages = append(req.Messages[:6], userMsg("go on"))
	if got, n := priorTools(req); n != 1 || got != "1. Read /src/parser.go → read" {
		t.Errorf("read: %d %q", n, got)
	}
	// a read that failed says so
	req.Messages[5].Parts[0] = result("r1", "File does not exist.", true)
	if got, _ := priorTools(req); got != "1. Read /src/parser.go → failed: File does not exist." {
		t.Errorf("failed read: %q", got)
	}
	// nothing called: nothing told
	if got, n := priorTools(&Request{Messages: []Message{userMsg("hi"), {Role: "assistant", Parts: []Part{{Kind: Text, Text: "hello"}}}, userMsg("go on")}}); got != "" || n != 0 {
		t.Errorf("no tools: %d %q", n, got)
	}
}

// The classifier is told the tool calls beside what came before, only
// when there are any: in a chat classifier's prompt and in Jev's state,
// whose instructions name the key; and an answer is kept per tool rounds.
func TestClassifierIsToldTheToolResults(t *testing.T) {
	tools := "1. Bash go test ./... → failed: --- FAIL: TestParse"
	prev := before{User: "make the tests pass", Tools: tools}
	for name, b := range map[string][]byte{
		"intent": classifyBody("m", "", []string{"x", "y"}, prev, "fix it"),
		"effort": effortBody("m", "", prev, "fix it"),
	} {
		var req struct {
			Messages []struct{ Content string } `json:"messages"`
		}
		if err := json.Unmarshal(b, &req); err != nil || len(req.Messages) != 2 {
			t.Fatalf("%s: %v %s", name, err, b)
		}
		if s := req.Messages[1].Content; !strings.Contains(s, "<recent_tool_results>\n"+tools+"\n</recent_tool_results>") {
			t.Errorf("%s: %s", name, s)
		}
	}
	for name, b := range map[string][]byte{
		"intent": classifyBody("m", "", []string{"x", "y"}, before{User: "make the tests pass"}, "fix it"),
		"effort": effortBody("m", "", before{}, "fix it"),
	} {
		if strings.Contains(string(b), "recent_tool_results") {
			t.Errorf("%s with no tools: %s", name, b)
		}
	}
	var jev struct {
		State     map[string]string `json:"state"`
		Questions map[string]struct {
			Instructions string `json:"instructions"`
		} `json:"questions"`
	}
	if err := json.Unmarshal(jevBody("jev-latest", []string{"simple task", "complex task"}, nil, prev, true, "fix it"), &jev); err != nil {
		t.Fatal(err)
	}
	if jev.State["recent_tool_results"] != tools {
		t.Errorf("state %v", jev.State)
	}
	for _, q := range []string{"intent", "level", "effort"} {
		in := jev.Questions[q].Instructions
		if !strings.Contains(in, "`previous_user_message` (the user's message before it) and `recent_tool_results`") {
			t.Errorf("%s: %q", q, in)
		}
	}
	jev.State = nil
	json.Unmarshal(jevBody("jev-latest", []string{"simple task", "complex task"}, nil, before{User: "u", Reply: "r", Tools: tools}, true, "fix it"), &jev)
	if in := jev.Questions["intent"].Instructions; !strings.Contains(in, "(the user's message before it), `previous_assistant_reply` (the assistant's last reply before it) and `recent_tool_results`") {
		t.Errorf("three keys: %q", in)
	}
	resetClassified(t)
	n := 0
	ask := func(_ access.Identity, _ string, _ []string, _ before, _ bool, _ string) (verdict, error) {
		n++
		return verdict{Intent: "x"}, nil
	}
	for _, p := range []before{prev, prev, {User: prev.User, Tools: "1. Bash go test ./... → PASS"}} {
		if _, _, err := classify(ask, access.Identity{}, t.Name(), []string{"x", "y"}, p, false, "fix it"); err != nil {
			t.Fatal(err)
		}
	}
	if n != 2 {
		t.Fatalf("asked %d times", n)
	}
}

// Through the gateway: a follow-up after a failed run asks the classifier
// with that run's call and result, masked as the message is when Privacy
// masks, and the trace says how many it was told of.
func TestRuleTellsTheClassifierTheToolResults(t *testing.T) {
	s, c, _, _ := smartRuled(t, "")
	if err := settings.Save(settings.Settings{Redact: true, RedactPersonal: true}); err != nil {
		t.Fatal(err)
	}
	c.set("1", 0)
	body := `{"model":"group/r","messages":[
		{"role":"user","content":"make the parser tests pass"},
		{"role":"assistant","content":null,"tool_calls":[{"id":"c0","type":"function","function":{"name":"Bash","arguments":"{\"command\":\"go test ./...\"}"}}]},
		{"role":"tool","tool_call_id":"c0","content":"--- FAIL: TestParse\nmail moon.shard@proton.me the log\nFAIL"},
		{"role":"assistant","content":"The parser test fails."},
		{"role":"user","content":"fix it"}]}`
	_, r := postOK(t, s, "cc", body)
	if r.Rule == nil || r.Rule.Classified == nil || r.Rule.Classified.Tools != 1 {
		t.Fatalf("%+v", r.Rule)
	}
	asked := c.last()
	var sent struct {
		Messages []struct{ Content string } `json:"messages"`
	}
	if err := json.Unmarshal([]byte(asked), &sent); err != nil || len(sent.Messages) != 2 {
		t.Fatalf("%v %s", err, asked)
	}
	// a chat API's tool result has no error flag, and a test run's FAIL
	// lines aren't a failure magpie tells: the text, never "ok"
	if !strings.Contains(sent.Messages[1].Content, "<recent_tool_results>\n1. Bash go test ./... → --- FAIL: TestParse mail ") {
		t.Fatalf("asked %s", asked)
	}
	if strings.Contains(asked, "moon.shard@proton.me") {
		t.Fatalf("the tool result went unmasked: %s", asked)
	}
	// the turn's own first request, with no rounds since the message
	// before: none told
	_, r = postOK(t, s, "cc2", toolChat("rename the helper"))
	if r.Rule == nil || r.Rule.Classified == nil || r.Rule.Classified.Tools != 0 || strings.Contains(c.last(), "recent_tool_results") {
		t.Fatalf("no rounds: %+v %s", r.Rule, c.last())
	}
}
