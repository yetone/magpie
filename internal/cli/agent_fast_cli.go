package cli

import (
	"strings"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/provider"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
)

// magpie <agent> fast <provider/model> [on|off|ultra]: the agent's fast
// pick of a model (#954), what the bolt beside it in the agent's model
// list sets (POST /api/agent-fast), from a terminal (#4860).

// agentFastForm reports whether rest, the words after the agent, are the
// fast form. Three words or more are never anything else. One or two
// are where "fast" names no field of the agent's (Aside's fast role
// keeps magpie aside fast <model>), and "fast" alone only where no field
// offers it as a value either, the model's included.
func agentFastForm(a *agent.Agent, rest []string) bool {
	if len(rest) == 0 || !strings.EqualFold(rest[0], "fast") {
		return false
	}
	if len(rest) > 2 || len(a.Fields) == 0 {
		return true
	}
	if a.Field("fast") != nil || modelAlias(a, "fast") {
		return false
	}
	if len(rest) == 2 {
		return true
	}
	vals := a.Values()
	for _, f := range a.Fields {
		if f.Options == nil {
			continue
		}
		for _, o := range f.Options(vals) {
			if o.Value == "fast" {
				return false
			}
		}
	}
	return true
}

// agentFast says or sets whether a's requests for a model are sent in its
// vendor's fast mode, under the agent its model lists are kept for
// (ListsFor), as the picker's fastFor names it. It goes through
// provider.SetFastTier as the window does, so a model with no fast mode
// magpie can ask for, or Ultrafast where no account offers it, is refused
// there. Off takes any model, one whose provider is gone too.
func agentFast(a *agent.Agent, args []string) error {
	form := fmt.Sprintf("magpie %s fast <provider/model> [on|off|ultra]", a.ID)
	if len(a.Fields) == 0 {
		return fmt.Errorf("%s has no model list in magpie to send fast", a.Name)
	}
	id := a.ListsFor()
	if len(args) == 0 {
		picks := provider.FastPicks(id)
		if len(picks) == 0 {
			fmt.Println("none", muted.Render("· "+form))
		}
		for _, ref := range picks {
			fmt.Println(ref+":", fastPickWord(id, ref))
		}
		return nil
	}
	if len(args) > 2 {
		return fmt.Errorf("too many arguments: %s", form)
	}
	pid, model, err := splitModelRef(args[0])
	if err != nil {
		return err
	}
	ref := pid + "/" + model
	if len(args) == 1 {
		fmt.Println(ref+":", fastPickWord(id, ref), muted.Render("· "+form))
		return nil
	}
	tier := ""
	switch strings.ToLower(strings.TrimSpace(args[1])) {
	case "on", "yes", "true":
		tier = "priority"
	case "off", "no", "false":
	case "ultra", "ultrafast":
		tier = "ultrafast"
	default:
		return fmt.Errorf("magpie %s fast %s on|off|ultra, not %q", a.ID, ref, args[1])
	}
	if err := provider.SetFastTier(id, ref, tier); err != nil {
		return err
	}
	fmt.Println(green.Render("✓"), bold.Render(a.Name), muted.Render("fast"), ref, fastPickWord(id, ref))
	return nil
}

// fastPickWord is how agentFast says the agent's pick of ref is sent:
// ultra, on or off.
func fastPickWord(id, ref string) string {
	switch {
	case provider.IsUltraPick(id, ref):
		return "ultra"
	case provider.IsFastPick(id, ref):
		return "on"
	}
	return "off"
}
