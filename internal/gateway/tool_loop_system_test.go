package gateway

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// Claude Desktop puts this in a system message after each tool result,
// not in the request's top-level system prompt.
const claudeToolStyle = "Concise output style is active. Be concise: lead with the result, skip preamble and narration, keep only what the user needs."

func toolNotesGateway(t *testing.T, v *countingVendor) string {
	t.Helper()
	fresh(t)
	vendor := httptest.NewServer(v)
	t.Cleanup(vendor.Close)
	if err := provider.Save(provider.Provider{ID: "wb", Name: "WorkBuddy", Key: "k", Chat: vendor.URL + "/v1", Models: []string{"deepseek-v4-pro"}}); err != nil {
		t.Fatal(err)
	}
	gw := httptest.NewServer(New().Front())
	t.Cleanup(gw.Close)
	return gw.URL
}

// toolNotes keeps the client's serialized A/U/system ordering. The
// command and result are synthetic; no real account or file is used.
func toolNotes(t *testing.T, body string, notes func(int) []map[string]any) string {
	t.Helper()
	var req map[string]any
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		t.Fatal(err)
	}
	var out []any
	turn := 0
	for _, raw := range req["messages"].([]any) {
		out = append(out, raw)
		msg := raw.(map[string]any)
		parts, ok := msg["content"].([]any)
		if msg["role"] != "user" || !ok || len(parts) == 0 || parts[0].(map[string]any)["type"] != "tool_result" {
			continue
		}
		for _, note := range notes(turn) {
			out = append(out, note)
		}
		turn++
	}
	req["messages"] = out
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestToolLoopWithClaudeSystemNotes(t *testing.T) {
	note := func(role, text string) map[string]any { return map[string]any{"role": role, "content": text} }
	style := func(int) []map[string]any { return []map[string]any{note("system", claudeToolStyle)} }
	for _, stream := range []bool{false, true} {
		for _, x := range []struct {
			name  string
			turns int
			turn  exchangeOfTurn
			notes func(int) []map[string]any
			tail  []string
			stop  bool
		}{
			{"style", toolLoopStops, codexRead, style, nil, true},
			{"style nudge", toolLoopRepeats, codexRead, style, nil, false},
			{"sixteen identical turns", 16, codexRead, style, nil, true},
			{"long history", 80, codexRead, style, nil, true},
			{"developer", toolLoopStops, codexRead, func(int) []map[string]any { return []map[string]any{note("developer", claudeToolStyle)} }, nil, true},
			{"several notes", toolLoopStops, codexRead, func(int) []map[string]any {
				return []map[string]any{note("system", claudeToolStyle), note("developer", "Use the existing plan."), note("system", "Today's date is 2026-11-13.")}
			}, nil, true},
			{"empty effort message", toolLoopStops, codexRead, func(int) []map[string]any {
				return []map[string]any{{"role": "system", "content": []any{}, "output_config": map[string]any{"effort": "high"}}}
			}, nil, true},
			{"empty string marker", toolLoopStops, codexRead, func(int) []map[string]any {
				return []map[string]any{note("system", "")}
			}, nil, true},
			{"text block note", toolLoopStops, codexRead, func(int) []map[string]any {
				return []map[string]any{{"role": "developer", "content": []any{map[string]any{"type": "text", "text": claudeToolStyle}}}}
			}, nil, true},
			{"seven turns", 7, codexRead, style, nil, false},
			{"progressing poll", 24, pollJob, style, nil, false},
			{"last result changed", toolLoopStops, func(i int) (string, string) {
				a, r := codexRead(i)
				if i == toolLoopStops-1 {
					r += "\nnew file content"
				}
				return a, r
			}, style, nil, false},
			{"last arguments changed", toolLoopStops, func(i int) (string, string) {
				a, r := codexRead(i)
				if i == toolLoopStops-1 {
					a = `{"cmd":"cat other.txt"}`
				}
				return a, r
			}, style, nil, false},
			{"changing system instruction", toolLoopStops, codexRead, func(i int) []map[string]any {
				return []map[string]any{note("system", fmt.Sprintf("Inspect item %d next.", i))}
			}, nil, false},
			{"new system instruction", toolLoopStops, codexRead, func(i int) []map[string]any {
				if i == toolLoopStops-1 {
					return []map[string]any{note("system", "Read once more to verify the new instruction.")}
				}
				return style(i)
			}, nil, false},
			{"new developer instruction", toolLoopStops, codexRead, func(i int) []map[string]any {
				if i == toolLoopStops-1 {
					return []map[string]any{note("developer", "Switch to the other file.")}
				}
				return []map[string]any{note("developer", claudeToolStyle)}
			}, nil, false},
			{"same text different role", toolLoopStops, codexRead, func(i int) []map[string]any {
				if i == toolLoopStops-1 {
					return []map[string]any{note("developer", claudeToolStyle)}
				}
				return style(i)
			}, nil, false},
			{"changed instruction after long prefix", toolLoopStops, codexRead, func(i int) []map[string]any {
				text := strings.Repeat("Keep the existing instruction. ", 1024)
				if i == toolLoopStops-1 {
					text += "Read the other file next."
				}
				return []map[string]any{note("system", text)}
			}, nil, false},
			{"user followup", toolLoopStops, codexRead, style, []string{`{"role":"user","content":"Read once more, then stop."}`}, false},
			{"assistant finished", toolLoopStops, codexRead, style, []string{`{"role":"assistant","content":"Finished checking."}`}, false},
			{"unknown note role", toolLoopStops, codexRead, func(int) []map[string]any { return []map[string]any{note("unknown", claudeToolStyle)} }, nil, false},
			{"unknown raw block", toolLoopStops, codexRead, func(i int) []map[string]any {
				instruction := "Keep reading the same file."
				if i == toolLoopStops-1 {
					instruction = "Read the other file next."
				}
				return []map[string]any{{"role": "system", "content": []any{map[string]any{"type": "client_instruction", "instruction": instruction}}}}
			}, nil, false},
			{"text and unknown raw block", toolLoopStops, codexRead, func(i int) []map[string]any {
				instruction := "Keep reading the same file."
				if i == toolLoopStops-1 {
					instruction = "Read the other file next."
				}
				return []map[string]any{{"role": "developer", "content": []any{
					map[string]any{"type": "text", "text": claudeToolStyle},
					map[string]any{"type": "client_instruction", "instruction": instruction},
				}}}
			}, nil, false},
		} {
			t.Run(fmt.Sprintf("%s/stream=%t", x.name, stream), func(t *testing.T) {
				v := &countingVendor{}
				gw := toolNotesGateway(t, v)
				body := toolNotes(t, toolTurns(provider.Anthropic, x.turns, x.turn, stream, x.tail...), x.notes)
				got := askAgent(t, gw+"/v1/messages", body)
				if stopped := strings.Contains(got, "This turn was stopped"); stopped != x.stop {
					t.Fatalf("stopped=%t, want %t: %s", stopped, x.stop, got)
				}
				wantCalls := int64(1)
				if x.stop {
					wantCalls = 0
				}
				if n := v.asked.Load(); n != wantCalls {
					t.Fatalf("vendor asked %d times, want %d", n, wantCalls)
				}
				if x.name == "style nudge" && !strings.Contains(*v.last.Load(), fmt.Sprintf(toolLoopNudge, toolLoopRepeats)) {
					t.Fatal("the repeated tool call was not nudged at the existing threshold")
				}
			})
		}
	}
}

