package library

// OpenMausBot offers every bot, at each turn and whatever its engine, the
// skills in its imported-skills store: the one its "Bring what you already
// use" fills (server/imported-skills.ts, OpenMausBot 0.1.188):
//
//	<data>/imported-skills/<name>/SKILL.md        one copy of each skill
//	<data>/skill-state/imported-skills.json       {"<name>": {description,
//	                                                source, root, origin, label,
//	                                                sha256, filesSha256,
//	                                                importedAt, warnings}}
//
// Its own skill folders are read only by some engines (nativeSkillFolders:
// ~/.claude/skills for Claude with "Also use my Claude Code skills", Codex's
// roots for Codex, none for an OpenAI-compatible one), and its skills
// library is behind a feature flag, so this store is where a skill reaches
// every engine. The index is read again at every turn.
//
// A copy is used only while its files hash to the entry's filesSha256
// (folderDigest, importedSkillIntact), and the whole index is dropped when
// one entry doesn't parse, so magpie writes each entry as OpenMausBot's
// own import does and leaves the others' bytes as they are. A copy is
// magpie's by its mark (which the digest counts, as it counts every file):
// only those, and their entries, are ever replaced or taken out.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/jsonread"
	"github.com/yetone/magpie/internal/lazyre"
)

// ombNameRe is a skill name OpenMausBot takes (shared/skill-md.ts
// isSkillName): an entry by any other name is left out of every turn.
var ombNameRe = lazyre.New(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

func ombName(n string) bool { return len(n) <= 64 && ombNameRe.MatchString(n) }

// ombIndex is the store's index, in data folder d.
func ombIndex(d string) string { return filepath.Join(d, "skill-state", "imported-skills.json") }

// ombLabel is what OpenMausBot's Skills settings show a skill came from.
const ombLabel = "magpie"

// ombMaxDepth is how deep folderDigest walks a copy before giving up on it.
const ombMaxDepth = 16

// ombDigest is OpenMausBot's folderDigest of the folder: one hash over
// each entry below it in its walk's order (names sorted as JavaScript's
// sort does, by UTF-16 code units), a folder as "d <path>" and a file as
// "f <x|-> <path> <sha256>". ok is false where it would be null: anything
// there not a plain file or folder (a link), or deeper than it walks.
func ombDigest(dir string) (string, bool) {
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() {
		return "", false
	}
	h := sha256.New()
	var walk func(folder, prefix string, depth int) bool
	walk = func(folder, prefix string, depth int) bool {
		if depth > ombMaxDepth {
			return false
		}
		f, err := os.Open(folder)
		if err != nil {
			return false
		}
		names, err := f.Readdirnames(-1)
		f.Close()
		if err != nil {
			return false
		}
		slices.SortFunc(names, jsCompare)
		for _, n := range names {
			full := filepath.Join(folder, n)
			p := n
			if prefix != "" {
				p = prefix + "/" + n
			}
			fi, err := os.Lstat(full)
			if err != nil {
				return false
			}
			switch {
			case fi.IsDir():
				fmt.Fprintf(h, "d %s\n", p)
				if !walk(full, p, depth+1) {
					return false
				}
			case fi.Mode().IsRegular():
				b, err := os.ReadFile(full)
				if err != nil {
					return false
				}
				x := "-"
				if fi.Mode().Perm()&0o100 != 0 {
					x = "x"
				}
				sum := sha256.Sum256(b)
				fmt.Fprintf(h, "f %s %s %s\n", x, p, hex.EncodeToString(sum[:]))
			default:
				return false
			}
		}
		return true
	}
	if !walk(dir, "", 0) {
		return "", false
	}
	return hex.EncodeToString(h.Sum(nil)), true
}

// jsCompare orders two names as JavaScript's default sort does: by their
// UTF-16 code units.
func jsCompare(a, b string) int {
	ua, ub := utf16.Encode([]rune(a)), utf16.Encode([]rune(b))
	for i := 0; i < len(ua) && i < len(ub); i++ {
		if ua[i] != ub[i] {
			return int(ua[i]) - int(ub[i])
		}
	}
	return len(ua) - len(ub)
}

// ombEntry is magpie's index entry for the copy at p of the library's
// skill name, read from where it came from (root, origin); an error
// when OpenMausBot couldn't use the copy: its SKILL.md isn't UTF-8 text
// (OpenMausBot hashes it as read into a string), or the folder has
// something its digest refuses.
func ombEntry(p, name, source, root, origin string) (map[string]any, error) {
	md, err := os.ReadFile(filepath.Join(p, "SKILL.md"))
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(md) {
		return nil, errors.New("its SKILL.md isn't UTF-8 text, which OpenMausBot can't read")
	}
	files, ok := ombDigest(p)
	if !ok {
		return nil, errors.New("it has a link in it, or folders deeper than 16, which OpenMausBot leaves out")
	}
	desc := ""
	if m, ok := readMeta(skillDir(name)); ok {
		desc = m.Description
	}
	sum := sha256.Sum256(md)
	return map[string]any{
		"description": desc,
		"source":      source,
		"root":        root,
		"origin":      origin,
		"label":       ombLabel,
		"sha256":      hex.EncodeToString(sum[:]),
		"filesSha256": files,
		"importedAt":  time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
		"warnings":    []string{},
	}, nil
}

// ombSame is whether the entry old says what e does, its time aside.
func ombSame(old gjson.Result, e map[string]any) bool {
	if !old.IsObject() {
		return false
	}
	for _, k := range []string{"description", "source", "root", "origin", "label", "sha256", "filesSha256"} {
		if v := old.Get(gjson.Escape(k)); v.Type != gjson.String || v.String() != e[k] {
			return false
		}
	}
	return old.Get("warnings").IsArray() && len(old.Get("warnings").Array()) == 0 && old.Get("importedAt").Type == gjson.String
}

// ombKept is whether old is a whole entry of magpie's saying the skill
// came from root and origin: one for a copy unchanged since needs no new
// one.
func ombKept(old gjson.Result, source, root, origin string) bool {
	if !old.IsObject() {
		return false
	}
	str := func(k string) (string, bool) {
		v := old.Get(k)
		return v.String(), v.Type == gjson.String
	}
	for k, want := range map[string]string{"source": source, "root": root, "origin": origin, "label": ombLabel} {
		if v, ok := str(k); !ok || v != want {
			return false
		}
	}
	for _, k := range []string{"sha256", "filesSha256"} {
		if v, ok := str(k); !ok || !ombHex.MatchString(v) {
			return false
		}
	}
	_, desc := str("description")
	_, at := str("importedAt")
	return desc && at && old.Get("warnings").IsArray()
}

var ombHex = lazyre.New(`^[a-f0-9]{64}$`)

// writeOMBIndex sets the entries in put and takes out those in drop, the
// others' bytes kept as they are, in the order they were. An index that
// can't be read, or isn't a JSON object, is left alone: written over, it
// would lose what OpenMausBot brought in.
func writeOMBIndex(path string, put map[string]map[string]any, drop []string) error {
	raw, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		raw = nil
	case err != nil:
		return err
	case !jsonread.ValidBytes(raw) || !gjson.ParseBytes(raw).IsObject():
		return fmt.Errorf("%s isn't the JSON object OpenMausBot writes, so magpie leaves it as it is", path)
	}
	var b bytes.Buffer
	b.WriteByte('{')
	n := 0
	add := func(k string, v []byte) {
		if n > 0 {
			b.WriteByte(',')
		}
		kb, _ := json.Marshal(k)
		b.Write(kb)
		b.WriteByte(':')
		b.Write(v)
		n++
	}
	done := map[string]bool{}
	changed := false
	gjson.ParseBytes(raw).ForEach(func(k, v gjson.Result) bool {
		name := k.String()
		if done[name] {
			return true
		}
		done[name] = true
		switch e, ok := put[name]; {
		case slices.Contains(drop, name):
			changed = true
		case ok:
			if !ombSame(v, e) {
				changed = true
				v, _ := json.Marshal(e)
				add(name, v)
			} else {
				add(name, []byte(v.Raw))
			}
		default:
			add(name, []byte(v.Raw))
		}
		return true
	})
	var added []string
	for name := range put {
		if !done[name] {
			added = append(added, name)
		}
	}
	slices.Sort(added)
	for _, name := range added {
		v, _ := json.Marshal(put[name])
		add(name, v)
		changed = true
	}
	b.WriteByte('}')
	if !changed {
		return nil
	}
	var out bytes.Buffer
	if err := json.Indent(&out, b.Bytes(), "", "  "); err != nil {
		return err
	}
	out.WriteByte('\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if raw == nil {
		// made private first, as OpenMausBot makes it: the write keeps
		// the mode of the file it replaces
		if err := appdir.WriteNew(path, nil); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	return edit.WriteAtomic(path, out.Bytes())
}

// ombFrom is where OpenMausBot is to take the library's skill s as having
// come from: an engine that loads that folder itself leaves the copy out
// (loadedInPlace), so a skill magpie gives Claude Code as well isn't
// offered twice to a bot on Claude with "Also use my Claude Code skills",
// nor one given Codex to a bot on Codex. Claude Code's comes first; one
// given to neither came from the library. OpenMausBot asks whether the
// folder there is still there at each turn, so one routed rather than
// linked (no folder of its own) still gets the copy.
func ombFrom(s *Skill, all []*Target) (source, root, origin string) {
	for _, o := range all {
		if o.Gone || o.Skills == "" || o.Agent.WSL != "" || !s.gives(o.Agent.ID) {
			continue
		}
		switch o.Agent.ID {
		case "claude":
			return "claudeCode", o.Skills, filepath.Join(o.Skills, s.Name)
		}
	}
	for _, o := range all {
		if o.Gone || o.Skills == "" || o.Agent.WSL != "" || o.Agent.ID != "codex" || !s.gives(o.Agent.ID) {
			continue
		}
		return "codex", o.Skills, filepath.Join(o.Skills, s.Name)
	}
	return "claudeCode", skillsDir(), skillDir(s.Name)
}

// syncOMBSkills gives OpenMausBot the library's skills it is to have, in
// its imported-skills store, and takes out the ones magpie put there that
// it no longer is to; its own imports stay as they are.
func (l *Library) syncOMBSkills(t *Target, res *Result, all []*Target) {
	if res.unreached(t) || t.OMB == "" {
		return
	}
	id := t.Agent.ID
	a := l.applied(id)
	prior := a.Skills
	index := ombIndex(t.OMB)
	raw, rerr := os.ReadFile(index)
	if rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
		// not known what OpenMausBot has: nothing is written or taken out
		res.fail(id, "skills", rerr)
		return
	}
	entry := func(name string) gjson.Result { return gjson.GetBytes(raw, gjson.Escape(name)) }
	var mine []string
	keep := func(name string) {
		if !slices.Contains(mine, name) {
			mine = append(mine, name)
		}
	}
	put := map[string]map[string]any{}
	var drop []string
	for _, name := range prior {
		s := l.skill(name)
		if s.gives(id) && ombName(name) {
			continue
		}
		p := filepath.Join(t.Skills, name)
		if !ours(p, name) {
			continue
		}
		// an agent gone from here keeps what it has until it is unticked
		if t.Gone && s.gives(id) {
			keep(name)
			continue
		}
		var err error
		if desktopEdited(p) {
			// changed in OpenMausBot: kept with the backups, not lost
			_, err = setAside(id, p)
		} else {
			err = unlink(p)
		}
		if err != nil {
			res.fail(id, "skill:"+name, err)
			keep(name)
			continue
		}
		drop = append(drop, name)
		res.changed(id)
	}
	for _, s := range l.Skills {
		if !s.gives(id) {
			continue
		}
		if t.Gone {
			if slices.Contains(prior, s.Name) {
				keep(s.Name)
			}
			continue
		}
		if !ombName(s.Name) {
			res.Problems = append(res.Problems, Problem{Agent: id, What: "skill:" + s.Name,
				Error: fmt.Sprintf("OpenMausBot takes a skill name of lowercase letters, digits and single hyphens, at most 64 long: %s isn't one", s.Name)})
			continue
		}
		p := filepath.Join(t.Skills, s.Name)
		copied := false
		if !ours(p, s.Name) {
			// one of OpenMausBot's own (brought in from another app) by
			// that name stays, the library's left out; magpie's own entry,
			// its folder gone, gets the folder back
			_, err := os.Lstat(p)
			if err == nil || entry(s.Name).Exists() && !slices.Contains(prior, s.Name) {
				res.Problems = append(res.Problems, Problem{Agent: id, What: "skill:" + s.Name, Own: true,
					Error: fmt.Sprintf("OpenMausBot already has a skill of its own called %s", s.Name)})
				continue
			}
			if err := copyIn(p, s.Name); err != nil {
				res.fail(id, "skill:"+s.Name, err)
				continue
			}
			copied = true
			res.changed(id)
		} else {
			current, err := copyIsFresh(p, l.libHash(s.Name), false)
			if err != nil {
				res.fail(id, "skill:"+s.Name, err)
				keep(s.Name)
				continue
			}
			switch {
			case !current && desktopEdited(p):
				// OpenMausBot leaves a changed copy out until it is
				// brought in again: the change isn't put over, nor is the
				// entry made to fit it
				keep(s.Name)
				res.Problems = append(res.Problems, Problem{Agent: id, What: "skill:" + s.Name,
					Error: fmt.Sprintf("%s was changed in OpenMausBot's copy, so the library's isn't put over it: delete %s to have the library's again", s.Name, p)})
				continue
			case !current:
				if err := copyIn(p, s.Name); err != nil {
					res.fail(id, "skill:"+s.Name, err)
					keep(s.Name)
					continue
				}
				copied = true
				res.changed(id)
			}
		}
		keep(s.Name)
		source, root, origin := ombFrom(s, all)
		// a copy as it was when its entry was written isn't read again
		// for the entry: each sync would read every file of every skill
		if !copied && ombKept(entry(s.Name), source, root, origin) {
			continue
		}
		e, err := ombEntry(p, s.Name, source, root, origin)
		if err != nil {
			res.fail(id, "skill:"+s.Name, err)
			continue
		}
		if !ombSame(entry(s.Name), e) {
			put[s.Name] = e
			res.changed(id)
		}
	}
	if len(put) > 0 || len(drop) > 0 {
		if err := writeOMBIndex(index, put, drop); err != nil {
			res.fail(id, "skills", err)
		}
	}
	a.Skills = mine
}
