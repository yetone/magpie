package library

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/skillscan"
	"github.com/yetone/magpie/internal/termsafe"
)

// An update with new warnings waits for the user (Hexguu on X). The
// skills.sh campaign of 2026 put up clean skills, let them be installed,
// and then updated them with instructions to run a loader. So the version
// fetched is read by the skill check (skill_scan.go) before it is put in
// the installed one's place: with a warning the installed one doesn't
// have, it isn't, and the user is shown the new ones to say.

// HeldUpdate is an update of a skill or a plugin not made, or a new skill
// of a folder taken whole not added, for the warnings it would bring; or
// what an install fetched with warnings nobody was shown (UnseenError).
type HeldUpdate struct {
	Name string `json:"name"`
	// Report is the warnings the version here doesn't have
	Report *skillscan.Report `json:"report"`
	// Seen says which warnings they are: an update asked for with it is
	// made as long as those are still the new ones (UpdateSkillSeen,
	// UpdatePluginSeen, InstallPluginsSeen and the other installs)
	Seen string `json:"seen,omitempty"`
	// ID is a new skill's (NewSkill.ID), which stays offered to add
	ID string `json:"id,omitempty"`
}

// WarnedError is an update of one skill or plugin refused for its new
// warnings.
type WarnedError struct {
	HeldUpdate
	plugin bool // of a plugin, which the plugin check read
}

func (e *WarnedError) Error() string {
	n, at, check := len(e.Report.Findings)+e.Report.More, "", "skill check"
	if e.plugin {
		check = "plugin check"
	}
	if len(e.Report.Findings) > 0 {
		f := e.Report.Findings[0]
		// a file's name is its repository's to choose, and this is said in
		// a terminal too
		if at = strings.Join(strings.Fields(termsafe.Text(f.File)), " "); f.Line > 0 {
			at += fmt.Sprintf(":%d", f.Line)
		}
	}
	if n == 1 {
		return fmt.Sprintf("%s isn't updated: the update brings a warning of the %s that the version here doesn't have (%s)", e.Name, check, at)
	}
	return fmt.Sprintf("%s isn't updated: the update brings %d warnings of the %s that the version here doesn't have (first %s)", e.Name, n, check, at)
}

// check reads the version fetched against the one installed, before the
// library's lock is taken: up.held is set when it brings new warnings. An
// installed one that isn't there or can't be read has none, so each of
// the fetched one's is new.
func (up *skillUpdate) check(s *Skill) {
	if !skillscan.On() {
		return
	}
	up.hash = hashDir(up.from)
	if up.hash != "" && up.hash == s.Hash {
		// the version it is at: unchanged there, or the one another
		// computer's user has (skill_carry.go)
		return
	}
	here := realDir(skillDir(up.name))
	now := scanWhole(up.from, here)
	if now.Warns() == 0 {
		return
	}
	up.held = freshUpdate(up.name, scanWhole(here, ""), now)
}

// freshUpdate is the update of name held for the warnings now has that
// old, the version here, doesn't: nil when there are none.
func freshUpdate(name string, old, now *skillscan.Report) *HeldUpdate {
	fresh := skillscan.Fresh(old, now)
	if len(fresh) == 0 {
		return nil
	}
	var keys []string
	for _, f := range fresh {
		keys = append(keys, f.Key())
	}
	slices.Sort(keys)
	sum := sha256.Sum256([]byte(strings.Join(slices.Compact(keys), "\n")))
	r := skillscan.New()
	r.Put(fresh...)
	return &HeldUpdate{Name: name, Report: r.Report(), Seen: hex.EncodeToString(sum[:6])}
}

// scanWhole is scanFetched with every finding kept, for skillscan.Fresh.
// A file that is the same in had, when given, is left out: it says
// nothing new, and what is read goes to what the update changes.
func scanWhole(root, had string) *skillscan.Report {
	r := newRead(skillscan.NewAll())
	r.fetched, r.had = true, had
	r.folder(root, "")
	return r.report()
}

// waits is whether the update still isn't to be made by itself: the
// library's skill isn't at that version by now (updated by hand while
// this one was fetched).
func (up *skillUpdate) waits(s *Skill) bool {
	return up.held != nil && (s == nil || up.hash == "" || s.Hash != up.hash)
}

// holdUpdate keeps a held update for the skill's row, which goes on
// saying there is one.
func holdUpdate(h *HeldUpdate) {
	checks.Lock()
	defer checks.Unlock()
	c := checks.m[h.Name]
	if c.Status != "update" {
		c = SkillCheck{Name: h.Name, Status: "update"}
	}
	c.Held = h
	checks.m[h.Name] = c
}

// stillHeld is had's held update, when the check made now finds the skill
// at the same commit there: read already, so not fetched and read again.
func stillHeld(had, now SkillCheck) *HeldUpdate {
	if had.Held == nil || now.Status != "update" || now.Commit == "" || now.Commit != had.Commit {
		return nil
	}
	return had.Held
}

// newWarned is the check of a new skill (NewSkill.Scan): nil without a
// warning.
func newWarned(dir string) *skillscan.Report {
	if r := scanFetched(dir); r.Warns() > 0 {
		return r
	}
	return nil
}

// holdWarned leaves out of the skills to add those that warn as fetched
// now and didn't when they were offered, and returns them. Each stays
// offered, its row saying what was found.
func (a *newAdds) holdWarned(hit []NewSkill) []HeldUpdate {
	if !skillscan.On() {
		return nil
	}
	var out []HeldUpdate
	for _, n := range hit {
		g := a.groups[n.From]
		if g == nil || n.Scan != nil {
			continue
		}
		r := newWarned(filepath.Join(g.p.root, filepath.FromSlash(n.Path)))
		if r == nil {
			continue
		}
		g.paths = slices.DeleteFunc(g.paths, func(p string) bool { return p == n.Path })
		out = append(out, HeldUpdate{Name: n.Name, ID: n.ID, Report: r})
		newFound.Lock()
		for i, x := range newFound.m[n.placeKey()] {
			if x.ID == n.ID {
				newFound.m[n.placeKey()][i].Scan = r
			}
		}
		newFound.Unlock()
	}
	a.order = slices.DeleteFunc(a.order, func(from string) bool { return len(a.groups[from].paths) == 0 })
	return out
}
