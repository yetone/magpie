package gateway

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

// Zen's free tier answers 429 FreeUsageLimitError to a request offering
// tools by some other agents' names, Claude Code's ReportFindings beside
// ScheduleWakeup every time (opencode2api #161), and to some of their
// descriptions (#188). So a tool of the client's that isn't one of
// OpenCode's goes under a name made from a hash of its own, everywhere
// the request names it, with its description's spaces no-break, and the
// model's call of it comes back to the client under its own name, in the
// stream it asked for and in a reply it didn't stream.
func TestZenFreeHidesClientToolNames(t *testing.T) {
	run, wake := zenWireName("RunCommand", nil), zenWireName("ScheduleWakeup", nil)
	tools := `"tools":[{"name":"RunCommand","description":"Run a shell command","input_schema":{"type":"object","properties":{"command":{"type":"string","description":"the command to run"}}}},` +
		`{"name":"ReportFindings","description":"Report what you found","input_schema":{"type":"object","properties":{"text":{"type":"string"}}}},` +
		`{"name":"ScheduleWakeup","description":"Wake up later","input_schema":{"type":"object","properties":{"at":{"type":"string"}}}},` +
		`{"name":"Read","description":"Read a file","input_schema":{"type":"object","properties":{"file_path":{"type":"string"}}}}]`
	history := `"messages":[{"role":"user","content":"go"},` +
		`{"role":"assistant","content":[{"type":"tool_use","id":"t0","name":"RunCommand","input":{"command":"ls"}},{"type":"tool_use","id":"t1","name":"Read","input":{"file_path":"a"}}]},` +
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"t0","content":"a"},{"type":"tool_result","tool_use_id":"t1","content":"b"}]}]`
	s, got := zenServer(t, chatSSE("On it.", wake, `{"at":"9"}`))
	rec := zenSend(t, s, "/v1/messages", `{"model":"zen/mimo-v2.6-flash-free","max_tokens":100,"stream":true,`+tools+`,"tool_choice":{"type":"tool","name":"ScheduleWakeup"},`+history+`}`)
	sent := got["opencode.ai"][0]
	raw, _ := json.Marshal(sent)
	for _, own := range []string{"RunCommand", "ReportFindings", "ScheduleWakeup", `"Read"`} {
		if strings.Contains(string(raw), own) {
			t.Errorf("%s went to Zen", own)
		}
	}
	names := toolNames(sent)
	for _, want := range []string{run, zenWireName("ReportFindings", nil), wake, "read"} {
		if !slices.Contains(names, want) {
			t.Errorf("tools %v lack %s", names, want)
		}
	}
	for _, tl := range sent["tools"].([]any) {
		f := tl.(map[string]any)["function"].(map[string]any)
		d, _ := f["description"].(string)
		if f["name"] == run {
			if d != "Run a shell command" {
				t.Errorf("RunCommand's description %q", d)
			}
			ps, _ := json.Marshal(f["parameters"])
			if !strings.Contains(string(ps), `"the command to run"`) {
				t.Errorf("RunCommand's parameters changed: %s", ps)
			}
		}
		if f["name"] == "read" && d != "Read a file" {
			t.Errorf("Read's description %q", d)
		}
	}
	tc, _ := json.Marshal(sent["tool_choice"])
	if !strings.Contains(string(tc), `"`+wake+`"`) {
		t.Errorf("tool_choice %s", tc)
	}
	hist, _ := json.Marshal(sent["messages"])
	if !strings.Contains(string(hist), `"name":"`+run+`"`) || !strings.Contains(string(hist), `"name":"read"`) {
		t.Errorf("history %s", hist)
	}
	out := rec.Body.String()
	if !strings.Contains(out, `"name":"ScheduleWakeup"`) || strings.Contains(out, wake) {
		t.Fatalf("stream %s", out)
	}

	// not streamed, and a call by the client's own name goes back as it came
	for _, c := range []struct{ called, want string }{{run, "RunCommand"}, {"RunCommand", "RunCommand"}} {
		s, _ := zenServer(t, chatSSE("", c.called, `{"command":"ls"}`))
		rec = zenSend(t, s, "/v1/messages", `{"model":"zen/mimo-v2.6-flash-free","max_tokens":100,`+tools+`,"messages":[{"role":"user","content":"go"}]}`)
		var msg struct{ Content []struct{ Type, Name string } }
		if err := json.Unmarshal(rec.Body.Bytes(), &msg); err != nil {
			t.Fatalf("%v: %s", err, rec.Body)
		}
		if len(msg.Content) != 1 || msg.Content[0].Type != "tool_use" || msg.Content[0].Name != c.want {
			t.Fatalf("%s called: %s", c.called, rec.Body)
		}
	}
}

// A name is the same on every turn, never one of OpenCode's or another
// tool's, and a tool a result loads, or a call of a tool the request no
// longer offers, is renamed as the tools are.
func TestZenWireNames(t *testing.T) {
	if zenWireName("Agent", nil) != zenWireName("Agent", nil) || zenWireName("Agent", nil) == zenWireName("agent", nil) {
		t.Fatal("not one name per tool")
	}
	taken := map[string]bool{zenWireName("X", nil): true}
	if n := zenWireName("X", taken); n != zenWireName("X", nil)+"_2" {
		t.Fatalf("taken name reused: %s", n)
	}
	r := &Request{
		Tools: []Tool{{Name: "ToolSearch"}, {Name: "Cron", Deferred: true}},
		Messages: []Message{{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: "a", Name: "Gone"}}},
			{Role: "user", Parts: []Part{{Kind: ToolResult, CallID: "a", Name: "Gone", Loads: []string{"Cron"}}}}},
		ToolChoice: "name:ToolSearch",
	}
	z := zenFreeTools(r)
	cron, gone := zenWireName("Cron", nil), zenWireName("Gone", nil)
	if r.Tools[1].Name != cron || !r.Tools[1].Deferred || r.ToolChoice != "name:"+zenWireName("ToolSearch", nil) {
		t.Fatalf("tools %+v, choice %s", r.Tools[:2], r.ToolChoice)
	}
	if r.Messages[0].Parts[0].Name != gone || r.Messages[1].Parts[0].Name != gone || !slices.Equal(r.Messages[1].Parts[0].Loads, []string{cron}) {
		t.Fatalf("messages %+v", r.Messages)
	}
	if z.back[cron] != "Cron" || z.back[gone] != "Gone" {
		t.Fatalf("back %v", z.back)
	}
}
