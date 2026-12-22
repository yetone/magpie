package library

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestSyncWorkersForCPU(t *testing.T) {
	cases := []struct {
		cpus int
		fg   int
		bg   int
	}{
		{0, 1, 1},
		{1, 1, 1},
		{2, 1, 1},
		{3, 1, 2},
		{4, 2, 2},
		{8, 4, 2},
		{12, 6, 2},
		{24, 6, 2},
	}
	for _, tc := range cases {
		if got := syncWorkersForCPU(tc.cpus, false); got != tc.fg {
			t.Errorf("syncWorkersForCPU(%d, false) = %d, want %d", tc.cpus, got, tc.fg)
		}
		if got := syncWorkersForCPU(tc.cpus, true); got != tc.bg {
			t.Errorf("syncWorkersForCPU(%d, true) = %d, want %d", tc.cpus, got, tc.bg)
		}
	}
}

// runWithPool must use free slots concurrently up to cap(sem) and must never
// deadlock when nested calls arrive against a saturated semaphore.
func TestRunWithPoolBoundedAndNoDeadlock(t *testing.T) {
	t.Run("bounded_parallelism", func(t *testing.T) {
		const limit = 4
		const tasks = 16
		sem := make(chan struct{}, limit)
		// Hold one slot for the caller itself, leaving limit-1 free slots.
		sem <- struct{}{}
		defer func() { <-sem }()

		var cur, peak, done atomic.Int64
		twoActive := make(chan struct{})
		var closeOnce sync.Once

		runWithPool(tasks, sem, func(i int) {
			n := cur.Add(1)
			for {
				p := peak.Load()
				if n <= p || peak.CompareAndSwap(p, n) {
					break
				}
			}
			if n >= 2 {
				closeOnce.Do(func() { close(twoActive) })
			} else if i == 0 {
				select {
				case <-twoActive:
				case <-time.After(10 * time.Second):
				}
			}
			done.Add(1)
			cur.Add(-1)
		})

		if got := done.Load(); got != tasks {
			t.Fatalf("done = %d, want %d", got, tasks)
		}
		if got := peak.Load(); got <= 1 || got > limit {
			t.Fatalf("peak concurrency = %d, want in [2, %d]", got, limit)
		}
		if got := len(sem); got != 1 {
			t.Fatalf("semaphore occupancy after runWithPool = %d, want 1", got)
		}
	})

	t.Run("saturated_nested_no_deadlock", func(t *testing.T) {
		const limit = 3
		const perOuter = 10
		sem := make(chan struct{}, limit)
		var cur, peak, done atomic.Int64

		finished := make(chan struct{})
		go func() {
			defer close(finished)
			var wg sync.WaitGroup
			for range limit {
				sem <- struct{}{}
				wg.Add(1)
				go func() {
					defer func() {
						<-sem
						wg.Done()
					}()
					runWithPool(perOuter, sem, func(int) {
						n := cur.Add(1)
						for {
							p := peak.Load()
							if n <= p || peak.CompareAndSwap(p, n) {
								break
							}
						}
						done.Add(1)
						cur.Add(-1)
					})
				}()
			}
			wg.Wait()
		}()

		select {
		case <-finished:
		case <-time.After(60 * time.Second):
			t.Fatal("nested runWithPool deadlocked on saturated semaphore")
		}
		if got := done.Load(); got != limit*perOuter {
			t.Fatalf("done = %d, want %d", got, limit*perOuter)
		}
		if got := peak.Load(); got > limit {
			t.Fatalf("peak concurrency = %d, want <= %d", got, limit)
		}
		if got := len(sem); got != 0 {
			t.Fatalf("semaphore leaked %d slots", got)
		}
	})
}

// Worker panics in runBounded and runWithPool must be recovered, wait for all
// workers to finish (releasing semaphore slots), and re-panic on the caller
// goroutine so callers (such as net/http) can recover as in serial execution.
func TestParallelWorkerPanicPropagatesToCaller(t *testing.T) {
	t.Run("runBounded", func(t *testing.T) {
		var caught any
		func() {
			defer func() { caught = recover() }()
			runBounded(8, 4, func(i int) {
				if i == 3 {
					panic("worker boom")
				}
			})
		}()
		if caught != "worker boom" {
			t.Fatalf("runBounded recovered %v, want %q", caught, "worker boom")
		}
	})

	t.Run("runWithPool", func(t *testing.T) {
		sem := make(chan struct{}, 4)
		sem <- struct{}{}
		defer func() { <-sem }()

		var caught any
		func() {
			defer func() { caught = recover() }()
			runWithPool(12, sem, func(i int) {
				if i == 5 {
					panic("pool boom")
				}
			})
		}()
		if caught != "pool boom" {
			t.Fatalf("runWithPool recovered %v, want %q", caught, "pool boom")
		}
		if got := len(sem); got != 1 {
			t.Fatalf("runWithPool leaked semaphore slots after panic: len(sem) = %d, want 1", got)
		}
	})
}

