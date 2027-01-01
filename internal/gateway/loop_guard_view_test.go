package gateway

import (
	"fmt"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// TestSseStrAsUnquoted: sseStr gives what unquoteJSON gives for every
// value, the plain strings it reads in place among them, and "" where
// unquoteJSON refuses.
func TestSseStrAsUnquoted(t *testing.T) {
	raws := []string{
		`""`, `"a"`, `"text_delta"`, `"Hello, world."`, `"中文，好。"`, `"emoji 😀"`,
		`"a\nb"`, `"\"q\""`, `"\\"`, `"\u00e9"`, `"\ud83d\ude00"`, `"é😀"`, `"\ud83d"`, `"tab\there"`, "\"raw\ttab\"", "\"raw\nline\"",
		`"\/"`, `"x\u0000y"`, "\"\xff\xfe\"", "\"ok\xc3\"", "\"\xed\xa0\x80\"",
		`"`, `"a`, `a"`, `''`, `123`, `true`, `null`, `{}`, `[]`, ``, `"a"b"`,
		`"` + strings.Repeat("loop ", 500) + `"`,
	}
	plain := 0
	for _, r := range raws {
		want, ok := unquoteJSON([]byte(r))
		if !ok {
			want = ""
		}
		if got := sseStr([]byte(r)); got != want {
			t.Errorf("sseStr(%q) = %q, unquoteJSON %q", r, got, want)
		}
		if ok && !strings.Contains(r, `\`) && want != "" && len(want) == len(r)-2 {
			plain++
		}
	}
	if plain < 6 {
		t.Fatalf("only %d plain strings: the in-place read is not tested", plain)
	}
}

// TestEventSaysReadsInPlace: what a reply's content events say is read
// with no allocation, in Anthropic's and Responses' events, when it has
// no escape (Chat's and Gemini's still gather pieces), and is what the
// event says.
func TestEventSaysReadsInPlace(t *testing.T) {
	cases := []struct {
		ev                string
		think, text, args string
	}{
		{`event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hello there."}}`, "", "Hello there.", ""},
		{`event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Let me think。"}}`, "Let me think。", "", ""},
		{`event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"path\":"}}`, "", "", `{"path":`},
		{`event: response.output_text.delta
data: {"type":"response.output_text.delta","item_id":"m1","output_index":0,"content_index":0,"delta":"words"}`, "", "words", ""},
		{`event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"1, 2, 3"}}`, "", "", "1, 2, 3"},
		{`event: response.reasoning_summary_text.delta
data: {"type":"response.reasoning_summary_text.delta","delta":"why"}`, "why", "", ""},
		{`event: response.function_call_arguments.delta
data: {"type":"response.function_call_arguments.delta","delta":"{\"a\""}`, "", "", `{"a"`},
	}
	for i, c := range cases {
		ev := []byte(c.ev + "\n\n")
		th, tx, args, _ := eventSays(ev)
		if th != c.think || tx != c.text || args != c.args {
			t.Errorf("case %d: %q %q %q, want %q %q %q", i, th, tx, args, c.think, c.text, c.args)
		}
		if strings.Contains(c.ev, `\"`) {
			continue // an escaped piece is unescaped into a copy
		}
		if n := testenv.AllocsPerRun(50, func() { eventSays(ev) }); n != 0 && !raceOn {
			t.Errorf("case %d: %.0f allocations an event, want 0", i, n)
		}
	}
}

// TestLoopGuardTripsOnViews: the guard still finds a loop when every
// piece it reads is a view of its own pending bytes, cut at every point
// of the stream, and a piece read is never changed by the next feed.
func TestLoopGuardTripsOnViews(t *testing.T) {
	var stream strings.Builder
	for i := 0; i < 600; i++ {
		fmt.Fprintf(&stream, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"Now I will write the file. \"}}\n\n")
	}
	b := []byte(stream.String())
	for _, step := range []int{1, 7, 64, 1000, len(b)} {
		var g loopGuard
		tripped := false
		for i := 0; i < len(b) && !tripped; i += step {
			end := min(i+step, len(b))
			_, tripped = g.feed(b[i:end])
		}
		if !tripped {
			t.Errorf("fed %d bytes at a time: the loop was not found", step)
		}
	}
}
