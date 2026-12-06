package library

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// 629911dw on X: Claude Code had its own aside-browser in
// ~/.claude/skills, and the library another aside-browser, not given to
// Claude Code. Claude Code's own was in no list: FoundSkills leaves out a
// name the library has. It is listed now as the agent's own, given or
// not, and settled either way: kept (the library's taken off the agent),
// or set aside with the backups for the library's, never deleted.
func TestSameNameSkillShown(t *testing.T) {
	h := sandbox(t)
	ok(t)(CreateSkill("aside-browser", "The library's", []string{"codex"}))
	claude := filepath.Join(h, ".claude/skills/aside-browser")
	skill(t, claude, "aside-browser", "Mine")

	one := func(want int) []SameNameSkill {
		t.Helper()
		v, err := Read(nil)
		if err != nil {
			t.Fatal(err)
		}
		if slices.ContainsFunc(v.FoundSkills, func(f FoundSkill) bool { return f.Name == "aside-browser" }) {
			t.Errorf("listed as one to bring in: %+v", v.FoundSkills)
		}
		if len(v.SameNameSkills) != want {
			t.Fatalf("same-name skills: %+v", v.SameNameSkills)
		}
		return v.SameNameSkills
	}
	// not given to Claude Code: its own is listed, Codex's link isn't
	f := one(1)[0]
	if f.Name != "aside-browser" || !slices.Equal(f.Agents, []string{"claude"}) || len(f.Given) != 0 || f.Same || f.Description != "Mine" || f.Path != claude {
		t.Errorf("claude's own: %+v", f)
	}

	// given to Claude Code: still listed, said to be in the way, untouched
	r, err := SkillAgents("aside-browser", []string{"codex", "claude"})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Problems) != 1 || r.Problems[0].Agent != "claude" || !r.Problems[0].Own {
		t.Fatalf("problems: %+v", r.Problems)
	}
	if f := one(1)[0]; !slices.Equal(f.Given, []string{"claude"}) {
		t.Errorf("given: %+v", f)
	}
	if linked(claude) || !strings.Contains(read(t, filepath.Join(claude, "SKILL.md")), "Mine") {
		t.Error("claude's own was touched")
	}

	// kept: Claude Code is off the library's, its own still listed
	ok(t)(KeepAgentSkill("aside-browser", "claude"))
	if f := one(1)[0]; len(f.Given) != 0 || !slices.Equal(f.Agents, []string{"claude"}) {
		t.Errorf("after keep: %+v", f)
	}

	// the library's in its place: Claude Code's own is with the backups,
	// whole, and no longer listed
	ok(t)(UseLibrarySkill("aside-browser", "claude"))
	if !ours(claude, "aside-browser") {
		t.Error("claude hasn't the library's")
	}
	m, _ := filepath.Glob(filepath.Join(BackupDir(), "*", "claude", "skills", "aside-browser", "SKILL.md"))
	if len(m) != 1 || !strings.Contains(read(t, m[0]), "Mine") || read(t, filepath.Join(filepath.Dir(m[0]), "scripts/run.sh")) == "" {
		t.Errorf("claude's own isn't kept whole with the backups: %v", m)
	}
	one(0)
}

// The very same files as the library's, in an agent not given it, are
// listed too, said to be the same; an agent linking to another folder by
// that name has it as its own, and agents sharing one folder are one row.
func TestSameNameSkillKinds(t *testing.T) {
	h := sandbox(t)
	ok(t)(CreateSkill("notes", "Notes", nil))
	copyTo := filepath.Join(h, ".gemini/skills/notes")
	if err := copyDir(skillDir("notes"), copyTo); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(h, "src/notes")
	skill(t, mine, "notes", "Elsewhere")
	if err := os.MkdirAll(filepath.Join(h, ".claude/skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(mine, filepath.Join(h, ".claude/skills/notes")); err != nil {
		t.Fatal(err)
	}
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]SameNameSkill{}
	for _, f := range v.SameNameSkills {
		got[f.Agents[0]] = f
	}
	if len(v.SameNameSkills) != 2 || !got["gemini"].Same || got["claude"].Same || got["claude"].Link != realDir(mine) {
		t.Errorf("same-name skills: %+v", v.SameNameSkills)
	}
}