func makeFakeWorktree(t *testing.T, repo, name, wt string) {
	t.Helper()
	own := filepath.Join(repo, ".git", "worktrees", name)
	write(t, filepath.Join(wt, ".git"), "gitdir: "+own+"\n")
	write(t, filepath.Join(own, "gitdir"), filepath.Join(wt, ".git")+"\n")
	write(t, filepath.Join(own, "commondir"), "../..\n")
}

// flipCasePath toggles the case of the Windows drive letter (or first ASCII
// letter of the final path segment on case-insensitive macOS) so two paths
// point to the same directory with different casing.
func flipCasePath(p string) string {
	if runtime.GOOS == "windows" && len(p) >= 2 && p[1] == ':' {
		c := p[0]
		if c >= 'A' && c <= 'Z' {
			return string(c+('a'-'A')) + p[1:]
		}
		if c >= 'a' && c <= 'z' {
			return string(c-('a'-'A')) + p[1:]
		}
	}
	dir, base := filepath.Split(p)
	if base != "" {
		if strings.ToUpper(base) != base {
			return filepath.Join(dir, strings.ToUpper(base))
		}
		return filepath.Join(dir, strings.ToLower(base))
	}
	return p
}

// Projects sharing a git repository (including subdirs, worktrees with
// mixed-case gitdir:, or mixed-case root paths on Windows/darwin) must be
// grouped together so .git/info/exclude and shared folders are never written
// concurrently.
func TestProjectRepoGroupsMixedCase(t *testing.T) {
	base := t.TempDir()
	repoA := filepath.Join(base, "RepoAlpha")
	subA := filepath.Join(repoA, "sub")
	wtA := filepath.Join(base, "RepoAlpha-wt")
	repoB := filepath.Join(base, "RepoBeta")
	for _, d := range []string{repoA, subA, wtA, repoB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(repoA, "README.md"), "a\n")
	gitInit(t, repoA)
	write(t, filepath.Join(repoB, "README.md"), "b\n")
	gitInit(t, repoB)

	// Point worktree gitdir to repoA with flipped drive/path case on Windows
	// or folded case under projectRepoGroupsForOS(..., true).
	own := filepath.Join(repoA, ".git", "worktrees", "wt")
	gitdirTarget := own
	if runtime.GOOS == "windows" {
		gitdirTarget = flipCasePath(own)
	}
	write(t, filepath.Join(wtA, ".git"), "gitdir: "+gitdirTarget+"\n")
	write(t, filepath.Join(own, "gitdir"), filepath.Join(wtA, ".git")+"\n")
	write(t, filepath.Join(own, "commondir"), "../..\n")

	subVariant := subA
	if runtime.GOOS == "windows" {
		subVariant = flipCasePath(subA)
	}
	projs := []*Project{
		{Dir: repoA},
		{Dir: subVariant},
		{Dir: wtA},
		{Dir: repoB},
	}
	groups := projectRepoGroups(projs)
	if len(groups) != 2 {
		t.Fatalf("projectRepoGroups = %v, want 2 groups ([0 1 2] and [3])", groups)
	}
	if !slices.Equal(groups[0], []int{0, 1, 2}) || !slices.Equal(groups[1], []int{3}) {
		t.Fatalf("projectRepoGroups = %v, want [[0 1 2] [3]]", groups)
	}

	// Explicitly exercise case-folding logic even on case-sensitive Linux by
	// passing foldCase=true with differently-cased strings for a non-git dir.
	nonGit := filepath.Join(base, "PlainDir")
	if err := os.MkdirAll(nonGit, 0o755); err != nil {
		t.Fatal(err)
	}
	folded := projectRepoGroupsForOS([]*Project{
		{Dir: nonGit},
		{Dir: strings.ToLower(nonGit)},
		{Dir: repoB},
	}, true)
	if len(folded) != 2 || !slices.Equal(folded[0], []int{0, 1}) || !slices.Equal(folded[1], []int{2}) {
		t.Fatalf("projectRepoGroupsForOS(foldCase=true) = %v, want [[0 1] [2]]", folded)
	}
}

