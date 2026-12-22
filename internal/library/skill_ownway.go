package library

// An agent may have a skill of its own by the name of one of the
// library's, in its own folder, and differing from it. Until the user
// settles it, the sync leaves the agent's as it is and says so in the
// Library's warning, which every update (by hand or by itself) brought
// back (#9872, IceCodeNew). SkillOwnWay is the user's standing answer,
// asked the first time skills are set to update by themselves and kept
// under Advanced:
//
//   - OwnKeep: the agent's own stays, the library's isn't put over it, and
//     the sync says nothing; the page lists it with the agents' skills by
//     the library's names, marked when the library's is newer.
//   - OwnLibrary: the library's is given in its place, and the agent's
//     own goes to the backups (setAside), at once and at every sync, so
//     an update brings the agents the library's new files.
//   - OwnAsk (and "", never chosen): the warning asks for each skill, as
//     before.
//
// Claude Desktop's and OpenMausBot's own can only be kept (takeLibrary):
// their warnings stay whatever the way.
//
// Several copies that differ (the library's and one or more agents') are
// settled for one of them with PickSkillCopy, after SkillCopyDiff shows
// what differs: the one picked is the library's, and every other goes to
// the backups.

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// The ways an agent's own skill by a library skill's name is settled.
const (
	OwnAsk     = "ask"
	OwnKeep    = "keep"
	OwnLibrary = "library"
)

// SetSkillOwnWay sets how an agent's own skill by a library skill's name
// is settled from now on. With OwnLibrary the change's sync settles every
// one there is now: each agent ticked for the library's gets it, its own
// kept with the backups.
func SetSkillOwnWay(way string) (*Result, error) {
	switch way {
	case OwnAsk, OwnKeep, OwnLibrary:
	default:
		return nil, fmt.Errorf("%q isn't a way: %s, %s or %s", way, OwnKeep, OwnLibrary, OwnAsk)
	}
	return change(func(l *Library) error {
		l.SkillOwnWay = way
		return nil
	})
}

// ownWay is the way in force: OwnAsk when none was chosen.
func (l *Library) ownWay() string {
	if l.SkillOwnWay == "" {
		return OwnAsk
	}
	return l.SkillOwnWay
}

// stamp is a time as the page reads it, "" for none.
func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// dated gives each same-name skill that differs from the library's when
// it and the library's last changed, and where the library's is: the
// page shows both sources with their times. Only those that differ are
// walked, the library's once a name.
func dated(out []SameNameSkill) {
	lib := map[string]string{}
	for i := range out {
		f := &out[i]
		if f.Same {
			continue
		}
		f.LibPath = skillDir(f.Name)
		if at, err := changedAt(realDir(f.Path)); err == nil {
			f.Changed = stamp(at)
		}
		at, ok := lib[f.Name]
		if !ok {
			if t, err := changedAt(realDir(f.LibPath)); err == nil {
				at = stamp(t)
			}
			lib[f.Name] = at
		}
		f.LibChanged = at
	}
}

// PickSkillCopy settles a skill the agents have copies of their own of,
// differing from the library's, for one of them. from is the copy's
// path as SameNameSkills lists it, or "" for the library's own. A copy
// picked takes the library's place (the library's as it was kept with
// the backups, and the skill counts as changed here, so an update asks
// before it is put over); then every agent with a copy of its own gets
// the library's, its own set aside with the backups. Claude Desktop's
// and OpenMausBot's can't be set aside and stay as they are.
func PickSkillCopy(name, from string) (*Result, error) {
	return change(func(l *Library) error {
		s := l.skill(name)
		if s == nil {
			return fmt.Errorf("no skill called %s", name)
		}
		var copies []SameNameSkill
		for _, f := range sameNameSkills(l) {
			if f.Name == name {
				copies = append(copies, f)
			}
		}
		if from != "" {
			i := slices.IndexFunc(copies, func(f SameNameSkill) bool { return f.Path == from })
			if i < 0 {
				return fmt.Errorf("%s isn't an agent's own %s", from, name)
			}
			lib := realDir(skillDir(name))
			if _, err := keepLibrarySkill(name, lib); err != nil {
				return err
			}
			err := mirrorDir(realDir(from), lib)
			l.cacheMu.Lock()
			delete(l.hashes, name)
			l.specNames = nil
			l.cacheMu.Unlock()
			if err != nil {
				return err
			}
		}
		done := map[string]bool{}
		for _, f := range copies {
			for _, id := range f.Agents {
				t := targetByID(id)
				if t == nil || t.indexed() || done[id] {
					continue
				}
				done[id] = true
				if err := takeLibrary(l, []*Skill{s}, t); err != nil {
					return fmt.Errorf("%s: %w", t.Agent.Name, err)
				}
			}
		}
		return nil
	})
}

// FileDiff is what differs in one file between the library's skill and
// an agent's copy: Lines, with Op "-" for the library's only, "+" for
// the copy's only and " " for both, around each change. Binary is a file
// that isn't text, and Cut a diff too long to show whole.
type FileDiff struct {
	Path   string     `json:"path"`
	Lines  []DiffLine `json:"lines,omitempty"`
	Binary bool       `json:"binary,omitempty"`
	Cut    bool       `json:"cut,omitempty"`
}

// DiffLine is a line of a FileDiff.
type DiffLine struct {
	Op   string `json:"op"`
	Text string `json:"text"`
}

const (
	diffFileMax  = 1 << 20 // a file bigger is said to differ, not compared
	diffLinesMax = 2000    // lines a side compared line by line
	diffShownMax = 4000    // lines shown, all files together
	diffAround   = 3       // unchanged lines shown around a change
)