// The scan may account for side notes, but must not rewrite the request
// or mutate the parsed messages the gateway subsequently sends upstream.
func TestToolLoopSystemNotesDoNotChangeMessages(t *testing.T) {
	body := toolNotes(t, toolTurns(provider.Anthropic, 8, codexRead, false), func(int) []map[string]any {
		return []map[string]any{{"role": "system", "content": claudeToolStyle}}
	})
	req, err := parse(provider.Anthropic, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	backing := make([][]Part, len(req.Messages))
	for i := range req.Messages {
		parts := req.Messages[i].Parts
		backing[i] = make([]Part, len(parts)+2)
		copy(backing[i], parts)
		for j := len(parts); j < len(backing[i]); j++ {
			backing[i][j] = Part{Kind: Text, Text: "unused capacity must remain unchanged"}
		}
		req.Messages[i].Parts = backing[i][:len(parts)]
	}
	snapshot := func() []byte {
		b, err := json.Marshal(struct {
			Messages []Message
			Backing  [][]Part
		}{req.Messages, backing})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	before := snapshot()
	if _, ok := toolLoopOf(req.Messages); !ok {
		t.Fatal("loop with system notes was not recognized")
	}
	after := snapshot()
	if string(before) != string(after) {
		t.Fatal("loop scan mutated the conversation")
	}
}

func TestToolLoopSystemNotesOptOut(t *testing.T) {
	v := &countingVendor{}
	gw := toolNotesGateway(t, v)
	if err := settings.Save(settings.Settings{NoLoopGuard: true}); err != nil {
		t.Fatal(err)
	}
	body := toolNotes(t, toolTurns(provider.Anthropic, 16, codexRead, false), func(int) []map[string]any {
		return []map[string]any{{"role": "system", "content": claudeToolStyle}}
	})
	got := askAgent(t, gw+"/v1/messages", body)
	if strings.Contains(got, "This turn was stopped") || v.asked.Load() != 1 || strings.Contains(*v.last.Load(), "This tool call has now been made") {
		t.Fatalf("tool-loop guard ran with Stop looping replies off: %s", got)
	}
}

func TestToolLoopSystemNotesNudgeKeepsRequest(t *testing.T) {
	const body = `{"model":"model","messages":[{"role":"user","content":[{"type":"tool_result","tool_use_id":"first","content":"earlier"}]},{"role":"assistant","content":[{"type":"tool_use","id":"last","name":"Read","input":{}}]},{"role":"user","content":[{"type":"tool_result","tool_use_id":"last","content":"latest"}]},{"role":"system","content":"same style","cache_control":{"type":"ephemeral"}},{"role":"developer","content":[{"type":"text","text":"same plan"}]}]}`
	const oldResult = `{"type":"tool_result","tool_use_id":"last","content":"latest"}`
	const newResult = `{"content":"latest\n\nNOTE","tool_use_id":"last","type":"tool_result"}`
	got, ok := nudged(provider.Anthropic, []byte(body), "NOTE")
	if !ok || string(got) != strings.Replace(body, oldResult, newResult, 1) {
		t.Fatalf("nudge changed more than the newest tool result: %s", got)
	}
}

func TestToolLoopChatNotesKeepUnknownBlocks(t *testing.T) {
	for _, role := range []string{"system", "developer"} {
		for _, stream := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/stream=%t", role, stream), func(t *testing.T) {
				var req map[string]any
				if err := json.Unmarshal([]byte(toolTurns(provider.Chat, toolLoopStops, codexRead, stream)), &req); err != nil {
					t.Fatal(err)
				}
				var out []any
				turn := 0
				for _, raw := range req["messages"].([]any) {
					out = append(out, raw)
					if raw.(map[string]any)["role"] != "tool" {
						continue
					}
					instruction := "Keep reading the same file."
					if turn == toolLoopStops-1 {
						instruction = "Read the other file next."
					}
					out = append(out, map[string]any{"role": role, "content": []any{
						map[string]any{"type": "text", "text": claudeToolStyle},
						map[string]any{"type": "client_instruction", "instruction": instruction},
					}})
					turn++
				}
				req["messages"] = out
				body, err := json.Marshal(req)
				if err != nil {
					t.Fatal(err)
				}
				v := &countingVendor{}
				gw := toolNotesGateway(t, v)
				got := askAgent(t, gw+"/v1/chat/completions", string(body))
				if strings.Contains(got, "This turn was stopped") || v.asked.Load() != 1 {
					t.Fatalf("unknown Chat note was counted as the same instruction: %s", got)
				}
			})
		}
	}
}

