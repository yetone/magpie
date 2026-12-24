package gateway

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// streamedCall is a streamed message that says words, if any, and then calls
// names, as Claude Code writes it: its blocks as they come, each finished
// block's whole message, and its stop. id begins its calls' ids too.
func streamedCall(id, words string, names ...string) []string {
	lines := []string{`{"type":"stream_event","event":{"type":"message_start","message":{"id":"` + id + `","model":"claude-opus-5-5","usage":{"input_tokens":3,"output_tokens":1}}}}`}
	i := 0
	block := func(start, delta, whole string) {
		n := string(rune('0' + i))
		i++
		lines = append(lines,
			`{"type":"stream_event","event":{"type":"content_block_start","index":`+n+`,"content_block":`+start+`}}`,
			`{"type":"stream_event","event":{"type":"content_block_delta","index":`+n+`,"delta":`+delta+`}}`,
			`{"type":"assistant","message":{"id":"`+id+`","model":"claude-opus-5-5","role":"assistant","content":[`+whole+`]}}`,
			`{"type":"stream_event","event":{"type":"content_block_stop","index":`+n+`}}`)
	}
	if words != "" {
		b, _ := json.Marshal(words)
		block(`{"type":"text","text":""}`, `{"type":"text_delta","text":`+string(b)+`}`, `{"type":"text","text":`+string(b)+`}`)
	}
	for _, n := range names {
		call := `{"type":"tool_use","id":"toolu_` + id + "_" + n + `","name":"` + n + `","input":`
		block(call+`{}}`, `{"type":"input_json_delta","partial_json":"{\"command\":\"ls\"}"}`, call+`{"command":"ls"}}`)
	}
	return append(lines,
		`{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":20}}}`,
		`{"type":"stream_event","event":{"type":"message_stop"}}`)
}

// noSuchTool is what Claude Code (2.1.356, --tools "") answers streamedCall's
// bare calls with by itself, before it asks the model again.
func noSuchTool(id string, names ...string) []string {
	var lines []string
	for _, n := range names {
		lines = append(lines, `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"<tool_use_error>Error: No such tool available: `+n+
			`. `+n+` is disabled for this session, in subagents as well as here.</tool_use_error>","is_error":true,"tool_use_id":"toolu_`+id+"_"+n+`"}]}}`)
	}
	return lines
}

// bareRun is a run that has the client's tools names.
func bareRun(names ...string) *subscriptionRun {
	run := &subscriptionRun{tools: map[string]bool{}}
	for _, n := range names {
		run.tools[n] = true
	}
	return run
}

