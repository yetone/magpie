package library

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCrushFolderCollisionKeepsCopiesAndSources(t *testing.T) {
	for _, first := range []string{"pdf_tools", "pdf-tools-81a1ed"} {
		t.Run(first, func(t *testing.T) {
			h := sandbox(t)
			ok(t)(SetSkillHow("crush", HowCopy))
			src := filepath.Join(h, "src")
			names := []string{"pdf_tools", "pdf-tools-81a1ed"}
			original := map[string]string{}
			for _, name := range names {
				skill(t, filepath.Join(src, name), name, "Read "+name)
				original[name] = read(t, filepath.Join(src, name, "SKILL.md"))
			}
			second := names[0]
			if second == first {
				second = names[1]
			}
			ok(t)(InstallSkills(src, []string{first}, []string{"crush", "claude"}))
			p := filepath.Join(targetByID("crush").Skills, "pdf-tools-81a1ed")
			copyBefore := read(t, filepath.Join(p, "SKILL.md"))
			checkConflict := func(r *Result, err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
				if len(r.Problems) != 1 || !r.Problems[0].Own || r.Problems[0].Agent != "crush" || r.Problems[0].What != "skill:"+second {
					t.Fatalf("colliding folder was not reported for %s: %+v", second, r.Problems)
				}
			}
			checkConflict(InstallSkills(src, []string{second}, []string{"crush", "claude"}))
			if got := read(t, filepath.Join(p, "SKILL.md")); got != copyBefore {
				t.Fatalf("the first skill's copy was overwritten: %q", got)
			}
			for _, name := range names {
				if got := read(t, filepath.Join(src, name, "SKILL.md")); got != original[name] {
					t.Fatalf("source %s changed: %q", name, got)
				}
			}
			edited := strings.Replace(copyBefore, "# "+first, "# Edited first skill", 1)
			write(t, filepath.Join(p, "SKILL.md"), edited)
			made, exists := copiedAt(p)
			if !exists {
				t.Fatal("the first copy has no mark")
			}
			later := made.Add(time.Minute)
			if err := os.Chtimes(filepath.Join(p, "SKILL.md"), later, later); err != nil {
				t.Fatal(err)
			}
			checkConflict(Sync())
			for _, name := range names {
				want := original[name]
				if name == first {
					want = strings.Replace(want, "# "+first, "# Edited first skill", 1)
				}
				for _, dir := range []string{filepath.Join(src, name), filepath.Join(h, ".claude", "skills", name)} {
					if got := read(t, filepath.Join(dir, "SKILL.md")); got != want {
						t.Fatalf("edit reached the wrong source or changed its name at %s: %q", dir, got)
					}
				}
			}
			ok(t)(SkillAgents(second, []string{"claude"}))
			ok(t)(RemoveSkill(second))
			if got := read(t, filepath.Join(p, "SKILL.md")); got != edited {
				t.Fatalf("removing the other skill removed or changed the first copy: %q", got)
			}
			ok(t)(RemoveSkill(first))
			if _, err := os.Lstat(p); !os.IsNotExist(err) {
				t.Fatalf("removed Crush copy remains: %v", err)
			}
		})
	}
}

func TestSkillCopyOwnershipUsesItsRecordedName(t *testing.T) {
	h := sandbox(t)
	p := filepath.Join(h, "copy")
	for _, c := range []struct {
		from string
		want bool
	}{
		{filepath.Join(h, "old-library", "pdf"), true},
		{filepath.Join(h, "old-library", "pdf-tools"), false},
	} {
		for _, suffix := range []string{"\n", " by magpie, and copied again when it changes\n"} {
			write(t, filepath.Join(p, marker), "copied from "+c.from+suffix)
			if got := ours(p, "pdf"); got != c.want {
				t.Errorf("ours with %q = %v, want %v", c.from+suffix, got, c.want)
			}
		}
	}
}
