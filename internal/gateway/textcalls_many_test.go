package gateway

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// The object a <tool_call> opens is read with the raw newlines in its
// strings taken as escapes, and how much of the text it took is counted
// back from those. After many newlines the count stopped short: the text
// went on from past the call's end, and a call the text ended with was
// read past the text's own end, a panic.
func TestHermesCallOfManyLines(t *testing.T) {
	names := map[string]bool{"write": true, "read": true}
	for _, lines := range []int{0, 1, 2, 3, 10, 200, 1000, 5000} {
		body := strings.Repeat("a\n", lines) + strings.Repeat("\n\t\r", lines)
		one := `{"name":"write","arguments":{"text":"` + body + `"}}`
		for _, c := range []struct {
			name, text string
			calls      []string
		}{
			{"two calls", "<tool_call>" + one + "</tool_call>\n<tool_call>" + `{"name":"read","arguments":{"n":1}}` + "</tool_call>", []string{"write", "read"}},
			{"no close", "<tool_call>" + one, []string{"write"}},
			{"a brace too many", "<tool_call>" + one + "}</tool_call>", []string{"write"}},
			{"words after", "<tool_call>" + one + "</tool_call>\ndone", []string{"write"}},
		} {
			t.Run(fmt.Sprintf("%s, %d lines", c.name, lines), func(t *testing.T) {
				calls, rest, ok := parseTextCalls(c.text, names)
				if !ok || len(calls) != len(c.calls) {
					t.Fatalf("%d calls, ok %v, want %d", len(calls), ok, len(c.calls))
				}
				for i, n := range c.calls {
					if calls[i].Name != n {
						t.Fatalf("call %d is of %s, want %s", i, calls[i].Name, n)
					}
				}
				if rest != "" {
					t.Fatalf("%q was left as text", rest)
				}
				var a struct{ Text string }
				if err := json.Unmarshal(calls[0].Args, &a); err != nil || a.Text != body {
					t.Fatalf("the text has %d bytes (%v), want %d", len(a.Text), err, len(body))
				}
			})
		}
	}
}

// A call of the history whose name is in single quotes is read as one in
// double quotes is, its wrapper before it and words before it told apart.
func TestHistoryCallNames(t *testing.T) {
	names := map[string]bool{"read": true}
	const call = `<parameter name="p">1</parameter></invoke>`
	for _, c := range []struct {
		name, before, open string
		good               bool
	}{
		{"double quotes", "", `<invoke name="read">`, true},
		{"single quotes", "", `<invoke name='read'>`, true},
		{"a wrapper", "<function_calls>\n", `<invoke name="read">`, true},
		{"a long wrapper", "<function_calls>\n<function_calls>\n<function_calls>\n", `<invoke name="read">`, true},
		{"words before it", "<function_calls> so I read it: ", `<invoke name="read">`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := c.before + c.open + call
			got, n, good := historyCall(s+" and on", names)
			if good != c.good {
				t.Fatalf("good is %v, want %v", good, c.good)
			}
			if !good {
				return
			}
			if got.Name != "read" || string(got.Args) != `{"p":1}` && string(got.Args) != `{"p":"1"}` || n != len(s) {
				t.Fatalf("%s %s took %d bytes, want %d", got.Name, got.Args, n, len(s))
			}
		})
	}
}

// Reading the calls a reply wrote into its text takes work in line with
// its length, however many there are and whatever tags they leave out.
// Each of these replies is under 1.5 MB; read through again to its end at
// every call, each took 10 seconds or more.
func TestManyWrittenCallsAreReadOnce(t *testing.T) {
	const most = 5 * time.Second
	names := map[string]bool{"read": true}
	for _, c := range []struct {
		name, before, one string
		n, calls          int
		tail              bool
	}{
		{"Hermes calls", "", `<tool_call>{"name":"read","arguments":{"p":"x"}}</tool_call>` + "\n", 20_000, 20_000, false},
		{"openers alone", "", "<tool_call>", 60_000, 0, false},
		{"invokes", "", `<invoke name="read"><parameter name="p">x</parameter></invoke>` + "\n", 20_000, 20_000, false},
		{"invokes without a close", "", `<invoke name="read"><parameter name="p">x</parameter>` + "\n", 20_000, 20_000, false},
		{"parameters without a close", `<tool_call>{"name":"read"}` + "\n", "<parameter=p>x", 100_000, 1, false},
		{"parameters left over", "</atem:invoke>", `<atem:parameter name="p">x</atem:invoke>`, 30_000, 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if raceOn { // which slows these loops far more than ten times
				c.n, c.calls = c.n/10, (c.calls+9)/10
			}
			s := c.before + strings.Repeat(c.one, c.n)
			start := time.Now()
			calls, _, ok := parseTextCalls(s, names)
			if took := time.Since(start); took > most {
				t.Errorf("%d bytes took %v", len(s), took)
			}
			if !ok || len(calls) != c.calls {
				t.Errorf("%d calls, ok %v, want %d", len(calls), ok, c.calls)
			}
		})
	}
}

// A < and spaces without an end aren't held back as a mark still being
// written, nor read through again with every piece.
func TestMarkStillWrittenHasALimit(t *testing.T) {
	const n = 40_000
	said := 0
	see := &textCallSee{names: map[string]bool{"read": true}, see: func(ev Event) {
		if ev.Kind == KText {
			said += len(ev.Text)
		}
	}}
	made := madeBy(func() {
		see.event(Event{Kind: KText, Text: "a <"})
		for range n {
			see.event(Event{Kind: KText, Text: " "})
		}
	})
	if left := n + 3 - said; left > 2*markMost {
		t.Errorf("%d bytes held back", left)
	}
	if made > 256<<20 {
		t.Errorf("%d MB allocated for %d bytes of text", made>>20, n)
	}
	see.event(Event{Kind: KStop, Stop: "stop"})
	if said != n+3 {
		t.Errorf("%d bytes said, want %d", said, n+3)
	}
}
