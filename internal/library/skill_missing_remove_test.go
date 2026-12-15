package library

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A skill brought in from the agents whose folder in the library is gone
// (windy on Discord: the row said its folder was gone from the library,
// and its trash failed with "lstat …/library/skills/orca-cli: no such
// file or directory"). Nothing is left to give back, so it is taken out
// as any other skill: its entry goes, and so do magpie's links to it in
// the agents, whichever way it is removed.
func TestRemoveSkillWithItsFolderGone(t *testing.T) {
	for _, how := range []struct {
		name   string
		remove func() (*Result, error)
	}{
		{"kept", func() (*Result, error) { return RemoveSkill("orca-cli") }},
		{"deleted", func() (*Result, error) { return RemoveSkillsHow([]string{"orca-cli"}, false) }},
		{"with others", func() (*Result, error) { return RemoveSkills([]string{"orca-cli", "pdf"}) }},
		{"taken off this computer", func() (*Result, error) { return DeleteSkill("orca-cli", true) }},
	} {
		t.Run(how.name, func(t *testing.T) {
			h := sandbox(t)
			noGoose(t, h)
			shared := filepath.Join(h, ".agents/skills")
			skill(t, filepath.Join(shared, "orca-cli"), "orca-cli", "Orca")
			// the user's own link to it in Claude Code's folder
			symlink(t, filepath.Join(shared, "orca-cli"), filepath.Join(h, ".claude/skills/orca-cli"))
			src := filepath.Join(h, "src/skills")
			skill(t, filepath.Join(src, "pdf"), "pdf", "Read PDFs")
			ok(t)(InstallSkills(src, []string{"pdf"}, []string{"claude"}))
			ok(t)(HandOverSkills([]string{"orca-cli"}))
			if !canPutBack(offSkill(t, "orca-cli")) {
				t.Fatal("a skill handed over can't be put back: the case isn't made")
			}
			claude := filepath.Join(h, ".claude/skills/orca-cli")
			if !ours(claude, "orca-cli") {
				t.Fatal("claude wasn't given the library's")
			}
			// gone from under the library, as the reporter's was
			if err := os.RemoveAll(skillDir("orca-cli")); err != nil {
				t.Fatal(err)
			}
			if v := offView(t, "orca-cli"); !v.Missing {
				t.Fatalf("its folder gone isn't said: %+v", v)
			}

			res, err := how.remove()
			if err != nil {
				t.Fatalf("removing it failed: %v", err)
			}
			if len(res.Unremoved) != 0 {
				t.Fatalf("unremoved: %+v", res.Unremoved)
			}
			v, err := Read(nil)
			if err != nil {
				t.Fatal(err)
			}
			if slices.ContainsFunc(v.Skills, func(s SkillView) bool { return s.Name == "orca-cli" }) {
				t.Error("it is still in the library")
			}
			if _, err := os.Lstat(claude); !os.IsNotExist(err) {
				t.Errorf("claude's link to it is still there: %v", err)
			}
			// nothing was there to put back where it came from
			if _, err := os.Lstat(filepath.Join(shared, "orca-cli")); !os.IsNotExist(err) {
				t.Errorf("something was made in ~/.agents/skills: %v", err)
			}
		})
	}
}

// offSkill is the library's record of the skill name.
func offSkill(t *testing.T, name string) *Skill {
	t.Helper()
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	s := l.skill(name)
	if s == nil {
		t.Fatalf("no skill %s", name)
	}
	return s
}
