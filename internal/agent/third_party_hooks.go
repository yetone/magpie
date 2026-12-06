package agent

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filememo"
)

// integrationOnly recognizes config files that third-party hook installers
// can create with no agent installed (#5302). It is used by both detection
// gates: rejecting Path alone lets the same file back in through Dir.
// Unknown, empty and malformed configs stay evidence, as before.
func (a *Agent) integrationOnly(p string) bool {
	if a.Path == "" || filepath.Clean(p) != filepath.Clean(a.Path) || a.ID != "kimi" && a.ID != "openclaw" {
		return false
	}
	parse := kimiHooksOnly
	if a.ID == "openclaw" {
		parse = pingIslandOnly
	}
	only, err := filememo.Read("agent integration-only hooks "+a.ID, p, parse)
	return err == nil && only
}

func kimiHooksOnly(b []byte) (bool, error) {
	var cfg map[string][]map[string]any
	if err := edit.UnmarshalTOML(b, &cfg); err != nil {
		return false, err
	}
	hooks := cfg["hooks"]
	if len(cfg) != 1 || len(hooks) == 0 {
		return false, nil
	}
	for _, hook := range hooks {
		command, _ := hook["command"].(string)
		event, _ := hook["event"].(string)
		if !kimiIntegrationCommand(command) {
			return false, nil
		}
		switch event {
		case "SessionStart", "SessionEnd", "UserPromptSubmit", "PreToolUse", "PostToolUse", "PostToolUseFailure", "PermissionRequest", "Stop", "StopFailure", "Interrupt", "SubagentStart", "SubagentStop", "Notification", "PreCompact":
		default:
			return false, nil
		}
		for key, value := range hook {
			switch key {
			case "command", "event":
			case "matcher":
				if _, ok := value.(string); !ok {
					return false, nil
				}
			case "timeout":
				if n, ok := value.(int64); !ok || n <= 0 || n > 600 {
					return false, nil
				}
			default:
				return false, nil
			}
		}
	}
	return true, nil
}

// These are invocations of the known integration, never just a mention of
// its path inside a user command. Keep unrecognized shell wrappers visible.
func kimiIntegrationCommand(command string) bool {
	command = strings.TrimSpace(command)
	if path, ok := strings.CutSuffix(command, " --source kimi"); ok && integrationScript(path, ".codeisland/codeisland-bridge") {
		return true
	}
	if integrationScript(command, ".orca/agent-hooks/kimi-hook.sh") || integrationScript(strings.TrimPrefix(command, "/bin/sh "), ".orca/agent-hooks/kimi-hook.sh") {
		return true
	}
	return orcaKimiHook(command)
}

// orcaKimiHook reports whether command is one of the forms Orca's
// wrapPosixHookCommand has written for its Kimi hook script, whole, so an
// extra user command is not hidden with it: `if [ -x 'p' ]` (its first
// version), the file-guarded form with either stdin drain, and since Orca
// 1.4.262 that form behind its pane guard.
func orcaKimiHook(command string) bool {
	rest, ok := strings.CutPrefix(command, "if ")
	if !ok {
		return false
	}
	rest = strings.TrimPrefix(rest, `[ -n "${ORCA_PANE_KEY-}${ORCA_AGENT_PANE-}" ] && `)
	path, _, found := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(rest, "[ -f "), "[ -x "), " ]")
	if !found || !integrationScript(path, ".orca/agent-hooks/kimi-hook.sh") || path[0] != '\'' {
		return false
	}
	if command == "if [ -x "+path+" ]; then /bin/sh "+path+"; fi" {
		return true
	}
	guards := "[ -f " + path + " ] && [ -r " + path + " ] && [ -x " + path + " ]"
	for _, drain := range []string{"{ command -p cat 2>/dev/null || cat; } >/dev/null 2>&1 || :", "cat >/dev/null 2>&1 || :"} {
		tail := guards + "; then /bin/sh " + path + "; else " + drain + "; fi"
		if command == "if "+tail || command == `if [ -n "${ORCA_PANE_KEY-}${ORCA_AGENT_PANE-}" ] && `+tail {
			return true
		}
	}
	return false
}

func integrationScript(token, suffix string) bool {
	quoted := len(token) >= 2 && (token[0] == '\'' && token[len(token)-1] == '\'' || token[0] == '"' && token[len(token)-1] == '"')
	if quoted {
		token = token[1 : len(token)-1]
	}
	return (strings.HasPrefix(token, "/") || strings.HasPrefix(token, "~/")) &&
		strings.HasSuffix(token, "/"+suffix) && !strings.ContainsAny(token, "'\"\r\n$`;&|<>") &&
		(quoted || !strings.ContainsAny(token, " \t"))
}

// Only the disabled Ping Island entry from the report is known to add no
// agent settings. Enabled integrations and any other key stay conservative.
func pingIslandOnly(b []byte) (bool, error) {
	var value any
	if err := json.Unmarshal(b, &value); err != nil {
		return false, err
	}
	for _, key := range []string{"hooks", "internal", "entries", "ping-island-openclaw", "enabled"} {
		object, ok := value.(map[string]any)
		if !ok || len(object) != 1 {
			return false, nil
		}
		value, ok = object[key]
		if !ok {
			return false, nil
		}
	}
	enabled, ok := value.(bool)
	return ok && !enabled, nil
}
