package gateway

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/testenv"
)

// TestBlockIsWrittenAsItsFields: a block's JSON has the fields Messages
// takes, in the order they were always sent in (what a provider has cached
// begins with them), and is as long as it was measured to be.
func TestBlockIsWrittenAsItsFields(t *testing.T) {
	mark := map[string]string{"type": "ephemeral", "ttl": "1h"}
	const marked = `"cache_control":{"ttl":"1h","type":"ephemeral"}`
	for name, c := range map[string]struct {
		b    aBlock
		want string
	}{
		"nothing":       {aBlock{}, `{"type":""}`},
		"a text":        {aBlock{Type: "text", Text: "a<b>\"\n\u2028é\xff"}, `{"type":"text","text":"a\u003cb\u003e\"\n\u2028é\ufffd"}`},
		"a marked text": {aBlock{Type: "text", Text: "a", CacheControl: mark}, `{"type":"text","text":"a",` + marked + `}`},
		"a picture": {aBlock{Type: "image", Source: &blockSource{Type: "base64", MediaType: "image/png", Data: "aGk="}, CacheControl: mark},
			`{"type":"image","source":{"type":"base64","media_type":"image/png","data":"aGk="},` + marked + `}`},
		"a picture's address": {aBlock{Type: "image", Source: &blockSource{Type: "url", URL: "https://x.test/?a&b"}},
			`{"type":"image","source":{"type":"url","url":"https://x.test/?a\u0026b"}}`},
		"a call": {aBlock{Type: "tool_use", ID: "1", Name: "ls", Input: json.RawMessage(`{ "p": "a  <b\u2028", "n": [1, 2] }`), CacheControl: mark},
			`{"type":"tool_use","id":"1","name":"ls","input":{"p":"a  \u003cb\u2028","n":[1,2]},` + marked + `}`},
		"a result":         {aBlock{Type: "tool_result", ToolUseID: "1", Text: "ok", IsError: true, CacheControl: mark}, `{"type":"tool_result","tool_use_id":"1","content":"ok","is_error":true,` + marked + `}`},
		"an empty result":  {aBlock{Type: "tool_result", ToolUseID: "1"}, `{"type":"tool_result","tool_use_id":"1","content":""}`},
		"a result as sent": {aBlock{Type: "tool_result", ToolUseID: "1", Content: json.RawMessage("[ {\"type\": \"tool_reference\"} ]\n")}, `{"type":"tool_result","tool_use_id":"1","content":[{"type":"tool_reference"}]}`},
		"a result with a picture": {aBlock{Type: "tool_result", ToolUseID: "1", holds: []aBlock{{Type: "text", Text: "see"}, {Type: "image", Source: &blockSource{Type: "url", URL: "u"}}}},
			`{"type":"tool_result","tool_use_id":"1","content":[{"type":"text","text":"see"},{"type":"image","source":{"type":"url","url":"u"}}]}`},
		"thinking":         {aBlock{Type: "thinking", Thinking: "hm", Signature: "s"}, `{"type":"thinking","thinking":"hm","signature":"s"}`},
		"thinking, bare":   {aBlock{Type: "thinking"}, `{"type":"thinking","thinking":"","signature":""}`},
		"thinking, marked": {aBlock{Type: "thinking", Thinking: "hm", CacheControl: mark}, `{"type":"thinking",` + marked + `,"thinking":"hm","signature":""}`},
		"a sealed block":   {aBlock{Type: "thinking", Thinking: "x", sealed: json.RawMessage(`{"type": "redacted_thinking", "data": "a&b"}`)}, `{"type":"redacted_thinking","data":"a\u0026b"}`},
	} {
		n, ok := c.b.size()
		got := string(c.b.append(nil))
		if want := strings.ReplaceAll(c.want, "\u2028", `\u2028`); got != want {
			t.Errorf("%s: wrote\n%s, want\n%s", name, got, want)
		}
		if !ok || n != len(got) {
			t.Errorf("%s: measured %d (%v), wrote %d", name, n, ok, len(got))
		}
		if std, err := json.Marshal(c.b); string(std) != got {
			t.Errorf("%s: json.Marshal wrote\n%s (%v), want\n%s", name, std, err, got)
		}
	}
	for _, b := range []aBlock{{Type: "tool_use", Input: json.RawMessage(`{`)}, {Type: "tool_result", Content: json.RawMessage(`]`)}, {sealed: json.RawMessage(`{"a"}`)}, {Type: "tool_result", holds: []aBlock{{Input: json.RawMessage(`{`)}}}} {
		if _, ok := b.size(); ok {
			t.Errorf("%+v was measured, though it isn't JSON", b)
		}
		if _, err := json.Marshal(b); err == nil {
			t.Errorf("%+v was written, though it isn't JSON", b)
		}
	}
}

