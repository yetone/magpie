package library

// An agent that holds a skill's name to the Agent Skills spec drops one
// whose SKILL.md gives any other, and says nothing the user sees: DeepSeek
// Harness's filesystem provider (packages/skill/skill-filesystem,
// discoverRoot → parseSkillFile) logs "ignored: invalid skill name" for a
// name that isn't lowercase letters, digits and single hyphens
// (packages/skill/skill isSkillName), and "frontmatter requires name and
// description" for none, and leaves the skill out. A skill kept in the
// library as neat-freak-KKKKhazix (a name given beside another before
// #6737 lowercased its owner's part) was in ~/.dsh/skills and gone in dsh
// (xiall on X found why).
//
// The library keeps its name, and a folder of the user's its files, as
// they are: such an agent is given a copy of the skill whose SKILL.md
// alone says another name, one it takes (agentNames), made and made again
// as any copy magpie gives is (copyInAs), and an edit made in it goes back
// to the library with the library's own name line (takeEdits).

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
)

// specAgents are the agents that drop a skill whose SKILL.md names it
// otherwise than the spec does, or names it not at all: dsh, and DS Bot,
// whose own dsh reads its folder with the same dsh-skill-filesystem
// (0.2.2-rc.1, rc.5); Mistral Vibe, which skips one with a warning
// (vibe/core/skills/models.py, manager.py, 3.2.1); Droid, which lists it
// as a config issue and won't run it (its binary's skill validation,
// status "invalid"); and oi, which takes [a-z0-9_:-] only and sends an
// error for the rest (src/skills.zig, commands.zig validName, egoist/oi
// 86e93de0). A name the spec takes is one each of them takes.
var specAgents = map[string]bool{
	"dsh":         true,
	"dsh-desktop": true,
	"ds-bot":      true,
	"vibe":        true,
	"droid":       true,
	"oi":          true,
}

// specNamed is whether t, or an agent reading the very same folder, drops
// a skill by a name the spec doesn't take: what that folder is given is
// one thing for both, or each sync would undo the other's.
func specNamed(t *Target, sharers []string) bool {
	if specAgents[kindOf(t.Agent.ID)] {
		return true
	}
	for _, id := range sharers {
		if specAgents[kindOf(id)] {
			return true
		}
	}
	return false
}

// kindOf is the agent an id is, in a WSL distro too: a twin there takes
// the names its kind does.
func kindOf(id string) string {
	k, _, _ := strings.Cut(id, "@wsl:")
	return k
}

// specOK is whether the spec takes n as a skill's name.
func specOK(n string) bool { return liveAgentNameOK(n) }

// specName is n as the spec takes a name: lower case, each run of anything
// but a letter or digit one hyphen, none at either end, at most 64 long.
// "" when nothing of it is left (a name in another script).
func specName(n string) string {
	var b strings.Builder
	gap := false
	for _, r := range strings.ToLower(n) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			if gap && b.Len() > 0 {
				b.WriteByte('-')
			}
			gap = false
			b.WriteRune(r)
			continue
		}
		gap = true
	}
	return cutName(b.String(), 64)
}

// cutName is s cut to at most max bytes, with no hyphen left at its end.
func cutName(s string, max int) string {
	if len(s) > max {
		s = s[:max]
	}
	return strings.TrimRight(s, "-")
}

// taggedName is base kept apart from every other by the library's name of
// its skill: a short hash of that, which no two skills share.
func taggedName(base, name string) string {
	sum := sha256.Sum256([]byte(name))
	tag := hex.EncodeToString(sum[:])[:6]
	if base == "" {
		return "skill-" + tag
	}
	return cutName(base, 64-len(tag)-1) + "-" + tag
}

// agentNames are, by the library's name, the skills whose SKILL.md gives
// a name a spec agent drops (or none), each with the name it is given
// there under instead: the one it gives made fit, or its folder's when it
// gives none. Two that come out the same, or the same as another skill's
// own, are each kept apart by a tag of their library name, so an agent
// never has two skills by one name. One whose SKILL.md can't be read, or
// has no front matter to name it in, is left as it is. Read once for a
// change.
func (l *Library) agentNames() map[string]string {
	if l.specNames != nil {
		return l.specNames
	}
	type rename struct{ name, base string }
	var renames []rename
	count := map[string]int{}
	for _, s := range l.Skills {
		m, ok := readMeta(skillDir(s.Name))
		if !ok || m.FrontmatterError != "" {
			continue
		}
		if specOK(m.Name) {
			count[m.Name]++
			continue
		}
		if !hasFront(filepath.Join(skillDir(s.Name), "SKILL.md")) {
			continue
		}
		n := m.Name
		if n == "" {
			n = s.Name
		}
		base := specName(n)
		renames = append(renames, rename{s.Name, base})
		count[base]++
	}
	l.specNames = map[string]string{}
	for _, r := range renames {
		n := r.base
		if n == "" || count[n] > 1 {
			n = taggedName(r.base, r.name)
		}
		l.specNames[r.name] = n
	}
	return l.specNames
}

