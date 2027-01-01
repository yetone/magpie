package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// A page DeepSeek Harness or Antigravity CLI published is sent back to
// it: their MCP clients name themselves dsh-mcp-client and
// antigravity-client, which no agent a comment could go to had, so the
// shell was told no_session and a send failed with claude_unavailable
// (ggbr on Discord).
func TestCommentGoesToDshAndAgy(t *testing.T) {
	look := sendLook
	t.Cleanup(func() { sendLook = look })
	sendLook = func(agent string) string {
		if agent == "dsh" || agent == "agy" {
			return filepath.Join(t.TempDir(), agent)
		}
		return ""
	}
	for publisher, want := range map[string]string{
		"dsh-mcp-client":         "dsh",
		"deepseek-harness/0.2.1": "dsh",
		"dsh":                    "dsh",
		"antigravity-client":     "agy",
		"agy":                    "agy",
	} {
		got := (&Server{}).commentAgent(stdinArtifact(publisher, t.TempDir(), time.Now()))
		if got.ID != want || got.Can != "available" || got.Name != sendAgentNames[want] || got.Name == "" {
			t.Errorf("a page %s published goes to %+v, want %s", publisher, got, want)
		}
	}
}

// dsh takes up the publisher's session by --session-id, with the comment
// on stdin. When it won't (a session recorded in another folder, under
// an agent preset, or running in a dsh open elsewhere), it says so and
// quits, and a new session in the same folder takes the comment.
func TestSendDshTakesUpTheSessionOrStartsOne(t *testing.T) {
	look, ses, run := sendLook, sendSessions, sendRun
	t.Cleanup(func() { sendLook, sendSessions, sendRun = look, ses, run })
	helpSays(t, allFlags)
	dir := t.TempDir()
	at := time.Now()
	sendLook = func(string) string { return filepath.Join(dir, "bin", "dsh") }
	sendSessions = func() []sessions.Session { return stdinSessions(t, "dsh", dir, at) }
	for _, refuse := range []bool{false, true} {
		var calls [][]string
		sendRun = func(_ context.Context, d, stdin string, env []string, _ string, args ...string) ([]byte, []byte, error) {
			calls = append(calls, noModule(t, args))
			if d != dir || stdin == "" || len(env) != 0 {
				t.Errorf("dsh started in %q with %v, stdin %q", d, env, stdin)
			}
			if refuse && slices.Contains(args, "--session-id") {
				return nil, []byte(`dsh: session "s1" runs under agent preset "plan", which the one-shot runner does not compose` + "\n"), errors.New("exit status 1")
			}
			return []byte("Done.\n"), nil, nil
		}
		said, err := sendAgent(context.Background(), stdinArtifact("dsh-mcp-client", dir, at), stdinThread, "dsh")
		if err != nil || strings.TrimSpace(said) != "Done." {
			t.Fatalf("refused %v: sendAgent = %q, %v", refuse, said, err)
		}
		want := [][]string{{"--profile", "headless", "--session-id", "s1"}}
		if refuse {
			want = append(want, []string{"--profile", "headless"})
		}
		if !slices.EqualFunc(calls, want, slices.Equal) {
			t.Errorf("refused %v: dsh was started with %q, want %q", refuse, calls, want)
		}
	}

	// another failure is the comment's, not a reason to start over
	var calls int
	sendRun = func(context.Context, string, string, []string, string, ...string) ([]byte, []byte, error) {
		calls++
		return nil, []byte("dsh: provider_error: no credential for provider route magpie\n"), errors.New("exit status 1")
	}
	_, err := sendAgent(context.Background(), stdinArtifact("dsh-mcp-client", dir, at), stdinThread, "dsh")
	if err == nil || !strings.Contains(err.Error(), "no credential") || calls != 1 {
		t.Errorf("a failed run: %v after %d runs", err, calls)
	}
}