// SkillCopyDiff is what differs between the library's skill and an
// agent's copy of its own, at path as SameNameSkills lists it: file by
// file, in order of their paths.
func SkillCopyDiff(name, path string) ([]FileDiff, error) {
	mu.Lock()
	l, err := load()
	mu.Unlock()
	if err != nil {
		return nil, err
	}
	if l.skill(name) == nil {
		return nil, fmt.Errorf("no skill called %s", name)
	}
	if !slices.ContainsFunc(sameNameSkills(l), func(f SameNameSkill) bool { return f.Name == name && f.Path == path }) {
		return nil, fmt.Errorf("%s isn't an agent's own %s", path, name)
	}
	a, err := skillFiles(realDir(skillDir(name)))
	if err != nil {
		return nil, err
	}
	b, err := skillFiles(realDir(path))
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for n := range a {
		names[n] = true
	}
	for n := range b {
		names[n] = true
	}
	order := make([]string, 0, len(names))
	for n := range names {
		order = append(order, n)
	}
	sort.Strings(order)
	out := []FileDiff{}
	shown := 0
	for _, n := range order {
		x, inA := a[n]
		y, inB := b[n]
		if inA && inB && bytes.Equal(x, y) {
			continue
		}
		d := FileDiff{Path: n}
		switch {
		case !text(x) || !text(y):
			d.Binary = true
		case shown >= diffShownMax:
			d.Cut = true
		default:
			d.Lines, d.Cut = lineDiff(splitText(x), splitText(y))
			if shown+len(d.Lines) > diffShownMax {
				d.Lines, d.Cut = d.Lines[:diffShownMax-shown], true
			}
			shown += len(d.Lines)
		}
		out = append(out, d)
	}
	return out, nil
}

// skillFiles are a skill folder's files by their slash paths, leaving
// aside magpie's mark and what Finder or version control keep. One too
// big to compare is held as nil, never equal to another's.
func skillFiles(dir string) (map[string][]byte, error) {
	out := map[string][]byte{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p != dir && skipSkillEntry(d.Name(), d.IsDir()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		rel = filepath.ToSlash(rel)
		if d.Type()&fs.ModeSymlink != 0 {
			t, err := os.Readlink(p)
			if err != nil {
				return nil
			}
			out[rel] = []byte("→ " + t)
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		if fi.Size() > diffFileMax {
			out[rel] = []byte{0}
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		out[rel] = b
		return nil
	})
	return out, err
}

// text is whether b reads as text: a file not there is (it is empty).
func text(b []byte) bool { return !bytes.Contains(b, []byte{0}) && utf8.Valid(b) }

func splitText(b []byte) []string {
	if len(b) == 0 {
		return nil
	}
	s := strings.ReplaceAll(string(b), "\r\n", "\n")
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// lineDiff is x to y line by line, the lines both have in common found
// by their longest common sequence, with diffAround lines kept around
// each change. Sides longer than diffLinesMax past what they start and
// end with alike are said whole: all of x out, all of y in, cut.
func lineDiff(x, y []string) ([]DiffLine, bool) {
	pre := 0
	for pre < len(x) && pre < len(y) && x[pre] == y[pre] {
		pre++
	}
	suf := 0
	for suf < len(x)-pre && suf < len(y)-pre && x[len(x)-1-suf] == y[len(y)-1-suf] {
		suf++
	}
	mx, my := x[pre:len(x)-suf], y[pre:len(y)-suf]
	var all []DiffLine
	for _, s := range x[:pre] {
		all = append(all, DiffLine{" ", s})
	}
	cut := false
	if len(mx) > diffLinesMax || len(my) > diffLinesMax {
		cut = true
		for _, s := range mx[:min(len(mx), diffLinesMax)] {
			all = append(all, DiffLine{"-", s})
		}
		for _, s := range my[:min(len(my), diffLinesMax)] {
			all = append(all, DiffLine{"+", s})
		}
	} else {
		n, m := len(mx), len(my)
		// lcs[i][j]: the longest common sequence of mx[i:] and my[j:]
		lcs := make([][]uint16, n+1)
		for i := range lcs {
			lcs[i] = make([]uint16, m+1)
		}
		for i := n - 1; i >= 0; i-- {
			for j := m - 1; j >= 0; j-- {
				if mx[i] == my[j] {
					lcs[i][j] = lcs[i+1][j+1] + 1
				} else {
					lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
				}
			}
		}
		i, j := 0, 0
		for i < n || j < m {
			switch {
			case i < n && j < m && mx[i] == my[j]:
				all = append(all, DiffLine{" ", mx[i]})
				i, j = i+1, j+1
			case i < n && (j == m || lcs[i+1][j] >= lcs[i][j+1]):
				all = append(all, DiffLine{"-", mx[i]})
				i++
			default:
				all = append(all, DiffLine{"+", my[j]})
				j++
			}
		}
	}
	for _, s := range x[len(x)-suf:] {
		all = append(all, DiffLine{" ", s})
	}
	// only the lines near a change
	keep := make([]bool, len(all))
	for k, d := range all {
		if d.Op == " " {
			continue
		}
		for c := max(0, k-diffAround); c <= min(len(all)-1, k+diffAround); c++ {
			keep[c] = true
		}
	}
	var out []DiffLine
	for k, d := range all {
		if keep[k] {
			if k > 0 && !keep[k-1] && len(out) > 0 {
				out = append(out, DiffLine{"…", ""})
			}
			out = append(out, d)
		}
	}
	return out, cut
}
