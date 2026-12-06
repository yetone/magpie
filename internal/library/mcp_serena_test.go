package library

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// wifibaby4u on X: `serena start-mcp-server --context claude-code
// --project-from-cwd`, the line Serena's docs give for Claude Code, is
// one Library server given to every agent. Each agent is told it is
// itself.
func TestSerenaContextPerAgent(t *testing.T) {
	reporter := "serena start-mcp-server --context claude-code --project-from-cwd"
	market := "uvx -p 3.13 serena-agent start-mcp-server --project-from-cwd --context desktop-app"
	for _, c := range []struct{ line, agents, want string }{
		{reporter, "claude", reporter},
		{reporter, "codex", "serena start-mcp-server --context codex --project-from-cwd"},
		{reporter, "claude#work", reporter},
		{reporter, "codex@wsl:Ubuntu", "serena start-mcp-server --context codex --project-from-cwd"},
		{reporter, "cursor", "serena start-mcp-server --context ide --project-from-cwd"},
		{reporter, "claude-desktop", "serena start-mcp-server --context desktop-app --project-from-cwd"},
		// an agent Serena has no context for keeps the line
		{reporter, "gemini", reporter},
		{market, "claude", "uvx -p 3.13 serena-agent start-mcp-server --project-from-cwd --context claude-code"},
		{market, "claude-desktop", market},
		{market, "opencode", market},
		// none written: the agent's own goes after start-mcp-server
		{"serena start-mcp-server --project-from-cwd", "codex", "serena start-mcp-server --context codex --project-from-cwd"},
		{"serena start-mcp-server", "claude-desktop", "serena start-mcp-server"},
		{"serena start-mcp-server", "gemini", "serena start-mcp-server"},
		{"uvx --from git+https://github.com/oraios/serena serena start-mcp-server", "claude",
			"uvx --from git+https://github.com/oraios/serena serena start-mcp-server --context claude-code"},
		{"uvx serena-agent@latest start-mcp-server --context=codex", "claude", "uvx serena-agent@latest start-mcp-server --context=claude-code"},
		{`C:\Users\me\.local\bin\serena.exe start-mcp-server`, "codex", `C:\Users\me\.local\bin\serena.exe start-mcp-server --context codex`},
		{"docker run --rm -i ghcr.io/oraios/serena:latest serena start-mcp-server --transport stdio", "codex",
			"docker run --rm -i ghcr.io/oraios/serena:latest serena start-mcp-server --context codex --transport stdio"},
		// a generic or custom context is the user's
		{"serena start-mcp-server --context ide", "claude", "serena start-mcp-server --context ide"},
		{"serena start-mcp-server --context=agent", "codex", "serena start-mcp-server --context=agent"},
		{"serena start-mcp-server --context /home/me/mine.yml", "codex", "serena start-mcp-server --context /home/me/mine.yml"},
		// one file two agents read holds one line: theirs when they agree
		{reporter, "claude codebuddy", reporter},
		{"serena start-mcp-server", "claude codebuddy", "serena start-mcp-server"},
		{"serena start-mcp-server", "agy antigravity", "serena start-mcp-server --context antigravity"},
		// not Serena
		{"other start-mcp-server --context claude-code", "codex", "other start-mcp-server --context claude-code"},
		{"serena --help", "codex", "serena --help"},
	} {
		f := strings.Fields(c.line)
		s := &Server{Name: "serena", Transport: "stdio", Command: f[0], Args: f[1:]}
		was := slices.Clone(s.Args)
		got := forSerena(s, strings.Fields(c.agents)...)
		if line := strings.Join(append([]string{got.Command}, got.Args...), " "); line != c.want {
			t.Errorf("%q for %s:\n got %s\nwant %s", c.line, c.agents, line, c.want)
		}
		if !slices.Equal(s.Args, was) {
			t.Errorf("%q for %s: the library's server changed to %v", c.line, c.agents, s.Args)
		}
	}
	if s := (&Server{Name: "serena", Transport: "http", URL: "http://localhost:9121/mcp"}); forSerena(s, "codex") != s {
		t.Error("a URL was changed")
	}
}

func serenaArgs(t *testing.T, e map[string]any, who string) string {
	t.Helper()
	if e == nil {
		t.Fatalf("%s has no serena entry", who)
	}
	return fmt.Sprint(e["args"])
}

