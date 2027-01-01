package gateway

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// TestAnthropicDeltaOfAsMarshalled: a text, thinking, signature or
// arguments delta written by hand is the bytes delta marshals for it,
// whatever the text holds and at any index.
func TestAnthropicDeltaOfAsMarshalled(t *testing.T) {
	texts := []string{"", "a", "word and more ", "line\nnext\r\n\ttab", `say "hi" \ back`, "<b>&amp;</b>",
		"\x00\x01\x08\x0c\x1f\x7f", "bad \xff\xfe utf-8 \xe2\x82", "sep \u2028 \u2029 end", "中文 émoji 🙂",
		`{"path":"/a<b>","n":1}`, strings.Repeat("x", 5000)}
	kinds := [][2]string{{"text", "text_delta"}, {"thinking", "thinking_delta"},
		{"signature", "signature_delta"}, {"partial_json", "input_json_delta"}}
	n := 0
	for _, text := range texts {
		for _, k := range kinds {
			for _, index := range []int{0, 1, 9, 10, 123456} {
				old := httptest.NewRecorder()
				oe := &anthropicEncoder{w: &sseWriter{w: old, f: old}, index: index}
				oe.delta(map[string]any{"type": k[1], k[0]: text})
				got := httptest.NewRecorder()
				ne := &anthropicEncoder{w: &sseWriter{w: got, f: got}, index: index}
				// twice through one encoder: the kept buffer holds nothing
				// of the delta before
				ne.deltaOf(k[0], k[1], strings.Repeat("y", 7000))
				got.Body.Reset()
				ne.deltaOf(k[0], k[1], text)
				if got.Body.String() != old.Body.String() {
					t.Fatalf("%s %q at %d:\n got %q\nwant %q", k[1], text, index, got.Body.String(), old.Body.String())
				}
				n++
			}
		}
	}
	if n < 200 {
		t.Fatalf("only %d cases", n)
	}
}

// TestAnthropicEncoderDeltasCostNothing: a translated reply's text,
// thinking and arguments pieces, after the first of each block, cost no
// allocation: each made a block map it threw away, two delta maps and a
// Marshal of them (~25 allocations a piece).
func TestAnthropicEncoderDeltasCostNothing(t *testing.T) {
	if raceOn {
		t.Skip("allocations differ under -race")
	}
	rec := httptest.NewRecorder()
	e := &anthropicEncoder{w: &sseWriter{w: rec, f: rec}, model: "m1", started: true}
	for _, ev := range []Event{{Kind: KText, Text: "warm"}, {Kind: KText, Text: "up"}} {
		e.event(ev)
	}
	text := Event{Kind: KText, Text: "a piece of <text> \"quoted\"\n"}
	if got := testenv.AllocsPerRun(200, func() { rec.Body.Reset(); e.event(text) }); got != 0 {
		t.Fatalf("a text piece allocates %v times, want 0", got)
	}
	e.event(Event{Kind: KThinkStart})
	e.event(Event{Kind: KThink, Text: "warm"})
	think := Event{Kind: KThink, Text: "thinking it over"}
	if got := testenv.AllocsPerRun(200, func() { rec.Body.Reset(); e.event(think) }); got != 0 {
		t.Fatalf("a thinking piece allocates %v times, want 0", got)
	}
	e.event(Event{Kind: KToolStart, ID: "toolu_1", Name: "Read"})
	e.event(Event{Kind: KToolArgs, Text: `{"pa`})
	args := Event{Kind: KToolArgs, Text: `th":"/a"`}
	if got := testenv.AllocsPerRun(200, func() { rec.Body.Reset(); e.event(args) }); got != 0 {
		t.Fatalf("an arguments piece allocates %v times, want 0", got)
	}
}

// TestAnthropicEncoderStreamUnchanged: a whole translated reply, text,
// thinking with and without the vendor's count, a signature, a tool's
// arguments and text after a search, is the stream the maps wrote.
func TestAnthropicEncoderStreamUnchanged(t *testing.T) {
	est := 42
	evs := []Event{
		{Kind: KStart, MsgID: "msg_1", Model: "m<1>"},
		{Kind: KThinkStart}, {Kind: KThink, Text: "let me <think>"}, {Kind: KThink, Estimated: &est},
		{Kind: KThink, Text: " more", Estimated: &est}, {Kind: KSig, Text: "sig=="},
		{Kind: KText, Text: "Hello "}, {Kind: KText, Text: "\"world\"\n"},
		{Kind: KToolStart, ID: "toolu_1", Name: "Read"}, {Kind: KToolArgs, Text: `{"path":`},
		{Kind: KToolArgs, Text: `"/a&b"}`},
		{Kind: KToolStart, ID: "toolu_2", Name: "Ls"},
		{Kind: KText, Text: "done \u2028"},
	}
	rec := httptest.NewRecorder()
	e := &anthropicEncoder{w: &sseWriter{w: rec, f: rec}, model: "m"}
	for _, ev := range evs {
		e.event(ev)
	}
	got := rec.Body.String()
	for _, want := range []string{
		`data: {"delta":{"thinking":"let me \u003cthink\u003e","type":"thinking_delta"},"index":0,"type":"content_block_delta"}`,
		`data: {"delta":{"estimated_tokens":42,"thinking":"","type":"thinking_delta"},"index":0,"type":"content_block_delta"}`,
		`data: {"delta":{"estimated_tokens":42,"thinking":" more","type":"thinking_delta"},"index":0,"type":"content_block_delta"}`,
		`data: {"delta":{"signature":"sig==","type":"signature_delta"},"index":0,"type":"content_block_delta"}`,
		`data: {"delta":{"text":"Hello ","type":"text_delta"},"index":1,"type":"content_block_delta"}`,
		`data: {"delta":{"text":"\"world\"\n","type":"text_delta"},"index":1,"type":"content_block_delta"}`,
		`data: {"delta":{"partial_json":"{\"path\":","type":"input_json_delta"},"index":2,"type":"content_block_delta"}`,
		`data: {"delta":{"partial_json":"\"/a\u0026b\"}","type":"input_json_delta"},"index":2,"type":"content_block_delta"}`,
		`data: {"delta":{"partial_json":"{}","type":"input_json_delta"},"index":3,"type":"content_block_delta"}`,
		`data: {"delta":{"text":"done \u2028","type":"text_delta"},"index":4,"type":"content_block_delta"}`,
	} {
		if !strings.Contains(got, "event: content_block_delta\n"+want+"\n\n") {
			t.Fatalf("stream lacks %s:\n%s", want, got)
		}
	}
	if c := strings.Count(got, "event: content_block_start\n"); c != 5 {
		t.Fatalf("%d blocks opened, want 5:\n%s", c, got)
	}
}
