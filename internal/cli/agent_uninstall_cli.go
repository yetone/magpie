package cli

import (
	"bufio"
	"errors"
	"io"
	"os"
	"strings"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gui"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
)

// agentUninstallUsage is `magpie agents uninstall --help`.
const agentUninstallUsage = `usage: magpie agents uninstall <agent> [--sessions] [--yes]

  Uninstalls the agent's CLI with the package manager that installed it
  (npm, bun, pnpm or Homebrew), then takes magpie out of its config, as
  Disconnect does. Only a CLI whose install magpie can tell is offered,
  and nothing is deleted by path: the agent's own folder, settings and
  sign-in stay.

  --sessions   also move the agent's sessions in magpie to its trash
  --yes        uninstall without asking first
`

func agentUninstallCmd(args []string) error {
	return agentUninstallTo(os.Stdout, os.Stdin, args)
}

// agentUninstallTo is `magpie agents uninstall`, args after "uninstall".
// A flag it doesn't know is refused, never taken for the agent.
func agentUninstallTo(out io.Writer, in io.Reader, args []string) error {
	var id string
	yes, trash := false, false
	for _, a := range args {
		switch {
		case a == "--yes" || a == "-y":
			yes = true
		case a == "--sessions":
			trash = true
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("unknown flag %s (magpie agents uninstall --help)", a)
		case id != "":
			return fmt.Errorf("one agent at a time: %q and %q", id, a)
		default:
			id = a
		}
	}
	if id == "" {
		return errors.New("usage: magpie agents uninstall <agent> [--sessions] [--yes]")
	}
	a, err := agent.Find(id)
	if err != nil {
		return err
	}
	command, err := a.UninstallCommand()
	if err != nil {
		return err
	}
	if !yes {
		fmt.Fprintf(out, "This runs: %s\n", command)
		if trash {
			fmt.Fprintf(out, "and moves %s's sessions in magpie to its trash.\n", a.Name)
		}
		fmt.Fprintf(out, "Uninstall %s? [y/N] ", a.Name)
		line, _ := bufio.NewReader(in).ReadString('\n')
		if s := strings.ToLower(strings.TrimSpace(line)); s != "y" && s != "yes" {
			fmt.Fprintln(out)
			return errors.New("nothing was uninstalled")
		}
	}
	res, err := a.UninstallCLI()
	var ue *agent.UninstallError
	if errors.As(err, &ue) && ue.Output != "" {
		fmt.Fprintln(out, ue.Output)
	}
	if err != nil {
		return err
	}
	if res.Still != "" {
		fmt.Fprintf(out, "Ran %s, and %s is still found at %s: another copy, installed some other way.\n", res.Command, a.Name, res.Still)
		return nil
	}
	fmt.Fprintf(out, "Uninstalled %s (%s).\n", a.Name, res.Command)
	if res.Disconnected {
		fmt.Fprintf(out, "magpie was taken out of %s's config.\n", a.Name)
	}
	if res.DisconnectError != "" {
		fmt.Fprintf(out, "magpie couldn't be taken out of %s's config: %s\n", a.Name, res.DisconnectError)
	}
	if trash {
		t := gui.TrashAgentSessions(a.ID)
		fmt.Fprintf(out, "%d of its sessions moved to magpie's trash.\n", len(t.Deleted))
		for _, r := range t.Refused {
			fmt.Fprintf(out, "  %s left: %s\n", r.ID, r.Error)
		}
	}
	return nil
}
