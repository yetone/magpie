package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

// TestToolItemsReadOncePerTry: a relayed Responses request's input is
// read once for joinToolRuns, orphanedToolOutputs and pairToolItems
// together when none of them has anything to change, and again only
// after one has written a new body.
func TestToolItemsReadOncePerTry(t *testing.T) {
	reads := 0
	was := toolItemsRead
	toolItemsRead = func(body []byte) *toolItems { reads++; return was(body) }
	t.Cleanup(func() { toolItemsRead = was })

	var items []string
	for i := 0; i < 50; i++ {
		items = append(items,
			fmt.Sprintf(`{"type":"function_call","call_id":"c%d","name":"ls","arguments":"{}"}`, i),
			fmt.Sprintf(`{"type":"function_call_output","call_id":"c%d","output":"%s"}`, i, strings.Repeat("x", 200)))
	}
	body := []byte(`{"model":"m","input":[` + strings.Join(items, ",") + `]}`)
	for _, mode := range [][2]bool{{true, true}, {true, false}, {false, false}} {
		reads = 0
		if got := mendToolItems(body, mode[0], mode[1]); !bytes.Equal(got, body) {
			t.Fatalf("mode %v: an answered conversation changed:\n%s", mode, got)
		}
		if reads != 1 {
			t.Errorf("mode %v: input read %d times, want 1", mode, reads)
		}
	}

	// a call nothing answers: pairToolItems writes a new body, which
	// nothing after it reads again
	lone := []byte(`{"model":"m","input":[{"type":"function_call","call_id":"z","name":"ls","arguments":"{}"}]}`)
	reads = 0
	if got := mendToolItems(lone, true, true); bytes.Equal(got, lone) || !bytes.Contains(got, []byte(`"function_call_output"`)) {
		t.Fatalf("the lone call got no result: %s", got)
	}
	if reads != 1 {
		t.Errorf("lone call: input read %d times, want 1", reads)
	}

	// an output with no call: orphanedToolOutputs writes a new body, and
	// pairToolItems reads that one
	orphan := []byte(`{"model":"m","input":[{"type":"function_call","call_id":"a","name":"ls","arguments":"{}"},{"type":"function_call_output","call_id":"a","output":"ok"},{"type":"function_call_output","output":"note"}]}`)
	reads = 0
	got := mendToolItems(orphan, true, true)
	if !bytes.Contains(got, []byte(`"role":"user"`)) {
		t.Fatalf("the orphaned output stayed: %s", got)
	}
	if reads != 2 {
		t.Errorf("orphaned output: input read %d times, want 2 (before and after the rewrite)", reads)
	}
}

// builtItems is a made-up input of n items as buildResponses makes them,
// its calls and results in any order: ids used twice, results with no
// call or ahead of it, calls left open, items inside a run, and now and
// then an item it doesn't make.
func builtItems(r *rand.Rand, n int) []any {
	id := func() string {
		if r.IntN(40) == 0 {
			return ""
		}
		return fmt.Sprintf("c%d", r.IntN(4))
	}
	// as buildResponses makes them, and as the map of the same fields
	item := func(it respItem) any {
		if r.IntN(4) == 0 {
			return it.asMap()
		}
		return &it
	}
	var input []any
	var due []string // calls to answer soon, so that many inputs are whole
	for len(input) < n {
		switch k := r.IntN(24); {
		case len(due) > 0 && k < 18:
			input = append(input, item(respItem{kind: respOutput, callID: due[0], text: "ok"}))
			due = due[1:]
		case k < 6:
			c := id()
			input = append(input, item(respItem{kind: respCall, callID: c, name: "ls", text: "{}"}))
			if r.IntN(20) > 0 {
				due = append(due, c)
			}
		case k < 7:
			input = append(input, item(respItem{kind: respOutput, callID: id(), text: "late"}))
		case k < 13:
			input = append(input, item(respItem{kind: respMessage, name: []string{"user", "assistant", "developer"}[r.IntN(3)],
				parts: []respPart{{typ: "input_text", text: `a "function_call" in words`}}}))
		case k < 16:
			input = append(input, map[string]any{"type": "reasoning", "summary": []any{}})
		case k < 20:
			input = append(input, json.RawMessage(`{"type":"reasoning","id":"rs_1","summary":[],"encrypted_content":"abc"}`))
		case k < 21:
			input = append(input, map[string]any{"type": "additional_tools", "role": "developer", "tools": []any{}})
		case r.IntN(12) > 0:
		case k < 22:
			input = append(input, map[string]any{"type": "function_call_output", "output": "a notice", "id": "n1"})
		case k < 23:
			input = append(input, json.RawMessage(`{"type":"function_call","call_id":"c1","name":"ls","arguments":"{}"}`))
		default:
			input = append(input, map[string]any{"type": "custom_tool_call", "call_id": id(), "name": "sh", "input": "ls"})
		}
	}
	for _, c := range due {
		input = append(input, item(respItem{kind: respOutput, callID: c, text: "ok"}))
	}
	return input
}

