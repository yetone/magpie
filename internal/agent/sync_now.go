package agent

import (
	"bytes"
	"fmt"
	"os"
	"strings"
)

// SyncNow brings magpie's models in a's own files up to date at once, as a
// sync's round does for every agent (syncRound): the entry magpie has there,
// with each model's context window and thinking levels, and nothing beside
// it. An agent not connected yet that can take magpie's models beside its
// own (Join: a MiniMax Code profile) gets them, and the model it starts on
// stays; any other is refused, since connecting it moves that model. changed
// is whether its config file has other bytes than before. `magpie agent
// sync` runs it, for a script that readies one profile before starting the
// agent on it (ZeroX2017 on X).
func (a *Agent) SyncNow() (changed bool, err error) {
	was, _ := os.ReadFile(a.Path)
	switch {
	case a.namesMagpie() && a.handWired():
		return false, fmt.Errorf("%s is pointed at magpie by hand: magpie leaves its config to you", a.Name)
	case a.Sync == nil:
		return false, fmt.Errorf("magpie keeps no list of its models in %s's config: there is nothing to sync", a.Name)
	case a.Wired():
		err = synced(a.Sync)
	case a.Join != nil && a.ListOnly:
		err = a.Connect()
	default:
		return false, fmt.Errorf("%s isn't connected to magpie: connect it on magpie's Agents page first", a.Name)
	}
	if err != nil {
		return false, err
	}
	now, err := os.ReadFile(a.Path)
	return !bytes.Equal(was, now), err
}

// ProfileIn is the row of all for a's profile name: a config folder of its
// own that a's program starts on (mcode --profile, omp's and Hermes'
// profiles, another Claude Code config folder). "" and "default" are a
// itself. The error of one that isn't there names those that are.
func ProfileIn(all []*Agent, a *Agent, name string) (*Agent, error) {
	if name == "" || name == "default" {
		return a, nil
	}
	kind, at, wsl := strings.Cut(a.ID, "@")
	base, _, _ := strings.Cut(kind, "#")
	var have []string
	for _, x := range all {
		k, xat, xwsl := strings.Cut(x.ID, "@")
		b, p, ok := strings.Cut(k, "#")
		if !ok || b != base || xat != at || xwsl != wsl {
			continue
		}
		if p == name {
			return x, nil
		}
		have = append(have, p)
	}
	if len(have) == 0 {
		return nil, fmt.Errorf("%s has no profile %q: magpie finds none beside its default one", a.Name, name)
	}
	return nil, fmt.Errorf("%s has no profile %q: it has %s", a.Name, name, strings.Join(have, ", "))
}