// nameIn is the name skill name is given in t's folder under, when its
// own isn't one t (or an agent reading that folder too) takes; "" when it
// goes as it is.
func (l *Library) nameIn(t *Target, sharers []string, name string) string {
	if specNamed(t, sharers) {
		return l.agentNames()[name]
	}
	if as := l.nameFor(t.Agent.ID, name); as != "" {
		return as
	}
	for _, id := range sharers {
		if as := l.nameFor(id, name); as != "" {
			return as
		}
	}
	return ""
}

// nameFor gives a skill a name only when id would drop the one it has.
// Gemini, Kimi Code, Qwen, Goose and Alma require a name but accept its
// spelling, so a missing one takes the library's folder name (#9119).
// Goose's shared folder is also read by Crush, which requires that match.
// Each one's twin in a WSL distro does as it does.
func (l *Library) nameFor(id, name string) string {
	id = kindOf(id)
	if specAgents[id] {
		return l.agentNames()[name]
	}
	switch id {
	case "crush":
		m, ok := readMeta(skillDir(name))
		if ok && m.FrontmatterError == "" && hasFront(filepath.Join(skillDir(name), "SKILL.md")) &&
			(!crushNameOK(m.Name) || !strings.EqualFold(m.Name, crushFolder(name))) {
			return crushFolder(name)
		}
	case "juggler":
		// a name line that isn't its folder's is a skill Juggler lists with
		// an error and won't load (jugglerFolder): it names the folder
		m, ok := readMeta(skillDir(name))
		if ok && m.FrontmatterError == "" && m.Name != "" && m.Name != jugglerFolder(name) &&
			hasFront(filepath.Join(skillDir(name), "SKILL.md")) {
			return jugglerFolder(name)
		}
	case "gemini", "kimi", "qwen", "goose", "alma":
		m, ok := readMeta(skillDir(name))
		if ok && m.Name == "" && m.FrontmatterError == "" && hasFront(filepath.Join(skillDir(name), "SKILL.md")) {
			return name
		}
	}
	return ""
}

var crushNamePattern = lazyre.New(`^[a-zA-Z0-9]+(-[a-zA-Z0-9]+)*$`)

func crushNameOK(name string) bool {
	return len(name) <= 64 && crushNamePattern.MatchString(name)
}

// Crush requires the name and folder to match, ignoring case (Crush
// 23a91682b0, internal/skills/skills.go, Validate). Invalid folder names
// get a stable tag so pdf_tools and pdf-tools keep separate copies.
func crushFolder(name string) string {
	if crushNameOK(name) {
		return name
	}
	return taggedName(specName(name), name)
}

// Juggler lists a skill whose folder's name isn't the spec's, or whose
// SKILL.md names it otherwise, with an error and won't load it
// (discoverSkills and ValidSkillName in cmd/juggler/core/skills.go,
// juggler-ai/juggler v0.8.5): a library name the spec doesn't take gets a
// folder that it does, tagged as Crush's is.
func jugglerFolder(name string) string {
	if specOK(name) {
		return name
	}
	return taggedName(specName(name), name)
}

// skillPath is the agent's entry for the library name, including Crush's
// and Juggler's matching folder, and Hermes's in a category folder
// (skill_nested.go). Applied keeps the library name for edits and removal.
func skillPath(t *Target, name string) string {
	switch baseID(t) {
	case "crush":
		name = crushFolder(name)
	case "juggler":
		name = jugglerFolder(name)
	}
	return skillEntry(t, name)
}

// hasFront is whether the SKILL.md at p opens with front matter.
func hasFront(p string) bool {
	b, err := os.ReadFile(p)
	if err != nil {
		return false
	}
	first, _, _ := strings.Cut(string(b), "\n")
	return strings.TrimRight(first, "\r") == "---"
}

