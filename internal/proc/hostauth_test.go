package proc

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// startedWith runs this test binary as a magpie started with env added to
// its own, and gives back the environment it is left with once it has
// started: what every program it starts inherits.
func startedWith(t *testing.T, env ...string) map[string]string {
	t.Helper()
	cmd := Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(append(slices.Clone(os.Environ()), env...), "MAGPIE_PROC_ENV=1")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("the started binary: %v", err)
	}
	got := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		k, v, _ := strings.Cut(strings.TrimRight(line, "\r"), "=")
		got[strings.ToUpper(k)] = v
	}
	return got
}

// Claude Desktop marks the whole tree it starts as signed in by the host
// (czr on Discord): a claude magpie started under it inherited
// CLAUDE_CODE_HOST_AUTH_ENV_VAR with no token behind it and said "Not
// logged in". magpie takes the marks out as it starts, so nothing it
// starts sees them.
func TestHostAuthMarksLeftBehind(t *testing.T) {
	got := startedWith(t,
		"CLAUDE_CODE_PROVIDER_MANAGED_BY_HOST=1",
		"CLAUDE_CODE_HOST_AUTH_ENV_VAR=ANTHROPIC_AUTH_TOKEN",
		"CLAUDE_CODE_SDK_HAS_HOST_AUTH_REFRESH=1",
		"CLAUDE_CODE_HOST_AUTH_ASK_AT_START=1",
		"CLAUDE_CODE_OAUTH_TOKEN_FILE_DESCRIPTOR=3",
		"ANTHROPIC_AUTH_TOKEN=the-hosts-token",
		"CLAUDE_CONFIG_DIR=/the/users/own",
		"MAGPIE_HOSTAUTH_KEPT=yes",
	)
	for _, k := range append(slices.Clone(hostAuthMarks), "ANTHROPIC_AUTH_TOKEN") {
		if v, ok := got[k]; ok {
			t.Errorf("%s=%s reached what magpie starts", k, v)
		}
	}
	for k, want := range map[string]string{"CLAUDE_CONFIG_DIR": "/the/users/own", "MAGPIE_HOSTAUTH_KEPT": "yes"} {
		if got[k] != want {
			t.Errorf("%s = %q, want the user's %q kept", k, got[k], want)
		}
	}
}

// Without CLAUDE_CODE_PROVIDER_MANAGED_BY_HOST the host manages no
// provider: a token the user set is theirs and stays, as Claude Code
// keeps it for its own children. A name that is no credential stays
// even when the host does manage it.
func TestHostAuthKeepsTheUsersOwn(t *testing.T) {
	got := startedWith(t,
		"CLAUDE_CODE_HOST_AUTH_ENV_VAR=ANTHROPIC_AUTH_TOKEN",
		"ANTHROPIC_AUTH_TOKEN=the-users-token",
	)
	if _, ok := got["CLAUDE_CODE_HOST_AUTH_ENV_VAR"]; ok {
		t.Error("CLAUDE_CODE_HOST_AUTH_ENV_VAR reached what magpie starts")
	}
	if got["ANTHROPIC_AUTH_TOKEN"] != "the-users-token" {
		t.Errorf("ANTHROPIC_AUTH_TOKEN = %q, want the user's kept", got["ANTHROPIC_AUTH_TOKEN"])
	}

	got = startedWith(t,
		"CLAUDE_CODE_PROVIDER_MANAGED_BY_HOST=1",
		"CLAUDE_CODE_HOST_AUTH_ENV_VAR=MAGPIE_HOSTAUTH_NOT_A_TOKEN",
		"MAGPIE_HOSTAUTH_NOT_A_TOKEN=kept",
	)
	if got["MAGPIE_HOSTAUTH_NOT_A_TOKEN"] != "kept" {
		t.Errorf("a variable that is no credential was taken out: %q", got["MAGPIE_HOSTAUTH_NOT_A_TOKEN"])
	}
}
