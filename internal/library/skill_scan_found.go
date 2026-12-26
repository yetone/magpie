package library

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/yetone/magpie/internal/skillscan"
)

// The skill check of the skills on this computer that aren't the
// library's (Hexguu on X: the ones already installed). `npx skills`, a
// company's own CLI and an agent's skill-creator all put a skill in an
// agent's folder, ~/.agents/skills or a project, where an agent reads it
// before the library ever has it. They get the library's rules
// (scanFolder), where the page lists them: In your agents, the same-name
// rows and a project's own. Read only: nothing here moves, changes or
// removes one.

// otherSkill is one of them. Key is what the page has for its row: a
// found skill's name, a same-name one's path, a project's own by the
// project's folder and its place in it. No name has a slash, so none is
// another's key.
type otherSkill struct {
	key  string
	root string
	// others are different skills by its name in other agents (the row's
	// "differs in"), read with it, as the row is all there is of them
	others []string
}

// otherSkills are the skills on this computer outside the library.
func otherSkills(l *Library) []otherSkill {
	var out []otherSkill
	for _, f := range foundSkills(l) {
		out = append(out, otherSkill{key: f.Name, root: f.real, others: f.otherAt})
	}
	for _, f := range sameNameSkills(l) {
		out = append(out, otherSkill{key: f.Path, root: f.real})
	}
	for _, p := range l.Projects {
		if fi, err := os.Stat(p.Dir); err != nil || !fi.IsDir() {
			continue
		}
		for _, o := range p.ownSkillsAll(p.guard()) {
			out = append(out, otherSkill{
				key:  p.Dir + "/" + o.Path,
				root: realDir(filepath.Join(p.Dir, filepath.FromSlash(o.Path))),
			})
		}
	}
	return out
}

// scan is o's report, kept while its files are as they were. Another by
// its name has its findings after, each file by where it is.
func (o otherSkill) scan() *skillscan.Report {
	return scanWith(o.root, o.others, func(root string) *skillscan.Report {
		return memoScan("found\x00"+root, root, scanFolder)
	})
}

// scanWith is read's report of root, with those of others after it, each
// file of theirs by where it is.
func scanWith(root string, others []string, read func(string) *skillscan.Report) *skillscan.Report {
	r := read(root)
	if len(others) == 0 || r.Off {
		return r
	}
	// a copy: the kept report is every reader's
	sum := &skillscan.Report{Findings: append([]skillscan.Finding{}, r.Findings...), More: r.More}
	for _, p := range others {
		x := read(realDir(p))
		if x.Off {
			return x
		}
		for _, f := range x.Findings {
			f.File = shownPath(p) + "/" + f.File
			sum.Findings = append(sum.Findings, f)
		}
		sum.More += x.More
	}
	return sum
}

// ScanFoundSkill is the check of one skill outside the library, by its
// key (otherSkill). A key that is none of them is refused: the page can't
// ask for any folder it likes.
func ScanFoundSkill(key string) (*skillscan.Report, error) {
	if !skillscan.On() {
		return offReport(), nil
	}
	l, err := load()
	if err != nil {
		return nil, err
	}
	for _, o := range otherSkills(l) {
		if o.key == key {
			return o.scan(), nil
		}
	}
	return nil, fmt.Errorf("no skill called %s outside the library", key)
}

// ScanFoundSkills is the check of every skill outside the library, by
// key: the ones with nothing found are left out. The check off, no
// folder is looked through.
func ScanFoundSkills() (map[string]ScanSummary, error) {
	out := map[string]ScanSummary{}
	if !skillscan.On() {
		return out, nil
	}
	l, err := load()
	if err != nil {
		return nil, err
	}
	for _, o := range otherSkills(l) {
		if r := o.scan(); len(r.Findings) > 0 {
			out[o.key] = SummaryOf(r)
		}
	}
	return out, nil
}