// TestBuiltMessages: what is sent for each kind of turn.
func TestBuiltMessages(t *testing.T) {
	word := func(s string) Part { return Part{Kind: Text, Text: s} }
	call := func(id string) Part { return Part{Kind: ToolCall, ID: id, Name: "ls", Args: json.RawMessage(`{}`)} }
	result := func(id, s string) Part { return Part{Kind: ToolResult, CallID: id, Text: s} }
	user := func(p ...Part) Message { return Message{Role: "user", Parts: p} }
	said := func(p ...Part) Message { return Message{Role: "assistant", Parts: p} }
	pic := Part{Kind: Image, URL: "u"}
	const (
		picSent = `{"type":"image","source":{"type":"url","url":"u"}}`
		callOne = `{"type":"tool_use","id":"1","name":"ls","input":{}}`
		callTwo = `{"type":"tool_use","id":"2","name":"ls","input":{}}`
		stopped = `"content":"` + interruptedTool + `","is_error":true}`
	)
	text := func(s string) string { return `{"type":"text","text":"` + s + `"}` }
	answer := func(id, s string) string {
		return `{"type":"tool_result","tool_use_id":"` + id + `","content":"` + s + `"}`
	}
	of := func(role string, blocks ...string) string {
		return `{"role":"` + role + `","content":[` + strings.Join(blocks, ",") + `]}`
	}
	for name, c := range map[string]struct {
		ms   []Message
		want []string
	}{
		"two of one role are one": {[]Message{user(word("a")), user(word("b")), said(word("c"))},
			[]string{of("user", text("a"), text("b")), of("assistant", text("c"))}},
		"with an empty one between": {[]Message{user(word("a")), said(), user(word("b"))},
			[]string{of("user", text("a"), text("b"))}},
		"calls and their results": {[]Message{user(word("a")), said(word("b"), call("1"), call("2")), user(word("c"), result("2", "y"), result("1", ""))},
			[]string{of("user", text("a")), of("assistant", text("b"), callOne, callTwo), of("user", answer("2", "y"), answer("1", ""), text("c"))}},
		"a result with a picture": {[]Message{said(call("1")), user(Part{Kind: ToolResult, CallID: "1", Text: "see", Images: []Part{pic}})},
			[]string{of("assistant", callOne), of("user", `{"type":"tool_result","tool_use_id":"1","content":[`+text("see")+`,`+picSent+`]}`)}},
		"one with a picture alone": {[]Message{said(call("1")), user(Part{Kind: ToolResult, CallID: "1", Text: " \n", Images: []Part{pic}})},
			[]string{of("assistant", callOne), of("user", `{"type":"tool_result","tool_use_id":"1","content":[`+picSent+`]}`)}},
		"words after a call": {[]Message{said(call("1"), word("b")), user(result("1", "x"))},
			[]string{of("assistant", text("b"), callOne), of("user", answer("1", "x"))}},
		"a call not answered": {[]Message{said(call("1"), call("2")), user(result("2", "y"), word("c"))},
			[]string{of("assistant", callOne, callTwo), of("user", answer("2", "y"), `{"type":"tool_result","tool_use_id":"1",`+stopped, text("c"))}},
		"the last calls not answered": {[]Message{said(call("1"), call("2"))},
			[]string{of("assistant", callOne, callTwo), of("user", `{"type":"tool_result","tool_use_id":"1",`+stopped, `{"type":"tool_result","tool_use_id":"2",`+stopped)}},
		"a call answered twice": {[]Message{said(call("1")), user(result("1", "x"), result("1", "y"))},
			[]string{of("assistant", callOne), of("user", answer("1", "x"))}},
		"answers after the words, one to no call": {[]Message{said(call("1")), user(result("1", "x"), word("c")), user(result("1", "y"), result("9", "z"))},
			[]string{of("assistant", callOne), of("user", answer("1", "x"), text("c"), text("z"))}},
		"two results for one of two calls": {[]Message{said(call("1"), call("2")), user(result("1", "x"), result("1", "y"))},
			[]string{of("assistant", callOne, callTwo), of("user", answer("1", "x"), `{"type":"tool_result","tool_use_id":"2",`+stopped)}},
		"a result for no call, beside one": {[]Message{said(call("1")), user(result("9", "x"), result("1", "y"))},
			[]string{of("assistant", callOne), of("user", answer("1", "y"), text("x"))}},
		"results for no call": {[]Message{user(result("9", "x"), result("8", " "), Part{Kind: ToolResult, CallID: "7", Text: "see", Images: []Part{pic}})},
			[]string{of("user", text("x"), text("Tool result received."), text("see"), picSent)}},
		"a call made twice, answered beside a stray": {[]Message{said(call("1"), call("1")), user(result("1", "x"), result("9", "y"))},
			[]string{of("assistant", callOne, callOne), of("user", answer("1", "x"), text("y"))}},
	} {
		got := gjson.GetBytes(anthropicBody(&Request{Messages: c.ms}, "claude-opus-4-1", "", false), "messages").Raw
		// the conversation's end is marked to be cached; the marks have
		// tests of their own
		got = strings.ReplaceAll(got, `,"cache_control":{"type":"ephemeral"}`, "")
		if want := "[" + strings.Join(c.want, ",") + "]"; got != want {
			t.Errorf("%s: sent\n%s, want\n%s", name, got, want)
		}
	}
}

