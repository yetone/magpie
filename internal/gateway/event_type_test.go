package gateway

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// TestEventTypeAsDecoded: eventType reads what decoding the event into a
// Type field reads, for every shape an event can take: the type in any
// case, said twice, escaped, not a string, null, missing, nested only,
// and data that is no object or no JSON at all.
func TestEventTypeAsDecoded(t *testing.T) {
	cases := []string{
		`{"type":"message_stop"}`, ` {"type" : "content_block_delta","index":0,"delta":{"type":"text_delta","text":"hi"}} `,
		`{"index":0,"type":"message_delta","delta":{"stop_reason":"end_turn"}}`,
		`{"Type":"message_stop"}`, `{"TYPE":"error"}`, `{"tYpE":"x"}`,
		`{"type":"a","type":"b"}`, `{"type":"a","Type":"b"}`, `{"type":"a","type":1}`, `{"type":1,"type":"a"}`,
		`{"type":null}`, `{"type":1}`, `{"type":true}`, `{"type":{"a":1}}`, `{"type":["x"]}`,
		`{"type":"esc"}`, `{"TYPE":"esc2"}`, `{"type":"esc3"}`, `{"ty\"pe":"no"}`,
		`{"type":"response.output_text.delta"}`, `{"type":"café"}`, `{"type":"中文"}`, `{"type":"a\nb"}`,
		`{"type":"bad \xff"}`, `{"type":""}`, `{}`, `{"delta":{"type":"text_delta"}}`, `{"types":"x"}`, `{"typ":"x"}`,
		`null`, `[]`, `["type"]`, `"type"`, `1`, ``, ` `, `[DONE]`, `{"type":"x"`, `{"type":"x"}}`, `{"type":"x"} x`,
		`{"type":"x",}`, `{type:"x"}`, "{\"type\":\"x\"}\n", `{"type"  :  "spaced"  }`,
		`{"type":"` + strings.Repeat("y", 40<<10) + `"}`,
	}
	for _, c := range cases {
		if got, want := eventType(c), eventTypeDecoded(c); got != want {
			t.Errorf("eventType(%.80q) = %q, decoded %q", c, got, want)
		}
	}
	if eventType(`{"Type":"message_stop"}`) != "message_stop" || eventType(`{"type":"a","type":"b"}`) != "b" {
		t.Fatal("the cases say nothing")
	}
}

// TestEventTypeAllocatesNothing: a plain event's type is read in place.
func TestEventTypeAllocatesNothing(t *testing.T) {
	ev := `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"word and more "}}`
	if n := testenv.AllocsPerRun(100, func() {
		if eventType(ev) != "content_block_delta" {
			t.Fatal("wrong type")
		}
	}); n != 0 && !raceOn {
		t.Errorf("%.0f allocations, want 0", n)
	}
}
