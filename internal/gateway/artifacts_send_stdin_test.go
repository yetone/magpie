package gateway

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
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
	look, ses, run, start := sendLook, sendSessions, sendRun, SendStart
	t.Cleanup(func() { sendLook, sendSessions, sendRun, SendStart = look, ses, run, start })
	SendStart = nil
	helpSays(t, allFlags)
	featuresSay(t, codexOff)
	dir := t.TempDir()
	at := time.Now()
	publishers := map[string]string{"claude": "claude-cli/2.1.0", "codex": "codex_cli_rs/0.80.0", "opencode": "opencode/1.19.6", "pi": "pi/1.8.0", "dsh": "dsh-mcp-client", "agy": "antigravity-client"}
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
			sendRun = func(_ context.Context, _, stdin string, _ []string, _ string, args ...string) ([]byte, []byte, error) {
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
				case "agy":
					return []byte(`{"event":"init"}` + "\n" + `{"event":"result","result":{"conversation_id":"s1","status":"SUCCESS","response":"Done."}}` + "\n"), nil, nil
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
			if agent == "agy" {
				// agy reads stream-json: one user event a line
				var e struct {
					Event   string
					Message struct{ Content string }
				}
				if strings.Count(gotStdin, "\n") != 1 || json.Unmarshal([]byte(gotStdin), &e) != nil || e.Event != "user" {
					t.Fatalf("agy's stdin = %q, not one stream-json user event", gotStdin)
				}
				gotStdin = e.Message.Content
			}
			if gotStdin != want || !strings.Contains(gotStdin, "Make the heading blue\nand the title bigger") {
				t.Errorf("%s's stdin = %q, want the prompt %q", agent, gotStdin, want)
			}
			if !strings.Contains(strings.Join(gotArgs, " "), "s1") {
				t.Errorf("%s wasn't resumed in its session: %q", agent, gotArgs)
			}
		})
	}
}

