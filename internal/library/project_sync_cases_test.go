package library

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// #10517, #10518 (wjhwjhn on X/GitHub): project sync reuses skill hashes,
// copy marks and folder checks, skips an unchanged library.json and syncs
// projects and worktrees side by side. None of that may hide a real
// change: these run the whole Sync, with four workers, for copies given
// because the project asks for them and for an agent that can't read a
// link (Antigravity, as on Windows), through the cases a reused answer
// could get wrong.

type syncCase struct {
	agents []string
	setup  func(t *testing.T, dir string)
	copy   string // a copy magpie gives in each project
}

func syncCases(t *testing.T) map[string]func(t *testing.T) syncCase {
	return map[string]func(t *testing.T) syncCase{
		"copies": func(t *testing.T) syncCase {
			sandbox(t)
			return syncCase{
				agents: []string{"claude", "codex"},
				setup:  func(t *testing.T, dir string) { ok(t)(ProjectCopy(dir, true)) },
				copy:   ".claude/skills",
			}
		},
		"antigravity": func(t *testing.T) syncCase {
			antigravity(t)
			agyAt(t, map[string]string{"agy": "1.5.30"})
			return syncCase{agents: []string{"agy"}, setup: func(*testing.T, string) {}, copy: ".agents/skills"}
		},
	}
}

func fourWorkers(t *testing.T) {
	was := syncWorkersFn
	syncWorkersFn = func(bool) int { return 4 }
	t.Cleanup(func() { syncWorkersFn = was })
}

// projectsWithTrees makes n repositories, each with two worktrees, each a
// project with the skills on for the case's agents.
func projectsWithTrees(t *testing.T, c syncCase, n int, names ...string) (projs, trees []string) {
	t.Helper()
	for i := range n {
		dir := filepath.Join(t.TempDir(), "repo")
		write(t, filepath.Join(dir, "README.md"), "hi\n")
		gitInit(t, dir)
		for _, w := range []string{"a", "b"} {
			wt := filepath.Join(t.TempDir(), "wt-"+w)
			makeFakeWorktree(t, dir, w+string(rune('0'+i)), wt)
			trees = append(trees, wt)
		}
		ok(t)(AddProject(dir))
		c.setup(t, dir)
		for _, s := range names {
			ok(t)(ProjectSkill(dir, s, c.agents))
		}
		projs = append(projs, dir)
	}
	return projs, trees
}

func installSome(t *testing.T, names ...string) {
	t.Helper()
	src := filepath.Join(t.TempDir(), "src")
	for _, n := range names {
		skill(t, filepath.Join(src, n), n, "fixture "+n)
	}
	ok(t)(InstallSkills(src, names, nil))
}

func copyHas(t *testing.T, dir, rel, name, want string) {
	t.Helper()
	p := filepath.Join(dir, rel, name)
	if fi, err := os.Lstat(p); err != nil || !fi.IsDir() {
		t.Fatalf("%s isn't a copy: %v %v", p, fi, err)
	}
	if got := read(t, filepath.Join(p, "SKILL.md")); !strings.Contains(got, want) {
		t.Fatalf("%s has %q, want %q in it", p, got, want)
	}
}

// The user edits the copy in one worktree, then syncs: the edit goes to
// the library and to every project and worktree, and nothing copies the
// old text back over it, on that sync or the next.
func TestProjectSyncEditedCopyReachesEveryFolder(t *testing.T) {
	for name, mk := range syncCases(t) {
		t.Run(name, func(t *testing.T) {
			c := mk(t)
			fourWorkers(t)
			installSome(t, "pdf", "xlsx")
			projs, trees := projectsWithTrees(t, c, 3, "pdf", "xlsx")
			ok(t)(Sync())
			for _, d := range append(append([]string{}, projs...), trees...) {
				copyHas(t, d, c.copy, "pdf", "fixture pdf")
			}
			edited := filepath.Join(trees[3], c.copy, "pdf", "SKILL.md")
			write(t, edited, "---\nname: pdf\ndescription: fixture pdf\n---\nthe user's own edit\n")
			for range 2 {
				ok(t)(Sync())
				if got := read(t, filepath.Join(skillDir("pdf"), "SKILL.md")); !strings.Contains(got, "the user's own edit") {
					t.Fatalf("the library's pdf: %q", got)
				}
				for _, d := range append(append([]string{}, projs...), trees...) {
					copyHas(t, d, c.copy, "pdf", "the user's own edit")
					copyHas(t, d, c.copy, "xlsx", "fixture xlsx")
				}
			}
		})
	}
}

// A skill taken out and another put in under a new name with the same
// files (as a rename): the old copy leaves every folder though its files
// hash the same as the new one, and the new one is placed.
func TestProjectSyncRenamedSkill(t *testing.T) {
	for name, mk := range syncCases(t) {
		t.Run(name, func(t *testing.T) {
			c := mk(t)
			fourWorkers(t)
			installSome(t, "pdf")
			projs, trees := projectsWithTrees(t, c, 2, "pdf")
			ok(t)(Sync())
			ok(t)(RemoveSkill("pdf"))
			src := filepath.Join(t.TempDir(), "src")
			skill(t, filepath.Join(src, "pdf-reader"), "pdf-reader", "fixture pdf")
			ok(t)(InstallSkills(src, []string{"pdf-reader"}, nil))
			for _, d := range projs {
				ok(t)(ProjectSkill(d, "pdf-reader", c.agents))
			}
			ok(t)(Sync())
			for _, d := range append(append([]string{}, projs...), trees...) {
				if _, err := os.Lstat(filepath.Join(d, c.copy, "pdf")); !os.IsNotExist(err) {
					t.Errorf("%s still has pdf: %v", d, err)
				}
				copyHas(t, d, c.copy, "pdf-reader", "fixture pdf")
			}
		})
	}
}

