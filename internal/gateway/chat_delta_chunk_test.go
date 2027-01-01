package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// TestChatDeltaChunkAsMarshalled: a text, reasoning or arguments chunk
// written by hand is the bytes chunk marshals for it, whatever the text,
// id and model hold: HTML characters, control characters, invalid UTF-8,
// U+2028, quotes and backslashes, and nothing.
func TestChatDeltaChunkAsMarshalled(t *testing.T) {
	texts := []string{"a", "word and more ", "line\nnext\r\n\ttab", `say "hi" \ back`, "<b>&amp;</b>",
		"\x00\x01\x1f\x7f", "bad \xff\xfe utf-8 \xe2\x82", "sep \u2028 \u2029 end", "中文 émoji 🙂", strings.Repeat("x", 5000)}
	ids := []string{"chatcmpl-msg_1", "chatcmpl-<&>", "chatcmpl-\xff", ""}
	models := []string{"m1", "claude-sonnet-4", "a<b>&c", "\u2028", ""}
	n := 0
	for _, text := range texts {
		for _, id := range ids {
			for _, model := range models {
				for _, tool := range []int{-1, 0, 3, 12} {
					for _, lead := range []string{"content", "reasoning_content"} {
						if tool >= 0 && lead != "content" {
							continue
						}
						old := httptest.NewRecorder()
						oe := &chatEncoder{w: &sseWriter{w: old, f: old}, id: id, model: model, created: 1765700000, started: true}
						if tool >= 0 {
							oe.chunk(map[string]any{"tool_calls": []map[string]any{{"index": tool,
								"function": map[string]any{"arguments": text}}}}, nil, nil)
						} else {
							oe.chunk(map[string]any{lead: text}, nil, nil)
						}
						got := httptest.NewRecorder()
						ne := &chatEncoder{w: &sseWriter{w: got, f: got}, id: id, model: model, created: 1765700000, started: true}
						switch {
						case tool >= 0:
							ne.deltaChunk(`{"tool_calls":[{"function":{"arguments":`, text, tool)
						default:
							ne.deltaChunk(`{"`+lead+`":`, text, -1)
						}
						if got.Body.String() != old.Body.String() {
							t.Fatalf("text %q id %q model %q tool %d %s:\n got %q\nwant %q", text, id, model, tool, lead, got.Body.String(), old.Body.String())
						}
						n++
					}
				}
			}
		}
	}
	if n < 500 {
		t.Fatalf("only %d cases", n)
	}
}

// TestChatEncoderDeltasThroughEvent: the encoder's own text, reasoning
// and arguments events write what chunk writes, and a chunk costs no
// allocation once the encoder's array has grown: the map marshalled for
// it cost ~30, and its own bytes one more before.
func TestChatEncoderDeltasThroughEvent(t *testing.T) {
	run := func(hand bool) string {
		rec := httptest.NewRecorder()
		e := &chatEncoder{w: &sseWriter{w: rec, f: rec}, model: "m<1>"}
		e.event(Event{Kind: KStart, MsgID: "msg_1", Model: "m<1>"})
		e.created = 1765700000
		for _, ev := range []Event{{Kind: KText, Text: "hi <there>\n"}, {Kind: KThink, Text: "think \u2028"},
			{Kind: KToolStart, ID: "call_1", Name: "Read"}, {Kind: KToolArgs, Text: `{"path":"a&b"}`}, {Kind: KText, Text: ""}} {
			if !hand {
				switch ev.Kind {
				case KText:
					if ev.Text != "" {
						e.chunk(map[string]any{"content": ev.Text}, nil, nil)
					}
					continue
				case KThink:
					e.chunk(map[string]any{"reasoning_content": ev.Text}, nil, nil)
					continue
				case KToolArgs:
					e.chunk(map[string]any{"tool_calls": []map[string]any{{"index": e.tool,
						"function": map[string]any{"arguments": ev.Text}}}}, nil, nil)
					continue
				}
			}
			e.event(ev)
		}
		s := rec.Body.String()
		return s[strings.Index(s, "\n\n")+2:] // after the start, whose created is the clock's
	}
	if got, want := run(true), run(false); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	rec := httptest.NewRecorder()
	e := &chatEncoder{w: &sseWriter{w: rec, f: rec}, model: "m1", id: "chatcmpl-msg_1", started: true, tool: 0}
	for _, c := range []struct {
		lead, text string
		tool       int
	}{{`{"content":`, "word and more ", -1}, {`{"reasoning_content":`, "so <", -1}, {`{"tool_calls":[{"function":{"arguments":`, `{"a":`, 0}} {
		e.deltaChunk(c.lead, c.text, c.tool)
		if n := testenv.AllocsPerRun(50, func() { rec.Body.Reset(); e.deltaChunk(c.lead, c.text, c.tool) }); n != 0 && !raceOn {
			t.Errorf("%s: %.0f allocations, want 0", c.lead, n)
		}
	}
}

// TestChatDeltasWrittenInOneArray: deltas long and short, one after
// another, each come out as an encoder made for it alone writes it, the
// array they are written in grown, shrunk to and written over.
func TestChatDeltasWrittenInOneArray(t *testing.T) {
	alone := func(lead, text string, tool int) string {
		rec := httptest.NewRecorder()
		e := &chatEncoder{w: &sseWriter{w: rec, f: rec}, model: "m1", id: "chatcmpl-msg_1", created: 1765700000, started: true}
		e.deltaChunk(lead, text, tool)
		return rec.Body.String()
	}
	rec := httptest.NewRecorder()
	e := &chatEncoder{w: &sseWriter{w: rec, f: rec}, model: "m1", id: "chatcmpl-msg_1", created: 1765700000, started: true}
	var want strings.Builder
	for i, n := range []int{3, 4000, 0, 17, 9000, 1, 200, 70000, 5} {
		lead, tool := `{"content":`, -1
		if i%3 == 1 {
			lead, tool = `{"tool_calls":[{"function":{"arguments":`, i
		}
		text := strings.Repeat(string(rune('a'+i))+"\"< ", n)
		want.WriteString(alone(lead, text, tool))
		e.deltaChunk(lead, text, tool)
	}
	if got := rec.Body.String(); got != want.String() {
		t.Fatalf("differs from each written alone at byte %d", firstDiff(got, want.String()))
	}
}