// nameLine sets the top-level name line of a SKILL.md's front matter to
// line: put in place of the one there, put in first when there is none,
// taken out when line is "". It gives the line it replaced ("" for none)
// and false when the file has no front matter.
func nameLine(s, line string) (string, string, bool) {
	lines := strings.SplitAfter(s, "\n")
	if len(lines) == 0 || strings.TrimRight(lines[0], "\r\n") != "---" {
		return s, "", false
	}
	eol := lines[0][len(strings.TrimRight(lines[0], "\r\n")):]
	for i := 1; i < len(lines); i++ {
		l := strings.TrimRight(lines[i], "\r\n")
		if l == "---" {
			break
		}
		if strings.HasPrefix(l, "name:") {
			if line == "" {
				return strings.Join(append(lines[:i:i], lines[i+1:]...), ""), l, true
			}
			lines[i] = line + lines[i][len(l):]
			return strings.Join(lines, ""), l, true
		}
	}
	if line == "" {
		return s, "", true
	}
	out := append([]string{lines[0], line + eol}, lines[1:]...)
	return strings.Join(out, ""), "", true
}

// giveName writes name into the SKILL.md of magpie's copy at dir, in
// place of the name line its front matter has (or as one, with none),
// and gives that line as it was: what an edit taken back from the copy
// gets again (unname). A SKILL.md the copy has as a link is written as a
// file of its own, the copy's.
func giveName(dir, name string) (string, error) {
	p := filepath.Join(dir, "SKILL.md")
	b, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	out, was, ok := nameLine(string(b), "name: "+name)
	if !ok {
		return "", nil
	}
	if fi, err := os.Lstat(p); err == nil && !fi.Mode().IsRegular() {
		if err := os.Remove(p); err != nil {
			return "", err
		}
	}
	return was, os.WriteFile(p, []byte(out), 0o644)
}

// unname puts back in the SKILL.md at dir the name line was ("" for none,
// which takes the line out).
func unname(dir, was string) error {
	p := filepath.Join(dir, "SKILL.md")
	fi, err := os.Lstat(p)
	if err != nil || !fi.Mode().IsRegular() {
		return err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	out, _, ok := nameLine(string(b), was)
	if !ok || out == string(b) {
		return nil
	}
	return os.WriteFile(p, []byte(out), fi.Mode().Perm())
}

// renameMark is what magpie's mark says of a copy given under the name
// as, made from the library's skill hashed from, whose name line was was.
func renameMark(as, from, was string) string {
	q, _ := json.Marshal(was)
	return "named " + as + "\nfrom " + from + "\nwas " + string(q) + "\n"
}

// renamed reads magpie's mark at p for a copy given under another name
// than the library's SKILL.md says: that name, the hash of the library's
// skill it was made from, and the name line the SKILL.md had. named is ""
// for a copy as the library has it.
func renamed(p string) (named, from, was string) {
	b, err := os.ReadFile(filepath.Join(p, marker))
	if err != nil {
		return "", "", ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, "named "); ok {
			named = v
		} else if v, ok := strings.CutPrefix(line, "from "); ok {
			from = v
		} else if v, ok := strings.CutPrefix(line, "was "); ok {
			json.Unmarshal([]byte(v), &was)
		}
	}
	return named, from, was
}

// copyHolds is whether magpie's copy at p is the library's skill hashed
// as lib, given under the name as (the library's own for ""), and nothing
// changed in it since: copyIsFresh for a copy that may be renamed.
func copyHolds(p, lib, as string, untouched bool) (bool, error) {
	named, from, _ := renamed(p)
	if named != as {
		return false, nil
	}
	if as == "" {
		return copyIsFresh(p, lib, untouched)
	}
	h, ok := markedHash(p)
	if lib == "" || from != lib || !ok {
		return false, nil
	}
	return copyIsFresh(p, h, untouched)
}

// sameAsLibrary reports whether the copy matches what magpie put there
// or the current library. Creating desktop.ini changes the directory time
// even though the copy's files still match its mark. A renamed copy can
// only be compared with its mark, as its name differs from the library's.
func sameAsLibrary(p, lib string) bool {
	if h, ok := markedHash(p); ok && hashDir(p) == h {
		return true
	}
	if named, _, _ := renamed(p); named != "" {
		return false
	}
	return sameTree(p, lib)
}
