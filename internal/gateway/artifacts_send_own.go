package gateway

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// ownServers are the agents whose command may hand a run to a server that
// is already up, and the flag that has it start one of its own. OpenCode 2
// gives every run to its background service while that runs; Antigravity
// has a shared server from 1.6.0 on, which its settings can have every
// start attach to. What the agent then calls comes from that server, which
// no comment started, so sentRunOf finds no run behind it and holds it to
// nothing (#12172).
var ownServers = map[string]struct {
	help []string // what prints the flags the run takes
	flag string
	has  string // a flag of every version magpie can send to
}{
	"opencode": {[]string{"run", "--help"}, "--standalone", "--format"},
	"agy":      {[]string{"--help"}, "--no-server", "--settings"},
}

// agentHelp is what the agent at bin prints when run with args; a var for
// tests.
var agentHelp = func(ctx context.Context, bin string, args ...string) string {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := proc.ProbeContext(ctx, bin, args...)
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	out, _ := proc.CombinedOutputOf(cmd)
	return string(out)
}

// ownServer is the arguments that keep the run of the agent at bin in
// processes of its own, none for a version that has no server to share. A
// version without the flag refuses it, so the program's help says which it
// is. One whose help can't be read is not run: its calls might be held to
// nothing.
func ownServer(ctx context.Context, agent, bin string) ([]string, error) {
	o, ok := ownServers[agent]
	if !ok {
		return nil, nil
	}
	said := agentHelp(ctx, bin, o.help...)
	switch {
	case namesFlag(said, o.flag):
		return []string{o.flag}, nil
	case namesFlag(said, o.has):
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("%s didn't say which options it has, so the comment wasn't sent to it. Send it again.", sendAgentNames[agent])
}

// namesFlag is whether a help text has flag, and not only a longer one it
// is part of.
func namesFlag(help, flag string) bool {
	return regexp.MustCompile(`(?:^|[^\w-])` + regexp.QuoteMeta(flag) + `(?:$|[^\w-])`).MatchString(help)
}