// Concurrent project/worktree sync and projectViews must run with bounded
// parallelism (forced via syncWorkersFn even on 2-3 core CI runners), keep
// same-repo projects serialized, and produce the exact deterministic problem
// and view order of serial execution across multiple repos and worktrees.
func TestSyncProjectsAndWorktreesParallelParityAndOrder(t *testing.T) {
	sandbox(t)
	origWorkers := syncWorkersFn
	syncWorkersFn = func(bool) int { return 4 }
	t.Cleanup(func() { syncWorkersFn = origWorkers })

	src := filepath.Join(t.TempDir(), "src")
	names := []string{"par-a", "par-b", "par-c"}
	for _, n := range names {
		write(t, filepath.Join(src, n, "SKILL.md"), "---\nname: "+n+"\ndescription: fixture\n---\nbody\n")
	}
	ok(t)(InstallSkills(src, names, nil))

	var projs []string
	wtByProj := make(map[string][]string, 3)
	for i := range 3 {
		dir := filepath.Join(t.TempDir(), fmt.Sprintf("repo-%d", i))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, "README.md"), "hi\n")
		gitInit(t, dir)
		wt1 := filepath.Join(t.TempDir(), fmt.Sprintf("repo-%d-wt1", i))
		wt2 := filepath.Join(t.TempDir(), fmt.Sprintf("repo-%d-wt2", i))
		makeFakeWorktree(t, dir, "wt1", wt1)
		makeFakeWorktree(t, dir, "wt2", wt2)

		// Put foreign par-b in BOTH wt1 and wt2 so both intra-repo worktree
		// order and inter-repo project order are checked.
		write(t, filepath.Join(wt1, ".agents/skills/par-b/SKILL.md"), "---\nname: par-b\ndescription: own wt1\n---\n")
		write(t, filepath.Join(wt2, ".agents/skills/par-b/SKILL.md"), "---\nname: par-b\ndescription: own wt2\n---\n")
		// Put a project-own skill in dir so projectViews exercises ownResources concurrently.
		write(t, filepath.Join(dir, ".agents/skills/own-skill/SKILL.md"), "---\nname: own-skill\ndescription: mine\n---\n")

		if _, err := AddProject(dir); err != nil {
			t.Fatal(err)
		}
		if _, err := ProjectCopy(dir, true); err != nil {
			t.Fatal(err)
		}
		for _, n := range names {
			if _, err := ProjectSkill(dir, n, []string{"claude", "codex"}); err != nil {
				t.Fatal(err)
			}
		}
		projs = append(projs, dir)
		wts := []string{wt1, wt2}
		slices.Sort(wts)
		wtByProj[dir] = wts
	}

	// Add a second project in a subfolder of repo-0 (with flipped drive case on
	// Windows) to verify mixed-case same-repo projects stay serialized and keep
	// both exclude blocks in repo-0/.git/info/exclude.
	repo0 := projs[0]
	sub0 := filepath.Join(repo0, "pkg-sub")
	if err := os.MkdirAll(sub0, 0o755); err != nil {
		t.Fatal(err)
	}
	sub0Add := sub0
	if runtime.GOOS == "windows" {
		sub0Add = flipCasePath(sub0)
	}
	if _, err := AddProject(sub0Add); err != nil {
		t.Fatal(err)
	}
	if _, err := ProjectCopy(sub0Add, true); err != nil {
		t.Fatal(err)
	}
	if _, err := ProjectSkill(sub0Add, "par-a", []string{"claude"}); err != nil {
		t.Fatal(err)
	}
	projs = append(projs, sub0Add)
	slices.Sort(projs)

	var wantOrder []string
	for _, dir := range projs {
		wantOrder = append(wantOrder, wtByProj[dir]...)
	}

	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	res := &Result{}
	l.syncProjects(res)

	var gotOrder []string
	for _, prob := range res.Problems {
		if prob.What == "project:par-b" {
			gotOrder = append(gotOrder, prob.Agent)
		}
	}
	if !slices.Equal(gotOrder, wantOrder) {
		t.Fatalf("parallel syncProjects problem order = %v, want %v", gotOrder, wantOrder)
	}

	// Both repo-0 and its subfolder project must retain their exclude blocks.
	excludeText := read(t, filepath.Join(repo0, ".git", "info", "exclude"))
	if !strings.Contains(excludeText, ".claude/skills/par-a") || !strings.Contains(excludeText, "pkg-sub/.claude/skills/par-a") {
		t.Fatalf("repo-0 info/exclude missing expected project blocks:\n%s", excludeText)
	}

	views := projectViews(l, res.Problems)
	if len(views) != len(projs) {
		t.Fatalf("projectViews len = %d, want %d", len(views), len(projs))
	}
	for i, v := range views {
		if v.Dir != projs[i] {
			t.Fatalf("views[%d].Dir = %s, want %s", i, v.Dir, projs[i])
		}
		if v.Dir != sub0Add && (len(v.Own["skills"]) != 1 || v.Own["skills"][0].Name != "own-skill") {
			t.Fatalf("views[%d].Own[skills] = %+v, want own-skill", i, v.Own["skills"])
		}
	}
}