// Each agent's own file has its context; library.json keeps the line as
// the user wrote it, with the router off and with Serena kept direct.
func TestSerenaContextInEachAgentsFile(t *testing.T) {
	h := sandbox(t)
	t.Cleanup(hubStopAll)
	line := []string{"start-mcp-server", "--context", "claude-code", "--project-from-cwd"}
	ok(t)(SaveServer("", Server{Name: "serena", Transport: "stdio", Command: "serena", Args: line, Agents: []string{"claude", "codex", "gemini"}}))
	check := func(when string) {
		t.Helper()
		want := map[string]string{
			"claude": "[start-mcp-server --context claude-code --project-from-cwd]",
			"codex":  "[start-mcp-server --context codex --project-from-cwd]",
			"gemini": "[start-mcp-server --context claude-code --project-from-cwd]",
		}
		for id, w := range want {
			e, err := targetByID(id).MCP.entries()
			if err != nil {
				t.Fatal(err)
			}
			if got := serenaArgs(t, e["serena"], id); got != w {
				t.Errorf("%s: %s is given %s, want %s", when, id, got, w)
			}
		}
		l, err := load()
		if err != nil {
			t.Fatal(err)
		}
		if s := l.server("serena"); s == nil || !slices.Equal(s.Args, line) {
			t.Errorf("%s: the library's line is %v", when, s)
		}
	}
	check("router off")
	ok(t)(ServerHub("serena", true))
	if _, err := SetMCPHub(true); err != nil {
		t.Fatal(err)
	}
	check("router on, serena direct")
	// synced again, neither file is written again
	files := []string{filepath.Join(h, ".claude.json"), filepath.Join(h, ".codex", "config.toml")}
	var before []string
	for _, f := range files {
		before = append(before, read(t, f))
	}
	if _, err := Sync(); err != nil {
		t.Fatal(err)
	}
	for i, f := range files {
		if read(t, f) != before[i] {
			t.Errorf("synced again, %s was written again:\n%s\nthen\n%s", f, before[i], read(t, f))
		}
	}
	check("synced again")
}

// Codex on magpie is given a shared command server at /mcp/run, which
// magpie starts: with Codex's context too, before a sync and after.
func TestSerenaContextRunForCodex(t *testing.T) {
	sandbox(t)
	resetRuns(t)
	ok(t)(SaveServer("", Server{Name: "serena", Transport: "stdio", Command: "serena", Args: []string{"start-mcp-server"}, Agents: []string{"codex"}}))
	runs.Lock()
	runs.given = nil
	runs.Unlock()
	spec, found := runSpecOf("serena")
	if !found || !slices.Equal(spec.Args, []string{"start-mcp-server", "--context", "codex"}) {
		t.Fatalf("/mcp/run starts %v (%v)", spec.Args, found)
	}
}

// A project's file is its agent's: Claude Code's .mcp.json says
// claude-code and Codex's config.toml codex. CodeBuddy reads .mcp.json
// too, so with both on it the line stays as written.
func TestSerenaContextInProjects(t *testing.T) {
	_, proj := mcpProject(t)
	ok(t)(SaveServer("", Server{Name: "serena", Transport: "stdio", Command: "serena", Args: []string{"start-mcp-server", "--project-from-cwd"}}))
	ok(t)(ProjectServer(proj, "serena", []string{"claude", "codex"}))
	m := servers(t, filepath.Join(proj, ".mcp.json"), "mcpServers")
	if got := serenaArgs(t, m["serena"].(map[string]any), ".mcp.json"); got != "[start-mcp-server --context claude-code --project-from-cwd]" {
		t.Errorf(".mcp.json: %s", got)
	}
	e, err := (&mcpFile{Path: filepath.Join(proj, ".codex", "config.toml"), Format: fmtCodex}).entries()
	if err != nil {
		t.Fatal(err)
	}
	if got := serenaArgs(t, e["serena"], "config.toml"); got != "[start-mcp-server --context codex --project-from-cwd]" {
		t.Errorf(".codex/config.toml: %s", got)
	}
	ok(t)(ProjectServer(proj, "serena", []string{"claude", "codebuddy"}))
	m = servers(t, filepath.Join(proj, ".mcp.json"), "mcpServers")
	if got := serenaArgs(t, m["serena"].(map[string]any), ".mcp.json"); got != "[start-mcp-server --project-from-cwd]" {
		t.Errorf(".mcp.json read by Claude Code and CodeBuddy: %s", got)
	}
}

// Serena from Discover is each agent's own: started in its folder, with
// its context, and not the router's one started from home.
func TestSerenaInstallsDirect(t *testing.T) {
	sandbox(t)
	ok(t)(InstallServer("io.github.oraios/serena", nil, []string{"claude"}))
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(l.MCP, func(s *Server) bool { return serenaAt(s) >= 0 })
	if i < 0 || l.MCP[i].Hub != HubDirect {
		t.Fatalf("serena installed as %+v", l.MCP)
	}
}
