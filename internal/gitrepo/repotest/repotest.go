// Package repotest lays out git repositories for tests, no git run.
package repotest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/uncpath"
)

// Put writes s to the file p, making its folder.
func Put(t testing.TB, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Clone lays out a repository at dir as git clone does, its remote url, ""
// for none.
func Clone(t testing.TB, dir, url string) {
	t.Helper()
	git := filepath.Join(dir, ".git")
	Put(t, filepath.Join(git, "HEAD"), "ref: refs/heads/main\n")
	for _, d := range []string{"objects", "refs/heads"} {
		if err := os.MkdirAll(filepath.Join(git, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Unreadable's is a folder
	if err := os.RemoveAll(filepath.Join(git, "config")); err != nil {
		t.Fatal(err)
	}
	c := "[core]\n\tbare = false\n"
	if url != "" {
		c += "[remote \"origin\"]\n\turl = " + url + "\n"
	}
	Put(t, filepath.Join(git, "config"), c)
}

// Worktree lays out a linked worktree of the repository at main.
func Worktree(t testing.TB, main, dir string) {
	t.Helper()
	at := filepath.Join(main, ".git", "worktrees", filepath.Base(dir))
	Put(t, filepath.Join(dir, ".git"), "gitdir: "+at+"\n")
	Put(t, filepath.Join(at, "HEAD"), "ref: refs/heads/x\n")
	Put(t, filepath.Join(at, "commondir"), "../..\n")
}

// Unreadable lays out a repository at dir whose config can't be read, as
// one on a drive that fails, on every system and as any user. Clone over it
// mends it.
func Unreadable(t testing.TB, dir string) {
	t.Helper()
	Clone(t, dir, "")
	p := filepath.Join(dir, ".git", "config")
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	Put(t, filepath.Join(p, "x"), "")
}

// Judged has paths judged as on Windows, or as elsewhere, for the rest of the
// test.
func Judged(t testing.TB, windows bool) {
	t.Helper()
	was := uncpath.GOOS
	t.Cleanup(func() { uncpath.GOOS = was })
	if uncpath.GOOS = "linux"; windows {
		uncpath.GOOS = "windows"
	}
}

// Away is a name of dir that is taken for a stranger's computer's on Windows
// and yet leads to dir, so that a reader that looks there finds it.
func Away(t testing.TB, dir string) string {
	t.Helper()
	at := "//./"
	drive := filepath.VolumeName(dir)
	if drive != "" {
		at += drive + "/Windows/../"
	}
	at += strings.TrimLeft(filepath.ToSlash(strings.TrimPrefix(dir, drive)), "/")
	if _, err := os.Stat(at); err != nil {
		t.Fatalf("%s doesn't lead to %s: %v", at, dir, err)
	}
	return at
}

// The ways a .git leads elsewhere.
const (
	AwayFile   = "a .git file"
	AwayShared = "the commondir of the folder a .git file names"
	AwayFolder = "a .git folder's commondir"
)

// LedAway lays out under root a folder for each way a .git leads elsewhere, each to
// the repository at main, whose remote is url, by a name that is Away's.
func LedAway(t testing.TB, root, url string) (main string, led map[string]string) {
	t.Helper()
	main = filepath.Join(root, "main")
	Clone(t, main, url)
	a, b, c := filepath.Join(root, "a"), filepath.Join(root, "b"), filepath.Join(root, "c")
	led = map[string]string{AwayFile: a, AwayShared: b, AwayFolder: c}
	Worktree(t, main, a)
	Put(t, filepath.Join(a, ".git"), "gitdir: "+Away(t, filepath.Join(main, ".git", "worktrees", "a"))+"\n")
	Worktree(t, main, b)
	Put(t, filepath.Join(main, ".git", "worktrees", "b", "commondir"), Away(t, filepath.Join(main, ".git"))+"\n")
	Put(t, filepath.Join(c, ".git", "HEAD"), "ref: refs/heads/x\n")
	Put(t, filepath.Join(c, ".git", "commondir"), Away(t, filepath.Join(main, ".git"))+"\n")
	return main, led
}
