package gateway

import (
	"encoding/json"
	"strings"
	"testing"
)

// A call a Gemini model writes out in its reply's text was read again from
// its start with every piece that came, so one told a few bytes at a time
// cost the square of its length, and so did a text with the starts of many.
func TestWrittenOutCallIsReadOnce(t *testing.T) {
	chunk := func(s string) string {
		b, _ := json.Marshal(s)
		return `{"candidates":[{"content":{"parts":[{"text":` + string(b) + `}]}}]}`
	}
	const end = `{"candidates":[{"content":{"parts":[]},"finishReason":"STOP"}]}`
	for _, c := range []struct {
		what, start, piece, last string
		n                        int
		calls                    int
	}{
		{"a call of small pieces", callMarker + "write{text:", "ab", "}", 125_000, 1},
		{"a call quoted in small pieces", callMarker + "write{text:" + ctrl46, "ab", ctrl46 + "}", 125_000, 1},
		{"a call of small objects", callMarker + "write{", "a:{},", "b:1}", 50_000, 1},
		{"a call with a long name", callMarker, "ab", "{a:1}", 125_000, 1},
		{"calls begun and never ended", "", callMarker + "a{", "", 200_000, 0},
		{"calls begun in one text", "", strings.Repeat(callMarker+"a{", 100_000), "", 1, 0},
		{"calls in one another in one text", "", strings.Repeat(callMarker+"a{x ", 100_000) + strings.Repeat("}", 100_000), "", 1, 0},
	} {
		pieces, last := chunk(c.piece), chunk(c.last)
		inOneGo(t, c.what, func() {
			var col collector
			dec := (&codeAssistDecoder{}).decode
			dec(chunk(c.start), col.add)
			for range c.n {
				dec(pieces, col.add)
			}
			dec(last, col.add)
			dec(end, col.add)
			calls, said := 0, 0
			for _, p := range col.finish().Parts {
				switch p.Kind {
				case ToolCall:
					calls++
					said += len(p.Args)
				case Text:
					said += len(p.Text)
				}
			}
			if calls != c.calls || said < c.n*len(c.piece) && c.what != "a call with a long name" {
				t.Errorf("%s: %d calls, %d bytes said", c.what, calls, said)
			}
		})
	}
}
