package gateway

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// allFlags is a help that names every flag ownServer and takesModule look
// for.
const allFlags = "--format --standalone --settings --no-server --session --extension --profile --patch"

// helpSays has every agent's help print said, and gives what was asked.
func helpSays(t *testing.T, said string) *[][]string {
	t.Helper()
	old := agentHelp
	t.Cleanup(func() { agentHelp = old })
	var asked [][]string
	agentHelp = func(_ context.Context, bin string, args ...string) string {
		asked = append(asked, append([]string{bin}, args...))
		return said
	}
	return &asked
}

// A comment's run of an agent that may share a server is started with a
// server of its own, so what it calls is known for the comment's (#12172).
// On macOS, with its background service up, OpenCode 2.5.1's `opencode run`
// had the service call the artifact tools, its parent launchd; with
// --standalone a child of the run did. The helps are the lines OpenCode
// 1.19.6, 2.0.0 and 2.7.0 and Antigravity 1.6.7 print.
func TestSentRunHasItsOwnServer(t *testing.T) {
	look, ses, run, start := sendLook, sendSessions, sendRun, SendStart
	t.Cleanup(func() { sendLook, sendSessions, sendRun, SendStart = look, ses, run, start })
	SendStart = nil
	dir, at := t.TempDir(), time.Now()
	const (
		oc1    = "      --format       format: default (formatted) or json (raw JSON events)\n      --attach       attach to a running opencode server (e.g., http://localhost:4096)      [string]\n"
		oc20   = "  --standalone            Run with a private server instead of the background service\n  --server string         Connect to a server URL instead of the background service\n  --format choice         Output format (choices: default, json)\n"
		oc27   = "  --format choice           Output format (choices: default, json)\n  --print-logs    Print logs to stderr (server logs require --standalone)\n  --standalone    Run with a private server instead of the background service\n"
		agyNew = "  --no-server                     Run with an embedded language server instead of attaching to or starting a shared server\n  --server                        Attach to a running shared CLI server (fail if none is running)\n  --settings                      Settings for this session only, never saved\n"
		agyOld = "  --settings                      Settings for this session only, never saved\n"
	)
	for _, c := range []struct {
		name, agent, publisher, help, flag string
		refused                            bool
	}{
		{"opencode 1", "opencode", "opencode/1.19.6", oc1, "", false},
		{"opencode 2.0", "opencode", "opencode/2.0.0", oc20, "--standalone", false},
		{"opencode 2.7", "opencode", "opencode/2.7.0", oc27, "--standalone", false},
		{"agy with a shared server", "agy", "antigravity-client", agyNew, "--no-server", false},
		{"agy before it", "agy", "antigravity-client", agyOld, "", false},
		{"opencode says nothing", "opencode", "opencode/2.7.0", "", "", true},
		{"opencode says something else", "opencode", "opencode/2.7.0", "Error: opencode.json: unexpected token\n", "", true},
		{"agy says nothing", "agy", "antigravity-client", "", "", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			bin := filepath.Join(dir, "bin", c.agent)
			sendLook = func(string) string { return bin }
			sendSessions = func() []sessions.Session { return stdinSessions(t, c.agent, dir, at) }
			asked := helpSays(t, c.help)
			var runs [][]string
			sendRun = func(_ context.Context, _, _ string, _ []string, _ string, args ...string) ([]byte, []byte, error) {
				runs = append(runs, args)
				if c.agent == "agy" {
					return []byte(`{"event":"result","result":{"conversation_id":"s1","status":"SUCCESS","response":"Done."}}` + "\n"), nil, nil
				}
				return []byte(`{"type":"text","part":{"type":"text","text":"Done."}}` + "\n"), nil, nil
			}
			said, err := sendAgent(context.Background(), stdinArtifact(c.publisher, dir, at), stdinThread, c.agent)
			if want := [][]string{append([]string{bin}, ownServers[c.agent].help...)}; !slices.EqualFunc(*asked, want, slices.Equal) {
				t.Errorf("asked %q, want %q", *asked, want)
			}
			if c.refused {
				if err == nil || !strings.Contains(err.Error(), "wasn't sent") || len(runs) != 0 {
					t.Errorf("sendAgent = %q, %v, after %q", said, err, runs)
				}
				return
			}
			if err != nil || said != "Done." || len(runs) != 1 {
				t.Fatalf("sendAgent = %q, %v, after %q", said, err, runs)
			}
			for _, f := range []string{"--standalone", "--no-server"} {
				if got := slices.Contains(runs[0], f); got != (f == c.flag) {
					t.Errorf("started with %q; %s is in it: %v", runs[0], f, got)
				}
			}
			if !slices.Contains(runs[0], "s1") {
				t.Errorf("not in the publisher's session: %q", runs[0])
			}
		})
	}
}

// A flag is named by itself, not by a longer one.
func TestNamesFlag(t *testing.T) {
	for help, want := range map[string]bool{
		"--no-server": true, "  --no-server  Run": true, "[--no-server]": true, "--no-server=false": true, "(needs --no-server)": true,
		"": false, "--no-servers": false, "--no-server-log": false, "--x--no-server": false, "--server": false,
	} {
		if got := namesFlag(help, "--no-server"); got != want {
			t.Errorf("namesFlag(%q) = %v", help, got)
		}
	}
}
