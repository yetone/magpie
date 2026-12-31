package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// `magpie agent sync --help` prints its usage under either name, and a flag
// it doesn't know is refused, never taken for the agent or a profile.
func TestAgentSyncArgs(t *testing.T) {
	groupsHome(t)
	for _, args := range [][]string{{"agent", "sync", "--help"}, {"agents", "sync", "minimax-code", "-h"}} {
		if !helpAsked(args) {
			t.Errorf("%q: no help asked", args)
		}
		if got := helpFor(args); got != agentSyncUsage {
			t.Errorf("%q: help %q", args, got)
		}
	}
	if !strings.Contains(usage, "magpie agent sync <agent> [--profile <name>]") {
		t.Error("magpie's usage doesn't name it")
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, "usage:"},
		{[]string{"--profile", "x"}, "usage:"},
		{[]string{"minimax-code", "--models-only"}, "unknown flag --models-only"},
		{[]string{"minimax-code", "--profile"}, "needs a profile's name"},
		{[]string{"minimax-code", "--profile", "--yes"}, "needs a profile's name"},
		{[]string{"minimax-code", "--profile="}, "needs a profile's name"},
		{[]string{"minimax-code", "codex"}, "one agent at a time"},
		{[]string{"no-such-agent"}, "no-such-agent"},
		{[]string{"minimax-code", "--profile", "nope"}, `no profile "nope"`},
	} {
		var out bytes.Buffer
		if err := agentSyncTo(&out, c.args); err == nil || !strings.Contains(err.Error(), c.want) || out.Len() != 0 {
			t.Errorf("%q: %v, printed %q; want %q", c.args, err, out.String(), c.want)
		}
	}
}

// ZeroX2017 on X: one command that readies a profile before mcode is
// started on it, and touches no other.
func TestAgentSyncProfile(t *testing.T) {
	groupsHome(t)
	t.Setenv("MINIMAX_DATA_DIR", "")
	t.Setenv("MAVIS_DATA_DIR", "")
	home := os.Getenv("HOME")
	conf := func(dir string) string { return filepath.Join(home, dir, "config.yaml") }
	for _, d := range []string{".minimax", ".minimax-acp-workers", ".minimax-lab"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(conf(d), []byte("defaultModel: minimax/own-"+d+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	read := func(dir string) string {
		b, err := os.ReadFile(conf(dir))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	var out bytes.Buffer
	if err := agentSyncTo(&out, []string{"minimax-code", "--profile", "acp-workers"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "MiniMax Code · acp-workers has magpie's models") {
		t.Errorf("said %q", out.String())
	}
	if got := read(".minimax-acp-workers"); !strings.Contains(got, "a~only-a") || !strings.HasPrefix(got, "defaultModel: minimax/own-.minimax-acp-workers\n") {
		t.Errorf("the profile:\n%s", got)
	}
	for _, d := range []string{".minimax", ".minimax-lab"} {
		if got := read(d); got != "defaultModel: minimax/own-"+d+"\n" {
			t.Errorf("%s was written:\n%s", d, got)
		}
	}
	// again, by the row's id and with "=": nothing to write, and it says so
	was := read(".minimax-acp-workers")
	for _, args := range [][]string{{"minimax-code#acp-workers"}, {"mcode", "--profile=acp-workers"}} {
		out.Reset()
		if err := agentSyncTo(&out, args); err != nil || !strings.Contains(out.String(), "already has magpie's models") {
			t.Errorf("%q: %v, said %q", args, err, out.String())
		}
		if read(".minimax-acp-workers") != was {
			t.Errorf("%q wrote the file", args)
		}
	}
	// the default one isn't connected: connecting it would move its model
	out.Reset()
	if err := agentSyncTo(&out, []string{"mcode"}); err == nil || !strings.Contains(err.Error(), "isn't connected to magpie") {
		t.Errorf("the default one: %v, said %q", err, out.String())
	}
}
