package cli

import (
	"errors"
	"io"
	"os"
	"strings"

	"github.com/yetone/magpie/internal/agent"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
)

// agentSyncUsage is `magpie agent sync --help`.
const agentSyncUsage = `usage: magpie agent sync <agent> [--profile <name>]

  Brings magpie's models in one agent's own config up to date now, with each
  model's context window and thinking levels. Its default model, permissions
  and sessions stay as they are. magpie does this by itself for every
  connected agent while it runs; this is for a script that readies one
  before it starts it.

  --profile <name>   that profile of the agent (mcode --profile <name>), not
                     its default one. A MiniMax Code profile magpie isn't
                     connected to yet gets magpie's models beside its own.

  magpie sync        refreshes the models themselves, from their vendors
`

func agentSyncCmd(args []string) error { return agentSyncTo(os.Stdout, args) }

func agentSyncTo(out io.Writer, args []string) error {
	const usage = "usage: magpie agent sync <agent> [--profile <name>]"
	var id, profile string
	for i := 0; i < len(args); i++ {
		a, v, eq := strings.Cut(args[i], "=")
		switch {
		case a == "--profile":
			if !eq {
				if i++; i < len(args) {
					v = args[i]
				}
			}
			if v == "" || strings.HasPrefix(v, "-") {
				return errors.New("--profile needs a profile's name")
			}
			profile = v
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("unknown flag %s (magpie agent sync --help)", args[i])
		case id != "":
			return fmt.Errorf("one agent at a time: %q and %q", id, args[i])
		default:
			id = args[i]
		}
	}
	if id == "" {
		return errors.New(usage)
	}
	all := agent.All()
	a, err := agent.FindIn(all, id)
	if err != nil {
		return err
	}
	if a, err = agent.ProfileIn(all, a, profile); err != nil {
		return err
	}
	changed, err := a.SyncNow()
	if err != nil {
		return err
	}
	if !changed {
		fmt.Fprintf(out, "%s already has magpie's models as they are now (%s).\n", a.Name, a.Path)
		return nil
	}
	fmt.Fprintf(out, "%s has magpie's models as they are now (%s). A session that is open reads them when it is started again.\n", a.Name, a.Path)
	return nil
}