// TestToolsSettledIsLeftAsWritten: an input toolsSettled lets pass is one
// mendToolItems gives back byte for byte.
func TestToolsSettledIsLeftAsWritten(t *testing.T) {
	// what isn't known isn't vouched for
	for _, item := range []any{
		json.RawMessage(`{"type":"message","role":"user","content":[]}`), json.RawMessage(`{"type":"function_call","name":"ls"}`),
		json.RawMessage(`{"summary":[]}`), json.RawMessage(`7`), map[string]any{"type": "web_search_call"}, "text", nil,
		&respItem{kind: respOutput, text: "ok"}, &respItem{kind: respCall, name: "ls", text: "{}"},
	} {
		if toolsSettled([]any{item}) {
			t.Errorf("%s is said to be settled", item)
		}
	}
	r := rand.New(rand.NewPCG(7, 11))
	settled, mended := 0, 0
	for range 30000 {
		input := builtItems(r, 1+r.IntN(9))
		body, err := json.Marshal(map[string]any{"model": "m", "input": input})
		if err != nil {
			t.Fatal(err)
		}
		got := mendToolItems(body, true, false)
		same := bytes.Equal(got, body)
		if !same {
			mended++
		}
		if !toolsSettled(input) {
			continue
		}
		settled++
		if !same {
			t.Fatalf("taken as settled, and mended:\n%s\n%s", body, got)
		}
	}
	if settled < 15000 || mended < 3000 {
		t.Fatalf("%d settled and %d mended of 30000: too few of one to say anything", settled, mended)
	}
}

// TestBuiltConversationNotReadBack: the body buildResponses writes for a
// conversation whose calls are all answered isn't read again to find
// nothing to mend, and one with a call left open, or a message inside a
// run, still is, and mended.
func TestBuiltConversationNotReadBack(t *testing.T) {
	reads := 0
	was := toolItemsRead
	toolItemsRead = func(body []byte) *toolItems { reads++; return was(body) }
	t.Cleanup(func() { toolItemsRead = was })

	call := func(id string) Part {
		return Part{Kind: ToolCall, ID: id, Name: "ls", Args: json.RawMessage(`{}`)}
	}
	result := func(id string) Part { return Part{Kind: ToolResult, CallID: id, Text: "said " + id} }
	talk := func() []Message {
		var msgs []Message
		for i := range 20 {
			a, b := fmt.Sprintf("a%d", i), fmt.Sprintf("b%d", i)
			msgs = append(msgs,
				Message{Role: "user", Parts: []Part{{Kind: Text, Text: "go on"}}},
				Message{Role: "assistant", Parts: []Part{{Kind: Text, Text: "looking"}, call(a), call(b)}},
				Message{Role: "user", Parts: []Part{result(b), result(a)}},
				Message{Role: "assistant", Parts: []Part{{Kind: Text, Text: "done"}}})
		}
		return msgs
	}
	build := func(msgs []Message) []byte {
		reads = 0
		return buildResponses(&Request{Messages: msgs}, "m", "api.example.com", false)
	}

	if body := build(talk()); reads != 0 {
		t.Errorf("a settled conversation's body was read back %d times", reads)
	} else if n := bytes.Count(body, []byte(`"function_call_output"`)); n != 40 {
		t.Errorf("%d results in the body, want 40", n)
	}

	open := append(talk(), Message{Role: "assistant", Parts: []Part{call("z")}},
		Message{Role: "user", Parts: []Part{{Kind: Text, Text: "never mind"}}})
	if body := build(open); reads == 0 {
		t.Error("a call left open wasn't looked for")
	} else if n := bytes.Count(body, []byte(`"function_call_output"`)); n != 41 {
		t.Errorf("%d results in the body, want 41, the open call's with them", n)
	}

	inside := append(talk(), Message{Role: "assistant", Parts: []Part{call("y"), call("z")}},
		Message{Role: "user", Parts: []Part{result("y"), {Kind: Text, Text: "a note"}, result("z")}})
	if body := build(inside); reads == 0 {
		t.Error("a message inside a run wasn't looked for")
	} else if note, last := bytes.Index(body, []byte("a note")), bytes.Index(body, []byte("said z")); note < last {
		t.Errorf("the note stayed inside the run: %s", body[len(body)-600:])
	}
}

func BenchmarkToolsSettled(b *testing.B) {
	var input []any
	for i := range 1000 {
		c := fmt.Sprintf("call_%d", i)
		input = append(input,
			map[string]any{"type": "message", "role": "assistant", "content": []map[string]any{{"type": "output_text", "text": "looking"}}},
			map[string]any{"type": "function_call", "call_id": c, "name": "ls", "arguments": "{}"},
			map[string]any{"type": "function_call_output", "call_id": c, "output": strings.Repeat("x", 1000)})
	}
	body, _ := json.Marshal(map[string]any{"model": "m", "input": input})
	b.Run("items", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			toolsSettled(input)
		}
	})
	b.Run("body", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			mendToolItems(body, true, false)
		}
	})
}
