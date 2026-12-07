package proc

import (
	"os"
	"slices"
	"strings"
)

// A Claude Code started by a host app (Claude Desktop, an SDK program) is
// told in its environment that the host signs it in: the host hands its
// own child the credential over the SDK protocol or a file descriptor,
// never in the environment, and the child waits for it instead of reading
// its own login. Claude Desktop sets these for the whole tree it starts,
// magpie's MCP servers included, so a claude magpie started under it (a
// comment sent to Claude Code, the bridge, a sign-in) inherited the marks
// with no credential behind them and said "Not logged in" (czr on
// Discord). magpie is no such host: what it starts signs in on its own.
//
// The names are Claude Code 2.1.332's: what its own child environment
// drops when CLAUDE_CODE_PROVIDER_MANAGED_BY_HOST is on (the marks, and
// the credential the host named), and the descriptors it never passes on
// (a descriptor number means nothing in a process magpie starts).
// CLAUDE_CODE_PROVIDER_MANAGED_BY_HOST alone turns a signed-in claude -p
// into "Not logged in · Please run /login".
var hostAuthMarks = []string{
	"CLAUDE_CODE_PROVIDER_MANAGED_BY_HOST",
	"CLAUDE_CODE_HOST_AUTH_ENV_VAR",
	"CLAUDE_CODE_SDK_HAS_HOST_AUTH_REFRESH",
	"CLAUDE_CODE_HOST_AUTH_ASK_AT_START",
	"CLAUDE_CODE_HOST_AUTH_REFRESH_TIMEOUT_MS",
	"CLAUDE_CODE_HOST_CREDS_FILE",
	"CLAUDE_CODE_LAUNCHER_RUNS_API_KEY_HELPER",
	"CLAUDE_CODE_HOST_GATEWAY_LINEAGE",
	"CLAUDE_CODE_OAUTH_TOKEN_FILE_DESCRIPTOR",
	"CLAUDE_CODE_GATEWAY_TOKEN_FILE_DESCRIPTOR",
	"CLAUDE_CODE_API_KEY_FILE_DESCRIPTOR",
	"CLAUDE_CODE_WEBSOCKET_AUTH_FILE_DESCRIPTOR",
	"CCR_AGENT_PROXY_TOKEN_FILE_DESCRIPTOR",
}

// hostCredentials are the variables CLAUDE_CODE_HOST_AUTH_ENV_VAR may
// name that hold a credential (Claude Code's own list). One of them set
// while the host manages the provider is the host's, for its child; a
// name outside the list is never taken out.
var hostCredentials = []string{
	"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_OAUTH_TOKEN",
	"AWS_BEARER_TOKEN_BEDROCK", "ANTHROPIC_FOUNDRY_API_KEY",
	"ANTHROPIC_FOUNDRY_AUTH_TOKEN", "ANTHROPIC_AWS_API_KEY",
}

func init() { LeaveHostAuth() }

// LeaveHostAuth takes a host app's sign-in marks out of magpie's own
// environment, so nothing magpie starts inherits them. It runs as magpie
// starts (init); what else a user set stays.
func LeaveHostAuth() {
	if on(os.Getenv("CLAUDE_CODE_PROVIDER_MANAGED_BY_HOST")) {
		if k := strings.ToUpper(strings.TrimSpace(os.Getenv("CLAUDE_CODE_HOST_AUTH_ENV_VAR"))); slices.Contains(hostCredentials, k) {
			os.Unsetenv(k)
		}
	}
	for _, k := range hostAuthMarks {
		os.Unsetenv(k)
	}
}

// on is Claude Code's reading of a flag: 1, true, yes or on.
func on(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}