// agy on magpie is started as `magpie agy run` starts it: SendStart's
// variables, and its --model. Its --settings, magpie's, goes into a
// settings file of the run's with the rules that let it edit files and
// use the artifact tools, but no command, beside the rules magpie's file
// and the user's settings.json have; a second --settings would replace
// the first.
func TestSendAgyOnMagpie(t *testing.T) {
	helpSays(t, allFlags)
	look, ses, run, start := sendLook, sendSessions, sendRun, SendStart
	t.Cleanup(func() { sendLook, sendSessions, sendRun, SendStart = look, ses, run, start })
	dir := t.TempDir()
	at := time.Now()
	cli := t.TempDir()
	over := filepath.Join(cli, "magpie-settings.json")
	os.WriteFile(filepath.Join(cli, "settings.json"), []byte(`{"permissions":{"allow":["command(git status)"],"deny":["command(rm *)"]}}`), 0o600)
	os.WriteFile(over, []byte(`{"modelProvider":"gemini","model":"magpie/gemini-3-flash","permissions":{"deny":["write_file(.env)"],"allow":["read_file(*)"]}}`), 0o600)
	SendStart = func(agent string) ([]string, []string) {
		if agent != "agy" {
			t.Errorf("SendStart(%q)", agent)
		}
		return []string{"GEMINI_API_KEY=k", "GOOGLE_GEMINI_BASE_URL=http://127.0.0.1:3425"}, []string{"--settings", over, "--model", "magpie/gemini-3-flash"}
	}
	sendLook = func(string) string { return filepath.Join(dir, "bin", "agy") }
	sendSessions = func() []sessions.Session { return stdinSessions(t, "agy", dir, at) }
	var gotArgs, gotEnv []string
	var settings map[string]any
	sendRun = func(_ context.Context, _, stdin string, env []string, _ string, args ...string) ([]byte, []byte, error) {
		gotArgs, gotEnv = args, env
		i := slices.Index(args, "--settings")
		if i < 0 || i+1 >= len(args) {
			t.Fatalf("no --settings in %q", args)
		}
		b, err := os.ReadFile(args[i+1])
		if err != nil || json.Unmarshal(b, &settings) != nil {
			t.Fatalf("the run's settings %s: %v %s", args[i+1], err, b)
		}
		return []byte(`{"event":"result","result":{"conversation_id":"s1","status":"SUCCESS","response":"Made the heading blue."}}` + "\n"), nil, nil
	}
	said, err := sendAgent(context.Background(), stdinArtifact("antigravity-client", dir, at), stdinThread, "agy")
	if err != nil || said != "Made the heading blue." {
		t.Fatalf("sendAgent = %q, %v", said, err)
	}
	if !slices.Equal(gotEnv, []string{"GEMINI_API_KEY=k", "GOOGLE_GEMINI_BASE_URL=http://127.0.0.1:3425"}) {
		t.Errorf("agy's variables: %q", gotEnv)
	}
	joined := strings.Join(gotArgs, " ")
	for _, want := range []string{"--model magpie/gemini-3-flash", "--input-format stream-json", "--output-format stream-json", "--conversation s1"} {
		if !strings.Contains(joined, want) {
			t.Errorf("agy's arguments %q have no %q", gotArgs, want)
		}
	}
	if strings.Count(joined, "--settings") != 1 || slices.Contains(gotArgs, over) || slices.Contains(gotArgs, "-p") || slices.Contains(gotArgs, "--dangerously-skip-permissions") {
		t.Errorf("agy's arguments: %q", gotArgs)
	}
	if settings["model"] != "magpie/gemini-3-flash" || settings["modelProvider"] != "gemini" {
		t.Errorf("the run's settings lost magpie's: %v", settings)
	}
	perm, _ := settings["permissions"].(map[string]any)
	var allow []string
	for _, r := range perm["allow"].([]any) {
		allow = append(allow, r.(string))
	}
	for _, want := range []string{"command(git status)", "read_file(*)", "write_file(" + dir + ")", "mcp(magpie-artifacts/publish_artifact)", "mcp(magpie/magpie-artifacts__publish_artifact)", "mcp(magpie/magpie-artifacts__read_artifact)"} {
		if !slices.Contains(allow, want) {
			t.Errorf("the run's allow rules %q have no %q", allow, want)
		}
	}
	for _, r := range allow {
		if r == "command(*)" || r == "write_file(*)" || strings.HasPrefix(r, "run_command") || strings.HasPrefix(r, "mcp(") && strings.Contains(r, "*") {
			t.Errorf("the run may %s without asking", r)
		}
		for _, never := range []string{"delete_artifact", "share_artifact", "artifact_endpoints"} {
			if strings.Contains(r, never) {
				t.Errorf("the run may %s without asking", r)
			}
		}
	}
	// the user's deny rules, magpie's, and what git or an editor would run
	for _, want := range []string{"command(rm *)", "write_file(.env)", "write_file(" + filepath.Join(dir, ".git") + ")"} {
		if d, _ := perm["deny"].([]any); !slices.Contains(d, any(want)) {
			t.Errorf("the run's deny rules %v have no %q", d, want)
		}
	}
	if _, err := os.Stat(gotArgs[slices.Index(gotArgs, "--settings")+1]); err == nil {
		t.Error("the run's settings file outlived it")
	}
}

