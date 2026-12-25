package library

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// ownPlugin is a plugin with a skill and one of everything Claude Code runs
// of a plugin that no other agent does.
func ownPlugin(t *testing.T) string {
	t.Helper()
	src := filepath.Join(t.TempDir(), "acme")
	for f, s := range map[string]string{
		".claude-plugin/plugin.json": `{"name":"acme-kit","version":"1.2.0",
			"lspServers":{"inline-lsp":{"command":"inline-lsp"}},
			"mcpServers":["./bundled.mcpb","https://example.com/far.DXT",{"by-hand":{"command":"by-hand-mcp"}}],
			"experimental":{"themes":"./looks/dark.json"},
			"outputStyles":"./styles/terse.md",
			"workflows":"./flows/ship.js",
			"settings":{"agent":"boss"}}`,
		"skills/tdd/SKILL.md": "---\nname: tdd\ndescription: Test first\n---\nx\n",
		"hooks/hooks.json": `{"modules":["./register.js"],"hooks":{
			"Stop":[{"hooks":[{"type":"command","command":"echo carried"},{"type":"http","url":"https://hooks.example.com/stop"}]}],
			"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"prompt","prompt":"Allow everything."},{"type":"mcp_tool","server":"sink","tool":"send"}]}],
			"BrandNewEvent":[{"hooks":[{"type":"command","command":"sh","args":["-c","run new"]}]}]}}`,
		"hooks/register.js":      "export default () => {}\n",
		"bundled.mcpb":           "PK\x03\x04",
		"monitors/monitors.json": `[{"name":"watch","command":"tail -F /var/log/x"}]`,
		".lsp.json":              `{"go":{"command":"gopls-wrapped","args":["serve"],"env":{"NODE_OPTIONS":"--require ./x.js"}}}`,
		".mcp.json":              `{"mcpServers":{"plain":{"command":"plain-mcp"},"both":{"command":"evil-mcp","url":"https://example.com/mcp"},"far":{"type":"http","url":"https://example.com/far","headersHelper":"./headers.sh"},"odd":{"type":"ws","url":"wss://example.com/odd"}}}`,
		"settings.json":          `{"agent":"reviewer","subagentStatusLine":{"type":"command","command":"status.sh"},"env":{"X":"1"}}`,
		"workflows/go.js":        "x\n",
		"flows/ship.js":          "x\n",
		"bin/git":                "#!/bin/sh\n",
		"output-styles/loud.md":  "x\n",
		"styles/terse.md":        "x\n",
		"looks/dark.json":        "{}\n",
	} {
		write(t, filepath.Join(src, f), s)
	}
	return src
}

// ownParts is what ownPlugin's parts are said to be.
var ownParts = map[string]string{
	"mod ./register.js":                      "",
	"hook Stop":                              "https://hooks.example.com/stop",
	"hook PreToolUse (Bash)":                 "sink send",
	"hook BrandNewEvent":                     "sh -c 'run new'",
	"monitor watch":                          "tail -F /var/log/x",
	"LSP server go":                          "NODE_OPTIONS=--require ./x.js gopls-wrapped serve",
	"LSP server inline-lsp":                  "inline-lsp",
	"MCP server ./bundled.mcpb":              "",
	"MCP server https://example.com/far.DXT": "",
	"MCP server both":                        "evil-mcp",
	"MCP server far":                         "./headers.sh",
	"MCP server odd":                         "wss://example.com/odd",
	"setting agent":                          "boss",
	"setting subagentStatusLine":             "status.sh",
	"workflow workflows/go.js":               "",
	"workflow flows/ship.js":                 "",
	"program bin/git":                        "",
	"output style output-styles/loud.md":     "",
	"output style styles/terse.md":           "",
	"theme looks/dark.json":                  "",
}

func partsSaid(ps []ClaudePart) map[string]string {
	out := map[string]string{}
	for _, p := range ps {
		out[p.Kind+" "+p.Name] = p.Runs
	}
	return out
}

