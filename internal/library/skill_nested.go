package library

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Skills in category folders (南京最清纯 on Discord): Hermes Agent keeps a
// skill at skills/<category>/<skill>/SKILL.md as well as at
// skills/<skill>/SKILL.md. Its skill_manage tool writes the category
// folder (tools/skill_manager_tool.py, _resolve_skill_dir), its hub
// installs under a nested one (mlops/training/<skill>,
// tools/skills_hub_install.py), and it finds them all with os.walk, links
// followed (agent/skill_utils.py, iter_skill_index_files). A skill's name
// is its front matter's or its folder's, never its category's.
//
// Only Hermes is read this way. The rules of such a walk are the agent's
// own (what it leaves out, how deep, whether links are followed), and
// they are Hermes's here; Claude Code reads one level only. Another agent
// whose folder takes categories is added to nestsSkills once its own
// source says how it walks (#9766).

// nestsSkills is whether the agent t finds skills in folders below the
// first level of its skills folder.
func nestsSkills(t *Target) bool { return t != nil && t.Skills != "" && baseID(t) == "hermes" }

// nestSkip are the folders Hermes never looks in for skills
// (EXCLUDED_SKILL_DIRS in agent/skill_utils.py), beside every folder whose
// name starts with a dot, which magpie leaves out of an agent's skills at
// the first level too. _org is Hermes's mirror of an organisation's skills
// (ORG_MIRROR_DIR_NAME), synced by Hermes from the organisation and read
// only while it is the active one: the organisation's, not the user's.
var nestSkip = map[string]bool{
	"venv": true, "node_modules": true, "site-packages": true, "__pycache__": true,
}

// nestDepth is how many folders down a walk goes at most. Hermes sets
// none; a link out to a large tree (a home folder) is held to this, and a
// link back up is never walked twice (seen).
const nestDepth = 8

// nestedSkill is a skill found below the first level: its name (the
// folder's) and its entry.
type nestedSkill struct{ name, path string }

// walkNested is every skill in a category folder under root, in the order
// of their paths. A folder holding a SKILL.md is a skill, never a
// category: nothing below it is looked at, as a skill's own folders
// (references, scripts) are no skills. A skill at the first level is
// left to the caller, which reads that level as for any agent. Each
// folder walked is said in stamp, for the index to tell when to walk
// again.
func walkNested(root string) (out []nestedSkill, stamp []dirStamp) {
	seen := map[string]bool{realDir(root): true}
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		fi, err := os.Stat(dir)
		if err != nil {
			return
		}
		stamp = append(stamp, dirStamp{dir, fi.ModTime(), fi.Size()})
		es, _ := os.ReadDir(dir)
		for _, e := range es {
			n := e.Name()
			if strings.HasPrefix(n, ".") || nestSkip[n] || depth == 0 && n == "_org" {
				continue
			}
			p := filepath.Join(dir, n)
			if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
				continue
			}
			if fi, err := os.Stat(filepath.Join(p, "SKILL.md")); err == nil && !fi.IsDir() {
				if depth > 0 {
					out = append(out, nestedSkill{n, p})
				}
				continue
			}
			r := realDir(p)
			if seen[r] || depth+1 >= nestDepth {
				continue
			}
			seen[r] = true
			walk(p, depth+1)
		}
	}
	walk(root, 0)
	slices.SortStableFunc(out, func(a, b nestedSkill) int { return strings.Compare(a.path, b.path) })
	return out, stamp
}

// dirStamp is a folder as a walk found it.
type dirStamp struct {
	dir  string
	mod  time.Time
	size int64
}

// nestIndex is one walk of an agent's skills folder, kept while no folder
// it walked has changed: each skill's entry is looked up by name for each
// skill and agent in a sync (skillPath), and a walk of a real Hermes
// folder (160 skills) takes ~3ms.
type nestIndex struct {
	at     time.Time
	stamp  []dirStamp
	skills []nestedSkill
}

