package gateway

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// blockEvent is one event of a content block, as an upstream sends it.
func blockEvent(typ string, index int, body string) string {
	if body != "" {
		body = "," + body
	}
	return fmt.Sprintf("event: %s\ndata: {\"type\":%q,\"index\":%d%s}\n\n", typ, typ, index, body)
}

func textStart(i int) string {
	return blockEvent("content_block_start", i, `"content_block":{"type":"text","text":""}`)
}

func textSaid(i int, s string) string {
	b, _ := json.Marshal(s)
	return blockEvent("content_block_delta", i, `"delta":{"type":"text_delta","text":`+string(b)+`}`)
}

func blockStop(i int) string { return blockEvent("content_block_stop", i, "") }

func bashStart(i int) string {
	return blockEvent("content_block_start", i, fmt.Sprintf(`"content_block":{"type":"tool_use","id":"toolu_%d","name":"Bash","input":{}}`, i))
}

func bashArgs(i int) string {
	return blockEvent("content_block_delta", i, `"delta":{"type":"input_json_delta","partial_json":"{\"command\":\"ls\"}"}`)
}

const (
	thoughtBlock = "event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":0,\"content_block\":{\"type\":\"thinking\",\"thinking\":\"\",\"signature\":\"\"}}\n\n" +
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"List the files.\"}}\n\n" +
		"event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":0}\n\n"
	msgBegins = "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"msg_1\",\"type\":\"message\",\"role\":\"assistant\",\"model\":\"m\",\"content\":[],\"stop_reason\":null,\"usage\":{\"input_tokens\":9,\"output_tokens\":1}}}\n\n"
	toolsEnd  = "event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"tool_use\",\"stop_sequence\":null},\"usage\":{\"output_tokens\":12}}\n\n" +
		"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
)

// blocksRead is a Messages stream's blocks as a client keeps them: what
// happened to each index, in the order it came. An event of an index no
// start opened, or a second start of one still open, fails.
func blocksRead(t *testing.T, name, raw string) string {
	t.Helper()
	open := map[int]bool{}
	next := 0
	var got []string
	for _, e := range events(raw) {
		typ, _ := e["type"].(string)
		if !strings.HasPrefix(typ, "content_block_") {
			continue
		}
		i := int(e["index"].(float64))
		switch typ {
		case "content_block_start":
			if i != next {
				t.Errorf("%s: block %d starts, want %d\n%s", name, i, next, raw)
			}
			next, open[i] = i+1, true
			got = append(got, fmt.Sprintf("+%d %s", i, e["content_block"].(map[string]any)["type"]))
		case "content_block_delta":
			if !open[i] {
				t.Errorf("%s: a delta of block %d, which isn't open\n%s", name, i, raw)
			}
			if s, ok := e["delta"].(map[string]any)["text"].(string); ok {
				got = append(got, fmt.Sprintf("%d %q", i, s))
			}
		case "content_block_stop":
			if !open[i] {
				t.Errorf("%s: block %d stops, which isn't open\n%s", name, i, raw)
			}
			delete(open, i)
			got = append(got, fmt.Sprintf("-%d", i))
		}
	}
	for i := range open {
		t.Errorf("%s: block %d never stops\n%s", name, i, raw)
	}
	return strings.Join(got, ", ")
}

