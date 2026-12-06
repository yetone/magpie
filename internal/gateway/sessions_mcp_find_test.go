package gateway

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// cryingLiu on X (Windows 11, Codex): search_sessions with agent=Codex
// found nothing, "alpha beta" found nothing where "alpha 和 beta" was
// said, a domain only a tool call held was not found, and read_session's
// find with no hit gave the session's start. Through the server, on a
// Codex rollout with Windows' line ends.
func TestSessionsMCPFindsWhatCodexSaidAndRan(t *testing.T) {
	fresh(t)
	codex := filepath.Join(os.Getenv("HOME"), ".codex")
	t.Setenv("CODEX_HOME", codex)
	sessions.Reset()
	t.Cleanup(sessions.Reset)
	sessions.ForgetSaid()
	t.Cleanup(sessions.ForgetSaid)
	id := "0190aaaa-0000-7000-8000-000000000001"
	at := time.Now().Add(-time.Hour).UTC()
	line := func(i int, payload string) string {
		return `{"timestamp":"` + at.Add(time.Duration(i)*time.Second).Format(time.RFC3339Nano) + `","type":"response_item","payload":` + payload + `}`
	}
	lines := []string{
		`{"timestamp":"` + at.Format(time.RFC3339Nano) + `","type":"session_meta","payload":{"id":"` + id + `","cwd":"C:\\work\\app","originator":"codex_cli_rs"}}`,
		line(1, `{"type":"message","role":"user","content":[{"type":"input_text","text":"alpha 和 beta 都要改"}]}`),
		line(2, `{"type":"function_call","name":"shell","arguments":"{\"command\":[\"curl\",\"https://api.example.com/v1/ping\"]}","call_id":"c1"}`),
		line(3, `{"type":"function_call_output","call_id":"c1","output":"`+strings.Repeat("noise ", 200)+`status.example.org answered 200"}`),
		line(4, `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"done"}]}`),
	}
	path := filepath.Join(codex, "sessions", "2026", "10", "30", "rollout-2026-10-30T09-00-00-"+id+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\r\n")+"\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := sessions.SaidReady(context.Background(), time.Minute, nil); err != nil {
		t.Fatal(err)
	}
	h := lanGuard(New().Handler())
	ref := "codex:" + id
	for _, q := range []string{`"alpha beta","agent":"Codex"`, `"beta alpha","agent":"codex"`, `"api.example.com"`, `"status.example.org 200","agent":" CODEX "`} {
		text, isErr := sessionsCall(t, h, sessionsSearchTool, `{"query":`+q+`}`)
		if isErr || !strings.Contains(text, ref) {
			t.Errorf("%s: %s", q, text)
		}
	}
	if text, _ := sessionsCall(t, h, sessionsSearchTool, `{"query":"\"alpha beta\""}`); strings.Contains(text, ref) {
		t.Errorf("a phrase not said: %s", text)
	}

	text, isErr := sessionsCall(t, h, sessionsReadTool, `{"session":"Codex:`+id+`","find":"example.org 200","max_chars":1000}`)
	if isErr || !strings.Contains(text, "tool answered: …") || !strings.Contains(text, "status.example.org answered 200") {
		t.Fatalf("read at the tool's answer:\n%s", text)
	}
	text, isErr = sessionsCall(t, h, sessionsReadTool, `{"session":"`+ref+`","find":"zanzibar","max_chars":1000}`)
	if !isErr || !strings.Contains(text, `holds every word of "zanzibar"`) || !strings.Contains(text, "from=0") || strings.Contains(text, "alpha") {
		t.Fatalf("a find not there:\n%s", text)
	}
}
