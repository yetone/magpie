package library

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

// @Eternalfate__ on X: with every skill brought into the library from the
// agents, a skill's Remove only ever gave it back to them, so nothing took
// it off this computer. DeleteSkill takes it out for good: the folder the
// import moved in is deleted (nothing in the backups when not asked), each
// agent's entry magpie put in its place goes, and it isn't in "In your
// agents" again. An agent's own skill by that name that wasn't brought in
// stays as it is.
func TestDeleteImportedSkill(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need Developer Mode on Windows")
	}
	h := sandbox(t)
	claude := filepath.Join(h, ".claude/skills/notes")
	skill(t, claude, "notes", "Mine")
	codex := filepath.Join(h, ".codex/skills/notes")
	if err := os.MkdirAll(filepath.Dir(codex), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../.claude/skills/notes", codex); err != nil {
		t.Fatal(err)
	}
	// written by hand in another agent: another skill by the same name
	gemini := filepath.Join(h, ".gemini/skills/notes")
	skill(t, gemini, "notes", "Gemini's own")

	ok(t)(ImportSkill("notes"))
	v, _ := Read(nil)
	if len(v.Skills) != 1 || !slices.Equal(v.Skills[0].Back, []string{"claude", "codex"}) {
		t.Fatalf("skills: %+v", v.Skills)
	}

	ok(t)(DeleteSkill("notes", false))
	for _, p := range []string{skillDir("notes"), claude, codex} {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v", p, err)
		}
	}
	if m, _ := filepath.Glob(filepath.Join(BackupDir(), "*", "skills", "notes")); len(m) != 0 {
		t.Errorf("kept with the backups, though not asked: %v", m)
	}
	if readMetaOf(t, gemini) != "Gemini's own" {
		t.Error("gemini's own skill was touched")
	}
	v, _ = Read(nil)
	if len(v.Skills) != 0 || len(v.FoundSkills) != 1 || !slices.Equal(v.FoundSkills[0].Agents, []string{"gemini"}) {
		t.Fatalf("after: skills %+v, found %+v", v.Skills, v.FoundSkills)
	}

	// kept, as the sheet's tick asks by default: the folder goes to the
	// backups, not back to the agents
	skill(t, filepath.Join(h, ".claude/skills/keep"), "keep", "Kept")
	ok(t)(ImportSkill("keep"))
	ok(t)(DeleteSkill("keep", true))
	if _, err := os.Lstat(filepath.Join(h, ".claude/skills/keep")); !os.IsNotExist(err) {
		t.Errorf("it went back to claude: %v", err)
	}
	if m, _ := filepath.Glob(filepath.Join(BackupDir(), "*", "skills", "keep", "SKILL.md")); len(m) != 1 {
		t.Errorf("keep isn't with the backups: %v", m)
	}
}

// One the library only linked to: brought in from ~/.agents/skills, that
// entry was what came in, and agents reading the folder would keep it, so
// it goes too. One that links on from there to a folder elsewhere loses
// only its link, and a folder elsewhere an agent linked to stays as it
// is: neither was magpie's.
func TestDeleteLinkedImport(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("links need Developer Mode on Windows")
	}
	h := sandbox(t)
	link := func(to, at string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(to, at); err != nil {
			t.Fatal(err)
		}
	}
	shared := filepath.Join(h, ".agents/skills/pdf")
	skill(t, shared, "pdf", "PDFs")
	link(shared, filepath.Join(h, ".claude/skills/pdf"))
	dev := filepath.Join(h, "src/dev")
	skill(t, dev, "dev", "Work in progress")
	link(dev, filepath.Join(h, ".claude/skills/dev"))
	far := filepath.Join(h, "src/far")
	skill(t, far, "far", "Linked from the shared folder")
	link(far, filepath.Join(h, ".agents/skills/far"))
	link(filepath.Join(h, ".agents/skills/far"), filepath.Join(h, ".claude/skills/far"))

	ok(t)(ImportSkills([]string{"pdf", "dev", "far"}))
	v, _ := Read(nil)
	for _, s := range v.Skills {
		if len(s.Back) == 0 {
			t.Fatalf("%s can't go back: %+v", s.Name, s)
		}
	}
	for _, n := range []string{"pdf", "dev", "far"} {
		ok(t)(DeleteSkill(n, false))
	}
	for _, p := range []string{shared, filepath.Join(h, ".agents/skills/far"), skillDir("pdf"), skillDir("dev"), skillDir("far"),
		filepath.Join(h, ".claude/skills/pdf"), filepath.Join(h, ".claude/skills/dev"), filepath.Join(h, ".claude/skills/far")} {
		if _, err := os.Lstat(p); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v", p, err)
		}
	}
	if read(t, filepath.Join(dev, "SKILL.md")) == "" || read(t, filepath.Join(far, "SKILL.md")) == "" {
		t.Error("a folder elsewhere went with it")
	}
	v, _ = Read(nil)
	if len(v.Skills) != 0 || len(v.FoundSkills) != 0 {
		t.Fatalf("after: skills %+v, found %+v", v.Skills, v.FoundSkills)
	}
}
