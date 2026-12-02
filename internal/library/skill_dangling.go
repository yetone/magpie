package library

// A skill linked in from a folder the user keeps, whose source is gone
// (@Eternalfate__ on X, #7226): "Bring in all" links a skill of the skills
// CLI's ~/.agents/skills into the library instead of moving it, and
// `npx skills remove <name>` then deletes that folder. The library's link
// leads nowhere, and every agent ticked for it was given a link to that
// link. markDangling marks such a skill Gone (the page offers to take it
// out, RemoveGoneSkills, which only removes the link) and Dangling, which
// `gives` reads, so no sync writes an agent a link to it. Nothing the user
// owns is touched: only magpie's own links are taken away, and a folder
// that can't be read is unknown, not gone.

import (
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"time"
)

// sourceGone is whether the library's skill by that name is a link to a
// folder that isn't there any more, or has no SKILL.md left. A skill that
// is a folder of the library's own, or a link that can't be looked at, is
// not: unknown keeps the entry.
func sourceGone(name string) bool {
	p := skillDir(name)
	if !linked(p) {
		return false
	}
	fi, err := os.Stat(p)
	if err != nil {
		return absent(err)
	}
	if !fi.IsDir() {
		return false
	}
	_, err = os.Stat(filepath.Join(p, "SKILL.md"))
	return err != nil && absent(err)
}

// markDangling sets Dangling for each skill linked in whose source is
// gone, marks it Gone, and clears that when it is back. It says whether a
// skill's Gone changed (to be saved). A skill from a repository keeps its
// Gone for skill_gone.go's own check.
func (l *Library) markDangling() bool {
	changed := false
	now := time.Now().UTC().Format(time.RFC3339)
	for _, s := range l.Skills {
		s.Dangling = false
		if s.Source.remote() {
			continue
		}
		switch {
		case sourceGone(s.Name):
			s.Dangling = true
			if s.Gone == "" {
				s.Gone, changed = now, true
			}
		case s.Gone != "" && linked(skillDir(s.Name)):
			if _, err := os.Stat(filepath.Join(skillDir(s.Name), "SKILL.md")); err == nil {
				s.Gone, changed = "", true
			}
		}
	}
	return changed
}

// removedByCLI is whether s is the library's link to a skill the skills
// CLI installed in ~/.agents/skills and `npx skills remove` has taken away
// since (@Eternalfate__ on X, #7226): that is what the CLI's remove leaves,
// and nothing else of it. All of these hold:
//   - s came from somewhere magpie traced when it was brought in (From:
//     the CLI's lock, or a git checkout), so it is no folder of the user's
//     own making;
//   - the library has it only as a link to an entry right in
//     ~/.agents/skills;
//   - ~/.agents/skills is there, and that entry itself isn't (not a link
//     to a drive that isn't mounted, not a folder emptied of its SKILL.md);
//   - the CLI's lock is there and no longer names it. `skills update`
//     keeps the entry while it writes the folder again, and a folder
//     deleted by hand leaves it (the CLI lists it as Missing): either way
//     the skill is only Gone, for the user to take out or get back.
//
// A folder or a lock that can't be read is unknown: the entry stays.
func removedByCLI(s *Skill) bool {
	if s.From == "" || s.Source.remote() {
		return false
	}
	p := skillDir(s.Name)
	to, ok := linkTarget(p)
	if !ok {
		return false
	}
	if !filepath.IsAbs(to) {
		to = filepath.Join(filepath.Dir(p), to)
	}
	to = filepath.Clean(to)
	sh := sharedSkillsDir()
	if fi, err := os.Stat(sh); err != nil || !fi.IsDir() || realDir(filepath.Dir(to)) != realDir(sh) {
		return false
	}
	if _, err := os.Lstat(to); !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	return cliForgot(filepath.Base(to))
}

// dropRemovedByCLI takes out of the library each skill linked in that
// `npx skills remove` took away (removedByCLI), as Remove takes out one
// gone: only the library's link and its entry go, and the next sync takes
// magpie's links to it out of the agents. The user isn't asked to clean up
// after a remove they made already. It says whether any went. Read after
// markDangling.
func (l *Library) dropRemovedByCLI() bool {
	var gone []string
	for _, s := range l.Skills {
		if s.Dangling && removedByCLI(s) {
			gone = append(gone, s.Name)
		}
	}
	for _, name := range gone {
		if _, err := removeSkillHow(l, name, "", false); err != nil {
			log.Printf("library: %s, removed by the skills CLI, stays: %v", name, err)
		}
	}
	return len(gone) > 0
}
