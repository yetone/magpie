package gateway

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/yetone/magpie/internal/mcprelay"
)

// magpie's settings (gandli on X: so many settings that an AI could tune
// them) are an MCP server an agent the user picks in Library → MCP can
// mount: it reads how magpie is set up (agents and their models,
// providers with no key or token, routing groups, settings) and changes
// what the Agents page's pickers and Settings › Models change, through the
// same saves. Streamable HTTP at SettingsMCPPath, served as SearchMCPPath
// is (serveMCP), to the agents on this computer alone, as `magpie
// settings` and `magpie <agent> <model>` are, and given as `magpie mcp
// settings`. Its tools are internal/settingsmcp's (SettingsMCP): the
// gateway doesn't know the agents.

// SettingsMCPPath is where the settings MCP server is served.
const SettingsMCPPath = mcprelay.SettingsPath

const settingsServerName = "magpie-settings"

// heldSettings is what a held gateway key is told by the settings server.
const heldSettings = "this gateway key is held to a budget, models or accounts, so it isn't told how this magpie is set up, nor changes it"

// SettingsTools are the settings server's tools.
type SettingsTools interface {
	// Tools are the tools as tools/list gives them.
	Tools() []any
	// Call runs the tool name with its arguments: what it says, or why it
	// did nothing.
	Call(ctx context.Context, name string, args json.RawMessage) (string, error)
}

// SettingsMCP is set by internal/settingsmcp; nil, the server has no tools.
var SettingsMCP SettingsTools

func (s *Server) settingsMCP(w http.ResponseWriter, r *http.Request) {
	// how this computer's magpie is set up, and a change to it: only an
	// agent on this computer, which could run magpie's commands itself.
	// Another computer's gateway key, a tunnel and a web page, even one
	// Settings lists, are turned away.
	if !local(r) || fromBrowser(r) {
		http.Error(w, "magpie's settings MCP server answers the agents on this computer alone", http.StatusForbidden)
		return
	}
	// a gateway key held to a budget, models or accounts is someone
	// else's to use: it isn't told the providers, nor moves the agents
	if refuseHeld(w, r, heldSettings) {
		return
	}
	serveMCP(w, r, "magpie's settings", settingsServerName, 1<<20, s.settingsMCPCall)
}

// settingsToolNames are the settings server's tools' names, for the
// picker of what a gateway key may use (OwnMCPTools).
func settingsToolNames() []string {
	if SettingsMCP == nil {
		return nil
	}
	var out []string
	for _, t := range SettingsMCP.Tools() {
		if m, ok := t.(map[string]any); ok {
			if n, ok := m["name"].(string); ok {
				out = append(out, n)
			}
		}
	}
	return out
}

func (s *Server) settingsMCPCall(r *http.Request, m mcpMessage) (any, map[string]any) {
	switch m.Method {
	case "initialize":
		return map[string]any{
			"protocolVersion": mcpVersion(m),
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": settingsServerName, "title": "Magpie Settings", "version": Version},
			"instructions": "How magpie is set up on this computer: the agents and the models each is on, the providers and their models, the routing groups, and the settings. " +
				"Read it before suggesting a change. A change is made only when the user asks for it, and says what it changed. " +
				"Keys, tokens and sign-ins are never read or written here, and nothing is removed.",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		tools := []any{}
		if SettingsMCP != nil {
			tools = SettingsMCP.Tools()
		}
		return map[string]any{"tools": tools}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(m.Params, &p); err != nil {
			return nil, map[string]any{"code": -32602, "message": "invalid params: " + err.Error()}
		}
		if SettingsMCP == nil {
			return toolResult("this magpie has no settings tools", true), nil
		}
		known := false
		for _, n := range settingsToolNames() {
			known = known || n == p.Name
		}
		if !known {
			return nil, map[string]any{"code": -32602, "message": "unknown tool " + p.Name}
		}
		said, err := SettingsMCP.Call(r.Context(), p.Name, p.Arguments)
		if err != nil {
			return toolResult(err.Error(), true), nil
		}
		return toolResult(said, false), nil
	}
	return nil, map[string]any{"code": -32601, "message": "method not found: " + m.Method}
}