func TestToolLoopSystemNotesKeepWaitsAndChangedParallelResults(t *testing.T) {
	for _, x := range []struct {
		name    string
		read    bool
		changed bool
		stop    bool
	}{
		{"only waits", false, false, false},
		{"read and wait repeat together", true, false, true},
		{"one parallel result changes", true, true, false},
	} {
		t.Run(x.name, func(t *testing.T) {
			var msgs []Message
			for i := range 8 {
				id := fmt.Sprintf("wait_%d", i)
				calls := []Part{{Kind: ToolCall, ID: id, Name: "clock__sleep", Args: json.RawMessage(`{"duration_ms":1000}`)}}
				results := []Part{{Kind: ToolResult, CallID: id, Text: "elapsed 1000ms"}}
				if x.read {
					id = fmt.Sprintf("read_%d", i)
					calls = append(calls, Part{Kind: ToolCall, ID: id, Name: "Read", Args: json.RawMessage(`{"path":"sample.txt"}`)})
					text := "unchanged file"
					if x.changed && i == 7 {
						text = "new file contents"
					}
					// Results may arrive in a different order from the calls.
					results = append([]Part{{Kind: ToolResult, CallID: id, Text: text}}, results...)
				}
				msgs = append(msgs, Message{Role: "assistant", Parts: calls}, Message{Role: "user", Parts: results}, Message{Role: "system", Parts: []Part{{Kind: Text, Text: claudeToolStyle}}})
			}
			if _, stopped := toolLoopOf(msgs); stopped != x.stop {
				t.Fatalf("stopped=%t, want %t", stopped, x.stop)
			}
		})
	}
}

