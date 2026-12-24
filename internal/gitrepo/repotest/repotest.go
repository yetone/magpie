// Package repotest lays out git repositories for tests, no git run.
package repotest

import (
	"os"
	"path/filepath"
	"testing"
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
