package library

import (
	"fmt"
	"strings"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/lazyre"
)

// A Claude Code plugin's subagent can say which tools it may use (tools:)
// and which it may not (disallowedTools:), Claude Code's own agent front
// matter (code.claude.com/docs/en/plugins-reference, agents). A tool of
// one of the plugin's own MCP servers is named there as Claude Code names
// a plugin's: mcp__plugin_<plugin>_<server>__<tool>. Through magpie the
// server is the library's, so the name Claude Code sees is the hub's,
// mcp__magpie__<server>__<tool> (gateway.HubToolName), or with the server
// kept direct its own entry's, mcp__<server>__<tool>. Each such name is
// kept as the server and tool (SubagentTool) and written as Claude Code
// sees it when the subagent's file is (#6137, bolin12): the server's way
// can change after the plugin is installed. Every other name (Read,
// Bash(git status:*), another plugin's tool) goes as written. A name of
// this plugin's that is no server of it is listed in Left and goes as
// written too: no tool has it here, as none has in Claude Code, and an
// allow list it was all of still allows nothing else.
//
// Only Claude Code is given them: no other agent magpie writes a subagent
// for names tools the same way.

// SubagentTool is a tool a subagent names: Name as written, or a library
// server's Tool.
type SubagentTool struct {
	Name   string `json:"name,omitempty"`
	Server string `json:"server,omitempty"`
	Tool   string `json:"tool,omitempty"`
}

// toolList is a tools: line, a list or one string of names split at its
// commas, a comma in a rule's ( ) kept: Bash(git diff:*), Read.
func toolList(v any) []string {
	var out []string
	add := func(s string) {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	switch x := v.(type) {
	case string:
		depth, from := 0, 0
		for i, r := range x {
			switch r {
			case '(':
				depth++
			case ')':
				if depth > 0 {
					depth--
				}
			case ',':
				if depth == 0 {
					add(x[from:i])
					from = i + 1
				}
			}
		}
		add(x[from:])
	case []any:
		for _, e := range x {
			add(plStr(e))
		}
	}
	return out
}

// claudeMCPChars are those Claude Code takes out of a server's name in
// its tools' names (normalizeNameForMCP): anything but letters, digits, _
// and -, each made _.
var claudeMCPChars = lazyre.New(`[^a-zA-Z0-9_-]`)

func claudeMCPName(s string) string { return claudeMCPChars.ReplaceAllString(s, "_") }

// pluginSubagentTools reads s's tools: and disallowedTools: once p's
// servers are read. names are the plugin's names Claude Code may have
// named its tools by: its manifest's and the library's.
func pluginSubagentTools(s *Subagent, p *plLoaded, names []string) {
	read := func(raw []string, what string) []SubagentTool {
		var out []SubagentTool
	next:
		for _, n := range raw {
			for _, pn := range names {
				if pn == "" {
					continue
				}
				pre := "mcp__" + claudeMCPName("plugin_"+pn+"_")
				if !strings.HasPrefix(n, pre) {
					continue
				}
				// the longest server name that fits: one may hold another's
				best := ""
				for _, sv := range p.servers {
					sp := "mcp__" + claudeMCPName("plugin_"+pn+"_"+sv.Name) + "__"
					if strings.HasPrefix(n, sp) && len(n) > len(sp) && len(sv.Name) > len(best) {
						best = sv.Name
					}
				}
				if best == "" {
					why := "it names a tool of none of this plugin's MCP servers"
					for _, sv := range p.servers {
						if n == "mcp__"+claudeMCPName("plugin_"+pn+"_"+sv.Name) {
							why = "a whole server's tools aren't named yet, only each tool"
						}
					}
					p.left = append(p.left, PluginLeft{What: fmt.Sprintf("subagent %s's %s %s", s.Name, what, n), Why: why})
					break
				}
				out = append(out, SubagentTool{Server: best, Tool: n[len("mcp__"+claudeMCPName("plugin_"+pn+"_"+best)+"__"):]})
				continue next
			}
			out = append(out, SubagentTool{Name: n})
		}
		return out
	}
	s.Tools, s.Disallowed = read(s.rawTools, "tool"), read(s.rawDeny, "disallowed tool")
	s.rawTools, s.rawDeny = nil, nil
}

// subagentToolNames are ts as Claude Code names them here: a server's tool
// through the hub's entry while the hub gives Claude Code the server, its
// own entry's name otherwise.
func (l *Library) subagentToolNames(ts []SubagentTool) []string {
	var out []string
	for _, t := range ts {
		if t.Server == "" {
			out = append(out, t.Name)
			continue
		}
		if sv := l.server(t.Server); sv != nil && l.MCPHub && inHub(sv, "claude") {
			out = append(out, "mcp__"+HubEntry+"__"+gateway.HubToolName(t.Server, t.Tool))
			continue
		}
		out = append(out, "mcp__"+claudeMCPName(t.Server)+"__"+t.Tool)
	}
	return out
}
