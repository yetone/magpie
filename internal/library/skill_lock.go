package library

// The skills CLI's lock, kept consistent with what magpie removes
// (@Eternalfate__ on X). As the CLI itself has it (vercel-labs/skills
// 1.9.1, src/skill-lock.ts, src/remove.ts, src/list.ts):
//   - the global lock is $XDG_STATE_HOME/skills/.skill-lock.json when that
//     is set, else ~/.agents/.skill-lock.json: {"version": 3, "skills":
//     {<installed name>: {...}}, "dismissed": ..., "lastSelectedAgents": ...};
//   - a skill's folder is ~/.agents/skills/<sanitizeName(installed name)>
//     (the canonical path), whatever XDG_STATE_HOME says;
//   - `skills remove` takes the lock entry away with that folder, once no
//     other agent's folder still has the skill: "the lock entry tracks the
//     canonical path, so it survives for as long as that path does";
//   - `skills list -g` lists an entry with no skill of its name on disk as
//     "Missing (in the lock file, not on disk)".
//
// So a skill magpie deletes from ~/.agents/skills takes its lock entry
// with it (forgetSkillLock), and one `skills remove` took away is one
// whose folder and entry are both gone (cliForgot, skill_dangling.go).

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/lazyre"
)

// cliLockFile is the lock the skills CLI reads and writes (getSkillLockPath).
func cliLockFile() string {
	if x := appdir.Getenv("XDG_STATE_HOME"); x != "" {
		return filepath.Join(x, "skills", ".skill-lock.json")
	}
	return filepath.Join(home(), ".agents", ".skill-lock.json")
}

// skillLockFiles are every lock tracer.lock reads: the CLI's, and
// ~/.agents' one written before XDG_STATE_HOME was set.
func skillLockFiles() []string {
	out := []string{cliLockFile()}
	if p := filepath.Join(home(), ".agents", ".skill-lock.json"); p != out[0] {
		out = append(out, p)
	}
	return out
}

var cliNameRun = lazyre.New(`[^a-z0-9._]+`)

// cliName is the folder the skills CLI keeps a skill of that installed
// name in (sanitizeName in its src/sanitize.ts).
func cliName(name string) string {
	s := cliNameRun.ReplaceAllString(strings.ToLower(name), "-")
	s = strings.TrimRight(strings.TrimLeft(s, ".-"), ".-")
	if len(s) > 255 {
		s = s[:255]
	}
	if s == "" {
		return "unnamed-skill"
	}
	return s
}

// lockNames are the folders the lock at path has entries for. ok is false
// when the lock is there but can't be read or isn't the CLI's shape:
// unknown. A lock that isn't there is ok, with none.
func lockNames(path string) (names map[string]bool, there, ok bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, false, absent(err)
	}
	var f struct {
		Skills map[string]json.RawMessage `json:"skills"`
	}
	if json.Unmarshal(b, &f) != nil || f.Skills == nil {
		return nil, true, false
	}
	names = map[string]bool{}
	for k := range f.Skills {
		names[cliName(k)] = true
	}
	return names, true, true
}

// cliStillHas is whether the skills CLI still finds a skill in the folder
// called name: in ~/.agents/skills, or in an agent's own folder, as
// `skills remove` looks before it takes the lock entry away. A folder that
// can't be looked at is taken as having it.
func cliStillHas(name string) bool {
	dirs := []string{sharedSkillsDir()}
	for _, t := range Targets() {
		if t.Skills != "" && t.Desktop == nil {
			dirs = append(dirs, t.Skills)
		}
	}
	for _, d := range dirs {
		if _, err := os.Stat(filepath.Join(d, name, "SKILL.md")); err == nil || !absent(err) {
			return true
		}
	}
	return false
}

// forgetSkillLock takes the skills CLI's lock entries for the skill whose
// folder was called name out of every lock, once magpie has taken that
// folder away and the CLI finds the skill nowhere else: what `npx skills
// remove` does with them. Left as they were, `skills list -g` names the
// skill "Missing (in the lock file, not on disk)". The rest of each lock is
// written back as it was (unknown fields and their order), through a temp
// file and a rename; a lock that can't be read or parsed is left alone.
func forgetSkillLock(name string) {
	if name == "" || cliStillHas(name) {
		return
	}
	for _, p := range skillLockFiles() {
		if err := dropFromLock(p, name); err != nil {
			log.Printf("library: the skills CLI's lock %s keeps %s: %v", p, name, err)
		}
	}
}

// dropFromLock takes the entries whose folder is name out of the lock at
// path.
func dropFromLock(path, name string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		if absent(err) {
			return nil
		}
		return err
	}
	top, err := objectOf(b)
	if err != nil {
		return err
	}
	i := top.index("skills")
	if i < 0 {
		return errors.New("no skills in it")
	}
	skills, err := objectOf(top.vals[i])
	if err != nil {
		return err
	}
	kept := object{}
	for j, k := range skills.keys {
		if cliName(k) != name {
			kept.keys, kept.vals = append(kept.keys, k), append(kept.vals, skills.vals[j])
		}
	}
	if len(kept.keys) == len(skills.keys) {
		return nil
	}
	if top.vals[i], err = kept.json(); err != nil {
		return err
	}
	whole, err := top.json()
	if err != nil {
		return err
	}
	var out bytes.Buffer
	// as the CLI writes it: JSON.stringify(lock, null, 2)
	if err := json.Indent(&out, whole, "", "  "); err != nil {
		return err
	}
	if bytes.HasSuffix(bytes.TrimRight(b, " \t\r"), []byte("\n")) {
		out.WriteByte('\n')
	}
	return edit.WriteAtomic(path, out.Bytes())
}

// object is a JSON object's members in the order they are written.
type object struct {
	keys []string
	vals []json.RawMessage
}

func (o object) index(k string) int {
	for i, x := range o.keys {
		if x == k {
			return i
		}
	}
	return -1
}

func objectOf(b []byte) (object, error) {
	var o object
	d := json.NewDecoder(bytes.NewReader(b))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return o, fmt.Errorf("not an object")
	}
	for d.More() {
		t, err := d.Token()
		if err != nil {
			return o, err
		}
		k, _ := t.(string)
		var v json.RawMessage
		if err := d.Decode(&v); err != nil {
			return o, err
		}
		o.keys, o.vals = append(o.keys, k), append(o.vals, v)
	}
	if t, err := d.Token(); err != nil || t != json.Delim('}') {
		return o, fmt.Errorf("not an object")
	}
	return o, nil
}

func (o object) json() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		e := json.NewEncoder(&b)
		e.SetEscapeHTML(false)
		if err := e.Encode(k); err != nil {
			return nil, err
		}
		b.Truncate(b.Len() - 1) // Encode's newline
		b.WriteByte(':')
		if err := json.Compact(&b, o.vals[i]); err != nil {
			return nil, err
		}
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// cliForgot is whether the skills CLI's lock no longer names the skill in
// ~/.agents/skills/<name>: its lock is there, can be read, and has no entry
// for that folder, which is what `skills remove` leaves. A lock that isn't
// there says nothing (the CLI isn't in use); one that can't be read is
// unknown.
func cliForgot(name string) bool {
	names, there, ok := lockNames(cliLockFile())
	return there && ok && !names[name]
}