// A comment reaches a Pi, an OpenCode and a dsh that are batch files, as
// npm installs them on Windows (pi.cmd, opencode.cmd, dsh.cmd), and an
// agy as one too, through the real sendRun and proc: the fake Pi and dsh
// write back what they read on stdin, and the fake OpenCode and agy
// answer only when the comment came on their stdin, agy only with the
// variables SendStart gives it, and both only when started with the flag
// their help names. Elsewhere they are shell scripts doing the same. Before, on Windows, proc refused to start Pi or OpenCode;
// elsewhere each read an empty stdin.
func TestSendReachesBatchFileAgents(t *testing.T) {
	look, ses, run, start := sendLook, sendSessions, sendRun, SendStart
	t.Cleanup(func() { sendLook, sendSessions, sendRun, SendStart = look, ses, run, start })
	SendStart = func(agent string) ([]string, []string) {
		if agent != "agy" {
			return nil, nil
		}
		return []string{"MAGPIE_SEND_TEST=on"}, []string{"--model", "magpie/m"}
	}
	bin := t.TempDir()
	dir := t.TempDir()
	at := time.Now()
	fakes := map[string]string{
		"pi":       "#!/bin/sh\n[ \"$*\" = --help ] && echo '--session, --extension' && exit\ncase \"$*\" in *--extension*) ;; *) exit 3 ;; esac\ncat\n",
		"opencode": "#!/bin/sh\n[ \"$*\" = 'run --help' ] && echo '--format, --standalone' && exit\ncase \"$*\" in *--standalone*) ;; *) exit 3 ;; esac\ngrep -q 'Make the heading blue' && echo '{\"type\":\"text\",\"part\":{\"type\":\"text\",\"text\":\"Took it\"}}'\n",
		"dsh":      "#!/bin/sh\n[ \"$*\" = --help ] && echo '--profile, --patch' && exit\ncase \"$*\" in *--patch*) ;; *) exit 3 ;; esac\ncat\n",
		"agy":      "#!/bin/sh\n[ \"$*\" = --help ] && echo '--settings, --no-server' >&2 && exit 2\ncase \"$*\" in *--no-server*) ;; *) exit 3 ;; esac\n[ \"$MAGPIE_SEND_TEST\" = on ] || exit 1\ngrep -q 'Make the heading blue' && echo '{\"event\":\"result\",\"result\":{\"status\":\"SUCCESS\",\"response\":\"Took it\"}}'\n",
	}
	name := func(agent string) string { return filepath.Join(bin, agent) }
	if runtime.GOOS == "windows" {
		fakes = map[string]string{
			"pi":       "@if \"%~1\"==\"--help\" (echo --session, --extension& exit /b 0)\r\n@echo %* | findstr /c:\"--extension\" >nul || exit /b 3\r\n@more\r\n",
			"opencode": "@if \"%~2\"==\"--help\" (echo --format, --standalone& exit /b 0)\r\n@echo %* | findstr /c:\"--standalone\" >nul || exit /b 3\r\n@findstr /c:\"Make the heading blue\" >nul && echo {\"type\":\"text\",\"part\":{\"type\":\"text\",\"text\":\"Took it\"}}\r\n",
			"dsh":      "@if \"%~1\"==\"--help\" (echo --profile, --patch& exit /b 0)\r\n@echo %* | findstr /c:\"--patch\" >nul || exit /b 3\r\n@more\r\n",
			"agy":      "@if \"%~1\"==\"--help\" (echo --settings, --no-server 1>&2& exit /b 2)\r\n@echo %* | findstr /c:\"--no-server\" >nul || exit /b 3\r\n@if not \"%MAGPIE_SEND_TEST%\"==\"on\" exit /b 1\r\n@findstr /c:\"Make the heading blue\" >nul && echo {\"event\":\"result\",\"result\":{\"status\":\"SUCCESS\",\"response\":\"Took it\"}}\r\n",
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
		{"dsh", "dsh-mcp-client", "Make the heading blue"},
		{"agy", "antigravity-client", "Took it"},
	} {
		t.Run(c.agent, func(t *testing.T) {
			sendSessions = func() []sessions.Session { return stdinSessions(t, c.agent, dir, at) }
			said, err := sendAgent(context.Background(), stdinArtifact(c.publisher, dir, at), stdinThread, c.agent)
			if err != nil || !strings.Contains(said, c.want) {
				t.Fatalf("sendAgent(%s) = %q, %v; want it to say %q", c.agent, said, err, c.want)
			}
			if (c.agent == "pi" || c.agent == "dsh") && !strings.Contains(said, "and the title bigger") {
				t.Errorf("%s read %q, not the whole comment", c.agent, said)
			}
		})
	}
}

// A Claude Code a comment goes to may use the artifact tools by the name
// its session has them under: the router's tools/list names them
// <server>__<tool>, behind the entry magpie. Before, the run was allowed
// mcp__magpie__publish_artifact, a name no tool has, so with the MCP
// router on it edited the page and could never publish it: "Claude
// requested permissions to use mcp__magpie__magpie-artifacts__publish_artifact,
// but you haven't granted it yet." (czr on Discord).
func TestSendClaudeMayPublishBehindTheRouter(t *testing.T) {
	look, ses, run, start := sendLook, sendSessions, sendRun, SendStart
	t.Cleanup(func() { sendLook, sendSessions, sendRun, SendStart = look, ses, run, start })
	SendStart = nil
	dir, at := t.TempDir(), time.Now()
	sendLook = func(string) string { return filepath.Join(dir, "bin", "claude") }
	sendSessions = func() []sessions.Session { return stdinSessions(t, "claude", dir, at) }
	var allowed []string
	sendRun = func(_ context.Context, _, _ string, _ []string, _ string, args ...string) ([]byte, []byte, error) {
		if i := slices.Index(args, "--allowedTools"); i >= 0 && i+1 < len(args) {
			allowed = strings.Split(args[i+1], ",")
		}
		return []byte(`{"type":"result","result":"Done.","is_error":false}`), nil, nil
	}
	if _, err := sendAgent(context.Background(), stdinArtifact("claude-cli/2.1.0", dir, at), stdinThread, "claude"); err != nil {
		t.Fatal(err)
	}
	// every tool the artifacts server lists, as the router names it
	var ts []HubTool
	for _, v := range artifactsMCPTools() {
		name, _ := v.(map[string]any)["name"].(string)
		ts = append(ts, HubTool{Server: artifactsServerName, Tool: name})
	}
	all := map[string]string{} // by each name a session may have it under
	for _, h := range hubNamed(ts) {
		all["mcp__magpie__"+h.name] = h.Tool
		all["mcp__magpie-artifacts__"+h.Tool] = h.Tool
	}
	may := []string{"publish_artifact", "read_artifact", "list_artifacts", "artifact_guide", "artifact_data", "artifact_check"}
	for name, tool := range all {
		if want := slices.Contains(may, tool); slices.Contains(allowed, name) != want {
			t.Errorf("%s allowed = %v, want %v: %q", name, !want, want, allowed)
		}
	}
	if len(ts) < len(may) {
		t.Fatalf("the artifacts server lists only %d tools", len(ts))
	}
	// and no MCP name that is none of these tools: the artifacts server as
	// a whole would allow deleting a page and sharing it at a public link,
	// and the router as a whole, or its call_tool and run_code, every
	// server's tools
	for _, name := range allowed {
		if strings.HasPrefix(name, "mcp__") && all[name] == "" {
			t.Errorf("%s is allowed, and is none of the artifact tools", name)
		}
	}
}
