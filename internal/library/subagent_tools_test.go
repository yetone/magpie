package library

import (
	"path/filepath"
	"strings"
	"testing"
)

// A plugin subagent's tools: and disallowedTools: (#6137, bolin12) reach
// Claude Code's agent file, each tool of the plugin's own server named as
// Claude Code sees it here: the hub's name while the hub gives Claude Code
// the server, the server's own entry's when it is kept direct, and the
// library's name for a server it renamed. Every other name goes as
// written; one of the plugin's that names no server of it is listed in
// Left and goes as written, so no tool has it. Codex isn't given them.
func TestPluginSubagentTools(t *testing.T) {
	h := sandbox(t)
	pluginAgents(t, h)
	src := filepath.Join(t.TempDir(), "my-plugin")
	write(t, filepath.Join(src, ".claude-plugin/plugin.json"), `{"name":"my-plugin","version":"1.0.0"}`)
	write(t, filepath.Join(src, ".mcp.json"), `{"mcpServers":{"my-server":{"command":"srv"},"my-server-admin":{"command":"adm"}}}`)
	write(t, filepath.Join(src, "agents/reader.md"), "---\nname: reader\ndescription: Reads records\n"+
		"tools: mcp__plugin_my-plugin_my-server__read_records, mcp__plugin_my-plugin_my-server-admin__list, Read, Bash(git diff:*, git log:*), mcp__plugin_my-plugin_gone__x\n"+
		"disallowedTools:\n  - mcp__plugin_my-plugin_my-server__delete_records\n  - Write\n---\nYou read records.\n")
	// a server of the user's own by the plugin's server's name: the
	// plugin's is taken in as my-plugin-my-server
	ok(t)(SaveServer("", Server{Name: "my-server", Transport: "stdio", Command: "mine", Agents: []string{}}))

	res := ok(t)(InstallPlugins(src, nil, []string{"claude", "codex"}))
	if len(res.Installed) != 1 {
		t.Fatalf("installed: %+v", res)
	}
	v := View0(t)
	left := ""
	for _, l := range v.Plugins[0].Left {
		left += l.What + ": " + l.Why + "\n"
	}
	if !strings.Contains(left, "mcp__plugin_my-plugin_gone__x") {
		t.Errorf("a tool of no server of the plugin isn't listed in Left:\n%s", left)
	}
	agentFile := filepath.Join(h, ".claude/agents/reader.md")
	direct := `tools: ["mcp__my-plugin-my-server__read_records", "mcp__my-server-admin__list", "Read", "Bash(git diff:*, git log:*)", "mcp__plugin_my-plugin_gone__x"]`
	deny := `disallowedTools: ["mcp__my-plugin-my-server__delete_records", "Write"]`
	if got := read(t, agentFile); !strings.Contains(got, direct) || !strings.Contains(got, deny) {
		t.Errorf("with the hub off, Claude Code's subagent:\n%s\nwant\n%s\n%s", got, direct, deny)
	}
	if got := read(t, filepath.Join(h, ".codex/agents/reader.toml")); strings.Contains(got, "read_records") || strings.Contains(got, "tools") {
		t.Errorf("Codex was given the tools:\n%s", got)
	}

	ok(t)(SetMCPHub(true))
	hub := `tools: ["mcp__magpie__my-plugin-my-server__read_records", "mcp__magpie__my-server-admin__list", "Read", "Bash(git diff:*, git log:*)", "mcp__plugin_my-plugin_gone__x"]`
	if got := read(t, agentFile); !strings.Contains(got, hub) || !strings.Contains(got, `"mcp__magpie__my-plugin-my-server__delete_records"`) {
		t.Errorf("through the hub, Claude Code's subagent:\n%s\nwant\n%s", got, hub)
	}
	ok(t)(ServerHub("my-server-admin", true))
	if got := read(t, agentFile); !strings.Contains(got, `"mcp__magpie__my-plugin-my-server__read_records", "mcp__my-server-admin__list"`) {
		t.Errorf("a server kept direct, Claude Code's subagent:\n%s", got)
	}

	// an edit of the subagent on the page keeps them
	s := *View0(t).Subagents[0].Subagent
	s.Description = "Reads records, carefully"
	s.Tools, s.Disallowed = nil, nil
	ok(t)(SaveSubagent(s.Name, s))
	if got := read(t, agentFile); !strings.Contains(got, "carefully") || !strings.Contains(got, `"mcp__magpie__my-plugin-my-server__read_records"`) {
		t.Errorf("after an edit on the page:\n%s", got)
	}
}
