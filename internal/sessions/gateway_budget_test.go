package sessions

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// #6541 (choco9527 on Discord): a system prompt and tool list over the 64
// KiB input budget left a turn's new question out of the recording. The
// question is kept first, the rest in request order after it.
func TestGatewayTurnKeepsItsQuestionFirst(t *testing.T) {
	gatewayHome(t)
	if err := SetGatewayRecording(true, false); err != nil {
		t.Fatal(err)
	}
	system := Part{Role: "system", Kind: "context", Name: "System prompt", Text: strings.Repeat("s", 23262)}
	tools := Part{Role: "system", Kind: "context", Name: "Tools", Text: strings.Repeat("t", 300000)}
	reminder := "<system-reminder>" + strings.Repeat("r", 120000) + "</system-reminder>"
	at := time.Now().UTC()
	turns := []GatewayTurn{
		{Agent: "dsh", Session: "s", Time: at, Input: []Part{system, tools,
			{Role: "user", Kind: "text", Text: "first question"}},
			Output: []Part{{Role: "assistant", Kind: "text", Text: "first answer"}}},
		{Agent: "dsh", Session: "s", Time: at.Add(time.Second), Input: []Part{system, tools,
			{Role: "user", Kind: "text", Text: "first question"},
			{Role: "assistant", Kind: "text", Text: "first answer"},
			{Role: "user", Kind: "text", Text: reminder},
			{Role: "user", Kind: "image", Text: "[image]"},
			{Role: "user", Kind: "text", Text: "second question"}},
			Output: []Part{{Role: "assistant", Kind: "text", Text: "second answer"}}},
	}
	for _, turn := range turns {
		if err := SaveGatewayTurn(turn); err != nil {
			t.Fatal(err)
		}
	}
	tr, err := GatewayTranscript("dsh", "s")
	if err != nil || !tr.Cut || tr.Captured != 2 {
		t.Fatalf("transcript: captured=%d cut=%v err=%v", tr.Captured, tr.Cut, err)
	}
	var said []string
	var reminderKept, systemKept int
	for _, p := range tr.Parts {
		switch {
		case p.Role == "user" && p.Kind == "text" && strings.HasPrefix(p.Text, "<system-reminder>"):
			reminderKept = len(p.Text)
		case p.Role == "user" && p.Kind == "text":
			said = append(said, p.Text)
		case p.Name == "System prompt":
			systemKept = len(p.Text)
		}
	}
	// each question once, in order: a later turn repeats no earlier one
	if strings.Join(said, "|") != "first question|second question" {
		t.Fatalf("recorded questions: %q", said)
	}
	// the reminder beside the question shares the budget; it can't take it all
	if reminderKept == 0 || reminderKept > 64<<10-200 {
		t.Fatalf("reminder kept %d bytes", reminderKept)
	}
	if systemKept == 0 {
		t.Fatal("what was left after the question no longer goes to the system prompt")
	}
	if got := GatewayTitle("dsh", "s"); got != "first question" {
		t.Fatalf("title: %q", got)
	}
	for _, q := range []string{"first question", "second question"} {
		if hit, ok, err := SearchGateway(t.Context(), "dsh", "s", NeedleOf(q)); err != nil || !ok || hit.Role != "user" {
			t.Fatalf("%q can't be found: hit=%+v ok=%v err=%v", q, hit, ok, err)
		}
	}
}

// The budget keeps parts in their order and gives the output none of the
// input's priority: a reply is kept from its start, as before.
func TestGatewayBoundOrderAndShares(t *testing.T) {
	parts := []Part{
		{Role: "system", Kind: "context", Name: "Tools", Text: strings.Repeat("t", 100000)},
		{Role: "user", Kind: "text", Text: strings.Repeat("a", 50000)},
		{Role: "user", Kind: "text", Text: strings.Repeat("b", 50000)},
		{Role: "user", Kind: "text", Text: "short"},
	}
	got, cut := gatewayBound(parts, true)
	if !cut || len(got) != 3 || got[0].Text[0] != 'a' || got[1].Text[0] != 'b' || got[2].Text != "short" {
		t.Fatalf("kept %d parts, cut=%v", len(got), cut)
	}
	if d := len(got[0].Text) - len(got[1].Text); d < -1 || d > 1 || got[0].Cut == 0 {
		t.Fatalf("the two long parts don't share evenly: %d and %d", len(got[0].Text), len(got[1].Text))
	}
	total := 0
	for _, p := range got {
		total += len(p.Text) + len(p.Name) + 128
	}
	if total > gatewayPartBudget {
		t.Fatalf("kept %d bytes, over the budget", total)
	}
	out, cut := gatewayBound(parts, false)
	if !cut || len(out) != 1 || out[0].Name != "Tools" || len(out[0].Text) != gatewayPartBudget {
		t.Fatalf("output budget changed: %d parts", len(out))
	}
	// a request carrying the turn on past a tool's result asks nothing new
	looping := append(slices.Clone(parts), Part{Role: "assistant", Kind: "tool_use", Name: "read", Text: "{}"}, Part{Role: "tool", Kind: "tool_result", Text: "ok"})
	if asked := gatewayAsked(looping); asked != nil {
		t.Fatalf("a tool's result reserved %v", asked)
	}
	// what is left after the question still goes to the context
	asked := "请检查蓝色方块 TEST_TURN_6541"
	ctx, _ := gatewayBound([]Part{{Role: "system", Kind: "context", Name: "System prompt", Text: strings.Repeat("A", 70<<10)}, {Role: "user", Kind: "text", Text: asked}}, true)
	if len(ctx) != 2 || ctx[1].Text != asked || len(ctx[0].Text) != gatewayPartBudget-(len(asked)+128) {
		t.Fatalf("context after the question: %d parts", len(ctx))
	}
	small, cut := gatewayBound(parts[3:], true)
	if cut || len(small) != 1 || small[0].Text != "short" {
		t.Fatalf("a turn under the budget is changed: %+v %v", small, cut)
	}
}