// A text block that said nothing keeps its start as well as its stop
// (JJasonSun, #4874; stones_2026_47172 on Discord): a relayed Messages
// reply that stopped a block it never started made Claude Code drop the
// tool call after it, "Part of the response never arrived". The empty
// block may stop before the next one starts, or after.
func TestEmptyTextBlockKeepsItsStart(t *testing.T) {
	written := `<invoke name="Bash"><parameter name="command">ls</parameter></invoke>`
	cases := []struct{ name, blocks, want string }{
		{"stopped before the call", thoughtBlock + textStart(1) + blockStop(1) + bashStart(2) + bashArgs(2) + blockStop(2),
			"+0 thinking, -0, +1 text, -1, +2 tool_use, -2"},
		{"stopped after the call starts", thoughtBlock + textStart(1) + bashStart(2) + blockStop(1) + bashArgs(2) + blockStop(2),
			"+0 thinking, -0, +1 text, +2 tool_use, -1, -2"},
		{"stopped after the call stops", thoughtBlock + textStart(1) + bashStart(2) + bashArgs(2) + blockStop(2) + blockStop(1),
			"+0 thinking, -0, +1 text, +2 tool_use, -2, -1"},
		{"first of the reply", textStart(0) + bashStart(1) + blockStop(0) + bashArgs(1) + blockStop(1),
			"+0 text, +1 tool_use, -0, -1"},
		{"an empty delta", textStart(0) + textSaid(0, "") + bashStart(1) + blockStop(0) + bashArgs(1) + blockStop(1),
			"+0 text, +1 tool_use, -0, -1"},
		{"two of them", textStart(0) + textStart(1) + bashStart(2) + blockStop(0) + blockStop(1) + bashArgs(2) + blockStop(2),
			"+0 text, +1 text, +2 tool_use, -0, -1, -2"},
		{"two calls", textStart(0) + bashStart(1) + bashArgs(1) + bashStart(2) + bashArgs(2) + blockStop(0) + blockStop(1) + blockStop(2),
			"+0 text, +1 tool_use, +2 tool_use, -0, -1, -2"},
		// its text was the call the model then made: the text goes, the
		// block that held it stays
		{"only a written call", textStart(0) + textSaid(0, written) + bashStart(1) + blockStop(0) + bashArgs(1) + blockStop(1),
			"+0 text, +1 tool_use, -0, -1"},
		{"text after it", textStart(0) + bashStart(1) + blockStop(0) + bashArgs(1) + blockStop(1) + textStart(2) + textSaid(2, "Done.") + blockStop(2),
			`+0 text, +1 tool_use, -0, -1, +2 text, 2 "Done.", -2`},
	}
	names := map[string]bool{"Bash": true}
	for _, c := range cases {
		stream := msgBegins + c.blocks + toolsEnd
		for _, n := range []int{1, 7, 64, len(stream)} {
			tc := &anthropicTextCalls{names: names, sse: true}
			var out []byte
			for _, p := range cutInto(stream, n) {
				out = append(out, tc.write([]byte(p))...)
			}
			out = append(out, tc.flush()...)
			if got := blocksRead(t, c.name, string(out)); got != c.want {
				t.Errorf("%s, %d bytes at a time:\n got %s\nwant %s", c.name, n, got, c.want)
			}
		}
	}

	// through the gateway, on every stage a relayed reply passes: alone
	// and in a group, whose first events are held for a failure
	fresh(t)
	a := &scripted{}
	scriptedOn(t, "a", provider.Anthropic, a)
	if err := provider.SaveGroup(provider.Group{Name: "G", Members: []string{"a/m"}, Routing: provider.Ordered}); err != nil {
		t.Fatal(err)
	}
	s := New().Handler()
	for _, model := range []string{"a/m", "group/g", "a/glm-5.3-flash", "a/gemini-3-pro", "a/claude-opus-5-6"} {
		for _, c := range cases {
			a.replies, a.n = []reply{{200, "text/event-stream", msgBegins + c.blocks + toolsEnd}}, 0
			rec := httptest.NewRecorder()
			s.ServeHTTP(rec, httptest.NewRequest("POST", "/v1/messages", strings.NewReader(
				`{"model":"`+model+`","max_tokens":100,"stream":true,"messages":[{"role":"user","content":"list the files"}],`+
					`"tools":[{"name":"Bash","description":"run","input_schema":{"type":"object","properties":{"command":{"type":"string"}}}}]}`)))
			if rec.Code != 200 {
				t.Fatalf("%s, %s: %d %s", model, c.name, rec.Code, rec.Body.String())
			}
			if got := blocksRead(t, model+", "+c.name, rec.Body.String()); got != c.want {
				t.Errorf("%s, %s:\n got %s\nwant %s", model, c.name, got, c.want)
			}
		}
	}
}
