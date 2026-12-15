package library

import (
	"bytes"
	"encoding/json"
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

// Hermes's own skills (windy on Discord): Hermes fills its skills folder
// with its own, about a hundred, which are Hermes's to update and of no
// use to another agent. They are not found as the user's (foundSkills),
// as LiveAgent's built-ins aren't; what the user wrote, had Hermes write
// (skill_manage), linked in or installed from a community hub is. Hermes
// itself tells them apart the same way (tools/skill_usage.py,
// is_agent_created: neither bundled nor from the hub), from:
//
//   - .bundled_manifest: the skills it copied from its own skills/
//     (tools/skills_sync.py), "name:hash" lines, or names alone from an
//     older Hermes. The name is the skill's front matter's, which an
//     older copy had differ from its folder's (fine-tuning-with-trl in
//     mlops/training/trl-fine-tuning).
//   - .curator_suppressed: those of them its curator pruned, a name a
//     line, "#" a comment.
//   - .hub/lock.json: what its hub installed, by name, with its
//     install_path in the folder. Only source "official" is Hermes's:
//     its optional-skills/, shipped with it and installed on asking
//     (hermes skills install official/<category>/<skill>, and the
//     backfill of a built-in moved there, tools/skills_sync_optional.py).
//     Another source's is the user's pick.
//   - Its own source, <HERMES_HOME>/hermes-agent (the profiles' root's for
//     a profile), where the installer puts it: a skill at the place one of
//     its skills/ or optional-skills/ is copied to. A manifest written
//     before a sync failed, or missing, leaves shipped ones unlisted (a
//     real ~/.hermes had 17 of skills/ and 8 of optional-skills/ so). The
//     place is the category and the skill's folder: Hermes moved some
//     within a category (mlops/vllm to mlops/inference/vllm).
//
// A link is never Hermes's own: Hermes copies; a link is the user's or
// magpie's. hermesOwn is read once for a look through the folder.
type hermesOwn struct {
	names map[string]bool // by front matter or folder name
	paths map[string]bool // by place in the folder, slash separated
	src   map[string]bool // srcKey of each skill in Hermes's own source
}

// hermesOwnIn reads what says which of the skills in Hermes's skills
// folder skills are Hermes's own.
func hermesOwnIn(skills string) *hermesOwn {
	h := &hermesOwn{names: map[string]bool{}, paths: map[string]bool{}, src: map[string]bool{}}
	for _, f := range []string{".bundled_manifest", ".curator_suppressed"} {
		b, _ := os.ReadFile(filepath.Join(skills, f))
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "#") {
				continue
			}
			if f == ".bundled_manifest" {
				line, _, _ = strings.Cut(line, ":")
			}
			if line = strings.TrimSpace(line); line != "" {
				h.names[line] = true
			}
		}
	}
	if b, err := os.ReadFile(filepath.Join(skills, ".hub", "lock.json")); err == nil {
		var lock struct {
			Installed map[string]struct {
				Source      string `json:"source"`
				InstallPath string `json:"install_path"`
			} `json:"installed"`
		}
		if json.Unmarshal(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), &lock) == nil {
			for name, e := range lock.Installed {
				if e.Source != "official" {
					continue
				}
				h.names[name] = true
				if p := strings.Trim(filepath.ToSlash(e.InstallPath), "/"); p != "" {
					h.paths[p] = true
				}
			}
		}
	}
	if src := hermesSource(skills); src != "" {
		for _, d := range []string{"skills", "optional-skills"} {
			root := filepath.Join(src, d)
			es, _ := os.ReadDir(root)
			for _, e := range es {
				if fi, err := os.Stat(filepath.Join(root, e.Name(), "SKILL.md")); err == nil && !fi.IsDir() {
					h.src[e.Name()] = true
				}
			}
			for _, n := range nestedIn(root, false) {
				if rel, err := filepath.Rel(root, n.path); err == nil {
					h.src[srcKey(rel)] = true
				}
			}
		}
	}
	return h
}

// hermesSource is Hermes's own source beside its skills folder skills:
// <HERMES_HOME>/hermes-agent, or for a profile's
// (<root>/profiles/<name>/skills) the root's; "" when there is none, as
// for a Hermes installed by pip.
func hermesSource(skills string) string {
	home := filepath.Dir(filepath.Clean(skills))
	homes := []string{home}
	if filepath.Base(filepath.Dir(home)) == "profiles" {
		homes = append(homes, filepath.Dir(filepath.Dir(home)))
	}
	for _, h := range homes {
		src := filepath.Join(h, "hermes-agent")
		if fi, err := os.Stat(filepath.Join(src, "tools", "skills_sync.py")); err == nil && !fi.IsDir() {
			return src
		}
	}
	return ""
}

// srcKey is a skill's place, rel below a skills folder, as Hermes's own
// source and its copy are matched: its category and its folder's name.
func srcKey(rel string) string {
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) == 1 {
		return parts[0]
	}
	return parts[0] + "/" + parts[len(parts)-1]
}

// own is whether the skill at p in Hermes's skills folder skills, whose
// front matter calls it name ("" when it says none), is Hermes's own.
func (h *hermesOwn) own(skills, p, name string) bool {
	if h == nil || linked(p) {
		return false
	}
	rel, err := filepath.Rel(skills, p)
	if err != nil || strings.HasPrefix(rel, "..") {
		return false
	}
	rel = filepath.ToSlash(rel)
	return h.names[filepath.Base(p)] || name != "" && h.names[name] || h.paths[rel] || h.src[srcKey(rel)]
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