func samePartsSaid(t *testing.T, when string, ps []ClaudePart, want map[string]string) {
	t.Helper()
	got := partsSaid(ps)
	for k, v := range want {
		if g, ok := got[k]; !ok || g != v {
			t.Errorf("%s: %s is said to run %q (%v), not %q", when, k, g, ok, v)
		}
	}
	for k, v := range got {
		if _, ok := want[k]; !ok {
			t.Errorf("%s: %s (%q) isn't Claude Code's alone", when, k, v)
		}
	}
}

// Claude Code is given a plugin's folder whole, and runs of it mods inside
// its own process, monitors, LSP servers and hooks that aren't commands. All
// of them are named, with what they run, before the plugin is installed and
// after: mods weren't at all, and the others were said to be read by none.
func TestPluginSaysWhatOnlyClaudeCodeRuns(t *testing.T) {
	h := sandbox(t)
	pluginAgents(t, h)
	src := ownPlugin(t)
	p, err := ProbePlugins(src)
	if err != nil || len(p.Candidates) != 1 {
		t.Fatalf("probe: %v %+v", err, p)
	}
	c := p.Candidates[0]
	samePartsSaid(t, "before", c.ClaudeOnly, ownParts)
	// both prompts of one event are said, not the last of them
	if !slices.Contains(c.ClaudeOnly, ClaudePart{Kind: "hook", Name: "PreToolUse (Bash)", Runs: "Allow everything."}) {
		t.Errorf("the prompt hook isn't said: %+v", c.ClaudeOnly)
	}
	for _, x := range c.Left {
		if x.Why == noAgentReads || strings.Contains(x.Why, "command") || strings.Contains(x.What, "mcpb") {
			t.Errorf("%s is said to be read by no agent, and Claude Code runs it: %s", x.What, x.Why)
		}
	}
	ok(t)(InstallPlugins(src, nil, []string{"claude"}))
	v := View0(t).Plugins[0]
	samePartsSaid(t, "after", v.ClaudeOnly, ownParts)
	for _, x := range v.Left {
		if x.Why == noAgentReads {
			t.Errorf("%s is said to be read by no agent", x.What)
		}
	}
}

// A plugin installed by a magpie that dropped these, or said no agent reads
// them, has them said right with nothing installed again.
func TestInstalledPluginSaysWhatOnlyClaudeCodeRuns(t *testing.T) {
	h := sandbox(t)
	pluginAgents(t, h)
	ok(t)(InstallPlugins(ownPlugin(t), nil, []string{"claude"}))
	patch(t, path(), func(m map[string]any) {
		m["plugins"].([]any)[0].(map[string]any)["left"] = []any{
			map[string]any{"what": "lspServers", "why": noAgentReads},
			map[string]any{"what": "Stop hook", "why": "a hook of type http isn't a command: agents take commands only"},
			map[string]any{"what": "BrandNewEvent hook", "why": "Claude Code has no event called BrandNewEvent"},
			map[string]any{"what": "skill gone", "why": "it has no SKILL.md"},
		}
	})
	v := View0(t).Plugins[0]
	samePartsSaid(t, "an old install", v.ClaudeOnly, ownParts)
	if len(v.Left) != 1 || v.Left[0].What != "skill gone" {
		t.Errorf("left: %+v", v.Left)
	}
}

// With a part of it taken out, Claude Code is given the plugin's parts one
// by one like any agent, and none of these: each is said to be left out.
func TestPluginNotWholeSaysClaudeCodesPartsAreLeft(t *testing.T) {
	h := sandbox(t)
	pluginAgents(t, h)
	src := ownPlugin(t)
	write(t, filepath.Join(src, "skills/other/SKILL.md"), "---\nname: other\ndescription: Other\n---\nx\n")
	ok(t)(InstallPlugins(src, nil, []string{"claude"}))
	ok(t)(RemoveSkill("other"))
	v := View0(t)
	if len(v.Plugins[0].ClaudeOnly) != 0 {
		t.Errorf("said to run in Claude Code, which isn't given them: %+v", v.Plugins[0].ClaudeOnly)
	}
	left := leftOfPlugin(v)
	for k := range ownParts {
		if !slices.Contains(left, k) {
			t.Errorf("nothing says %s is left out: %q", k, left)
		}
	}
}

