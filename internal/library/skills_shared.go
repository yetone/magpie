package library

// Where the library's skills go (usrname1833 on Discord): to the agents
// each is ticked for, in each agent's own folder (the default), or also
// into ~/.agents/skills, the folder many agents and tools read besides
// their own (readsShared, Target.SharedToo), so every one of them finds
// every skill, ticked or not, as it finds one the user keeps there.
//
// The skill's files stay in the library's folder and ~/.agents/skills
// gets magpie's link to it, as it does for an agent whose folder it is
// (Goose, Kimi Code, Cindy), or a marked copy while an agent that can't
// use a link reads the folder (sharedCopies): an update, a check, an
// edit, a sync and turning one off on this computer work as for any
// skill, and turning the setting off takes out magpie's entries there
// and nothing else. An entry of the user's own by a skill's name is
// never written over.
//
// It is this computer's setting: Collect never carries it.

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

// The places SetSkillsWhere takes.
const (
	SkillsInAgents = "agents" // each agent's own folder, as ticked
	SkillsInShared = "shared" // ~/.agents/skills too, every skill
)

// SetSkillsWhere sets where the library's skills go: SkillsInAgents or
// SkillsInShared. Every skill is put in ~/.agents/skills, or taken out of
// it, at the sync it runs.
func SetSkillsWhere(where string) (*Result, error) {
	if where != SkillsInAgents && where != SkillsInShared {
		return nil, fmt.Errorf("skills go in %s or %s, not %q", SkillsInAgents, SkillsInShared, where)
	}
	return change(func(l *Library) error {
		l.SharedSkills = where == SkillsInShared
		return nil
	})
}

// keepsShared is whether the library puts its skill s in ~/.agents/skills:
// the setting is on, the skill is on here, its folder is there, and it
// isn't one kept for projects alone (forProjectsOnly), which every agent
// reading the folder would then have user-wide.
func (l *Library) keepsShared(s *Skill) bool {
	if !l.SharedSkills || s == nil || s.OffHere || l.forProjectsOnly(s) {
		return false
	}
	_, err := os.Stat(filepath.Join(skillDir(s.Name), "SKILL.md"))
	return err == nil
}

// inSharedHere is whether ~/.agents/skills has the library's skill s by
// the setting: magpie's link (or copy) there.
func (l *Library) inSharedHere(s *Skill) bool {
	return l.keepsShared(s) && ours(filepath.Join(sharedSkillsDir(), s.Name), s.Name)
}

// syncShared puts each skill the setting keeps there into ~/.agents/skills,
// before the agents that read it are synced (they then get no second
// link, but Codex: ownFolderToo). One given to an agent whose folder that is (Kimi Code) is that
// agent's sync's, which puts it there its own way; sweepShared takes out
// what the setting no longer keeps.
func (l *Library) syncShared(all []*Target, res *Result) {
	if !l.SharedSkills {
		return
	}
	shared := realDir(sharedSkillsDir())
	var holders []*Target
	for _, o := range all {
		if o.Skills != "" && !o.Gone && realDir(o.Skills) == shared {
			holders = append(holders, o)
		}
	}
	// a reader of the folder that can't use a link there (agy): copies,
	// made again when the library's skill changes, an edit made in one
	// taken into the library first (takeEdits)
	cp := sharedCopies(all)
	for _, s := range l.Skills {
		if !l.keepsShared(s) || sharedEntry(s.Name) != "" || slices.ContainsFunc(holders, func(o *Target) bool { return s.gives(o.Agent.ID) }) {
			continue
		}
		p := filepath.Join(sharedSkillsDir(), s.Name)
		if l.blocked(p) {
			continue
		}
		if ours(p, s.Name) && cp {
			again := linked(p)
			if h := l.libHash(s.Name); !again && h != "" {
				current, err := copyHolds(p, h, "", l.untouched[p])
				if err != nil {
					res.fail("agents", "skill:"+s.Name, err)
					continue
				}
				again = !current
			}
			if again {
				if err := copyIn(p, s.Name); err != nil {
					res.fail("agents", "skill:"+s.Name, err)
				}
			}
			continue
		}
		if ours(p, s.Name) {
			if linked(p) {
				continue
			}
			// a copy, where no link could be made (Windows without the
			// right to): a link once one can be, else made again when the
			// library's skill has changed, an edited copy kept aside
			if ok, err := relink("agents", p, s.Name); err != nil || ok {
				if err != nil {
					res.fail("agents", "skill:"+s.Name, err)
				}
				continue
			}
			if h := l.libHash(s.Name); h != "" {
				fresh, err := copyIsFresh(p, h, false)
				if err == nil && !fresh {
					_, err = setAside("agents", p)
					if err == nil {
						err = link(p, s.Name)
					}
				}
				if err != nil {
					res.fail("agents", "skill:"+s.Name, err)
				}
			}
			continue
		}
		if _, err := os.Lstat(p); err == nil {
			// the user's own by that name stays theirs, and is what the
			// agents reading the folder find; the agents ticked for the
			// library's still get it in their own folders (inSharedHere
			// is false for it). Said at no sync: every change would carry
			// it as a failure
			continue
		}
		put := link
		if cp {
			put = copyIn
		}
		if err := put(p, s.Name); err != nil {
			res.fail("agents", "skill:"+s.Name, err)
		}
	}
}

// forProjectsOnly is whether the library keeps s for projects alone: it
// is ticked for no agent user-wide, and a project of the library's has
// it (its own, or through a plugin the project has), as a skill
// installed into a project is (intoProject). Such a skill goes only
// where those projects' agents read it: not into ~/.agents/skills by
// the setting that puts every skill there, which made a project's skill
// one every agent reading that folder had everywhere (jasonidae on X),
// nor to an address or another computer's agent that is given every
// skill (givenSkills, remoteSkill).
func (l *Library) forProjectsOnly(s *Skill) bool {
	if s == nil || len(s.Agents) != 0 {
		return false
	}
	for _, p := range l.Projects {
		if len(p.Skills[s.Name]) > 0 {
			return true
		}
		// a plugin's skill, as withPlugins adds it, without its copies:
		// this is asked for each skill and agent of a sync
		if s.Bundle == "" {
			continue
		}
		if agents := p.Plugins[s.Bundle]; len(agents) > 0 {
			if b := l.plugin(s.Bundle); b != nil && !b.Off && slices.Contains(b.Skills, s.Name) {
				return true
			}
		}
	}
	return false
}
