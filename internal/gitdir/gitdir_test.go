package gitdir

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A file too long to be one of git's is not read whole, nor is a folder or
// one that isn't there.
func TestFileIsBounded(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "short"), "ref: refs/heads/main\n")
	if b, err := File(filepath.Join(dir, "short")); err != nil || string(b) != "ref: refs/heads/main\n" {
		t.Errorf("%q, %v", b, err)
	}
	write(t, filepath.Join(dir, "long"), strings.Repeat("x", fileMost+1))
	if b, err := File(filepath.Join(dir, "long")); err == nil {
		t.Errorf("read %d bytes of a file over the bound", len(b))
	}
	for _, p := range []string{dir, filepath.Join(dir, "none")} {
		if _, err := File(p); err == nil {
			t.Errorf("no error for %s", p)
		}
	}
}

// Every checkout of one repository is the same project, told by its remote
// however the address is written; one with no remote is told by its folder.
func TestCheckoutsOfOneRepository(t *testing.T) {
	dir := t.TempDir()
	config := func(url string) string { return "[remote \"origin\"]\n\turl = " + url + "\n" }
	write(t, filepath.Join(dir, "a", ".git", "HEAD"), "ref: refs/heads/main\n")
	write(t, filepath.Join(dir, "a", ".git", "config"), config("git@github.com:o/r.git"))
	write(t, filepath.Join(dir, "a", "sub", "f"), "")
	write(t, filepath.Join(dir, "b", ".git", "HEAD"), "ref: refs/heads/main\n")
	write(t, filepath.Join(dir, "b", ".git", "config"), config("https://github.com/o/r"))
	// a worktree of a: .git is a file, and its folder names the common one
	write(t, filepath.Join(dir, "w", ".git"), "gitdir: "+filepath.Join(dir, "a", ".git", "worktrees", "w")+"\n")
	write(t, filepath.Join(dir, "a", ".git", "worktrees", "w", "HEAD"), "ref: refs/heads/w\n")
	write(t, filepath.Join(dir, "a", ".git", "worktrees", "w", "commondir"), "../..\n")
	write(t, filepath.Join(dir, "alone", ".git", "HEAD"), "ref: refs/heads/main\n")
	write(t, filepath.Join(dir, "alone", ".git", "config"), "[core]\n")

	for _, r := range []string{"a", "b", "alone"} {
		for _, d := range []string{"objects", "refs"} {
			if err := os.MkdirAll(filepath.Join(dir, r, ".git", d), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}

	a := ProjectOf(filepath.Join(dir, "a", "sub"))
	if a.Key == "" || a.Name != "r" {
		t.Fatalf("%+v", a)
	}
	for _, p := range []string{"a", "b", "w"} {
		if got := ProjectOf(filepath.Join(dir, p)); got.Key != a.Key || got.Name != a.Name {
			t.Errorf("%s is %q (%s), want %q (%s)", p, got.Key, got.Name, a.Key, a.Name)
		}
	}
	if got := ProjectOf(filepath.Join(dir, "alone")); got.Key == a.Key || got.Name != "alone" {
		t.Errorf("one with no remote is %q (%s)", got.Key, got.Name)
	}
}

// TestRemoteKeyNamesNoFile: a repository on a disk, a share's too, is no
// remote another computer would know the project by.
func TestRemoteKeyNamesNoFile(t *testing.T) {
	for u, want := range map[string]string{
		"file://server/share/x.git":  "",
		"file:///srv/x.git":          "",
		"https://server/share/x.git": "server/share/x",
		"git@server:share/x.git":     "server/share/x",
	} {
		if got := RemoteKey(u); got != want {
			t.Errorf("%s is %q, want %q", u, got, want)
		}
	}
}
