package agent

import (
	"fmt"
	"strings"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// DeleteGroup removes a routing group and moves the agents on it as
// Reseat does; it answers the moves. A group a setting is on is refused
// before any agent is moved (provider.InUse).
func DeleteGroup(id string) ([]Move, error) {
	return Reseat(func() error { return provider.DeleteGroup(id) })
}

// DeleteGroups is DeleteGroup for several at once, all or none.
func DeleteGroups(ids []string) ([]Move, error) {
	return Reseat(func() error { return provider.DeleteGroups(ids) })
}

func init() {
	provider.AgentHere = agentHere
	provider.OnJobPicks(memoryPicks)
}

// agentHere says an agent of id is on this computer, or in a WSL distro
// of it. One that can't be told yet counts as here.
func agentHere(id string) bool {
	for _, a := range All() {
		if a.ID != id && !strings.HasPrefix(a.ID, id+"@") {
			continue
		}
		if ok, known := a.DetectedAnswer(); ok || !known {
			return true
		}
	}
	return false
}

// memoryPicks is the model each Codex here has in its own config for its
// memories ([memories]), which no setting of magpie's holds.
func memoryPicks() ([]provider.JobPick, error) {
	var out []provider.JobPick
	for _, a := range Detected() {
		f := a.Field("memories")
		if f == nil {
			continue
		}
		p := provider.JobPick{Agent: a.Name, Label: f.Label, In: provider.InAgents, Ref: f.Get()}
		if a.ID == "codex" {
			p.Agent, p.Label = "", "Codex memories model"
		}
		// Get has a config that can't be read as none set. A distro's is
		// not read here: it would start a stopped one
		if a.WSL == "" {
			if _, err := edit.GetTOMLTable(a.Path, "memories"); err != nil {
				return nil, fmt.Errorf("%s's config: %w", a.Name, err)
			}
		}
		if p.Ref != "" {
			out = append(out, p)
		}
	}
	return out, nil
}
