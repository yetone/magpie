package sessions

import "encoding/json"

// What wrote a user turn, when the agent's own file says a program did and
// not a person (#9006): an orchestrator's prompt, a scheduled task's, a
// headless run's, another session's message. Memory reads what the user
// said; a program's prompt read as theirs became their profile and rules.
// Only an agent's own word for it counts; an agent whose file says nothing
// has every turn read as a person's, as before.

// ccBy is what wrote a Claude Code user line, "" for a person or a line
// that doesn't say. turn is the line's turnOrigin, origin its
// origin.kind, prompt its promptSource and entry its entrypoint.
//
// A turnOrigin or origin of "human" is a person's, and any other but
// "sdk" a program's own (scheduled, peer, task_notification,
// auto_continuation, host_synthetic, system). "sdk" says only that the
// turn came in through the SDK, as an app's chat does too (Zed's
// external agent and others start Claude Code as sdk-ts), so it is
// decided by the entrypoint, as a line older than turnOrigin is: a
// headless `claude -p` (sdk-cli), Claude Code serving MCP (mcp) and its
// GitHub Action are programs; the CLI, the desktop app and an SDK app
// (sdk-ts, sdk-py) are read as a person.
func ccBy(entry, turn, prompt, origin string) string {
	switch {
	case turn == "human", origin == "human":
		return ""
	case turn != "" && turn != "sdk" && turn != "unknown":
		return turn
	case origin != "":
		return origin
	case prompt == "system":
		return prompt
	}
	switch entry {
	case "sdk-cli", "mcp", "claude-code-github-action":
		return entry
	}
	return ""
}

// ccOriginKind is a Claude Code line's origin.kind, "" when it has none
// or it isn't an object.
func ccOriginKind(raw json.RawMessage) string {
	var o struct {
		Kind string `json:"kind"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &o) != nil {
		return ""
	}
	return o.Kind
}

// cxBy is what wrote a Codex session's user turns, from its session_meta
// line: `codex exec` (source exec, originator codex_exec), Codex served
// as an MCP server to another agent (mcp) and a subagent are programs;
// the CLI, the IDE extension and the app (cli, vscode) are read as a
// person, as is a source not known.
func cxBy(source json.RawMessage, originator string) string {
	var name string
	if json.Unmarshal(source, &name) == nil {
		switch name {
		case "exec", "mcp":
			return name
		}
	} else if role, _ := codexSource(source); role == codexRoleSubagent {
		return "subagent"
	}
	if originator == "codex_exec" {
		return "exec"
	}
	return ""
}
