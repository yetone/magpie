package gateway

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/sessions"
)

// stdinThread is a thread whose comment has a line break in it, as
// sendPrompt's text always has.
var stdinThread = artifact.Thread{ID: "t1", Version: 1, Comments: []artifact.Comment{{Text: "Make the heading blue\nand the title bigger"}}}

// stdinArtifact is a page agent published from dir, in the session s1
// that it can be resumed in (stdinSessions).
func stdinArtifact(agent, dir string, at time.Time) *artifact.Artifact {
	return &artifact.Artifact{ID: "01HZZZZZZZZZZZZZZZZZZZZZZZ", Title: "Plan", Versions: []artifact.Version{{N: 1, Agent: agent, Cwd: dir, At: at}}}
}

func stdinSessions(t *testing.T, agent, dir string, at time.Time) []sessions.Session {
	transcript := filepath.Join(t.TempDir(), "s1.jsonl")
	os.WriteFile(transcript, []byte(`{"tool":"publish","id":"01HZZZZZZZZZZZZZZZZZZZZZZZ"}`+"\n"), 0o600)
	return []sessions.Session{{Agent: agent, ID: "s1", Cwd: dir, Start: at.Add(-time.Hour), Last: at, Path: transcript}}
}

// Every agent a comment goes to takes the prompt on stdin, and nothing
// it is started with has a line break in it: on Windows an npm-installed
// pi or opencode is a batch file, and proc refuses to hand cmd.exe a line
// break in one's argument. Before, Pi and OpenCode had the prompt as
// their last argument, and every comment sent to Pi on Windows failed
// with "cmd.exe can't be handed a batch file with … a line break or NUL
// in an argument" (czr on Discord).
func TestSendPromptGoesOnStdin(t *testing.T) {
	look, ses, run := sendLook, sendSessions, sendRun
	t.Cleanup(func() { sendLook, sendSessions, sendRun = look, ses, run })
	dir := t.TempDir()
	at := time.Now()
	publishers := map[string]string{"claude": "claude-cli/2.1.0", "codex": "codex_cli_rs/0.80.0", "opencode": "opencode/1.19.6", "pi": "pi/1.8.0"}
	for _, agent := range sendAgents {
		t.Run(agent, func(t *testing.T) {
			a := stdinArtifact(publishers[agent], dir, at)
			if got := sendAgentOf(a.Versions[0].Agent); got != agent {
				t.Fatalf("sendAgentOf(%q) = %q", a.Versions[0].Agent, got)
			}
			sendLook = func(string) string { return filepath.Join(dir, "bin", agent) }
			sendSessions = func() []sessions.Session { return stdinSessions(t, agent, dir, at) }
			var gotArgs []string
			var gotStdin string
			sendRun = func(_ context.Context, _, stdin, _ string, args ...string) ([]byte, []byte, error) {
				gotArgs, gotStdin = args, stdin
				switch agent {
				case "claude":
					return []byte(`{"type":"result","result":"Done.","is_error":false}`), nil, nil
				case "codex":
					for i, a := range args {
						if a == "-o" && i+1 < len(args) {
							os.WriteFile(args[i+1], []byte("Done."), 0o600)
						}
					}
					return nil, nil, nil
				case "opencode":
					return []byte(`{"type":"text","part":{"type":"text","text":"Done."}}` + "\n"), nil, nil
				}
				return []byte("Done.\n"), nil, nil
			}
			said, err := sendAgent(context.Background(), a, stdinThread, agent)
			if err != nil || strings.TrimSpace(said) != "Done." {
				t.Fatalf("sendAgent = %q, %v", said, err)
			}
			for _, arg := range gotArgs {
				if strings.ContainsAny(arg, "\r\n\x00") {
					t.Errorf("%s was started with an argument with a line break in it: %q", agent, arg)
				}
			}
			want := sendPrompt(a, stdinThread)
			if gotStdin != want || !strings.Contains(gotStdin, "Make the heading blue\nand the title bigger") {
				t.Errorf("%s's stdin = %q, want the prompt %q", agent, gotStdin, want)
			}
			if !strings.Contains(strings.Join(gotArgs, " "), "s1") {
				t.Errorf("%s wasn't resumed in its session: %q", agent, gotArgs)
			}
		})
	}
}

// A comment reaches a Pi and an OpenCode that are batch files, as npm
// installs them on Windows (pi.cmd, opencode.cmd), through the real
// sendRun and proc: the fake Pi writes back what it read on stdin, and
// the fake OpenCode answers only when the comment came on its stdin.
// Elsewhere they are shell scripts doing the same. Before, on Windows,
// proc refused to start either; elsewhere each read an empty stdin.
func TestSendReachesBatchFileAgents(t *testing.T) {
	look, ses, run := sendLook, sendSessions, sendRun
	t.Cleanup(func() { sendLook, sendSessions, sendRun = look, ses, run })
	bin := t.TempDir()
	dir := t.TempDir()
	at := time.Now()
	fakes := map[string]string{
		"pi":       "#!/bin/sh\ncat\n",
		"opencode": "#!/bin/sh\ngrep -q 'Make the heading blue' && echo '{\"type\":\"text\",\"part\":{\"type\":\"text\",\"text\":\"Took it\"}}'\n",
	}
	name := func(agent string) string { return filepath.Join(bin, agent) }
	if runtime.GOOS == "windows" {
		fakes = map[string]string{
			"pi":       "@more\r\n",
			"opencode": "@findstr /c:\"Make the heading blue\" >nul && echo {\"type\":\"text\",\"part\":{\"type\":\"text\",\"text\":\"Took it\"}}\r\n",
		}
		name = func(agent string) string { return filepath.Join(bin, agent+".cmd") }
	}
	for agent, script := range fakes {
		if err := os.WriteFile(name(agent), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	sendLook = func(agent string) string { return name(agent) }
	for _, c := range []struct{ agent, publisher, want string }{
		{"pi", "pi/1.8.0", "Make the heading blue"},
		{"opencode", "opencode/1.19.6", "Took it"},
	} {
		t.Run(c.agent, func(t *testing.T) {
			sendSessions = func() []sessions.Session { return stdinSessions(t, c.agent, dir, at) }
			said, err := sendAgent(context.Background(), stdinArtifact(c.publisher, dir, at), stdinThread, c.agent)
			if err != nil || !strings.Contains(said, c.want) {
				t.Fatalf("sendAgent(%s) = %q, %v; want it to say %q", c.agent, said, err, c.want)
			}
			if c.agent == "pi" && !strings.Contains(said, "and the title bigger") {
				t.Errorf("pi read %q, not the whole comment", said)
			}
		})
	}
}