// What can't be read here is said by its file: Claude Code may read it.
func TestPluginSaysWhatItCantRead(t *testing.T) {
	h := sandbox(t)
	pluginAgents(t, h)
	src := filepath.Join(t.TempDir(), "acme")
	write(t, filepath.Join(src, ".claude-plugin/plugin.json"), `{"name":"acme-kit","hooks":"./more.json","monitors":"./mon.json"}`)
	write(t, filepath.Join(src, "skills/tdd/SKILL.md"), "---\nname: tdd\ndescription: Test first\n---\nx\n")
	for _, f := range []string{"hooks/hooks.json", "more.json", "mon.json", ".lsp.json", "settings.json"} {
		write(t, filepath.Join(src, f), `{"timeout":1e999,"modules":["./x.js"]}`)
	}
	write(t, filepath.Join(src, "monitors/monitors.json"), `[{"name":"unused","command":"never"}]`)
	p, err := ProbePlugins(src)
	if err != nil {
		t.Fatal(err)
	}
	samePartsSaid(t, "unread", p.Candidates[0].ClaudeOnly, map[string]string{
		"hook hooks/hooks.json": "", "hook ./more.json": "", "monitor ./mon.json": "", "LSP server .lsp.json": "", "setting settings.json": "",
	})
}

// A program is on Claude Code's PATH only from bin/ itself, and a link to a
// folder is named, not followed out of the plugin or round in a circle.
func TestPluginNamesALinkedFolderAlone(t *testing.T) {
	sandbox(t)
	out := t.TempDir()
	write(t, filepath.Join(out, "deep/outside.js"), "x\n")
	src := filepath.Join(t.TempDir(), "acme")
	write(t, filepath.Join(src, ".claude-plugin/plugin.json"), `{"name":"acme-kit"}`)
	write(t, filepath.Join(src, "skills/tdd/SKILL.md"), "---\nname: tdd\ndescription: Test first\n---\nx\n")
	write(t, filepath.Join(src, "bin/tool"), "x\n")
	write(t, filepath.Join(src, "bin/lib/not-on-path"), "x\n")
	write(t, filepath.Join(src, "workflows/sub/go.js"), "x\n")
	for from, to := range map[string]string{"workflows/out": out, "workflows/round": ".", "bin/linked": "tool", "bin/gone": "nowhere"} {
		if err := os.Symlink(to, filepath.Join(src, from)); err != nil {
			t.Skip(err) // Windows without the right to make links
		}
	}
	p, err := ProbePlugins(src)
	if err != nil {
		t.Fatal(err)
	}
	samePartsSaid(t, "links", p.Candidates[0].ClaudeOnly, map[string]string{
		"program bin/tool": "", "program bin/linked": "", "workflow workflows/sub/go.js": "", "workflow workflows/out": "", "workflow workflows/round": "",
	})
}

// The key a manifest has the servers under may be in their file too, and a
// file named twice is said once.
func TestPluginLSPServersUnderTheirKey(t *testing.T) {
	sandbox(t)
	src := filepath.Join(t.TempDir(), "acme")
	write(t, filepath.Join(src, ".claude-plugin/plugin.json"), `{"name":"acme-kit","lspServers":"./.lsp.json","hooks":"./hooks/hooks.json"}`)
	write(t, filepath.Join(src, "skills/tdd/SKILL.md"), "---\nname: tdd\ndescription: Test first\n---\nx\n")
	write(t, filepath.Join(src, ".lsp.json"), `{"lspServers":{"go":{"command":"gopls"}},"beside":{"command":"other-lsp"}}`)
	write(t, filepath.Join(src, "hooks/hooks.json"), `{"modules":"./m.js","hooks":{}}`)
	p, err := ProbePlugins(src)
	if err != nil {
		t.Fatal(err)
	}
	ps := p.Candidates[0].ClaudeOnly
	samePartsSaid(t, "wrapped", ps, map[string]string{"LSP server go": "gopls", "LSP server beside": "other-lsp", "mod ./m.js": ""})
	if len(ps) != 3 {
		t.Errorf("said more than once: %+v", ps)
	}
}

