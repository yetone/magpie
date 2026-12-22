package library

// An agent given its skills as copies (#896) may change one of them: the
// agent itself edits the skill, or the user does in that agent's folder.
// The copy then differs from the library's skill, as it does when the
// library's has changed, and a sync made it again from the library's,
// which undid the edit at the next start of magpie (Joren on Discord). So
// a sync first tells the two apart by magpie's mark, written as the copy
// was made: a copy with anything in it newer than its mark was edited since,
// and the library takes the newest such edit, which the sync then gives to
// every other agent. The library's own change wins when it is newer still
// (an update, a folder edited by hand). An edit that loses, to the library
// or to a newer edit in another agent, is never lost: it is kept aside
// with the backups, as an agent's own skill is.

import (
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// blocked is whether the copy at p is one takeEdits couldn't scan. With
// none, which is nearly always, p isn't followed: a sync asked for each
// skill in each agent, and following every one was seconds of a click on
// Windows (zysicyj on X).
func (l *Library) blocked(p string) bool {
	return len(l.blockedSkills) > 0 && l.blockedSkills[realDir(p)]
}

// takeEdits takes into the library the newest edit made in an agent's copy
// of each of its skills, before the sync gives the library's to the agents.
func (l *Library) takeEdits(targets []*Target, res *Result) {
	failed := func(agent, name, p string, err error) {
		res.fail(agent, "skill:"+name, err)
		if l.blockedSkills == nil {
			l.blockedSkills = map[string]bool{}
		}
		l.blockedSkills[realDir(p)] = true
	}
	doneParts := scanParts()
	defer func() { doneParts() }()
	dropParts := func() {
		doneParts()
		doneParts = func() {}
	}
	workers := syncWorkersFn(l.bg)
	if workers > 1 && len(l.Skills) > 1 {
		runBounded(len(l.Skills), workers, func(i int) {
			l.libHash(l.Skills[i].Name)
		})
	}

	type edit struct {
		agent, path string
		at          time.Time
	}
	type projCand struct {
		skill, path, lib string
	}
	type projScan struct {
		valid     bool
		real      string
		untouched bool
		edited    bool
		at        time.Time
	}

	libBySkill := make(map[string]string, len(l.Skills))
	for _, s := range l.Skills {
		lib := realDir(skillDir(s.Name))
		if l.libHash(s.Name) != "" {
			libBySkill[s.Name] = lib
		}
	}

	// Collect project and worktree Placed entries once by skill name and scan
	// non-link copies with bounded concurrency.
	var cands []projCand
	candIdxBySkill := map[string][]int{}
	for _, p := range l.Projects {
		for _, f := range append([]*Project{p}, p.Trees...) {
			for _, e := range f.Placed {
				name := filepath.Base(filepath.FromSlash(e))
				lib, ok := libBySkill[name]
				if !ok {
					continue
				}
				idx := len(cands)
				cands = append(cands, projCand{
					skill: name,
					path:  filepath.Join(f.Dir, filepath.FromSlash(e)),
					lib:   lib,
				})
				candIdxBySkill[name] = append(candIdxBySkill[name], idx)
			}
		}
	}
	scans := make([]projScan, len(cands))
	runBounded(len(cands), workers, func(i int) {
		c := cands[i]
		fi, err := os.Lstat(c.path)
		if err != nil || linkEntry(fi) || !fi.IsDir() {
			return
		}
		m, ok := readCopyMark(c.path)
		if !ok || !m.isOurs(c.skill) || m.modTime.IsZero() {
			return
		}
		real := realDir(c.path)
		at, err := changedAt(c.path)
		if err != nil {
			// A project copy that can't be read is reported by syncProjects.
			scans[i] = projScan{valid: true, real: real}
			return
		}
		if !at.After(m.modTime) {
			scans[i] = projScan{valid: true, real: real, untouched: true}
			return
		}
		if !sameAsLibrary(c.path, c.lib) {
			scans[i] = projScan{valid: true, real: real, edited: true, at: at}
			return
		}
		scans[i] = projScan{valid: true, real: real}
	})

	for _, s := range l.Skills {
		lib, ok := libBySkill[s.Name]
		if !ok {
			continue
		}
		var edits []edit
		seen := map[string]bool{}
		for _, t := range targets {
			if t.Skills == "" || t.indexed() || t.Unreached != nil || !s.gives(t.Agent.ID) {
				continue
			}
			p := skillPath(t, s.Name)
			// A copy from before Crush's matching folders may hold an edit.
			if _, err := os.Lstat(p); os.IsNotExist(err) {
				p = filepath.Join(t.Skills, s.Name)
			}
			// an agent in WSL linked to magpie's copy there: an edit made
			// through the link is in that copy (wsl_skills.go)
			if t.Store != "" && ours(p, s.Name) && linked(p) {
				p = filepath.Join(t.Store, s.Name)
			}
			fi, err := os.Lstat(p)
			if err != nil || linkEntry(fi) || !fi.IsDir() {
				continue
			}
			m, ok := readCopyMark(p)
			if !ok || !m.isOurs(s.Name) || m.modTime.IsZero() {
				continue
			}
			real := realDir(p)
			if seen[real] {
				continue
			}
			seen[real] = true
			at, err := changedAt(p)
			if err != nil {
				failed(t.Agent.ID, s.Name, p, err)
				continue
			}
			if !at.After(m.modTime) {
				if l.untouched == nil {
					l.untouched = map[string]bool{}
				}
				l.untouched[p] = true
				continue
			}
			if sameAsLibrary(p, lib) {
				continue
			}
			edits = append(edits, edit{t.Agent.ID, p, at})
		}
		// a copy outside an agent's own folder: an edit made there is the
		// library's to take as one in an agent's copy is
		// (a project's that can't be read is said by its sync, as one)
		other := func(agent, p string) {
			fi, err := os.Lstat(p)
			if err != nil || linkEntry(fi) || !fi.IsDir() {
				return
			}
			m, ok := readCopyMark(p)
			if !ok || !m.isOurs(s.Name) || m.modTime.IsZero() {
				return
			}
			real := realDir(p)
			if seen[real] {
				return
			}
			seen[real] = true
			at, err := changedAt(p)
			switch {
			case err != nil:
				if agent != "project" {
					failed(agent, s.Name, p, err)
				}
			case !at.After(m.modTime):
				if l.untouched == nil {
					l.untouched = map[string]bool{}
				}
				l.untouched[p] = true
			case !sameAsLibrary(p, lib):
				edits = append(edits, edit{agent, p, at})
			}
		}
		// An interrupted Crush migration may leave both entries. Read the
		// older folder too before syncSkills removes it.
		for _, t := range targets {
			if baseID(t) != "crush" || t.Skills == "" || t.Unreached != nil || !s.gives(t.Agent.ID) {
				continue
			}
			if old := filepath.Join(t.Skills, s.Name); old != skillPath(t, s.Name) {
				other(t.Agent.ID, old)
			}
		}
		// the shared copy (#4958), in ~/.agents/skills where no link could
		// be made (Windows without the right to), before syncShared sets
		// the stale copy aside. An agent whose own folder that is has had
		// its copy read above.
		if !seen[realDir(sharedSkillsDir())] {
			other("agents", filepath.Join(sharedSkillsDir(), s.Name))
		}
		// a project's copies: of a project that takes copies, and those
		// of an agent that skips a junction (#6610), where a link was
		// edited in place in the library's own folder
		for _, idx := range candIdxBySkill[s.Name] {
			sc := scans[idx]
			if !sc.valid || seen[sc.real] {
				continue
			}
			seen[sc.real] = true
			p := cands[idx].path
			switch {
			case sc.untouched:
				if l.untouched == nil {
					l.untouched = map[string]bool{}
				}
				l.untouched[p] = true
			case sc.edited:
				edits = append(edits, edit{"project", p, sc.at})
			}
		}
		if len(edits) == 0 {
			continue
		}
		dropParts()
		// the newest edit, unless the library changed after it
		slices.SortStableFunc(edits, func(a, b edit) int { return b.at.Compare(a.at) })
		at, err := changedAt(lib)
		if err != nil {
			for _, e := range edits {
				failed(e.agent, s.Name, e.path, err)
			}
			continue
		}
		won := -1
		if edits[0].at.After(at) {
			won = 0
		}
		if won == 0 {
			e := edits[0]
			// the library's as it was, kept with the backups
			if _, err := keepLibrarySkill(s.Name, lib); err != nil {
				res.fail(e.agent, "skill:"+s.Name, err)
				continue
			}
			// a copy given under another name than the library's
			// (skill_specname.go) gives the edit back with the library's
			// own name line
			named, _, was := renamed(e.path)
			if named != "" {
				if err := unname(e.path, was); err != nil {
					res.fail(e.agent, "skill:"+s.Name, err)
					continue
				}
			}
			err := mirrorDir(e.path, lib)
			l.cacheMu.Lock()
			for _, otherSkill := range l.Skills {
				if otherSkill.Name == s.Name || samePlace(realDir(skillDir(otherSkill.Name)), lib) {
					delete(l.hashes, otherSkill.Name)
				}
			}
			l.specNames = nil
			l.cacheMu.Unlock()
			if err != nil {
				res.fail(e.agent, "skill:"+s.Name, err)
				continue
			}
			log.Printf("library: %s changed %s in its copy; the library takes it, and the other agents get it", e.agent, s.Name)
			// made again, with a mark newer than the edit, so the copy isn't
			// taken for edited once the library's changes after it
			if err := copyInAs(e.path, s.Name, named); err != nil {
				res.fail(e.agent, "skill:"+s.Name, err)
			}
			res.changed(e.agent)
		}
		for i, e := range edits {
			if i == won {
				continue
			}
			// lost to a newer change: kept aside, and the sync makes the
			// copy again from the library's
			if dst, err := setAside(e.agent, e.path); err != nil {
				res.fail(e.agent, "skill:"+s.Name, err)
			} else {
				log.Printf("library: %s's edit of %s lost to a newer change; kept at %s", e.agent, s.Name, dst)
				res.changed(e.agent)
			}
		}
	}
}

// copiedAt is when magpie made the copy at p: its mark's time.
func copiedAt(p string) (time.Time, bool) {
	fi, err := os.Stat(filepath.Join(p, marker))
	if err != nil {
		return time.Time{}, false
	}
	return fi.ModTime(), true
}

// changedAt is when anything in the folder last changed: the newest time
// of what is in it, a file or a folder (one taken away changes its
// folder's), leaving aside magpie's mark and what Finder or version
// control keep in it. An incomplete walk can't establish when it changed.
func changedAt(dir string) (time.Time, error) {
	var at time.Time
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
		fi, err := d.Info()
		if err != nil {
			return err
		}
		if fi.ModTime().After(at) {
			at = fi.ModTime()
		}
		return nil
	})
	return at, err
}