// TestManyCallsAtOnceAreAnswered: more results in a message than are looked
// through one against another.
func TestManyCallsAtOnceAreAnswered(t *testing.T) {
	var calls, results []Part
	for i := range slabMost + 20 {
		id := "c" + strings.Repeat("x", i)
		calls = append(calls, Part{Kind: ToolCall, ID: id, Name: "ls", Args: json.RawMessage(`{}`)})
		results = append(results, Part{Kind: ToolResult, CallID: id, Text: id})
	}
	built := anthropicBody(&Request{Messages: []Message{{Role: "assistant", Parts: calls}, {Role: "user", Parts: results}}}, "claude-opus-4-1", "", false)
	got := gjson.GetBytes(built, "messages.1.content").Array()
	if len(got) != len(calls) {
		t.Fatalf("%d results sent for %d calls", len(got), len(calls))
	}
	for i, r := range got {
		if r.Get("tool_use_id").Str != calls[i].ID || r.Get("content").Str != calls[i].ID {
			t.Errorf("result %d is %s", i, r.Raw)
		}
	}
	var ids []string
	var blocks []aBlock
	for _, c := range calls {
		ids = append(ids, c.ID)
		blocks = append(blocks, aBlock{Type: "tool_result", ToolUseID: c.ID})
	}
	if !answersCalls(blocks[:slabMost], ids[:slabMost]) || answersCalls(blocks[:slabMost+1], ids[:slabMost+1]) {
		t.Errorf("not %d calls are looked through and no more", slabMost)
	}
}

// TestSettledTurnsAreNotCopied: a message whose calls and results are in
// place goes on as it is.
func TestSettledTurnsAreNotCopied(t *testing.T) {
	msgs := []aMessage{
		{Role: "user", Content: []aBlock{{Type: "text", Text: "a"}}},
		{Role: "assistant", Content: []aBlock{{Type: "thinking"}, {Type: "text", Text: "b"}, {Type: "tool_use", ID: "1"}, {Type: "tool_use", ID: "2"}, {Type: "thinking"}, {sealed: json.RawMessage(`{}`)}, {Type: "redacted_thinking"}}},
		{Role: "user", Content: []aBlock{{Type: "tool_result", ToolUseID: "2", Text: "y"}, {Type: "tool_result", ToolUseID: "1", Text: "x"}, {Type: "text", Text: "c"}}},
	}
	got := pairToolBlocks(msgs)
	if len(got) != len(msgs) {
		t.Fatalf("%d messages of %d", len(got), len(msgs))
	}
	for i := range got {
		if len(got[i].Content) != len(msgs[i].Content) || &got[i].Content[0] != &msgs[i].Content[0] {
			t.Errorf("message %d was copied: %+v", i, got[i])
		}
	}
}

// TestCompactJSONSize: a client's own JSON is measured as it is written.
func TestCompactJSONSize(t *testing.T) {
	for _, s := range []string{`{}`, ` { "a" : [ 1 , 2.5e3 , true , null ] } `, "\t\"a b<\"\r\n", `"\u003c\"  \\"`, "[\"\u2028\",\"\u2029\",\"\u2027\",\"\u202a\",\"é&>\"]", `0`} {
		want := appendCompactJSON(nil, []byte(s), true)
		if n, ok := compactJSONSize([]byte(s)); !ok || n != len(want) {
			t.Errorf("%q measured %d (%v), written as %d: %s", s, n, ok, len(want), want)
		}
	}
	for _, s := range []string{``, `{`, `{"a":}`, `[1] 2`} {
		if n, ok := compactJSONSize([]byte(s)); ok {
			t.Errorf("%q isn't JSON, measured %d", s, n)
		}
	}
}

