package gateway

import (
	"bufio"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// TestResponsesDeltaOfAsMarshalled: a text, reasoning summary, arguments
// or custom tool input delta written by hand is the bytes write marshals
// for its map, whatever the text and item id hold, at any index and
// sequence number.
func TestResponsesDeltaOfAsMarshalled(t *testing.T) {
	texts := []string{"", "a", "word and more ", "line\nnext\r\n\ttab", `say "hi" \ back`, "<b>&amp;</b>",
		"\x00\x01\x08\x0c\x1f\x7f", "bad \xff\xfe utf-8 \xe2\x82", "sep \u2028 \u2029 end", "中文 émoji 🙂",
		`{"path":"/a<b>","n":1}`, strings.Repeat("x", 5000)}
	type kind struct {
		typ, index string
		logprobs   bool
	}
	kinds := []kind{{"response.output_text.delta", "content_index", true},
		{"response.reasoning_summary_text.delta", "summary_index", false},
		{"response.function_call_arguments.delta", "", false},
		{"response.custom_tool_call_input.delta", "", false}}
	ids := []string{"msg_abc123", "rs_x", "fc_<id>&\"q\"", ""}
	n := 0
	for _, text := range texts {
		for _, k := range kinds {
			for i, at := range [][2]int{{0, 0}, {1, 9}, {10, 123456}, {-1, 7}} {
				id := ids[i]
				fields := map[string]any{"item_id": id, "output_index": at[0], "delta": text}
				if k.index != "" {
					fields[k.index] = 0
				}
				if k.logprobs {
					fields["logprobs"] = []any{}
				}
				old := httptest.NewRecorder()
				oe := &responsesEncoder{w: &sseWriter{w: old, f: old}, item: at[0], itemID: id, seq: at[1]}
				oe.send(k.typ, fields)
				got := httptest.NewRecorder()
				ne := &responsesEncoder{w: &sseWriter{w: got, f: got}, item: at[0], itemID: id, seq: at[1] - 1}
				// twice through one encoder: the kept buffer holds nothing
				// of the delta before
				ne.deltaOf(k.typ, k.index, strings.Repeat("y", 7000), k.logprobs)
				got.Body.Reset()
				ne.deltaOf(k.typ, k.index, text, k.logprobs)
				if got.Body.String() != old.Body.String() {
					t.Fatalf("%s %q at %v:\n got %q\nwant %q", k.typ, text, at, got.Body.String(), old.Body.String())
				}
				if ne.seq != oe.seq {
					t.Fatalf("%s: sequence %d after, want %d", k.typ, ne.seq, oe.seq)
				}
				n++
			}
		}
	}
	if n < 150 {
		t.Fatalf("only %d cases", n)
	}
}

// TestResponsesDeltaOfWaitsWithAHeldMessage: while a message's done waits
// for its phase, a delta waits behind it and goes after it, in order, as
// the map did.
func TestResponsesDeltaOfWaitsWithAHeldMessage(t *testing.T) {
	run := func(hand bool) string {
		rec := httptest.NewRecorder()
		e := &responsesEncoder{w: &sseWriter{w: rec, f: rec}, item: 2, itemID: "rs_1", seq: 5}
		e.heldMsg = map[string]any{"id": "msg_1", "type": "message"}
		e.held = []heldEvent{{"response.output_item.done", map[string]any{"output_index": 1, "item": e.heldMsg}}}
		if hand {
			e.deltaOf("response.reasoning_summary_text.delta", "summary_index", "a <b>", false)
		} else {
			e.send("response.reasoning_summary_text.delta", map[string]any{"item_id": e.itemID, "output_index": e.item, "summary_index": 0, "delta": "a <b>"})
		}
		if rec.Body.Len() != 0 {
			t.Fatalf("written while a message waits: %q", rec.Body.String())
		}
		e.release("final_answer")
		return rec.Body.String()
	}
	got, want := run(true), run(false)
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	if !strings.Contains(got, `"phase":"final_answer"`) || strings.Index(got, "output_item.done") > strings.Index(got, "summary_text.delta") {
		t.Fatalf("the message's done doesn't go first: %q", got)
	}
}

// TestResponsesEncoderDeltasCostNothing: a translated reply's text,
// reasoning and arguments pieces, after an item's first, cost no
// allocation: each was a map of five or six fields and a Marshal of it.
func TestResponsesEncoderDeltasCostNothing(t *testing.T) {
	if raceOn {
		t.Skip("allocations differ under -race")
	}
	rec := httptest.NewRecorder()
	e := &responsesEncoder{w: &sseWriter{w: rec, f: rec}, model: "m1"}
	e.event(Event{Kind: KStart})
	e.event(Event{Kind: KThink, Text: "warm"})
	e.event(Event{Kind: KThink, Text: "up"})
	think := Event{Kind: KThink, Text: "thinking it over"}
	if got := testenv.AllocsPerRun(200, func() { rec.Body.Reset(); e.event(think) }); got != 0 {
		t.Fatalf("a reasoning piece allocates %v times, want 0", got)
	}
	e.event(Event{Kind: KToolStart, ID: "call_1", Name: "Read"})
	e.event(Event{Kind: KToolArgs, Text: `{"pa`})
	args := Event{Kind: KToolArgs, Text: `th":"/a"`}
	if got := testenv.AllocsPerRun(200, func() { rec.Body.Reset(); e.event(args) }); got != 0 {
		t.Fatalf("an arguments piece allocates %v times, want 0", got)
	}
	e.event(Event{Kind: KText, Text: "warm"})
	e.event(Event{Kind: KText, Text: "up"})
	if e.heldMsg != nil {
		t.Fatal("a message is held while its own text streams")
	}
	text := Event{Kind: KText, Text: "a piece of <text> \"quoted\"\n"}
	if got := testenv.AllocsPerRun(200, func() { rec.Body.Reset(); e.event(text) }); got != 0 {
		t.Fatalf("a text piece allocates %v times, want 0", got)
	}
}

// TestResponsesEncoderStreamAsMarshalled: every event of a whole
// translated reply, text, reasoning before and after a held message, a
// call's arguments, is what json.Marshal writes for its fields, named for
// its type, numbered one after another.
func TestResponsesEncoderStreamAsMarshalled(t *testing.T) {
	rec := httptest.NewRecorder()
	e := &responsesEncoder{w: &sseWriter{w: rec, f: rec}, model: "m1"}
	for _, ev := range []Event{{Kind: KStart, MsgID: "chatcmpl-1"},
		{Kind: KThink, Text: "first <thought>"}, {Kind: KThink, Text: " more \u2028"},
		{Kind: KText, Text: "Hello "}, {Kind: KText, Text: "\"world\" & co"},
		{Kind: KThinkStart}, {Kind: KThink, Text: "after the text"}, {Kind: KThink, Text: " bad \xff"},
		{Kind: KText, Text: "second message"},
		{Kind: KToolStart, ID: "call_1", Name: "Read"}, {Kind: KToolArgs, Text: `{"path":`}, {Kind: KToolArgs, Text: `"/a<b>"}`},
		{Kind: KStop, Stop: "tool"}} {
		e.event(ev)
	}
	e.finish()
	sc := bufio.NewScanner(strings.NewReader(rec.Body.String()))
	sc.Buffer(nil, 1<<20)
	name, seq, deltas := "", 0, 0
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data := strings.TrimPrefix(line, "data: ")
			var m map[string]any
			if err := json.Unmarshal([]byte(data), &m); err != nil {
				t.Fatalf("%s: %v: %s", name, err, data)
			}
			again, _ := json.Marshal(m)
			// Marshal writes a byte that isn't UTF-8 as \ufffd, and the
			// U+FFFD it decodes to as itself
			if string(again) != strings.ReplaceAll(data, `\ufffd`, "\ufffd") {
				t.Fatalf("%s isn't as marshalled:\n got %s\nwant %s", name, data, again)
			}
			if m["type"] != name {
				t.Fatalf("event %s carries type %v", name, m["type"])
			}
			if m["sequence_number"] != float64(seq) {
				t.Fatalf("%s numbered %v, want %d", name, m["sequence_number"], seq)
			}
			seq++
			if strings.HasSuffix(name, ".delta") {
				deltas++
			}
		}
	}
	if deltas != 9 {
		t.Fatalf("%d deltas, want 9:\n%s", deltas, rec.Body.String())
	}
	for _, want := range []string{`"delta":" bad \ufffd"`, `"delta":" more \u2028"`, `"delta":"\"/a\u003cb\u003e\"}"`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("no %s in\n%s", want, rec.Body.String())
		}
	}
}