// SkipInSkill is whether a name in a skill folder is not part of the
// skill: magpie's mark on a copy it made, version control's folder, and
// what a file manager writes into a folder the user opened — Finder's
// .DS_Store, Windows Explorer's desktop.ini and Thumbs.db, whose case
// isn't fixed. Every walker of a skill's files leaves the same ones out,
// so its hash, its tree, a copy of it and a bundle of it agree, and none
// of them counts as a change the user made to the skill.
func SkipInSkill(name string) bool {
	return name == marker || name == ".git" ||
		strings.EqualFold(name, ".DS_Store") ||
		strings.EqualFold(name, "desktop.ini") ||
		strings.EqualFold(name, "Thumbs.db")
}

// runtimeCacheDirs are folders created by running or checking a skill's
// scripts (Python bytecode and tool caches), never part of the skill itself.
var runtimeCacheDirs = map[string]bool{
	"__pycache__":   true,
	".pytest_cache": true,
	".mypy_cache":   true,
	".ruff_cache":   true,
}

// isPythonBytecode is whether a file name is compiled Python bytecode (.pyc or .pyo).
func isPythonBytecode(name string) bool {
	return len(name) > 4 && (strings.EqualFold(name[len(name)-4:], ".pyc") || strings.EqualFold(name[len(name)-4:], ".pyo"))
}

