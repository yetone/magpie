package library

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// #7226: a skill brought in from ~/.agents/skills is a link into it. After
// `npx skills remove` the folder is gone: the library shows the skill as
// gone, no agent is given a link to it (and magpie's own link there is
// taken away), and the user's own files are untouched.
func TestLinkedInSkillWhoseSourceIsGone(t *testing.T) {
	h := sandbox(t)
	shared := filepath.Join(h, ".agents/skills")
	skill(t, filepath.Join(shared, "grilling"), "grilling", "Grill a plan")
	skill(t, filepath.Join(shared, "keeper"), "keeper", "Stays")
	os.MkdirAll(filepath.Join(h, ".claude"), 0o755)
	if _, err := ImportSkills([]string{"grilling", "keeper"}); err != nil {
		t.Fatal(err)
	}
	if _, err := SkillAgents("grilling", []string{"claude"}); err != nil {
		t.Fatal(err)
	}
	cl := filepath.Join(h, ".claude/skills/grilling")
	if _, err := os.Stat(filepath.Join(cl, "SKILL.md")); err != nil {
		t.Fatalf("the agent isn't given the skill: %v", err)
	}
	// npx skills remove grilling
	if err := os.RemoveAll(filepath.Join(shared, "grilling")); err != nil {
		t.Fatal(err)
	}
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range v.Skills {
		switch s.Name {
		case "grilling":
			if s.Gone == "" {
				t.Errorf("a skill whose source is gone isn't said to be: %+v", s)
			}
		case "keeper":
			if s.Gone != "" {
				t.Errorf("a skill whose source is there is gone: %+v", s)
			}
		}
	}
	// a change syncs every agent: none gets a link to it
	if _, err := SkillAgents("grilling", []string{"claude", "codex"}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{cl, filepath.Join(h, ".codex/skills/grilling")} {
		if _, err := os.Lstat(p); err == nil {
			t.Errorf("%s: an agent still has a link to the gone skill", p)
		}
	}
	if _, err := os.Stat(filepath.Join(shared, "keeper/SKILL.md")); err != nil {
		t.Errorf("another skill of the user's was touched: %v", err)
	}
	// the source comes back (an unmounted drive, a reinstall): given again
	skill(t, filepath.Join(shared, "grilling"), "grilling", "Grill a plan")
	if _, err := SkillAgents("grilling", []string{"claude"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(cl, "SKILL.md")); err != nil {
		t.Errorf("not given again once its source is back: %v", err)
	}
	v, _ = Read(nil)
	for _, s := range v.Skills {
		if s.Name == "grilling" && s.Gone != "" {
			t.Errorf("still gone with its source back: %+v", s)
		}
	}
}

// A folder with its SKILL.md taken out, what a skills CLI that empties the
// entry leaves, is as gone. The library's own folder never is.
func TestSourceGoneKinds(t *testing.T) {
	h := sandbox(t)
	shared := filepath.Join(h, ".agents/skills")
	skill(t, filepath.Join(shared, "a"), "a", "A")
	skill(t, skillDir("own"), "own", "Own")
	if err := dirLink(filepath.Join(shared, "a"), skillDir("a")); err != nil {
		t.Fatal(err)
	}
	if sourceGone("a") || sourceGone("own") {
		t.Fatal("a skill that is there is gone")
	}
	os.Remove(filepath.Join(shared, "a/SKILL.md"))
	if !sourceGone("a") {
		t.Error("an emptied entry isn't gone")
	}
	if sourceGone("own") || sourceGone("nothing") {
		t.Error("the library's own folder, or no entry, is gone")
	}
	os.RemoveAll(filepath.Join(shared, "a"))
	if !sourceGone("a") {
		t.Error("a removed folder isn't gone")
	}
	if _, err := os.Lstat(skillDir("a")); err != nil {
		t.Errorf("the library's link was taken away: %v", err)
	}
}

// @Eternalfate__ on X (#7226): a skill the skills CLI installed and the
// library brought in, removed with `npx skills remove`, goes from the
// library on its own: no Gone row to clean up, no agent left a link to it.
// What the CLI's remove doesn't leave keeps the entry, as Gone: the lock
// still naming it (an update writing the folder again, a folder deleted by
// hand), a link to a drive not mounted, no lock at all, a lock that can't
// be read.
func TestSkillsCLIRemoveTakesTheLinkedInSkillOut(t *testing.T) {
	for _, c := range []struct {
		name string
		gone func(t *testing.T, h, shared, lock string)
		out  bool
		// whether it reads as Gone is markDangling's: a link on to a
		// drive not there isn't followed alike on Windows
		either bool
	}{
		{"removed", func(t *testing.T, h, shared, lock string) {
			os.RemoveAll(filepath.Join(shared, "grilling"))
			cliLock(t, lock, "keeper")
		}, true, false},
		{"lock still names it", func(t *testing.T, h, shared, lock string) {
			os.RemoveAll(filepath.Join(shared, "grilling"))
		}, false, false},
		{"no lock", func(t *testing.T, h, shared, lock string) {
			os.RemoveAll(filepath.Join(shared, "grilling"))
			os.Remove(lock)
		}, false, false},
		{"lock unreadable", func(t *testing.T, h, shared, lock string) {
			os.RemoveAll(filepath.Join(shared, "grilling"))
			write(t, lock, `{"version": 3, "skills": {`)
		}, false, false},
		{"entry links to a drive not there", func(t *testing.T, h, shared, lock string) {
			os.RemoveAll(filepath.Join(shared, "grilling"))
			if err := os.Symlink(filepath.Join(h, "Volumes/gone/grilling"), filepath.Join(shared, "grilling")); err != nil {
				t.Skip("no symlinks here:", err)
			}
			cliLock(t, lock, "keeper")
		}, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := sandbox(t)
			shared := filepath.Join(h, ".agents/skills")
			lock := filepath.Join(h, ".agents/.skill-lock.json")
			skill(t, filepath.Join(shared, "grilling"), "grilling", "Grill a plan")
			skill(t, filepath.Join(shared, "keeper"), "keeper", "Stays")
			cliLock(t, lock, "grilling", "keeper")
			os.MkdirAll(filepath.Join(h, ".claude"), 0o755)
			if _, err := ImportSkills([]string{"grilling", "keeper"}); err != nil {
				t.Fatal(err)
			}
			if _, err := SkillAgents("grilling", []string{"claude"}); err != nil {
				t.Fatal(err)
			}
			cl := filepath.Join(h, ".claude/skills/grilling")
			if _, err := os.Stat(filepath.Join(cl, "SKILL.md")); err != nil {
				t.Fatalf("the agent isn't given the skill: %v", err)
			}
			c.gone(t, h, shared, lock)
			v, err := Read(nil)
			if err != nil {
				t.Fatal(err)
			}
			var listed *SkillView
			for i, s := range v.Skills {
				if s.Name == "grilling" {
					listed = &v.Skills[i]
				}
			}
			if !slices.ContainsFunc(v.Skills, func(s SkillView) bool { return s.Name == "keeper" && s.Gone == "" }) {
				t.Fatal("the other skill isn't listed as it was")
			}
			if _, err := os.Stat(filepath.Join(shared, "keeper/SKILL.md")); err != nil {
				t.Fatalf("the user's other skill was touched: %v", err)
			}
			if !c.out {
				if listed == nil {
					t.Fatal("taken out, though the skills CLI didn't remove it")
				}
				if listed.Gone == "" && !c.either {
					t.Fatalf("not said to be gone: %+v", *listed)
				}
				return
			}
			if listed != nil {
				t.Fatalf("still listed after npx skills remove: %+v", *listed)
			}
			if _, err := os.Lstat(skillDir("grilling")); err == nil {
				t.Error("the library's link to it stayed")
			}
			if _, err := os.Lstat(cl); err == nil {
				t.Error("the agent was left a link to it")
			}
			// and it stays out: the next change doesn't bring it back
			if _, err := SkillAgents("keeper", []string{"claude"}); err != nil {
				t.Fatal(err)
			}
			v, _ = Read(nil)
			if slices.ContainsFunc(v.Skills, func(s SkillView) bool { return s.Name == "grilling" }) {
				t.Error("listed again")
			}
		})
	}
}

// Taking out a skill whose linked-in source is gone gives the agents no
// link back to that source: it would point at nothing.
func TestRemoveGoneLinkedInSkillLeavesNoDanglingLink(t *testing.T) {
	h := sandbox(t)
	shared := filepath.Join(h, ".agents/skills")
	skill(t, filepath.Join(shared, "grilling"), "grilling", "Grill a plan")
	os.MkdirAll(filepath.Join(h, ".claude/skills"), 0o755)
	if err := os.Symlink(filepath.Join(shared, "grilling"), filepath.Join(h, ".claude/skills/grilling")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	if _, err := ImportSkills([]string{"grilling"}); err != nil {
		t.Fatal(err)
	}
	os.RemoveAll(filepath.Join(shared, "grilling"))
	if _, err := Read(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := RemoveGoneSkillsHow([]string{"grilling"}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(h, ".claude/skills/grilling")); err == nil {
		t.Error("the agent was given back a link to a folder that is gone")
	}
}
