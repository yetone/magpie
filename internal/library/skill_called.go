package library

import "cmp"

// SkillsCalled is, for each of the Library's skills, the names an agent
// calls it by in its sessions: the Library's own, which its SKILL.md is
// given too, and for one taken from a Claude plugin `plugin:skill` as
// well, as Claude Code names it while it has that plugin installed itself.
// Another plugin's skill of the same name is none of the Library's.
func SkillsCalled() (map[string][]string, error) {
	l, err := load()
	if err != nil {
		return nil, err
	}
	out := make(map[string][]string, len(l.Skills))
	for _, s := range l.Skills {
		names := []string{s.Name}
		if s.Bundle != "" {
			names = append(names, s.Bundle+":"+cmp.Or(s.Called, s.Name))
		}
		out[s.Name] = names
	}
	return out, nil
}