// What agy's result says when it has no answer reaches the comment:
// its error, or the tools it was refused, which a run without a window
// can't ask for.
func TestSendAgyNoAnswer(t *testing.T) {
	helpSays(t, allFlags)
	look, ses, run, start := sendLook, sendSessions, sendRun, SendStart
	t.Cleanup(func() { sendLook, sendSessions, sendRun, SendStart = look, ses, run, start })
	SendStart = nil
	dir := t.TempDir()
	sendLook = func(string) string { return filepath.Join(dir, "bin", "agy") }
	sendSessions = func() []sessions.Session { return nil }
	for _, c := range []struct{ out, want string }{
		{`{"event":"result","result":{"conversation_id":"","status":"ERROR","response":"","error":"authentication failed or timed out"}}`, "authentication failed or timed out"},
		{`{"event":"result","result":{"conversation_id":"c","status":"SUCCESS","response":"","denied_actions":[{"action":"command","display_name":"Bash"}]}}`, "It needed Bash"},
	} {
		sendRun = func(_ context.Context, _, _ string, _ []string, _ string, args ...string) ([]byte, []byte, error) {
			if slices.Contains(args, "--conversation") {
				t.Errorf("a new run was given a conversation: %q", args)
			}
			return []byte(`{"event":"init"}` + "\n" + c.out + "\n"), nil, nil
		}
		_, err := sendAgent(context.Background(), stdinArtifact("antigravity-client", dir, time.Now()), stdinThread, "agy")
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("sendAgent: %v, want %q", err, c.want)
		}
	}
}

// withEnv puts a variable in place of one of the same name: on Windows
// in any case.
func TestWithEnv(t *testing.T) {
	got := withEnv([]string{"PATH=/bin", "GEMINI_API_KEY=old", "HOME=/h"}, []string{"GEMINI_API_KEY=k"})
	if !slices.Equal(got, []string{"PATH=/bin", "HOME=/h", "GEMINI_API_KEY=k"}) {
		t.Errorf("withEnv = %q", got)
	}
}

// A conversation agy no longer has is not a reason to drop the comment:
// agy says `conversation "<id>" not found`, and a new one takes it.
func TestSendAgyConversationGone(t *testing.T) {
	helpSays(t, allFlags)
	look, run, start := sendLook, sendRun, SendStart
	t.Cleanup(func() { sendLook, sendRun, SendStart = look, run, start })
	SendStart = nil
	var calls [][]string
	sendRun = func(_ context.Context, _, _ string, _ []string, _ string, args ...string) ([]byte, []byte, error) {
		calls = append(calls, args)
		if slices.Contains(args, "--conversation") {
			return []byte(`{"event":"result","result":{"conversation_id":"s1","status":"ERROR","response":"","error":"conversation \"s1\" not found"}}` + "\n"), []byte("Error: conversation \"s1\" not found\n"), errors.New("exit status 1")
		}
		return []byte(`{"event":"result","result":{"conversation_id":"c2","status":"SUCCESS","response":"Done."}}` + "\n"), nil, nil
	}
	said, err := sendAgy(context.Background(), t.TempDir(), "Make the heading blue", "agy", "s1")
	if err != nil || said != "Done." || len(calls) != 2 || slices.Contains(calls[1], "--conversation") {
		t.Errorf("sendAgy = %q, %v after %q", said, err, calls)
	}

	// another error is the comment's
	calls = nil
	sendRun = func(_ context.Context, _, _ string, _ []string, _ string, args ...string) ([]byte, []byte, error) {
		calls = append(calls, args)
		return []byte(`{"event":"result","result":{"status":"ERROR","error":"quota exceeded"}}` + "\n"), nil, errors.New("exit status 1")
	}
	if _, err := sendAgy(context.Background(), t.TempDir(), "Make the heading blue", "agy", "s1"); err == nil || err.Error() != "quota exceeded" || len(calls) != 1 {
		t.Errorf("sendAgy: %v after %d runs", err, len(calls))
	}
}
