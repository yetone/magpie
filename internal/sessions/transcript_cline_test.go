package sessions

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// What Cline 3.0.77 writes, from its source: what was typed in its tags
// (formatUserInputBlock, formatModeSwitchNotice, formatUserCommandBlock),
// its own user messages with their marks (flushPendingHookContexts,
// addUserReminderMessage, a compaction's summary), a file block, an error
// kept for display, and the prompts it sends as if typed.
const clineTalk = `{"version":1,"updated_at":"2026-12-20T08:30:00.000Z","agent":"lead","sessionId":"` + clineMain + `","messages":[
{"role":"user","content":[{"type":"text","text":"Context summary:\n\n## Goal\nMove the importer"}],"id":"m0","metadata":{"kind":"compaction_summary","displayRole":"system","userRunSpan":3,"summary":"x"}},
{"role":"user","content":[{"type":"text","text":"<mode_notice>The user switched from plan mode to act mode before sending this message.</mode_notice>\n<user_input mode=\"act\"><b> tags: never use tabs here</user_input>\n<file_content path=\"a.go\">\npackage a\n</file_content>"},{"type":"file","path":"/work/cline/b.go","content":"package b"},{"type":"image","data":"AAAA","mediaType":"image/png"}],"id":"m1","ts":1790503201000,"metadata":{"userRunSpan":1}},
{"role":"user","content":[{"type":"text","text":"<hook_context source=\"UserPromptSubmit\">\nsay hi\n</hook_context>"}],"id":"m2","metadata":{"userRunSpan":0,"displayRole":"system"}},
{"role":"assistant","content":[{"type":"thinking","thinking":"tabs or spaces"},{"type":"text","text":"Spaces, then."},{"type":"tool_use","id":"t1","name":"read_files","input":{"paths":["a.go"]}}],"id":"m3","ts":1790503202000,"modelInfo":{"id":"claude-opus-5-5","provider":"anthropic"}},
{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","name":"read_files","content":[{"type":"text","text":"package a"}]}],"id":"m4","ts":1790503203000},
{"role":"user","content":[{"type":"text","text":"Your previous response was cut off because it reached the model's output-token limit before finishing."}],"id":"m5","metadata":{"userRunSpan":0}},
{"role":"user","content":[{"type":"text","text":"<user_input mode=\"act\">and two spaces, sent mid-run</user_input>"}],"id":"m5b","metadata":{"userRunSpan":0}},
{"role":"assistant","content":[{"type":"text","text":"provider said 500"}],"id":"m6","metadata":{"displayOnly":true,"displayRole":"error"}},
{"role":"user","content":"<user_input mode=\"act\">System-delivered teammate async run updates:\n- r1 (a1) -> completed\n\nNo teammate runs are currently in progress. Continue coordination using these updates.</user_input>"},
{"role":"user","content":[{"type":"text","text":"<user_input mode=\"plan\"><user_command slash=\"team\">split it in two</user_command></user_input>"}]},
{"role":"user","content":[{"type":"text","text":"<user_input mode=\"act\">The user approved switching to act mode. Continue with the approved plan now.</user_input>"}]},
{"role":"user","content":[{"type":"text","text":"plain, as an older one kept it"}]},
{"role":"assistant","content":[{"type":"text","text":"Done."}],"modelInfo":{"id":"claude-opus-5-5"}}
]}`

const clineTalkSaid = `user/context: Context summary: ## Goal Move the importer
user/context: <mode_notice>The user switched from plan mode to act mode before sending this message.</mode_notice>
user/text: <b> tags: never use tabs here
user/context: <file_content path="a.go"> package a </file_content>
user/context: [file] /work/cline/b.go
user/image: [image]
user/context: <hook_context source="UserPromptSubmit"> say hi </hook_context>
assistant/thinking: tabs or spaces (claude-opus-5-5)
assistant/text: Spaces, then. (claude-opus-5-5)
assistant/tool_use read_files: { "paths": [ "a.go" ] } (claude-opus-5-5)
tool/tool_result read_files: package a
user/context: Your previous response was cut off because it reached the model's output-token limit before finishing.
user/text: and two spaces, sent mid-run
assistant/context: provider said 500
user/context: <user_input mode="act">System-delivered teammate async run updates: - r1 (a1) -> completed No teammate runs are currently in progress. Continue coordination using these updates.</user_input>
user/text: split it in two
user/context: <user_input mode="act">The user approved switching to act mode. Continue with the approved plan now.</user_input>
user/text: plain, as an older one kept it
assistant/text: Done. (claude-opus-5-5)
`

func TestClineTranscript(t *testing.T) {
	inZone(t, 0)
	home := setupAgents(t)
	path := filepath.Join(home, ".cline", "data", "sessions", clineMain, clineMain+".messages.json")
	if err := os.WriteFile(path, []byte(clineTalk), 0o644); err != nil {
		t.Fatal(err)
	}
	s := find(t, List(0), "cline", clineMain)
	if !s.Transcript {
		t.Fatal("listed with no conversation to read")
	}
	tr, err := TranscriptOf(s)
	if err != nil {
		t.Fatal(err)
	}
	if got := spokenAs(tr.Parts); got != clineTalkSaid {
		t.Fatalf("got:\n%s\nwant:\n%s", got, clineTalkSaid)
	}
	if hit, ok, err := SearchSession(t.Context(), s, NeedleOf("never use tabs")); err != nil || !ok || hit.Kind != "text" {
		t.Fatalf("search: %v %v %+v", err, ok, hit)
	}
	// half written: nothing is said of it, and nothing fails
	if err := os.WriteFile(path, []byte(clineTalk[:len(clineTalk)/2]), 0o644); err != nil {
		t.Fatal(err)
	}
	if tr, err := TranscriptOf(s); err != nil || len(tr.Parts) != 0 {
		t.Fatalf("half written: %v, %d parts", err, len(tr.Parts))
	}
	if err := clineTranscript(strings.TrimSuffix(path, ".json"), func(bool, Part) bool { return true }); !os.IsNotExist(err) {
		t.Fatalf("a file that is gone: %v", err)
	}
}

// Each mark says alone that Cline wrote a message.
func TestClineOwnMarks(t *testing.T) {
	for meta, own := range map[string]bool{
		`{"kind":"recovery_notice"}`: true, `{"displayRole":"system"}`: true, `{"displayRole":"status"}`: true,
		`{"displayOnly":true}`: true, `{"userRunSpan":1}`: false, `{}`: false,
	} {
		var m clineSaid
		if err := json.Unmarshal([]byte(`{"role":"user","content":"x","metadata":`+meta+`}`), &m); err != nil {
			t.Fatal(err)
		}
		if m.own() != own {
			t.Errorf("%s: own %v, want %v", meta, m.own(), own)
		}
	}
}