// askTold is the words of the one line a run was told.
func askTold(t *testing.T, lines []string) string {
	t.Helper()
	if len(lines) != 1 {
		t.Fatalf("the run was told %d lines, want the one ask: %q", len(lines), lines)
	}
	var ask struct {
		Type    string `json:"type"`
		Message struct {
			Role    string `json:"role"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal([]byte(lines[0]), &ask) != nil || ask.Type != "user" || ask.Message.Role != "user" || len(ask.Message.Content) != 1 {
		t.Fatalf("the run was told %s", lines[0])
	}
	return ask.Message.Content[0].Text
}

const bashBlocked = "Bash is disabled in this session, so I can't run it."

// zalan159 on #10713, StevenGuo42 and #958's reporters: the client's prompt
// says Bash, the run has mcp__tools__Bash, and the model called Bash. Claude
// Code told it there is no such tool, it ended its turn on that, and the
// client got a 200 with a report that Bash is off and no call. The run is
// told its name, and the reply goes on with the call.
func TestClaudeBareCallsAreMadeForReal(t *testing.T) {
	run := bareRun("Bash", "Read")
	told := stdinOf(t, run)
	lines := slices.Concat(
		streamedCall("msg_a", "Let me look.\n", "Bash"), noSuchTool("msg_a", "Bash"),
		textCallTurn("msg_b", "Bash is disabled ", "in this session, so I can't run it."),
		streamedCall("msg_c", "", "mcp__tools__Bash"))
	text, stop, _, _, raw, ended, ok := claudeReply(t, run, lines, true)
	if text != "Let me look.\n[Bash]" || stop != "tool_use" || ended != "tool" || !ok {
		t.Fatalf("reply %q stop %q, run ended %q %v:\n%s", text, stop, ended, ok, raw)
	}
	if strings.Contains(raw, "disabled") || strings.Contains(raw, "toolu_msg_a") {
		t.Fatalf("the client was shown the call that never ran, or what the model made of it:\n%s", raw)
	}
	if !strings.Contains(raw, `"id":"toolu_msg_c_mcp__tools__Bash"`) || strings.Count(raw, `"type":"message_start"`) != 1 {
		t.Fatalf("the reply didn't go on as one message with the real call:\n%s", raw)
	}
	ask := askTold(t, told())
	if ask != bareCallsAsk([]string{"Bash"}) || !strings.Contains(ask, "Bash is mcp__tools__Bash here.") {
		t.Fatalf("the run was told %q", ask)
	}
	if got := run.takeBare(); len(got) != 0 {
		t.Fatalf("still to be told of %q after the ask", got)
	}
}

// Several bare calls, in one message and over two, are told of in one ask,
// each tool once, a client's MCP tool by its own long name among them.
func TestClaudeBareCallsToldTogether(t *testing.T) {
	run := bareRun("Bash", "Read", "mcp__paseo__progress")
	told := stdinOf(t, run)
	lines := slices.Concat(
		streamedCall("msg_a", "", "Bash", "Read"), noSuchTool("msg_a", "Bash", "Read"),
		streamedCall("msg_b", "Trying the others.", "Bash", "mcp__paseo__progress"), noSuchTool("msg_b", "Bash", "mcp__paseo__progress"),
		textCallTurn("msg_c", bashBlocked),
		streamedCall("msg_d", "", "mcp__tools__Bash", "mcp__tools__mcp__paseo__progress"))
	text, stop, _, _, raw, _, _ := claudeReply(t, run, lines, true)
	if text != "[Bash,mcp__paseo__progress]" || stop != "tool_use" {
		t.Fatalf("reply %q stop %q:\n%s", text, stop, raw)
	}
	ask := askTold(t, told())
	want := "No tool ran for your call of Bash, Read, mcp__paseo__progress: this session has those tools under another name. " +
		"Bash is mcp__tools__Bash here. Read is mcp__tools__Read here. mcp__paseo__progress is mcp__tools__mcp__paseo__progress here. "
	if !strings.HasPrefix(ask, want) {
		t.Fatalf("the run was told\n%q, want it to begin\n%q", ask, want)
	}
}

// The model finds the name by itself: the reply goes on with its words and
// its call, and the run is asked nothing.
func TestClaudeBareCallsRightedByTheModel(t *testing.T) {
	run := bareRun("Bash", "Read")
	told := stdinOf(t, run)
	lines := slices.Concat(
		streamedCall("msg_a", "", "Bash", "Read"), noSuchTool("msg_a", "Bash", "Read"),
		streamedCall("msg_b", "I'll use the other one.", "mcp__tools__Bash"))
	text, stop, _, _, raw, ended, ok := claudeReply(t, run, lines, true)
	if text != "I'll use the other one.[Bash]" || stop != "tool_use" || ended != "tool" || !ok {
		t.Fatalf("reply %q stop %q, run ended %q %v:\n%s", text, stop, ended, ok, raw)
	}
	if got := told(); len(got) != 0 {
		t.Fatalf("the run was asked %q", got)
	}
	// Read, still not called by its name, is said beside the call's result
	if got := run.takeBare(); !slices.Equal(got, []string{"Read"}) {
		t.Fatalf("to be told of %q, want Read", got)
	}
}

// A bare call beside a real one: the turn waits on the client's result, so
// the name is told with it (evrenverse on #958: a real call went through,
// and the model reported Bash and Read as blocked).
func TestClaudeBareCallBesideARealOne(t *testing.T) {
	run := bareRun("Bash", "Read")
	told := stdinOf(t, run)
	text, stop, _, _, raw, ended, _ := claudeReply(t, run, streamedCall("msg_a", "Both.", "Bash", "mcp__tools__Read"), true)
	if text != "Both.[Read]" || stop != "tool_use" || ended != "tool" {
		t.Fatalf("reply %q stop %q, run ended %q:\n%s", text, stop, ended, raw)
	}
	if got := told(); len(got) != 0 {
		t.Fatalf("the run was asked %q", got)
	}
	results := []Part{{Kind: ToolResult, CallID: "a", Text: "one"}, {Kind: ToolResult, CallID: "b", Text: "two\n"}}
	noted := withBareNote(results, run.takeBare())
	if noted[0].Text != "one" || noted[1].Text != "two\n\n[Bash is mcp__tools__Bash here.]" {
		t.Fatalf("results %q, %q", noted[0].Text, noted[1].Text)
	}
	if results[1].Text != "two\n" {
		t.Fatalf("the client's own message was changed: %q", results[1].Text)
	}
	if got := withBareNote(results, nil); got[1].Text != "two\n" {
		t.Fatalf("a run with nothing to be told was told %q", got[1].Text)
	}
}

// Told once, a reply that ends on a bare call again reaches the client in
// its own words: the run isn't asked over and over.
func TestClaudeBareCallsAskedOnce(t *testing.T) {
	run := bareRun("Bash")
	told := stdinOf(t, run)
	lines := slices.Concat(
		streamedCall("msg_a", "", "Bash"), noSuchTool("msg_a", "Bash"), textCallTurn("msg_b", bashBlocked),
		streamedCall("msg_c", "", "Bash"), noSuchTool("msg_c", "Bash"), textCallTurn("msg_d", "Still blocked."))
	text, stop, _, _, raw, ended, ok := claudeReply(t, run, lines, true)
	if text != "Still blocked." || stop != "end_turn" || ended != "stop" || !ok {
		t.Fatalf("reply %q stop %q, run ended %q %v:\n%s", text, stop, ended, ok, raw)
	}
	askTold(t, told())
}

// The model needs the tool no longer and writes its answer again: the
// client has it once.
func TestClaudeBareCallNoLongerNeeded(t *testing.T) {
	run := bareRun("Bash")
	told := stdinOf(t, run)
	lines := slices.Concat(
		streamedCall("msg_a", "", "Bash"), noSuchTool("msg_a", "Bash"),
		textCallTurn("msg_b", "It is 4."), textCallTurn("msg_c", "It is 4."))
	text, stop, _, _, raw, ended, _ := claudeReply(t, run, lines, true)
	if text != "It is 4." || stop != "end_turn" || ended != "stop" {
		t.Fatalf("reply %q stop %q, run ended %q:\n%s", text, stop, ended, raw)
	}
	askTold(t, told())
}

// Where the run can't be told, or its turn doesn't end by itself, the client
// gets every word as written.
func TestClaudeBareCallsWordsKept(t *testing.T) {
	cut := textCallTurn("msg_b", bashBlocked)
	for i, l := range cut {
		cut[i] = strings.Replace(l, `"stop_reason":"end_turn"`, `"stop_reason":"max_tokens"`, 1)
	}
	call := slices.Concat(streamedCall("msg_a", "", "Bash"), noSuchTool("msg_a", "Bash"))
	for _, c := range []struct {
		name, stop string
		input      bool
		lines      []string
	}{
		{"no input", "end_turn", false, slices.Concat(call, textCallTurn("msg_b", bashBlocked))},
		{"out of tokens", "max_tokens", true, slices.Concat(call, cut)},
	} {
		t.Run(c.name, func(t *testing.T) {
			run := bareRun("Bash")
			var told func() []string
			if c.input {
				told = stdinOf(t, run)
			}
			text, stop, _, _, raw, _, _ := claudeReply(t, run, c.lines, true)
			if text != bashBlocked || stop != c.stop {
				t.Fatalf("reply %q stop %q, want %q:\n%s", text, stop, c.stop, raw)
			}
			if told != nil && len(told()) != 0 {
				t.Fatalf("the run was asked %q", told())
			}
		})
	}
}

// An answer held to a schema is asked for by its own tool's call, which
// readOutput sees to: that ask isn't joined by this one.
func TestClaudeBareCallsBesideASchema(t *testing.T) {
	run := bareRun("Bash")
	run.schema = true
	told := stdinOf(t, run)
	text, _, _, _, raw, _, _ := claudeReply(t, run, slices.Concat(streamedCall("msg_a", "", "Bash"), noSuchTool("msg_a", "Bash"), textCallTurn("msg_b", bashBlocked)), true)
	if text != "" || strings.Contains(strings.Join(told(), "\n"), "another name") {
		t.Fatalf("reply %q, told %q:\n%s", text, told(), raw)
	}
}

// A name that is none of the client's tools, and Claude Code's own
// WebSearch where it has it on, are Claude Code's business: nothing is held
// back and nobody is asked.
func TestClaudeOwnCallsAreNotBareOnes(t *testing.T) {
	for _, c := range []struct {
		name, called string
		own          bool
		want         []string
	}{
		{"not the client's", "NotebookEdit", false, nil},
		{"Claude Code's web search", "WebSearch", true, nil},
		{"the client's web search", "WebSearch", false, []string{"WebSearch"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			run := bareRun("Bash", "WebSearch")
			run.ownSearch = c.own
			told := stdinOf(t, run)
			lines := slices.Concat(streamedCall("msg_a", "", c.called), noSuchTool("msg_a", c.called), textCallTurn("msg_b", "Said."))
			if c.want != nil {
				lines = append(lines, textCallTurn("msg_c", "Said.")...)
			}
			text, _, _, _, raw, _, _ := claudeReply(t, run, lines, true)
			if text != "Said." {
				t.Fatalf("reply %q:\n%s", text, raw)
			}
			if c.want == nil {
				if len(told()) != 0 {
					t.Fatalf("the run was asked %q", told())
				}
			} else if ask := askTold(t, told()); ask != bareCallsAsk(c.want) {
				t.Fatalf("the run was told %q", ask)
			}
		})
	}
}

// An attempt cut short after a bare call takes only its own words back: the
// reply's next attempt is the one held, and the client is given it when the
// model calls the tool properly.
func TestClaudeBareCallsAfterACutAttempt(t *testing.T) {
	run := bareRun("Bash")
	stdinOf(t, run)
	half := []string{
		`{"type":"stream_event","event":{"type":"message_start","message":{"id":"msg_half","model":"claude-opus-5-5","usage":{"input_tokens":3,"output_tokens":1}}}}`,
		`{"type":"stream_event","event":{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}}`,
		`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Half a th"}}}`,
		`{"type":"stream_event","event":{"type":"content_block_stop","index":0}}`,
		`{"type":"stream_event","event":{"type":"message_stop"}}`,
	}
	lines := slices.Concat(
		streamedCall("msg_a", "", "Bash"), noSuchTool("msg_a", "Bash"), half,
		streamedCall("msg_b", "Half a thought, whole.", "mcp__tools__Bash"))
	text, stop, _, _, raw, _, _ := claudeReply(t, run, lines, true)
	if text != "Half a thought, whole.[Bash]" || stop != "tool_use" {
		t.Fatalf("reply %q stop %q:\n%s", text, stop, raw)
	}
}

// The same calls where Claude Code fell back to a whole answer, streamed no
// more (the cut stream of #726).
func TestClaudeBareCallsUnstreamed(t *testing.T) {
	was := unstreamedQuiet
	unstreamedQuiet = 50 * time.Millisecond
	t.Cleanup(func() { unstreamedQuiet = was })
	whole := func(id, stop, block string) string {
		return `{"type":"assistant","message":{"id":"` + id + `","model":"claude-opus-5-5","role":"assistant","content":[` + block + `],"stop_reason":"` + stop + `","usage":{"output_tokens":7}}}`
	}
	run := bareRun("Bash")
	told := stdinOf(t, run)
	lines := slices.Concat(cutAttempt, cutAttempt,
		[]string{whole("msg_a", "tool_use", `{"type":"tool_use","id":"toolu_msg_a_Bash","name":"Bash","input":{"command":"ls"}}`)},
		noSuchTool("msg_a", "Bash"),
		[]string{
			whole("msg_b", "end_turn", `{"type":"text","text":"`+bashBlocked+`"}`),
			`{"type":"result","subtype":"success","is_error":false,"result":"done"}`,
		},
		streamedCall("msg_c", "", "mcp__tools__Bash"))
	text, stop, _, _, raw, ended, _ := claudeReply(t, run, lines, true)
	if text != "[Bash]" || stop != "tool_use" || ended != "tool" {
		t.Fatalf("reply %q stop %q, run ended %q:\n%s", text, stop, ended, raw)
	}
	if ask := askTold(t, told()); ask != bareCallsAsk([]string{"Bash"}) {
		t.Fatalf("the run was told %q", ask)
	}
}

// What the run is told goes to the vendor: it names neither magpie, nor
// Claude Code, nor what they do to each other's tools.
func TestClaudeBareCallsAskIsNeutral(t *testing.T) {
	said := bareCallsAsk([]string{"Bash", "Read"}) + withBareNote([]Part{{Kind: ToolResult}}, []string{"Bash"})[0].Text
	for _, w := range []string{"magpie", "claude", "anthropic", "gateway", "proxy", "bridge", "disabled"} {
		if strings.Contains(strings.ToLower(said), w) {
			t.Errorf("it says %q: %s", w, said)
		}
	}
	if one := bareCallsAsk([]string{"Bash"}); !strings.Contains(one, "that tool") || strings.Contains(one, "those") {
		t.Errorf("one tool is told as several: %s", one)
	}
}

// #958: the client's ToolSearch loaded ExitWorktree, the run read "Tool
// ExitWorktree is loaded and can be called now." and called that. It is told
// the name it has the tool under, in the live run and in one told the
// conversation from its start; a tool the turn doesn't offer keeps its own.
func TestClaudeLoadedToolsSaidByTheRunsName(t *testing.T) {
	body := `{"model":"claude-opus-5-5","max_tokens":100,"tools":[
		{"name":"ToolSearch","input_schema":{"type":"object"}},
		{"name":"ExitWorktree","input_schema":{"type":"object"}}],
		"messages":[{"role":"user","content":"leave"},
		{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"ToolSearch","input":{"query":"select:ExitWorktree"}}]},
		{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":[
			{"type":"tool_reference","tool_name":"ExitWorktree"},{"type":"tool_reference","tool_name":"GoneTool"}]}]}]}`
	req, err := parseAnthropic([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	const mine, gone = "Tool mcp__tools__ExitWorktree is loaded and can be called now.", "Tool GoneTool is loaded and can be called now."
	last := req.Messages[len(req.Messages)-1].Parts
	live := withLoadedNames(last, req.Tools)
	if len(live) != 1 || !strings.Contains(live[0].Text, mine) || !strings.Contains(live[0].Text, gone) || strings.Contains(live[0].Text, "Tool ExitWorktree") {
		t.Errorf("the live run is told %+v", live)
	}
	if !strings.Contains(last[0].Text, "Tool ExitWorktree is loaded") {
		t.Errorf("the client's own message was changed: %q", last[0].Text)
	}
	var text strings.Builder
	renderCachedParts(nil, &text, last, offeredTools(req.Tools), false)
	if !strings.Contains(text.String(), mine) || !strings.Contains(text.String(), gone) || strings.Contains(text.String(), "Tool ExitWorktree") {
		t.Errorf("a new run is told %q", text.String())
	}
}

// The whole way, against a stand-in for Claude Code: the client asks once
// and gets the call, its result goes to the same run, which had one ask in
// between and is answered there. On the old code the first answer was the
// model's words that read isn't available, and no call (#3373's hand-over of
// the bare call left its result with no run to go to).
func TestClaudeBareCallEndToEnd(t *testing.T) {
	h := newPrefixHarness(t)
	if err := os.WriteFile(filepath.Join(h.logs, "bare.on"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	extra := `"tools":` + prefixTools + `,`
	_, body := h.ask(extra, "["+rmsg("user", "CALLTOOL please")+"]")
	if strings.Contains(body, "not available") || !strings.Contains(body, `"name":"read"`) || !strings.Contains(body, `"stop_reason":"tool_use"`) {
		t.Fatalf("the client wasn't given the call:\n%s", body)
	}
	id := regexp.MustCompile(`toolu_B\d+_\d+`).FindString(body)
	pids := h.pids()
	if id == "" || len(pids) != 1 {
		t.Fatalf("call %q, runs %v:\n%s", id, pids, body)
	}
	answer, body := h.ask(extra, "["+rmsg("user", "CALLTOOL please")+`,{"role":"assistant","content":[{"type":"tool_use","id":"`+id+`","name":"read","input":{}}]},`+
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"`+id+`","content":"the file"}]}]`)
	if !strings.Contains(answer, "call answered") || answerPID(t, answer) != pids[0] {
		t.Fatalf("the result didn't go to the run that called: %q\n%s", answer, body)
	}
	if got := h.pids(); !slices.Equal(got, pids) {
		t.Fatalf("a new run was started: %v", got)
	}
	log := h.log(pids[0])
	if n := strings.Count(log, "read is mcp__tools__read here."); n != 1 {
		t.Fatalf("the run was told the name %d times:\n%s", n, log)
	}
}

// A bare call beside a real one: the client answers the real one, and its
// result tells the run the name of the other.
func TestClaudeBareCallBesideARealOneEndToEnd(t *testing.T) {
	h := newPrefixHarness(t)
	if err := os.WriteFile(filepath.Join(h.logs, "beside.on"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	extra := `"tools":` + prefixTools + `,`
	_, body := h.ask(extra, "["+rmsg("user", "CALLTOOL please")+"]")
	id := regexp.MustCompile(`toolu_R\d+_\d+`).FindString(body)
	if id == "" || strings.Contains(body, "toolu_X") {
		t.Fatalf("the client wasn't given the one real call:\n%s", body)
	}
	answer, body := h.ask(extra, "["+rmsg("user", "CALLTOOL please")+`,{"role":"assistant","content":[{"type":"tool_use","id":"`+id+`","name":"read","input":{}}]},`+
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"`+id+`","content":"the file"}]}]`)
	pids := h.pids()
	if len(pids) != 1 || !strings.Contains(answer, "call answered") {
		t.Fatalf("runs %v, answer %q:\n%s", pids, answer, body)
	}
	log := h.log(pids[0])
	if !strings.Contains(log, "the file") || strings.Count(log, "[read is mcp__tools__read here.]") != 1 {
		t.Fatalf("the run's result doesn't say the name:\n%s", log)
	}
}
