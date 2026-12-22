package library

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// Syncing projects with copied skills used to resolve the project root and
// parent skills folder via EvalSymlinks once per skill, open each copy's
// .magpie-library mark file several times, and re-hash each library skill
// per project copy rather than sharing l.libHash across the sync.
func TestProjectSyncReusesHashesParentChecksAndMarks(t *testing.T) {
	sandbox(t)
	src := filepath.Join(t.TempDir(), "src")
	const nSkills = 6
	var names []string
	for i := range nSkills {
		name := fmt.Sprintf("perf-skill-%02d", i)
		names = append(names, name)
		write(t, filepath.Join(src, name, "SKILL.md"), "---\nname: "+name+"\ndescription: fixture\n---\nbody\n")
	}
	ok(t)(InstallSkills(src, names, nil))

	var projs []string
	for i := range 2 {
		dir := filepath.Join(t.TempDir(), fmt.Sprintf("proj-%d", i))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		ok(t)(AddProject(dir))
		ok(t)(ProjectCopy(dir, true))
		for _, name := range names {
			ok(t)(ProjectSkill(dir, name, []string{"claude", "codex"}))
		}
		projs = append(projs, dir)
	}

	l, err := load()
	if err != nil {
		t.Fatal(err)
	}

	var evalCalls, markOpens, libSkillLooks atomic.Int64
	origEval := evalSymlinks
	evalSymlinks = func(p string) (string, error) {
		evalCalls.Add(1)
		return origEval(p)
	}
	t.Cleanup(func() { evalSymlinks = origEval })

	origOpen := openMarker
	openMarker = func(name string) (*os.File, error) {
		markOpens.Add(1)
		return origOpen(name)
	}
	t.Cleanup(func() { openMarker = origOpen })

	skillsRoot := realDir(filepath.Join(Dir(), "skills"))
	origLook := lookAt
	lookAt = func(p string) (part, bool) {
		if filepath.Dir(filepath.Clean(p)) == skillsRoot && strings.HasPrefix(filepath.Base(p), "perf-skill-") {
			libSkillLooks.Add(1)
		}
		return origLook(p)
	}
	t.Cleanup(func() { lookAt = origLook })

	res := &Result{}
	l.syncProjects(res)
	if len(res.Problems) > 0 {
		t.Fatalf("unexpected problems: %+v", res.Problems)
	}

	// 2 projects * (1 root + 2 skills dirs) = 6 EvalSymlinks calls;
	// old code called EvalSymlinks twice per entry (48+ calls).
	const maxEval = 10
	if got := evalCalls.Load(); got == 0 || got > maxEval {
		t.Fatalf("syncProjects called EvalSymlinks %d times, want in [1, %d]", got, maxEval)
	}
	// 2 projects * 6 skills * 2 dirs = 24 copies, each mark opened once;
	// old code opened each mark 3+ times (72+ opens).
	const totalCopies = 2 * nSkills * 2
	if got := markOpens.Load(); got == 0 || got > totalCopies {
		t.Fatalf("syncProjects opened .magpie-library %d times for %d copies, want in [1, %d]", got, totalCopies, totalCopies)
	}
	// Each library skill is resolved/hashed once via l.libHash across all
	// 24 copies; old code resolved realDir(skillDir(name)) 24 times.
	if got := libSkillLooks.Load(); got == 0 || got > nSkills {
		t.Fatalf("syncProjects resolved library skill dirs %d times for %d skills, want in [1, %d]", got, nSkills, nSkills)
	}

	// ownResources reuses folderGuard and skips EvalSymlinks on missing files.
	evalCalls.Store(0)
	_ = l.project(projs[0]).ownResources()
	if got := evalCalls.Load(); got > 4 {
		t.Fatalf("ownResources called EvalSymlinks %d times, want <= 4", got)
	}

	// Behavior parity: editing a library skill still updates the project copies.
	write(t, filepath.Join(skillDir(names[0]), "SKILL.md"), "---\nname: "+names[0]+"\ndescription: updated\n---\nnew body\n")
	l.hashes = nil
	res = &Result{}
	l.syncProjects(res)
	if len(res.Problems) > 0 {
		t.Fatalf("problems after skill edit: %+v", res.Problems)
	}
	if got := read(t, filepath.Join(projs[0], ".claude/skills", names[0], "SKILL.md")); !strings.Contains(got, "new body") {
		t.Fatalf("project copy did not update after library edit: %q", got)
	}
}