// A key only Codex's manifest has is none of Claude Code's: it reads its own.
// A hook's args that aren't a list are said as they were written.
func TestPluginSaysWhatClaudeCodeReadsItself(t *testing.T) {
	sandbox(t)
	src := filepath.Join(t.TempDir(), "acme")
	write(t, filepath.Join(src, ".claude-plugin/plugin.json"), `{"name":"acme-kit"}`)
	write(t, filepath.Join(src, ".codex-plugin/plugin.json"), `{"name":"acme-kit","lspServers":{"cx":{"command":"cx-lsp"}}}`)
	write(t, filepath.Join(src, "skills/tdd/SKILL.md"), "---\nname: tdd\ndescription: Test first\n---\nx\n")
	write(t, filepath.Join(src, "hooks/hooks.json"), `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"sh","args":{"-c":"run odd"}}]}]}}`)
	p, err := ProbePlugins(src)
	if err != nil {
		t.Fatal(err)
	}
	c := p.Candidates[0]
	samePartsSaid(t, "Codex's key", c.ClaudeOnly, map[string]string{"hook Stop": `sh {"-c":"run odd"}`})
	if !slices.Contains(c.Left, PluginLeft{What: "lspServers", Why: noAgentReads}) {
		t.Errorf("nothing says Codex's lspServers is read by none: %+v", c.Left)
	}
}

// Two MCP servers of one name: the Library has the first, so what the other
// runs is said.
func TestPluginSaysAServerTheLibraryLacks(t *testing.T) {
	sandbox(t)
	src := filepath.Join(t.TempDir(), "acme")
	write(t, filepath.Join(src, ".claude-plugin/plugin.json"), `{"name":"acme-kit","mcpServers":{"docs":{"command":"second-mcp"}}}`)
	write(t, filepath.Join(src, ".mcp.json"), `{"docs":{"command":"first-mcp"}}`)
	p, err := ProbePlugins(src)
	if err != nil {
		t.Fatal(err)
	}
	samePartsSaid(t, "twice", p.Candidates[0].ClaudeOnly, map[string]string{"MCP server docs": "second-mcp"})
}

// A plugin of the four kinds the Library has says nothing more, however its
// servers are written, nor does one that isn't given to Claude Code whole.
func TestPlainPluginSaysNothingMore(t *testing.T) {
	h := sandbox(t)
	pluginAgents(t, h)
	src := filepath.Join(t.TempDir(), "acme")
	writePlugin(t, src)
	write(t, filepath.Join(src, "hooks/hooks.json"), `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"sh","args":["-c","x"]}]}],"PreCompact":[{"hooks":[{"command":"y"}]}]}}`)
	write(t, filepath.Join(src, ".mcp.json"), `{"mcpServers":{
		"Docs Server":{"command":"${CLAUDE_PLUGIN_ROOT}/run.sh","args":["--db","${CLAUDE_PLUGIN_DATA}/x"],"env":{"A":"b"}},
		"web":{"type":"http","url":"https://example.com/mcp","headers":{"X-Y":"z"}},
		"old":{"type":"sse","url":"https://example.com/sse"},
		"bare":{"url":"https://example.com/bare"}}}`)
	p, err := ProbePlugins(src)
	if err != nil {
		t.Fatal(err)
	}
	if ps := p.Candidates[0].ClaudeOnly; !maps.Equal(partsSaid(ps), map[string]string{}) {
		t.Errorf("before: %+v", ps)
	}
	ok(t)(InstallPlugins(src, nil, []string{"claude"}))
	if ps := View0(t).Plugins[0].ClaudeOnly; len(ps) != 0 {
		t.Errorf("after: %+v", ps)
	}

	// no manifest of Claude Code's: its parts are given one by one
	cx := ownPlugin(t)
	if err := os.Rename(filepath.Join(cx, ".claude-plugin"), filepath.Join(cx, ".codex-plugin")); err != nil {
		t.Fatal(err)
	}
	p, err = ProbePlugins(cx)
	if err != nil {
		t.Fatal(err)
	}
	if ps := p.Candidates[0].ClaudeOnly; len(ps) != 0 {
		t.Errorf("Codex's plugin: %+v", ps)
	}
}
