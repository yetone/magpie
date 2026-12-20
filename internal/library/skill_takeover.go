package library

// Skills that turn up in the agents after the user brought theirs into
// the library (qingnianxiaozhe on X): installed with `npx skills`, a
// company's own CLI, or made by an agent's skill-creator in
// ~/.agents/skills or an agent's own folder. Each one is outside the
// library, so the skill router can't list it and the agents that read it
// there get it whatever is ticked. The page offers the new ones in one
// line, to take over with a click or leave where they are; nothing moves
// without that click. There is no setting that takes them over by
// itself: a folder skill-creator or the skills CLI is still writing, or
// that the CLI's lock still names, would be moved out from under it.

import (
	"errors"
	"fmt"
	"slices"
)

// newFound are the skills found in the agents (FoundSkills) that the
// page offers to take over: once the library has skills of its own, each
// found one the user hasn't left where it is (LeaveFoundSkills). One in
// the library's own folder isn't among them: a read brings it in by
// itself (adoptLibraryFolders).
func (l *Library) newFound(found []FoundSkill) []string {
	if len(l.Skills) == 0 {
		return nil
	}
	var out []string
	for _, f := range found {
		if f.Library == "" && !slices.Contains(l.FoundLeft, f.Name) {
			out = append(out, f.Name)
		}
	}
	return out
}

// takeOverDirect is whether a skill taken over (TakeOverSkills) is kept
// out of the skill router (direct), as more than half of the library's
// skills are. A plugin's skills follow their plugin and aren't counted.
// Which agents it goes to is no default of the library's: it stays with
// the agents that had it (takeOver).
func (l *Library) takeOverDirect() bool {
	n, nd := 0, 0
	for _, s := range l.Skills {
		if s.Bundle != "" {
			continue
		}
		n++
		if s.Router == SkillDirect {
			nd++
		}
	}
	return n > 0 && 2*nd > n
}

// TakeOverSkills takes skills found in the agents into the library in one
// change, as a Bring in and, for one kept in ~/.agents/skills, a Manage
// in magpie (HandOverSkills) would: its folder is the library's, and no
// agent reads it past the library any more. Each stays where it was
// found (jasonidae on X: taken over, a skill of one agent's went to the
// agents most library skills are ticked for, "提升到全局"): one in an
// agent's own folder is ticked for the agents that had it (and those with
// a copy of the very same), and one in ~/.agents/skills for the agents
// that read it there, as handOver ticks them. Giving it to more agents is
// the user's, with its row's chips or All. It is kept out of the skill
// router when most skills are (takeOverDirect). With the setting that
// keeps every skill in ~/.agents/skills on, one there is only brought in:
// that setting is the user's, and handing it over would turn it off. One
// that can't be taken over is said in Unimported, and the others are taken
// over all the same.
func TakeOverSkills(names []string) (*Result, error) {
	if len(names) == 0 {
		return nil, fmt.Errorf("no skills to take over")
	}
	names = slices.Compact(slices.Sorted(slices.Values(names)))
	var failed, partly []Problem
	res, err := change(func(l *Library) error {
		direct := l.takeOverDirect()
		found := foundSkills(l)
		ts := Targets()
		for _, name := range names {
			left, err := takeOver(l, &found, ts, name, direct)
			if err != nil {
				failed = append(failed, Problem{What: "skill:" + name, Error: err.Error()})
			} else if left != "" {
				partly = append(partly, Problem{Agent: "agents", What: "skill:" + name, Error: left})
			}
		}
		if len(failed) == len(names) {
			return errors.New(failed[0].Error)
		}
		l.FoundLeft = slices.DeleteFunc(l.FoundLeft, func(n string) bool { return slices.Contains(names, n) })
		return nil
	})
	if res != nil {
		res.Unimported = failed
		res.Problems = append(res.Problems, partly...)
	}
	return res, err
}

// takeOver takes one skill over (TakeOverSkills). left says what of its
// folder in ~/.agents/skills couldn't be taken away after a whole copy
// was made. The agents it is ticked for are those importSkill and
// handOver give it: the ones that had it, and no more.
func takeOver(l *Library, found *[]FoundSkill, ts []*Target, name string, direct bool) (left string, err error) {
	i := slices.IndexFunc(*found, func(f FoundSkill) bool { return f.Name == name })
	if i < 0 {
		return "", fmt.Errorf("no agent has a skill called %s that the library hasn't", name)
	}
	f := (*found)[i]
	shared := f.Library == "" && (f.Shared != "" || within(f.real, realDir(sharedSkillsDir())))
	if shared && !l.SharedSkills {
		left, err = handOver(l, found, ts, name)
	} else {
		err = importSkill(l, *found, name)
	}
	if err != nil {
		return "", err
	}
	if s := l.skill(name); s != nil && direct {
		s.Router = SkillDirect
	}
	return left, nil
}

// LeaveFoundSkills leaves the skills named, of those found in the agents,
// where they are: the page no longer offers them as new (newFound). They
// are still listed under the agents' own, to bring in one at a time. A
// name no agent has any more is forgotten, so a skill made again by that
// name later is offered as new.
func LeaveFoundSkills(names []string) error {
	if len(names) == 0 {
		return fmt.Errorf("no skills to leave")
	}
	mu.Lock()
	defer mu.Unlock()
	l, err := load()
	if err != nil {
		return err
	}
	var have []string
	for _, f := range foundSkills(l) {
		have = append(have, f.Name)
	}
	keep := slices.Concat(l.FoundLeft, names)
	keep = slices.DeleteFunc(keep, func(n string) bool { return !slices.Contains(have, n) })
	l.FoundLeft = slices.Compact(slices.Sorted(slices.Values(keep)))
	return l.save()
}

// SetFoundSkip leaves the agents named out of finding skills in the
// agents (FoundSkip): their skills aren't listed under the agents' own or
// offered to take over, and every other agent is looked through again.
// None looks through every agent. Nothing in an agent or the library is
// changed. An agent named must be here with skills, unless it was left
// out already: the page keeps one that isn't shown any more.
func SetFoundSkip(agents []string) error {
	mu.Lock()
	defer mu.Unlock()
	l, err := load()
	if err != nil {
		return err
	}
	for _, id := range agents {
		// one left out before stays so while it isn't here
		if t := targetByID(id); (t == nil || t.Skills == "") && !slices.Contains(l.FoundSkip, id) {
			return fmt.Errorf("%q is no agent with skills here", id)
		}
	}
	l.FoundSkip = slices.Compact(slices.Sorted(slices.Values(agents)))
	return l.save()
}

// NewFoundSkills are the skills the page offers to take over (newFound),
// for magpie library skill take-over --new.
func NewFoundSkills() ([]string, error) {
	mu.Lock()
	defer mu.Unlock()
	l, err := load()
	if err != nil {
		return nil, err
	}
	return l.newFound(foundSkills(l)), nil
}
