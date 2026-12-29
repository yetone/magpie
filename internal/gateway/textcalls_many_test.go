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

// A call written out in a text may name a tool with something after it,
// Write.path for Write (calledAs), which asks whether a tool of that kind
// of name is offered. Each such call looked through every tool's name, and
// a reply that made calls itself had the tools' names copied at each one,
// so the time was in line with the calls and the tools multiplied.
func TestWrittenCallsOfManyTools(t *testing.T) {
	const call = `<invoke name="read.p"><parameter name="result">x</parameter></invoke>`
	tools := []Tool{{Name: "read"}}
	for i := range 40_000 {
		tools = append(tools, Tool{Name: fmt.Sprintf("tool_%d.x", i)})
	}
	t.Run("history", func(t *testing.T) {
		msgs := make([]Message, 40_000)
		for i := range msgs {
			msgs[i] = Message{Role: "assistant", Parts: []Part{{Kind: Text, Text: call + "x"}}}
		}
		inOneGo(t, "a history of written-out calls", func() {
			got := dropPseudoCalls(msgs, tools)
			if len(got) != len(msgs) || got[len(got)-1].Parts[0].Text != "x" {
				t.Errorf("%d messages, the last %+v", len(got), got[len(got)-1])
			}
		})
	})
	t.Run("reply", func(t *testing.T) {
		names, reply := textCallNames(tools), strings.Repeat(call, 40_000)
		inOneGo(t, "a reply of written-out calls", func() {
			if calls, _, ok := parseTextCalls(reply, names); !ok || len(calls) != 40_000 || calls[0].Name != "read" {
				t.Errorf("%d calls, ok %v", len(calls), ok)
			}
		})
	})
	// each call the reply makes itself comes after the text of one
	echoes := func(t *testing.T, what string, n int, see *textCallSee, tool func(i int) string) {
		inOneGo(t, what, func() {
			see := *see
			made, said := 0, ""
			see.see = func(ev Event) {
				switch ev.Kind {
				case KToolStart:
					made++
				case KText:
					said += ev.Text
				}
			}
			see.event(Event{Kind: KToolStart, Name: "read"})
			for i := range n {
				see.event(Event{Kind: KText, Text: call})
				see.event(Event{Kind: KToolStart, Name: tool(i)})
			}
			see.event(Event{Kind: KStop})
			if made != n+1 || said != "" {
				t.Errorf("%d calls, and %d bytes of text", made, len(said))
			}
		})
	}
	t.Run("calls beside their text", func(t *testing.T) {
		echoes(t, "a reply that says each call it makes", 20_000, &textCallSee{names: textCallNames(tools)},
			func(int) string { return "read" })
	})
	t.Run("renamed tools", func(t *testing.T) {
		echoes(t, "the same with a tool renamed", 10_000, &textCallSee{names: textCallNames(tools), aliases: map[string]string{"Read": "read"}},
			func(int) string { return "read" })
	})
	t.Run("no tools offered", func(t *testing.T) {
		echoes(t, "calls of tools never offered", 40_000, &textCallSee{},
			func(i int) string { return fmt.Sprintf("tool_%d", i) })
	})
}

// A renamed tool's call, written with the name it had, is the call the
// reply made with the new one, and goes.
func TestEchoOfRenamedTool(t *testing.T) {
	var said string
	see := &textCallSee{names: map[string]bool{"shell": true, "read": true}, aliases: map[string]string{"bash": "shell"},
		see: func(ev Event) { said += ev.Text }}
	const bash = `<invoke name="bash"><parameter name="p">x</parameter></invoke>`
	const read = `<invoke name="read"><parameter name="p">x</parameter></invoke>`
	for _, ev := range []Event{
		{Kind: KToolStart, Name: "shell"},
		{Kind: KText, Text: bash}, {Kind: KToolStart, Name: "shell"},
		{Kind: KText, Text: read}, {Kind: KToolStart, Name: "shell"},
		{Kind: KStop},
	} {
		see.event(ev)
	}
	if said != read {
		t.Fatalf("the text is %q, want %q: read was never called", said, read)
	}
}