// skipSkillEntry is whether an entry in a skill folder is not part of the
// skill: everything SkipInSkill leaves out, plus Python runtime caches
// (__pycache__, .pytest_cache, .mypy_cache, .ruff_cache directories and
// .pyc/.pyo files). Matching directories and files separately keeps a
// real directory such as fixtures.pyc/ intact.
func skipSkillEntry(name string, dir bool) bool {
	if SkipInSkill(name) {
		return true
	}
	if dir {
		return runtimeCacheDirs[name]
	}
	return isPythonBytecode(name)
}

// keepLibrarySkill copies the library's skill to the backups before an
// edit is taken over it.
func keepLibrarySkill(name, lib string) (string, error) {
	dst := filepath.Join(BackupDir(), time.Now().Format("2006-01-02_15-04-05.000"), "library", "skills", name)
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return "", err
	}
	return dst, copyDir(lib, dst)
}

// mirrorDir makes the folder to hold what from does: its files written
// over to's, and what to has that from doesn't taken away, leaving aside
// magpie's mark and what Finder or version control keep. File by file, so
// a library skill that is a folder of the user's stays that folder.
func mirrorDir(from, to string) error {
	err := filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		if p != from && skipSkillEntry(d.Name(), d.IsDir()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		dst := filepath.Join(to, rel)
		switch {
		case d.IsDir():
			if fi, err := os.Lstat(dst); err == nil && !fi.IsDir() {
				os.Remove(dst)
			}
			return os.MkdirAll(dst, 0o755)
		case d.Type()&fs.ModeSymlink != 0:
			t, err := os.Readlink(p)
			if err != nil {
				return nil
			}
			if cur, err := os.Readlink(dst); err == nil && cur == t {
				return nil
			}
			if err := os.RemoveAll(dst); err != nil {
				return err
			}
			return os.Symlink(t, dst)
		case d.Type().IsRegular():
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if fi, err := os.Lstat(dst); err == nil && !fi.Mode().IsRegular() {
				if err := os.RemoveAll(dst); err != nil {
					return err
				}
			}
			mode := fs.FileMode(0o644)
			if fi, err := d.Info(); err == nil {
				mode = fi.Mode().Perm()
			}
			return os.WriteFile(dst, b, mode)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return filepath.WalkDir(to, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == to {
			return err
		}
		if skipSkillEntry(d.Name(), d.IsDir()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(to, p)
		if _, err := os.Lstat(filepath.Join(from, rel)); err == nil {
			return nil
		}
		if err := os.RemoveAll(p); err != nil {
			return err
		}
		if d.IsDir() {
			return filepath.SkipDir
		}
		return nil
	})
}
