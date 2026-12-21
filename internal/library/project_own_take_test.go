package library

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// realRepo makes proj a real git repository, and magpie's git the
// machine's, for git ls-files to answer.
func realRepo(t *testing.T, proj string) func(args ...string) {
	t.Helper()
	if realGit == "" {
		t.Skip("git isn't installed")
	}
	old := gitPath
	gitPath = func() string { return realGit }
	t.Cleanup(func() { gitPath = old })
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command(realGit, append([]string{"-C", proj}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+filepath.Join(t.TempDir(), "gitconfig"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-q")
	return run
}

// skillBackedUp is whether a backup holds a skill folder named name whose
// SKILL.md says said.
func skillBackedUp(t *testing.T, name, said string) bool {
	t.Helper()
	found := false
	filepath.WalkDir(BackupDir(), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() == "SKILL.md" && filepath.Base(filepath.Dir(p)) == name && read(t, p) == said {
			found = true
		}
		return nil
	})
	return found
}

// jasonidae on X: "你只是单个agent和全局做了区别对吧，不是单个project和全局
// project做了区别". Take over on a skill of the project's own makes it the
// library's for that project alone: its folder, every byte, moves into the
// library, and magpie places it back where it was for the agents here that
// read that folder in a project, a link recorded in Placed, kept out of
// git and followed by the repository's worktrees. No agent has it
// user-wide, ~/.agents/skills included, and no other project gets it.
// Removed from the library, its folder goes to the backups.
func TestProjectOwnSkillTakenOverForThisProjectAlone(t *testing.T) {
	h, proj := projectLib(t)
	realRepo(t, proj)
	ok(t)(SetSkillsWhere(SkillsInShared))
	other := filepath.Join(t.TempDir(), "other")
	gitInit(t, other)
	ok(t)(AddProject(other))
	own := filepath.Join(proj, ".claude", "skills", "mine")
	skill(t, own, "mine", "Mine")
	write(t, filepath.Join(own, "notes", "deep.txt"), "the user's own words\n")
	said := read(t, filepath.Join(own, "SKILL.md"))
	// git worktree add ../app-wt
	wt := filepath.Join(filepath.Dir(proj), "app-wt")
	tree := filepath.Join(proj, ".git", "worktrees", "app-wt")
	write(t, filepath.Join(wt, ".git"), "gitdir: "+tree+"\n")
	write(t, filepath.Join(tree, "gitdir"), filepath.Join(wt, ".git")+"\n")
	write(t, filepath.Join(tree, "commondir"), "../..\n")
	keepProjectTrees()

	if _, err := ProjectSkillTakeOver(proj, ".claude/skills/nope"); err == nil {
		t.Error("a skill the project doesn't have was taken over")
	}
	if _, err := ProjectSkillTakeOver(proj, "../x/mine"); err == nil {
		t.Error("a folder out of the project's skills folders was taken over")
	}
	ok(t)(ProjectSkillTakeOver(proj, ".claude/skills/mine"))

	l, _ := load()
	s := l.skill("mine")
	if s == nil {
		t.Fatal("mine isn't in the library")
	}
	if len(s.Agents) > 0 || s.Home != nil {
		t.Errorf("the library's mine is given user-wide, or kept to go back: %+v", s)
	}
	if fi, err := os.Lstat(skillDir("mine")); err != nil || linkEntry(fi) {
		t.Errorf("the library's mine isn't a folder of its own: %v", err)
	}
	if read(t, filepath.Join(skillDir("mine"), "SKILL.md")) != said || read(t, filepath.Join(skillDir("mine"), "notes", "deep.txt")) != "the user's own words\n" {
		t.Error("the library's mine hasn't the project's bytes")
	}
	p := l.project(proj)
	if !slices.Equal(p.Skills["mine"], []string{"claude"}) || !slices.Contains(p.Placed, ".claude/skills/mine") {
		t.Errorf("the project hasn't mine for Claude Code: %v placed %v", p.Skills["mine"], p.Placed)
	}
	if !ours(own, "mine") || read(t, filepath.Join(own, "notes", "deep.txt")) != "the user's own words\n" {
		t.Error("the project's folder isn't magpie's mine")
	}
	if slices.ContainsFunc(p.ownResources()["skills"], func(o OwnResource) bool { return o.Path == ".claude/skills/mine" }) {
		t.Error("mine is still listed as the project's own")
	}
	if !strings.Contains(excluded(t, proj), "/.claude/skills/mine\n") {
		t.Errorf("mine isn't kept out of git:\n%s", excluded(t, proj))
	}
	if p := filepath.Join(wt, ".claude", "skills", "mine"); !ours(p, "mine") {
		t.Error("the worktree hasn't mine")
	}
	for _, p := range []string{
		filepath.Join(h, ".claude", "skills", "mine"),
		filepath.Join(h, ".agents", "skills", "mine"),
		filepath.Join(other, ".claude", "skills", "mine"),
		filepath.Join(other, ".agents", "skills", "mine"),
	} {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Errorf("%s is there: %v", p, err)
		}
	}
	// a sync later keeps it so
	ok(t)(Sync())
	if _, err := os.Lstat(filepath.Join(h, ".agents", "skills", "mine")); !os.IsNotExist(err) {
		t.Error("a sync gave mine user-wide")
	}

	ok(t)(RemoveSkill("mine"))
	gone(t, own)
	if !skillBackedUp(t, "mine", said) {
		t.Error("mine removed from the library isn't in the backups")
	}
}

// A skill the library has by that name already: the very same files and
// the project gets the library's, its own copy set aside in the backups;
// other files and nothing is taken, so neither is lost, and the page is
// told which (OwnResource.Library) to offer Take over on the first alone.
// A folder the project's git keeps, or a link, is left as it is.
func TestProjectOwnSkillTakeOverRefusals(t *testing.T) {
	_, proj := projectLib(t)
	git := realRepo(t, proj)
	same := filepath.Join(proj, ".claude", "skills", "pdf")
	skill(t, same, "pdf", "Read PDFs")
	said := read(t, filepath.Join(same, "SKILL.md"))
	differ := filepath.Join(proj, ".claude", "skills", "docx")
	skill(t, differ, "docx", "Our own Word")
	team := filepath.Join(proj, ".claude", "skills", "team")
	skill(t, team, "team", "The team's")
	git("add", ".claude/skills/team")
	if err := os.Symlink(filepath.Join(proj, ".claude", "skills", "team"), filepath.Join(proj, ".claude", "skills", "linked")); err != nil {
		t.Skip("no symlinks here:", err)
	}

	v, _ := Read(nil)
	marks := map[string]string{}
	for _, r := range v.Projects[0].Own["skills"] {
		marks[r.Path] = r.Library
	}
	if marks[".claude/skills/pdf"] != "same" || marks[".claude/skills/docx"] != "other" || marks[".claude/skills/team"] != "" {
		t.Errorf("own rows: %v", marks)
	}

	refused := func(rel, want string) {
		t.Helper()
		abs := filepath.Join(proj, filepath.FromSlash(rel))
		was, _ := os.Lstat(abs)
		_, err := ProjectSkillTakeOver(proj, rel)
		var r *TakeOverRefused
		if !errors.As(err, &r) || r.Said != want {
			t.Errorf("%s: %v", rel, err)
		}
		if fi, err := os.Lstat(abs); err != nil || fi.Mode() != was.Mode() || ours(abs, filepath.Base(abs)) {
			t.Errorf("%s was changed: %v", rel, err)
		}
	}
	refused(".claude/skills/docx", takeOverOther)
	refused(".claude/skills/team", takeOverGit)
	refused(".claude/skills/linked", takeOverLink)
	if read(t, filepath.Join(skillDir("docx"), "SKILL.md")) == read(t, filepath.Join(differ, "SKILL.md")) {
		t.Error("the library's docx was written over")
	}
	l, _ := load()
	if l.skill("team") != nil || l.skill("linked") != nil || len(l.project(proj).Skills) > 0 {
		t.Errorf("a refused take over changed the library: %v", l.project(proj).Skills)
	}

	ok(t)(ProjectSkillTakeOver(proj, ".claude/skills/pdf"))
	l, _ = load()
	if s := l.skill("pdf"); s == nil || len(s.Agents) > 0 {
		t.Errorf("the library's pdf: %+v", s)
	}
	if !slices.Equal(l.project(proj).Skills["pdf"], []string{"claude"}) || !ours(same, "pdf") {
		t.Error("the project hasn't the library's pdf in its own's place")
	}
	if !skillBackedUp(t, "pdf", said) {
		t.Error("the project's own pdf isn't in the backups")
	}
}
