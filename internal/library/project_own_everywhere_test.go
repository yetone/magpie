package library

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// jasonidae on X: a skill a project keeps in its own folder stays that
// project's. magpie lists it under the project, raises it to no agent
// user-wide by itself, also when two projects have it, and brings it into
// the library only when the user gives it to every project
// (ProjectSkillEverywhere): linked to the project's folder, which is left as
// it was, for the agents that read that folder in a project.
func TestProjectOwnSkillRaisedOnlyByHand(t *testing.T) {
	h, proj := projectLib(t)
	ok(t)(SetSkillsWhere(SkillsInShared))
	other := filepath.Join(t.TempDir(), "other")
	gitInit(t, other)
	ok(t)(AddProject(other))
	own := filepath.Join(proj, ".claude", "skills", "mine")
	for _, p := range []string{proj, other} {
		skill(t, filepath.Join(p, ".claude", "skills", "mine"), "mine", "Mine")
	}
	before := read(t, filepath.Join(own, "SKILL.md"))
	ok(t)(Sync())

	userWide := []string{filepath.Join(h, ".claude", "skills", "mine"), filepath.Join(h, ".agents", "skills", "mine")}
	l, _ := load()
	if l.skill("mine") != nil {
		t.Fatal("the projects' own skill was brought into the library by itself")
	}
	if slices.ContainsFunc(foundSkills(l), func(f FoundSkill) bool { return f.Name == "mine" }) {
		t.Error("the projects' own skill is offered as one found in the agents")
	}
	for _, p := range userWide {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Errorf("%s is there before the user asked: %v", p, err)
		}
	}
	if !slices.ContainsFunc(l.project(proj).ownResources()["skills"], func(o OwnResource) bool { return o.Path == ".claude/skills/mine" }) {
		t.Fatal("the project's own skill isn't listed under the project")
	}

	if _, err := ProjectSkillEverywhere(t.Context(), proj, ".claude/skills/pdf"); err == nil {
		t.Error("a skill the project doesn't have was given to every project")
	}
	if _, err := ProjectSkillEverywhere(t.Context(), proj, "../x/mine"); err == nil {
		t.Error("a folder out of the project's skills folders was taken")
	}
	ok(t)(ProjectSkillEverywhere(t.Context(), proj, ".claude/skills/mine"))
	l, _ = load()
	s := l.skill("mine")
	if s == nil || !slices.Equal(s.Agents, []string{"claude"}) {
		t.Fatalf("mine isn't the library's for Claude Code: %+v", s)
	}
	if realDir(skillDir("mine")) != realDir(own) {
		t.Errorf("the library doesn't link the project's folder: %s", realDir(skillDir("mine")))
	}
	for _, p := range userWide {
		if !ours(p, "mine") {
			t.Errorf("%s isn't magpie's link to mine", p)
		}
	}
	if fi, err := os.Lstat(own); err != nil || linkEntry(fi) || read(t, filepath.Join(own, "SKILL.md")) != before {
		t.Errorf("the project's own folder was changed: %v", err)
	}
	if !slices.ContainsFunc(l.project(proj).ownResources()["skills"], func(o OwnResource) bool { return o.Path == ".claude/skills/mine" }) {
		t.Error("the project's own skill isn't its own any more")
	}
}