// TestWrittenBlocksAreLetGo: a message written in a body holds nothing
// more, though its array holds the next ones' blocks.
func TestWrittenBlocksAreLetGo(t *testing.T) {
	turns := newTurnBlocks([]Message{{Role: "user", Parts: make([]Part, 2)}, {Role: "assistant", Parts: make([]Part, 1)}})
	turns.add("user", []aBlock{{Type: "text", Text: "a"}}, []aBlock{{Type: "text", Text: "b"}})
	turns.add("assistant", nil, []aBlock{{Type: "text", Text: "c"}})
	msgs := turns.done()
	first, last := msgs[0].Content, msgs[1].Content
	system := &aBlock{Type: "text", Text: "s"}
	got, err := marshalBody(map[string]any{"messages": msgs, "system": []any{system}}, "messages")
	const want = `{"messages":[{"role":"user","content":[{"type":"text","text":"a"},{"type":"text","text":"b"}]},{"role":"assistant","content":[{"type":"text","text":"c"}]}],"system":[{"type":"text","text":"s"}]}`
	if err != nil || string(got) != want {
		t.Fatalf("wrote %s (%v), want %s", got, err, want)
	}
	if got, err := marshalBody(map[string]any{"messages": []aMessage{{Role: "user"}, {Role: "user"}}}, "messages"); string(got) != `{"messages":[{"role":"user","content":null},{"role":"user","content":null}]}` {
		t.Errorf("a message with no blocks is written as %s (%v)", got, err)
	}
	for _, b := range append(first[:2:2], last...) {
		if b.Text != "" {
			t.Errorf("a block written still holds %q", b.Text)
		}
	}
}

// TestTurnsKeepTheirBlocks: what is added to one message's blocks isn't
// written over the next one's.
func TestTurnsKeepTheirBlocks(t *testing.T) {
	turns := newTurnBlocks(nil)
	for i := range 3 * slabMost {
		turns.add([]string{"user", "assistant"}[i%2], nil, []aBlock{{Type: "text", Text: strings.Repeat("x", i)}})
	}
	msgs := turns.done()
	for i := range msgs {
		msgs[i].Content = append(msgs[i].Content, aBlock{Type: "text", Text: "more"})
	}
	for i, m := range msgs {
		if len(m.Content) != 2 || len(m.Content[0].Text) != i || m.Content[1].Text != "more" {
			t.Fatalf("message %d of %d is %+v", i, len(msgs), m)
		}
	}
	if len(msgs) != 3*slabMost {
		t.Errorf("%d messages", len(msgs))
	}

	turns = newTurnBlocks(nil)
	for _, s := range []string{"a", "b"} {
		turns.add("system", nil, []aBlock{{Type: "text", Text: s}})
	}
	if msgs = turns.done(); len(msgs) != 2 || len(msgs[0].Content) != 1 || msgs[1].Content[0].Text != "b" {
		t.Errorf("two system messages became %+v", msgs)
	}
}

// TestAnthropicBodyAllocatesLittlePerTurn: a turn sent before costs no
// allocation of its own, nor does a picture in it a copy beside the body's.
func TestAnthropicBodyAllocatesLittlePerTurn(t *testing.T) {
	if raceOn {
		t.Skip("the race detector allocates on its own")
	}
	allocs := func(n int) float64 {
		req := longResponses(n)
		return testenv.AllocsPerRun(5, func() {
			anthropicBody(req, "claude-opus-4-1", "", false)
		})
	}
	small, big := allocs(100), allocs(1100)
	if per := (big - small) / 1000; per > 0.5 {
		t.Errorf("%.2f allocations a turn (%v for 100 turns, %v for 1100)", per, small, big)
	}

	pic := strings.Repeat("iVBORw0KGgo", 200_000) // 2.2 MB
	image := Part{Kind: Image, MediaType: "image/png", Data: pic}
	req := &Request{Messages: []Message{
		{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: "1", Name: "see", Args: json.RawMessage(`{}`)}}},
		{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: "1", Text: "x", Images: []Part{image}}, image}},
	}}
	var built []byte
	res := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			built = anthropicBody(req, "claude-opus-4-1", "", false)
		}
	})
	if n := bytes.Count(built, []byte(`"data":"iVBORw0KGgo`)); n != 2 {
		t.Fatalf("%d pictures in the body, want 2: %.300s", n, built)
	}
	if got := res.AllocedBytesPerOp(); got > int64(2*len(pic))*5/4 {
		t.Errorf("%d bytes allocated for two pictures of %d", got, len(pic))
	}
}

func BenchmarkBuildMessages(b *testing.B) {
	req := longResponses(700)
	b.ReportAllocs()
	for b.Loop() {
		anthropicBody(req, "claude-opus-4-1", "", false)
	}
}
