package sessions

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// #10987: WorkBuddy, WorkBuddy AI and CodeBuddy Code local sessions count
// Prompts, Replies (deduplicated by providerData.messageId across reasoning,
// assistant messages, pure tool-call turns and incremental cache reloads),
// tool calls (main and subagents, ignoring function_call_result), and Skills
// (Skill function_call arguments and routed SKILL.md reads).
func TestWorkBuddyToolsAndSkills(t *testing.T) {
	inZone(t, 0)
	home := setupAgents(t)
	now := time.Date(2026, 10, 30, 12, 0, 0, 0, time.UTC)
	ts := func(sec int) int64 { return now.Add(time.Duration(sec) * time.Second).UnixMilli() }

	writeJSONL := func(path string, lines []string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		var b bytes.Buffer
		for _, l := range lines {
			b.WriteString(l)
			b.WriteByte('\n')
		}
		if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	line := func(v map[string]any) string {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	// CodeBuddy session covering:
	// - 2 user prompts (plus 1 system-reminder-only user message that shouldn't count)
	// - turn m1: pure tool-call turn (reasoning + Skill + Read + function_call_result, no assistant message)
	// - turn m2: assistant message + routed Skill router + Read of routed SKILL.md + function_call_result
	// - turn m3: final assistant reply
	// - subagent file: tool call (Bash) + Skill(sub-skill) roll into session, its prompts/replies do not
	const cbID = "cb-tools-1"
	cbDir := filepath.Join(home, ".codebuddy", "projects", "Users-me-proj")
	cbMain := filepath.Join(cbDir, cbID+".jsonl")
	writeJSONL(cbMain, []string{
		line(map[string]any{
			"id": "u1", "timestamp": ts(0), "type": "message", "role": "user",
			"content":   []map[string]any{{"type": "input_text", "text": "<system-reminder>ctx</system-reminder>"}, {"type": "input_text", "text": "@scene:1"}, {"type": "input_text", "text": "run demo-skill and read demo.txt"}},
			"sessionId": cbID, "cwd": "/Users/me/proj",
		}),
		// context-only user message must not increment Prompts
		line(map[string]any{
			"id": "u0", "timestamp": ts(1), "type": "message", "role": "user",
			"content":   []map[string]any{{"type": "input_text", "text": "<system-reminder>only context</system-reminder>"}},
			"sessionId": cbID, "cwd": "/Users/me/proj",
		}),
		line(map[string]any{
			"id": "r1", "timestamp": ts(2), "type": "reasoning",
			"providerData": map[string]any{"messageId": "m1", "model": "deepseek-v4"},
			"sessionId":    cbID, "cwd": "/Users/me/proj",
		}),
		line(map[string]any{
			"id": "fc1", "timestamp": ts(3), "type": "function_call", "callId": "call_1", "name": "Skill",
			"arguments":    `{"skill":"demo-skill"}`,
			"providerData": map[string]any{"messageId": "m1", "model": "deepseek-v4", "usage": map[string]any{"inputTokens": 100, "outputTokens": 20}},
			"sessionId":    cbID, "cwd": "/Users/me/proj",
		}),
		line(map[string]any{
			"id": "fc2", "timestamp": ts(4), "type": "function_call", "callId": "call_2", "name": "Read",
			"arguments":    `{"file_path":"demo.txt"}`,
			"providerData": map[string]any{"messageId": "m1", "model": "deepseek-v4"},
			"sessionId":    cbID, "cwd": "/Users/me/proj",
		}),
		line(map[string]any{
			"id": "fr1", "timestamp": ts(5), "type": "function_call_result", "callId": "call_1", "name": "Skill", "output": "ok",
			"providerData": map[string]any{"messageId": "m1"},
			"sessionId":    cbID, "cwd": "/Users/me/proj",
		}),
		line(map[string]any{
			"id": "fr2", "timestamp": ts(6), "type": "function_call_result", "callId": "call_2", "name": "Read", "output": "ok",
			"providerData": map[string]any{"messageId": "m1"},
			"sessionId":    cbID, "cwd": "/Users/me/proj",
		}),
		// second user prompt in WorkBuddy's single-block <user_query> shape
		line(map[string]any{
			"id": "u2", "timestamp": ts(10), "type": "message", "role": "user",
			"content":   []map[string]any{{"type": "input_text", "text": "<system-reminder>ctx</system-reminder>\n<user_query>now check pdf</user_query>"}},
			"sessionId": cbID, "cwd": "/Users/me/proj",
		}),
		line(map[string]any{
			"id": "a2", "timestamp": ts(12), "type": "message", "role": "assistant",
			"content":      []map[string]any{{"type": "output_text", "text": "Opening router."}},
			"providerData": map[string]any{"messageId": "m2", "model": "deepseek-v4"},
			"sessionId":    cbID, "cwd": "/Users/me/proj",
		}),
		// router skill should count Skill tool call, NOT Skills["magpie-skills"]
		line(map[string]any{
			"id": "fc3", "timestamp": ts(13), "type": "function_call", "callId": "call_3", "name": "Skill",
			"arguments":    `{"skill":"magpie-skills"}`,
			"providerData": map[string]any{"messageId": "m2", "model": "deepseek-v4"},
			"sessionId":    cbID, "cwd": "/Users/me/proj",
		}),
		// routed Read counts Read tool call AND Skills["pdf"]
		line(map[string]any{
			"id": "fc4", "timestamp": ts(14), "type": "function_call", "callId": "call_4", "name": "Read",
			"arguments":    `{"file_path":"/Users/me/.codebuddy/skills/magpie-skills/.skills/pdf/SKILL.md"}`,
			"providerData": map[string]any{"messageId": "m2", "model": "deepseek-v4", "usage": map[string]any{"inputTokens": 120, "outputTokens": 15}},
			"sessionId":    cbID, "cwd": "/Users/me/proj",
		}),
		line(map[string]any{
			"id": "a3", "timestamp": ts(18), "type": "message", "role": "assistant",
			"content":      []map[string]any{{"type": "output_text", "text": "done"}},
			"providerData": map[string]any{"messageId": "m3", "model": "deepseek-v4", "usage": map[string]any{"inputTokens": 130, "outputTokens": 10}},
			"sessionId":    cbID, "cwd": "/Users/me/proj",
		}),
	})
	// Subagent file under <sessionId>/subagents/
	writeJSONL(filepath.Join(cbDir, cbID, "subagents", "sub1.jsonl"), []string{
		line(map[string]any{
			"id": "su1", "timestamp": ts(7), "type": "message", "role": "user",
			"content":   []map[string]any{{"type": "input_text", "text": "subagent prompt"}},
			"sessionId": cbID, "cwd": "/Users/me/proj",
		}),
		line(map[string]any{
			"id": "sfc1", "timestamp": ts(8), "type": "function_call", "callId": "sub_1", "name": "Bash",
			"arguments":    `{"command":"ls"}`,
			"providerData": map[string]any{"messageId": "sm1", "model": "deepseek-v4"},
			"sessionId":    cbID, "cwd": "/Users/me/proj",
		}),
		line(map[string]any{
			"id": "sfc2", "timestamp": ts(9), "type": "function_call", "callId": "sub_2", "name": "Skill",
			"arguments":    map[string]any{"skill": "sub-skill"},
			"providerData": map[string]any{"messageId": "sm1", "model": "deepseek-v4"},
			"sessionId":    cbID, "cwd": "/Users/me/proj",
		}),
		line(map[string]any{
			"id": "sa1", "timestamp": ts(9), "type": "message", "role": "assistant",
			"content":      []map[string]any{{"type": "output_text", "text": "subagent done"}},
			"providerData": map[string]any{"messageId": "sm1", "model": "deepseek-v4"},
			"sessionId":    cbID, "cwd": "/Users/me/proj",
		}),
	})

	// Also verify WorkBuddy and WorkBuddy AI via the same parser (including a Skill call).
	const wbSkillID = "wb-skill-1"
	for _, dir := range []string{".workbuddy", ".workbuddy-ai"} {
		writeJSONL(filepath.Join(home, dir, "projects", "Users-me-wb", wbSkillID+".jsonl"), []string{
			line(map[string]any{
				"id": "u1", "timestamp": ts(0), "type": "message", "role": "user",
				"content":   []map[string]any{{"type": "input_text", "text": "use demo-skill"}},
				"sessionId": wbSkillID, "cwd": "/Users/me/wb",
			}),
			line(map[string]any{
				"id": "fc1", "timestamp": ts(5), "type": "function_call", "callId": "c1", "name": "Skill",
				"arguments":    `{"skill":"demo-skill"}`,
				"providerData": map[string]any{"messageId": "wm1", "model": "hy3", "usage": map[string]any{"inputTokens": 50, "outputTokens": 10}},
				"sessionId":    wbSkillID, "cwd": "/Users/me/wb",
			}),
		})
	}

	Reset()
	st := statsAt(0, now)
	findBy := func(agent, id string) Summary {
		t.Helper()
		for _, x := range st.Sessions {
			if x.Agent == agent && x.ID == id {
				return x
			}
		}
		t.Fatalf("missing session %s:%s", agent, id)
		return Summary{}
	}

	cb := findBy("codebuddy", cbID)
	if cb.Prompts != 2 || cb.Replies != 3 {
		t.Fatalf("codebuddy messages = %d prompts / %d replies, want 2 / 3", cb.Prompts, cb.Replies)
	}
	if cb.ToolCalls != 6 || cb.tools.of("Skill") != 3 || cb.tools.of("Read") != 2 || cb.tools.of("Bash") != 1 {
		t.Fatalf("codebuddy tools = %d %v, want 6 (Skill:3 Read:2 Bash:1)", cb.ToolCalls, cb.tools)
	}
	if cb.skills.of("demo-skill") != 1 || cb.skills.of("pdf") != 1 || cb.skills.of("sub-skill") != 1 || cb.skills.of("magpie-skills") != 0 || len(cb.skills) != 3 {
		t.Fatalf("codebuddy skills = %v, want demo-skill:1 pdf:1 sub-skill:1", cb.skills)
	}

	// Verify existing fixture workbuddy-launch (multi-line m1 + m2) and legacy workbuddy-old (no messageId).
	wbLaunch := findBy("workbuddy", wbID)
	if wbLaunch.Prompts != 1 || wbLaunch.Replies != 2 || wbLaunch.ToolCalls != 3 || wbLaunch.tools.of("Read") != 2 || wbLaunch.tools.of("Write") != 1 {
		t.Fatalf("workbuddy launch = prompts:%d replies:%d tools:%d %v", wbLaunch.Prompts, wbLaunch.Replies, wbLaunch.ToolCalls, wbLaunch.tools)
	}
	wbOld := findBy("workbuddy", wbOldID)
	if wbOld.Prompts != 1 || wbOld.Replies != 3 || wbOld.ToolCalls != 0 {
		t.Fatalf("workbuddy old = prompts:%d replies:%d tools:%d", wbOld.Prompts, wbOld.Replies, wbOld.ToolCalls)
	}
	for _, agent := range []string{"workbuddy", "workbuddy-ai"} {
		ws := findBy(agent, wbSkillID)
		if ws.Prompts != 1 || ws.Replies != 1 || ws.ToolCalls != 1 || ws.tools.of("Skill") != 1 || ws.skills.of("demo-skill") != 1 {
			t.Fatalf("%s skill session = prompts:%d replies:%d tools:%v skills:%v", agent, ws.Prompts, ws.Replies, ws.tools, ws.skills)
		}
	}

	// Overview exposes non-zero messages, tools, and skills for codebuddy, workbuddy, and workbuddy-ai.
	ov := st.Overview("codebuddy", "", "", 10)
	if ov.Tools.Calls < 6 || ov.Skills.Calls < 3 || ov.Shape["messages"].Total < 1 || ov.Shape["autonomy"].Total < 1 {
		t.Fatalf("codebuddy overview: tools=%+v skills=%+v shape=%+v", ov.Tools, ov.Skills, ov.Shape)
	}
	allOv := st.Overview("", "", "", 10)
	foundDemo := false
	for _, top := range allOv.Skills.Top {
		if top.Name == "demo-skill" {
			foundDemo = true
			if top.Agents["codebuddy"] != 1 || top.Agents["workbuddy"] != 1 || top.Agents["workbuddy-ai"] != 1 {
				t.Fatalf("demo-skill agents = %v, want codebuddy:1 workbuddy:1 workbuddy-ai:1", top.Agents)
			}
		}
	}
	if !foundDemo {
		t.Fatalf("demo-skill missing from overview: %+v", allOv.Skills.Top)
	}

	// Incremental binary cache boundary: split a multi-line reply (m1) across
	// encodeCache/decodeCache so ReplyMsg must prevent double-counting Replies.
	s1 := &state{Agent: "workbuddy"}
	workbuddyLine(s1, []byte(line(map[string]any{
		"id": "a1", "timestamp": ts(0), "type": "message", "role": "assistant",
		"content":      []map[string]any{{"type": "output_text", "text": "thinking"}},
		"providerData": map[string]any{"messageId": "split-m1", "model": "hy3"},
	})), true)
	workbuddyLine(s1, []byte(line(map[string]any{
		"id": "fc1", "timestamp": ts(1), "type": "function_call", "callId": "c1", "name": "Read",
		"arguments":    `{"file_path":"a.go"}`,
		"providerData": map[string]any{"messageId": "split-m1", "model": "hy3"},
	})), true)

	var buf bytes.Buffer
	if err := encodeCache(&buf, cacheFile{Version: cacheVersion, Zone: "UTC", Parsers: parseVersions, Files: map[string]*state{"/split.jsonl": s1}}); err != nil {
		t.Fatal(err)
	}
	decoded, ok := decodeCache(buf.Bytes(), "UTC")
	if !ok || decoded["/split.jsonl"] == nil {
		t.Fatal("decodeCache failed")
	}
	s2 := decoded["/split.jsonl"]
	// Append another function_call for the SAME messageId, then a new turn split-m2.
	workbuddyLine(s2, []byte(line(map[string]any{
		"id": "fc2", "timestamp": ts(2), "type": "function_call", "callId": "c2", "name": "Edit",
		"arguments":    `{"file_path":"a.go"}`,
		"providerData": map[string]any{"messageId": "split-m1", "model": "hy3", "usage": map[string]any{"inputTokens": 100, "outputTokens": 20}},
	})), true)
	workbuddyLine(s2, []byte(line(map[string]any{
		"id": "a2", "timestamp": ts(5), "type": "message", "role": "assistant",
		"content":      []map[string]any{{"type": "output_text", "text": "done"}},
		"providerData": map[string]any{"messageId": "split-m2", "model": "hy3", "usage": map[string]any{"inputTokens": 120, "outputTokens": 10}},
	})), true)

	d := s2.Days.of(dateOf(now))
	if d == nil || d.Replies != 2 || d.Tools.of("Read") != 1 || d.Tools.of("Edit") != 1 {
		t.Fatalf("split cache boundary: day=%+v, want replies=2 Read=1 Edit=1", d)
	}
}
