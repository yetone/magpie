package provider

// A model's reasoning picked per turn (GoldenLoaf12h on X): the decision
// model the user had rate how hard each turn is for one model, in its
// Model settings, kept in settings' ModelEffortDeciders by "<provider
// id>/<model id>". A request for the model, from any agent, is then
// decided as a routing group of that one model whose effort is picked per
// turn (EffortAuto) would be: the decision model is asked as the turn
// begins, where the agent asked for reasoning, and the turn's requests
// ask the model for the level it picked. The model is never changed. A
// request that names a routing group goes by the group's own effort.

import (
	"fmt"
	"strings"

	"github.com/yetone/magpie/internal/settings"
)

// ModelEffortBy is the decision model ("provider/model") or routing group
// ("group/<id>") that picks provider pid's model's reasoning for each
// turn, "" for the agent's. It reads the held settings, as it is asked on
// every request.
func ModelEffortBy(pid, model string) string {
	if pid == "" || model == "" {
		return ""
	}
	return heldSettings().ModelEffortDeciders[pid+"/"+model]
}

// effortGroupPrefix marks the group a model with a decider is decided as
// (EffortGroup): no group the user makes has a ':' in its id, so its
// turns, and what its classifier was asked, are never a real group's.
const effortGroupPrefix = "effort:"

// EffortGroup is the routing group a request for provider p's model is
// decided as when by picks its reasoning (ModelEffortBy): the model alone,
// its effort picked per turn by by. Its members are the one model.
func EffortGroup(p Provider, model, by string) (Group, []Member) {
	ref := p.ID + "/" + model
	g := Group{ID: effortGroupPrefix + ref, Name: ref, Members: []string{ref}, Effort: EffortAuto, Classifier: by}
	return g, []Member{{ID: ref, Path: []string{ref}, Provider: p, Model: model}}
}

// SetModelEffortBy has by pick provider/model's reasoning for each turn: a
// decision model ("provider/model") or a routing group ("group/<id>"),
// as a routing group's classifier is named; "" leaves it to the agent.
func SetModelEffortBy(ref, by string) error {
	_, err := setModelEffortBy(ref, by)
	return err
}

// mapEffortDeciders names each model's decision model by what to gives
// for it, as a routing group's classifier is named again when the model
// or group it names is (a provider renamed or folded, a model's id, a
// group's id); whether any changed.
func mapEffortDeciders(s *settings.Settings, to func(string) string) bool {
	changed := false
	for k, by := range s.ModelEffortDeciders {
		if now := to(by); now != by {
			s.ModelEffortDeciders[k], changed = now, true
		}
	}
	return changed
}

func setModelEffortBy(ref, by string) (bool, error) {
	p, model, err := splitRef(ref)
	if err != nil {
		return false, err
	}
	by = strings.TrimPrefix(strings.TrimSpace(by), "magpie/")
	key := p.ID + "/" + model
	if by != "" {
		if err := classifierWhy(by); err != nil {
			return false, fmt.Errorf("%s's effort: %w", key, err)
		}
	}
	s := settings.Load()
	if s.ModelEffortDeciders[key] == by {
		return false, nil
	}
	if by == "" {
		delete(s.ModelEffortDeciders, key)
	} else {
		if s.ModelEffortDeciders == nil {
			s.ModelEffortDeciders = map[string]string{}
		}
		s.ModelEffortDeciders[key] = by
	}
	if err := settings.Save(s); err != nil {
		return false, err
	}
	return true, nil
}
