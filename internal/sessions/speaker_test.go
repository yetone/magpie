package sessions

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// speakers are a transcript's user text parts as by:text, "" by a person.
func speakers(ps []Part) []string {
	var out []string
	for _, p := range ps {
		if p.Role == "user" && p.Kind == "text" {
			out = append(out, p.By+":"+p.Text)
		}
	}
	return out
}

// Each user line of a Claude Code session says what wrote it, in lines
// shaped as Claude Code 2.1.281 to 2.1.316 wrote them (only the words and
// ids changed): a person typing, a scheduled task (/loop), `claude -p`
// (sdk-cli), an SDK app's chat (sdk-ts, read as a person: Zed starts
// Claude Code so), and lines older than turnOrigin, by their entrypoint
// alone. A peer's message is isMeta, never read (#9006).
func TestClaudeTurnsSayWhoWroteThem(t *testing.T) {
	file := filepath.Join(t.TempDir(), "sess1.jsonl")
	line := func(text, rest string) string {
		return `{"parentUuid":"p","isSidechain":false,"promptId":"q","type":"user","message":{"role":"user","content":"` + text + `"},"uuid":"u","timestamp":"2026-12-04T09:45:28.851Z",` + rest + `,"userType":"external","cwd":"/w","sessionId":"sess1","version":"2.1.316","gitBranch":"main"}`
	}
	writeLines(t, file,
		line("typed by me", `"permissionMode":"bypassPermissions","origin":{"kind":"human"},"promptSource":"typed","turnOrigin":"human","entrypoint":"cli"`),
		line("check the queue", `"scheduledTaskId":"8ec6dd30","scheduledFireId":"601a9202","turnOrigin":"scheduled","queuePriority":"later","queueSkipAttachments":true,"entrypoint":"cli"`),
		line("a peer said", `"isMeta":true,"permissionMode":"bypassPermissions","origin":{"kind":"peer","from":"a1"},"promptSource":"system","turnOrigin":"peer","queueSkipAttachments":true,"entrypoint":"cli"`),
		line("headless prompt", `"permissionMode":"acceptEdits","promptSource":"sdk","turnOrigin":"sdk","turnPosition":{"promptIndex":0,"turnIndex":1},"entrypoint":"sdk-cli"`),
		line("chat in an app", `"permissionMode":"default","promptSource":"sdk","turnOrigin":"sdk","entrypoint":"sdk-ts"`),
		line("a task finished", `"origin":{"kind":"task-notification"},"entrypoint":"cli"`),
		line("old cli line", `"entrypoint":"cli"`),
		line("old headless line", `"entrypoint":"sdk-cli"`),
		line("an origin not an object", `"origin":"x","entrypoint":"cli"`),
	)
	tr, err := TranscriptOf(Session{Agent: "claude", ID: "sess1", Path: file})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		":typed by me",
		"scheduled:check the queue",
		"sdk-cli:headless prompt",
		":chat in an app",
		"task-notification:a task finished",
		":old cli line",
		"sdk-cli:old headless line",
		":an origin not an object",
	}
	if got := speakers(tr.Parts); !reflect.DeepEqual(got, want) {
		t.Fatalf("speakers\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A Codex rollout says what started it in its session_meta line, shaped
// as Codex 0.172.0 wrote it: `codex exec` (source exec, originator
// codex_exec) is a program, the IDE extension and the app (vscode) and
// the CLI a person; a subagent is a program, and an exec rollout that
// names only its originator too.
func TestCodexTurnsSayWhoWroteThem(t *testing.T) {
	for _, c := range []struct{ meta, want string }{
		{`"originator":"codex_exec","cli_version":"0.172.0","source":"exec"`, "exec"},
		{`"originator":"miyi-helper","cli_version":"0.172.0","source":"vscode"`, ""},
		{`"originator":"codex_cli_rs","cli_version":"0.172.0","source":"cli"`, ""},
		{`"originator":"codex_cli_rs","source":"mcp"`, "mcp"},
		{`"originator":"codex_cli_rs","source":{"subagent":{"thread_spawn":{"parent_thread_id":"p","depth":1}}}`, "subagent"},
		{`"originator":"codex_exec"`, "exec"},
		{`"originator":"x","source":{"custom":"atlas"}`, ""},
	} {
		file := filepath.Join(t.TempDir(), "rollout.jsonl")
		writeLines(t, file,
			`{"timestamp":"2026-11-30T13:08:28.100Z","type":"session_meta","payload":{"session_id":"x","id":"x","timestamp":"2026-11-30T13:08:28.100Z","cwd":"/w",`+c.meta+`,"model_provider":"openai"}}`,
			`{"type":"turn_context","payload":{"turn_id":"a","model":"gpt-6"}}`,
			`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Review the change"}]}}`,
			`{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Done."}]}}`,
		)
		tr, err := TranscriptOf(Session{Agent: "codex", ID: "x", Path: file})
		if err != nil {
			t.Fatal(err)
		}
		if got, want := speakers(tr.Parts), []string{c.want + ":Review the change"}; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, want %v", c.meta, got, want)
		}
	}
}
