package library

import (
	"path/filepath"
	"slices"
	"testing"
)

// These are independent startup fields in the agents' own decoders:
// Grok/Kigi's McpServerConfig, Hermes' _discover_and_register_server and
// Crush's MCPConfig/createSession. A tool-call timeout is a separate value
// (Crush has none), never a substitute for the startup timeout (#3536).
var startupAgents = []struct{ id, key, call string }{
	{"grok", "startup_timeout_sec", "tool_timeout_sec"},
	{"grok-app", "startup_timeout_sec", "tool_timeout_sec"},
	{"kigi", "startup_timeout_sec", "tool_timeout_sec"},
	{"hermes", "connect_timeout", "timeout"},
	{"crush", "timeout", ""},
}

func startupSandbox(t *testing.T) string {
	t.Helper()
	h := sandbox(t)
	t.Setenv("GROK_APP_HOME", filepath.Join(h, "grok-app-data"))
	t.Setenv("HERMES_HOME", filepath.Join(h, ".hermes"))
	for _, rel := range []string{".grok/config.toml", ".kigi/config.toml", "grok-app-data/agent-home/config.toml", ".hermes/config.yaml"} {
		write(t, filepath.Join(h, rel), "")
	}
	holdCLI(t, h, "hermes")
	return h
}

// SaveServer writes actual config files, then an unchanged sync must still
// carry the new startup value: encode alone would miss the behind check.
func TestAgentStartupTimeoutFollowsLibrary(t *testing.T) {
	startupSandbox(t)
	ids := []string{"grok", "grok-app", "kigi", "hermes", "crush", "claude"}
	for _, transport := range []string{"stdio", "http"} {
		srv := Server{Name: "slow-" + transport, Transport: transport, Command: "npx", URL: "https://example.invalid/mcp", Agents: ids, CallTimeout: 120}
		if transport == "stdio" {
			srv.URL = ""
		} else {
			srv.Command = ""
		}
		ok(t)(SaveServer("", srv))
		for _, n := range []int{1, 73, maxStartupTimeout, 0} {
			srv.StartupTimeout = n
			_, err := SaveServer(srv.Name, srv)
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range startupAgents {
				e := entryOf(t, c.id, srv.Name)
				if e == nil || n > 0 && !isNumber(e[c.key], float64(n)) || n == 0 && e[c.key] != nil {
					t.Errorf("%s %s: startup %d did not reach %s: %v", c.id, transport, n, c.key, e)
				}
				if c.call != "" && !isNumber(e[c.call], 120) {
					t.Errorf("%s %s: startup changed tool timeout: %v", c.id, transport, e)
				}
			}
			if e := entryOf(t, "claude", srv.Name); e["startup_timeout_sec"] != nil || e["connect_timeout"] != nil || !isNumber(e["timeout"], 120000) {
				t.Errorf("startup changed Claude Code's tool timeout: %v", e)
			}
		}
	}
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range startupAgents {
		if i := slices.IndexFunc(v.Agents, func(a AgentView) bool { return a.ID == c.id }); i < 0 || !v.Agents[i].Startup {
			t.Errorf("%s: the editor is not told it takes the startup timeout", c.id)
		}
	}
}

// A hand edit before or after magpie's write owns that startup field;
// taking it out lets the Library write again. Existing Applied.Startup
// records remain in seconds, as for Codex before other agents had one.
func TestAgentStartupTimeoutKeepsUsers(t *testing.T) {
	startupSandbox(t)
	srv := Server{Name: "slow", Transport: "stdio", Command: "npx", Agents: []string{"grok", "grok-app", "kigi", "hermes", "crush"}, CallTimeout: 120}
	ok(t)(SaveServer("", srv))
	set := func(n int) {
		t.Helper()
		for _, c := range startupAgents {
			f := targetByID(c.id).MCP
			e := entryOf(t, c.id, "slow")
			delete(e, c.key)
			if n > 0 {
				e[c.key] = n
			}
			e["note"] = "my setting"
			var o ordered
			for k, v := range e {
				o = append(o, kv{k, v})
			}
			if err := f.putEntry(&srv, o); err != nil {
				t.Fatal(err)
			}
		}
	}
	want := func(n float64) {
		t.Helper()
		for _, c := range startupAgents {
			e := entryOf(t, c.id, "slow")
			if !isNumber(e[c.key], n) || e["note"] != "my setting" {
				t.Fatalf("%s %s = %v, want %v with the user's other fields kept: %v", c.id, c.key, e[c.key], n, e)
			}
			if c.call != "" && !isNumber(e[c.call], 120) {
				t.Fatalf("%s: startup overwrote the tool timeout: %v", c.id, e)
			}
		}
	}
	set(90)
	srv.StartupTimeout = 20
	ok(t)(SaveServer("slow", srv))
	want(90)
	set(0)
	ok(t)(Sync())
	want(20)
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range startupAgents {
		if got := l.Applied[c.id].Startup["slow"]; got != 20 {
			t.Fatalf("%s: Applied.Startup = %v, want 20 seconds", c.id, got)
		}
	}
	srv.StartupTimeout = 25
	ok(t)(SaveServer("slow", srv))
	want(25)
	set(75)
	for _, n := range []int{30, 0} {
		srv.StartupTimeout = n
		ok(t)(SaveServer("slow", srv))
		want(75)
	}
}