// A decoded non-text system payload keeps its conservative boundary.
func TestToolLoopSystemNotesKeepNonTextBoundary(t *testing.T) {
	body := toolNotes(t, toolTurns(provider.Anthropic, 8, codexRead, false), func(int) []map[string]any {
		return []map[string]any{{"role": "system", "content": []any{map[string]any{
			"type": "image", "source": map[string]any{"type": "base64", "media_type": "image/png", "data": "iVBO"},
		}}}}
	})
	req, err := parse(provider.Anthropic, []byte(body))
	if err != nil {
		t.Fatal(err)
	}
	parts := req.Messages[len(req.Messages)-1].Parts
	if len(parts) != 1 || parts[0].Kind != Image {
		t.Fatalf("non-text fixture was not preserved by the parser: %+v", parts)
	}
	if _, stopped := toolLoopOf(req.Messages); stopped {
		t.Fatal("non-text system content was ignored")
	}
}

// A Chat client's note after each tool round (a string, or text parts)
// is read as Anthropic's is: the same note each round is the same
// exchange, a changed one starts the count again.
func TestToolLoopWithChatSystemNotes(t *testing.T) {
	for _, x := range []struct {
		name  string
		turns int
		note  func(i int) any
		stop  bool
	}{
		{"string", toolLoopStops, func(int) any { return claudeToolStyle }, true},
		{"text parts", toolLoopStops, func(int) any { return []any{map[string]any{"type": "text", "text": claudeToolStyle}} }, true},
		{"nudge", toolLoopRepeats, func(int) any { return claudeToolStyle }, false},
		{"changed note", toolLoopStops, func(i int) any {
			if i == toolLoopStops-1 {
				return "Read the other file next."
			}
			return claudeToolStyle
		}, false},
	} {
		for _, role := range []string{"system", "developer"} {
			t.Run(x.name+"/"+role, func(t *testing.T) {
				var req map[string]any
				if err := json.Unmarshal([]byte(toolTurns(provider.Chat, x.turns, codexRead, false)), &req); err != nil {
					t.Fatal(err)
				}
				var out []any
				turn := 0
				for _, raw := range req["messages"].([]any) {
					out = append(out, raw)
					if raw.(map[string]any)["role"] == "tool" {
						out = append(out, map[string]any{"role": role, "content": x.note(turn)})
						turn++
					}
				}
				req["messages"] = out
				body, err := json.Marshal(req)
				if err != nil {
					t.Fatal(err)
				}
				v := &countingVendor{}
				gw := toolNotesGateway(t, v)
				got := askAgent(t, gw+"/v1/chat/completions", string(body))
				if stopped := strings.Contains(got, "This turn was stopped"); stopped != x.stop {
					t.Fatalf("stopped=%t, want %t: %s", stopped, x.stop, got)
				}
				if x.name == "nudge" && !strings.Contains(*v.last.Load(), fmt.Sprintf(toolLoopNudge, toolLoopRepeats)) {
					t.Fatal("the repeated tool call was not nudged")
				}
			})
		}
	}
}