var nestMu sync.Mutex
var nestCache = map[string]*nestIndex{}

// nestSettle is how long after a folder's last change a walk of it is
// kept: a change in the same tick of a coarse clock (one second on
// FAT, two on HFS+) leaves the time as it was.
const nestSettle = 2 * time.Second

func (x *nestIndex) current() bool {
	for _, s := range x.stamp {
		fi, err := os.Stat(s.dir)
		if err != nil || !fi.ModTime().Equal(s.mod) || fi.Size() != s.size || x.at.Sub(s.mod) < nestSettle {
			return false
		}
	}
	return true
}

// nestedIn is the skills in category folders under root, walked again
// when a folder walked has changed since.
func nestedIn(root string, fresh bool) []nestedSkill {
	root = filepath.Clean(root)
	nestMu.Lock()
	defer nestMu.Unlock()
	if x := nestCache[root]; x != nil && !fresh && x.current() {
		return x.skills
	}
	at := time.Now()
	skills, stamp := walkNested(root)
	nestCache[root] = &nestIndex{at: at, stamp: stamp, skills: skills}
	return skills
}

// nestedAt is the entry of the skill called name in a category folder
// under root, the first by path when there are several; "" for none.
func nestedAt(root, name string) string {
	for _, fresh := range []bool{false, true} {
		ns := nestedIn(root, fresh)
		i := slices.IndexFunc(ns, func(n nestedSkill) bool { return n.name == name })
		if i < 0 {
			continue
		}
		// its SKILL.md taken away leaves its folder's time as it was
		if fi, err := os.Stat(filepath.Join(ns[i].path, "SKILL.md")); err == nil && !fi.IsDir() {
			return ns[i].path
		}
	}
	return ""
}

// skillEntry is the agent's entry for the skill folder called name: in its
// skills folder, or for an agent that reads category folders, in the
// first that has it when its skills folder itself doesn't.
func skillEntry(t *Target, name string) string {
	p := filepath.Join(t.Skills, name)
	if !nestsSkills(t) {
		return p
	}
	if _, err := os.Lstat(p); err == nil {
		return p
	}
	if q := nestedAt(t.Skills, name); q != "" {
		return q
	}
	return p
}

// hermesBundled are the skills Hermes put in its folder itself, from its
// .bundled_manifest (tools/skills_sync.py: "name:hash" lines, or names
// alone from an older Hermes). Hermes updates each of them in place
// while the user hasn't changed it, and never puts back one deleted:
// they are Hermes's own, as LiveAgent's built-ins are, and not offered as
// the user's.
func hermesBundled(skills string) map[string]bool {
	b, err := os.ReadFile(filepath.Join(skills, ".bundled_manifest"))
	if err != nil {
		return nil
	}
	out := map[string]bool{}
	for _, line := range strings.Split(string(b), "\n") {
		n, _, _ := strings.Cut(strings.TrimSpace(line), ":")
		if n = strings.TrimSpace(n); n != "" {
			out[n] = true
		}
	}
	return out
}

// homeEntry is where the library's skill s goes in the agent t when it
// has no entry there yet: in the category folder the agent had it in
// before it was brought in (SkillHome), so that it is found where the
// user put it, while that folder is still there.
func homeEntry(t *Target, s *Skill, p string) string {
	if !nestsSkills(t) || s == nil || s.Home == nil || p != filepath.Join(t.Skills, s.Name) {
		return p
	}
	if _, err := os.Lstat(p); err == nil {
		return p
	}
	for _, e := range s.Home.Entries {
		if e.Agent != t.Agent.ID || filepath.Base(e.Path) != s.Name || e.Path == p || !within(e.Path, t.Skills) {
			continue
		}
		if _, err := os.Lstat(e.Path); err == nil {
			continue
		}
		if fi, err := os.Stat(filepath.Dir(e.Path)); err == nil && fi.IsDir() {
			return e.Path
		}
	}
	return p
}
