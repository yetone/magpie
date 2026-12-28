package gateway

import (
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

// manyResults is an assistant's n calls and their results, the last call's
// first.
func manyResults(n int, result func(i int) ollamaMessage) []ollamaMessage {
	calls := make([]ollamaToolCall, n)
	for i := range calls {
		calls[i].ID = fmt.Sprintf("call-%08d", i)
		calls[i].Function.Name = fmt.Sprintf("tool-%08d", i)
	}
	in := []ollamaMessage{{Role: "assistant", ToolCalls: calls}}
	for i := n - 1; i >= 0; i-- {
		in = append(in, result(i))
	}
	return in
}

// Each result was looked for among all the calls still open, and the calls
// after it moved one place down.
func TestOllamaResultsInAnyOrder(t *testing.T) {
	n := 150_000
	if raceOn {
		n = 15_000
	}
	for what, result := range map[string]func(i int) ollamaMessage{
		"by id":   func(i int) ollamaMessage { return ollamaMessage{Role: "tool", ToolCallID: fmt.Sprintf("call-%08d", i)} },
		"by name": func(i int) ollamaMessage { return ollamaMessage{Role: "tool", ToolName: fmt.Sprintf("tool-%08d", i)} },
	} {
		in := manyResults(n, result)
		var out []map[string]any
		var err error
		inOneGo(t, fmt.Sprintf("%d results %s", n, what), func() { out, err = ollamaMessages(in) })
		if err != nil || len(out) != n+1 {
			t.Fatalf("%s: %d messages, %v", what, len(out), err)
		}
		for i, m := range out[1:] {
			if want := fmt.Sprintf("call-%08d", n-1-i); m["tool_call_id"] != want {
				t.Fatalf("%s: result %d is for %v, want %s", what, i, m["tool_call_id"], want)
			}
		}
	}
}

// Whatever the calls and results are named, a result goes to the call it
// went to when they were looked through one by one.
func TestOllamaResultsFindTheSameCall(t *testing.T) {
	type call struct{ id, name string }
	rnd := rand.New(rand.NewSource(1))
	word := func(p string) string {
		if rnd.Intn(3) == 0 {
			return ""
		}
		return fmt.Sprint(p, rnd.Intn(12))
	}
	for round := range 3000 {
		n := rnd.Intn(40)
		msg := ollamaMessage{Role: "assistant", ToolCalls: make([]ollamaToolCall, n)}
		var open []call
		for j := range msg.ToolCalls {
			c := &msg.ToolCalls[j]
			c.ID, c.Function.Name = word("i"), word("n")
			open = append(open, call{c.ID, c.Function.Name})
			if c.ID == "" {
				open[j].id = fmt.Sprintf("call_0_%d", j)
			}
		}
		in := []ollamaMessage{msg}
		var want []string
		for range rnd.Intn(n + 2) {
			m := ollamaMessage{Role: "tool", ToolCallID: word("i"), ToolName: word("n")}
			id, pick := m.ToolCallID, -1
			for j, c := range open {
				if id != "" && c.id == id || id == "" && m.ToolName != "" && c.name == m.ToolName {
					pick = j
					break
				}
			}
			if pick < 0 && id == "" && len(open) > 0 {
				pick = 0
			}
			if pick >= 0 {
				id = open[pick].id
				open = append(open[:pick], open[pick+1:]...)
			}
			if id == "" {
				break // refused: see below
			}
			in, want = append(in, m), append(want, id)
		}
		out, err := ollamaMessages(in)
		if err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		var got []string
		for _, m := range out[1:] {
			got = append(got, m["tool_call_id"].(string))
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("round %d: results went to %q, want %q", round, got, want)
		}
	}
	if _, err := ollamaMessages([]ollamaMessage{{Role: "tool", ToolName: "n1"}}); err == nil || !strings.Contains(err.Error(), "no tool call before it") {
		t.Errorf("a result with no call: %v", err)
	}
}