// A project taken out: what magpie put in it and its worktrees comes out,
// the other projects keep theirs, and a sync after that writes nothing.
func TestProjectSyncRemovedProject(t *testing.T) {
	for name, mk := range syncCases(t) {
		t.Run(name, func(t *testing.T) {
			c := mk(t)
			fourWorkers(t)
			installSome(t, "pdf")
			projs, trees := projectsWithTrees(t, c, 3, "pdf")
			ok(t)(Sync())
			ok(t)(RemoveProject(projs[1], false))
			ok(t)(Sync())
			for i, d := range projs {
				gone := i == 1
				for _, x := range []string{d, trees[2*i], trees[2*i+1]} {
					_, err := os.Lstat(filepath.Join(x, c.copy, "pdf"))
					if gone != os.IsNotExist(err) {
						t.Errorf("%s: pdf there = %v, want %v", x, err == nil, !gone)
					}
				}
			}
			before, err := os.ReadFile(path())
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(before, []byte(projs[1])) {
				t.Errorf("library.json still names %s", projs[1])
			}
			saves := countSaves(t)
			ok(t)(Sync())
			after, _ := os.ReadFile(path())
			if !bytes.Equal(before, after) || saves() != 0 {
				t.Errorf("a sync that changed nothing wrote library.json %d times", saves())
			}
		})
	}
}

// A worktree made while a sync is placing copies: that sync finishes,
// and the next one gives the new worktree its skills.
func TestProjectSyncWorktreeAddedMidSync(t *testing.T) {
	for name, mk := range syncCases(t) {
		t.Run(name, func(t *testing.T) {
			c := mk(t)
			fourWorkers(t)
			installSome(t, "pdf", "xlsx")
			projs, _ := projectsWithTrees(t, c, 2, "pdf", "xlsx")
			ok(t)(Sync())
			late := filepath.Join(t.TempDir(), "wt-late")
			var once sync.Once
			was := openMarker
			openMarker = func(name string) (*os.File, error) {
				once.Do(func() { makeFakeWorktree(t, projs[0], "late", late) })
				return was(name)
			}
			t.Cleanup(func() { openMarker = was })
			// the library changes, so every copy's mark is read
			write(t, filepath.Join(skillDir("xlsx"), "SKILL.md"), "---\nname: xlsx\ndescription: fixture xlsx\n---\nv2\n")
			ok(t)(Sync())
			ok(t)(Sync())
			copyHas(t, late, c.copy, "pdf", "fixture pdf")
			copyHas(t, late, c.copy, "xlsx", "v2")
		})
	}
}

// The same library, synced with one worker and with four, writes the
// same library.json, and a second sync leaves it alone.
func TestProjectSyncSameJSONAnyWorkers(t *testing.T) {
	sandbox(t)
	installSome(t, "pdf", "xlsx", "docx")
	c := syncCase{agents: []string{"claude", "codex"}, setup: func(t *testing.T, dir string) { ok(t)(ProjectCopy(dir, true)) }, copy: ".claude/skills"}
	was := syncWorkersFn
	t.Cleanup(func() { syncWorkersFn = was })
	syncWorkersFn = func(bool) int { return 1 }
	projectsWithTrees(t, c, 4, "pdf", "xlsx", "docx")
	ok(t)(Sync())
	one, _ := os.ReadFile(path())
	syncWorkersFn = func(bool) int { return 4 }
	saves := countSaves(t)
	ok(t)(Sync())
	four, _ := os.ReadFile(path())
	if !bytes.Equal(one, four) || saves() != 0 {
		t.Errorf("four workers wrote library.json %d times, same bytes %v", saves(), bytes.Equal(one, four))
	}
}

// countSaves counts library.json writes from here on.
func countSaves(t *testing.T) func() int {
	t.Helper()
	var mu sync.Mutex
	n := 0
	was := writeLibrary
	writeLibrary = func(p string, b []byte) error {
		if p == path() {
			mu.Lock()
			n++
			mu.Unlock()
		}
		return was(p, b)
	}
	t.Cleanup(func() { writeLibrary = was })
	return func() int { mu.Lock(); defer mu.Unlock(); return n }
}

// Projects of one repository, synced at once, each keep their block in its
// shared info/exclude: none reads the file, waits, and writes over another's
// block written in between.
func TestProjectExcludeBlocksKeptSideBySide(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	gitInit(t, repo)
	g, found := gitOf(repo)
	if !found {
		t.Fatal("no repository")
	}
	was := readExclude
	readExclude = func(f string) ([]byte, error) {
		b, err := was(f)
		time.Sleep(20 * time.Millisecond) // the gap a busy disk leaves
		return b, err
	}
	t.Cleanup(func() { readExclude = was })
	var wg sync.WaitGroup
	var subs []string
	for i := range 6 {
		sub := filepath.Join(repo, "pkg", string(rune('a'+i)))
		subs = append(subs, sub)
		wg.Go(func() {
			if err := (&Project{Dir: sub}).writeExclude(g, []string{".claude/skills/pdf"}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	b := read(t, filepath.Join(repo, ".git", "info", "exclude"))
	for i := range subs {
		if want := "/pkg/" + string(rune('a'+i)) + "/.claude/skills/pdf"; !strings.Contains(b, want) {
			t.Errorf("info/exclude lost %s:\n%s", want, b)
		}
	}
}
