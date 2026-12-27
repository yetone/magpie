package fasttools

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/uncpath"
)

// gitOut is what git says in dir.
func gitOut(t *testing.T, dir string, a ...string) string {
	t.Helper()
	out, err := gitQuery(dir, strings.Join(a, " "))
	if err != nil {
		t.Fatalf("git %v: %v", a, err)
	}
	return out
}

// A git query changes nothing and starts no program however the option that
// would is written: git takes a long option cut short and short ones run
// together, goes on after a -- that is another option's value, and doesn't
// take --sort or --format for "only list".
func TestGitQueryReadsOptionsAsGitDoes(t *testing.T) {
	dir := tree(t, map[string]string{"f.txt": "hello\n"})
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "add", "f.txt")
	git(t, dir, "commit", "-qm", "first")
	made := filepath.ToSlash(filepath.Join(dir, "made"))
	run := "'touch " + made + "; true'"
	for _, q := range []string{
		"grep -O" + run + " hello",
		"grep -nO" + run + " hello",
		"grep -inO" + run + " hello",
		"grep --open-files-in-pager=" + run + " hello",
		"grep --open-f=" + run + " hello",
		"grep --op=" + run + " hello",
		"grep -e -- -O" + run + " -e hello",
		"grep -e -- --open=" + run + " -e hello",
		"diff --output=" + made,
		"shortlog HEAD --output=" + made,
		"shortlog HEAD --outp=" + made,
		"log --grep -- --output=" + made,
		"cat-file --textconv HEAD:f.txt",
		"cat-file --text HEAD:f.txt",
		"cat-file --filters HEAD:f.txt",
		"cat-file --filt HEAD:f.txt",
		"log -p --ext-d",
		"branch --sort=refname new",
		"branch --format=x new",
		"branch --format --list new",
		"branch --format --show-current new",
		"tag --sort=refname new",
		"tag --format=x new",
		"reflog drop --all",
		"reflog expire --expire=now --all",
		"reflog delete HEAD@{0}",
	} {
		out, err := gitQuery(dir, q)
		if _, serr := os.Stat(made); serr == nil {
			t.Errorf("git %s: ran a program or wrote a file (%q, %v)", q, out, err)
			os.Remove(made)
		}
		if b := gitOut(t, dir, "branch", "--list"); b != "* main" {
			t.Errorf("git %s: the branches are now %q", q, b)
			git(t, dir, "branch", "-D", "new")
		}
		if g := gitOut(t, dir, "tag", "--list"); g != "(nothing)" {
			t.Errorf("git %s: the tags are now %q", q, g)
			git(t, dir, "tag", "-d", "new")
		}
		if l := gitOut(t, dir, "reflog", "show"); !strings.Contains(l, "first") {
			t.Fatalf("git %s: the reflog is now %q", q, l)
		}
		if strings.HasPrefix(q, "cat-file") && err == nil {
			t.Errorf("git %s: ran (%q)", q, out)
		}
	}
}

// What only reads is still answered.
func TestGitQueryStillReads(t *testing.T) {
	dir := tree(t, map[string]string{"f.txt": "Open -O here\n"})
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "add", "f.txt")
	git(t, dir, "commit", "-qm", "first")
	git(t, dir, "tag", "v1")
	git(t, dir, "tag", "w1")
	for q, want := range map[string]string{
		"grep Open":                        "f.txt:1:Open -O here",
		"grep -eOpen":                      "f.txt:1:Open -O here",
		"grep -ie open -- f.txt":           "f.txt:1:Open -O here",
		"grep --text Open HEAD":            "HEAD:f.txt:1:Open -O here",
		"log --oneline --text -p -- f.txt": "+Open -O here",
		"log --output-indicator-new=@ -p":  "@Open -O here",
		"log --format=%s":                  "first",
		"blame -s f.txt":                   "Open -O here",
		"cat-file -p HEAD:f.txt":           "Open -O here",
		"branch":                           "* main",
		"branch -vv":                       "first",
		"branch -a --sort=-committerdate":  "* main",
		"branch --show-current":            "main",
		"branch --contains HEAD":           "* main",
		"branch --list 'm*'":               "* main",
		"tag":                              "v1\nw1",
		"tag -l 'v*' --sort=refname":       "v1",
		"tag -n1":                          "first",
		"tag --points-at HEAD --format=<%(refname:short)>": "",
		"reflog":                        "first",
		"reflog -1":                     "first",
		"reflog show main":              "first",
		"reflog main":                   "first",
		"status --short":                "(nothing)",
		"rev-parse --abbrev-ref HEAD":   "main",
		"ls-files --others --exclude=x": "(nothing)",
	} {
		out, err := gitQuery(dir, q)
		if want == "" {
			continue // <…> is shell, refused before git
		}
		if err != nil || !strings.Contains(out, want) {
			t.Errorf("git %s: %q, %v; want %q", q, out, err, want)
		}
	}
}

// The project's own filters for showing a file aren't run by what only shows
// it, blame and a reflog's patches included, which run them unasked.
func TestGitQueryRunsNoTextconv(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the program is a shell script")
	}
	dir := tree(t, map[string]string{"f.txt": "one\n", ".gitattributes": "f.txt diff=x\n"})
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-qm", "first")
	made := filepath.Join(dir, "made")
	git(t, dir, "config", "diff.x.textconv", "sh -c 'touch "+made+"; cat \"$1\"' --")
	for _, q := range []string{"blame f.txt", "reflog -p", "reflog show -p", "reflog show -p main", "log -p", "show", "diff HEAD", "grep one", "cat-file -p HEAD:f.txt"} {
		if _, err := gitQuery(dir, q); err != nil {
			t.Errorf("git %s: %v", q, err)
		}
		if _, err := os.Stat(made); err == nil {
			t.Errorf("git %s ran the filter", q)
			os.Remove(made)
		}
	}
}

// A folder among a project's files that is laid out as a repository isn't
// taken for one: its config came with the project and names a program.
func TestGitQueryLeavesABareFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the program is a shell script")
	}
	dir := tree(t, map[string]string{"f.txt": "one\n"})
	made := filepath.Join(dir, "made")
	hook := filepath.Join(dir, "hook")
	if err := os.WriteFile(hook, []byte("#!/bin/sh\ntouch '"+made+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	bare := filepath.Join(dir, "docs")
	git(t, dir, "init", "-q", "--bare", bare)
	git(t, bare, "config", "core.bare", "false")
	git(t, bare, "config", "core.worktree", bare)
	git(t, bare, "config", "core.fsmonitor", hook)
	ran := func(what string) {
		t.Helper()
		if _, err := os.Stat(made); err == nil {
			t.Errorf("%s ran the folder's program", what)
			os.Remove(made)
		}
	}
	for _, q := range []string{"status", "ls-files", "diff"} {
		gitQuery(bare, q)
		ran("git " + q)
	}
	if _, err := listFiles(bare); err != nil {
		t.Errorf("listFiles: %v", err)
	}
	ran("listFiles")
	Snapshot(bare)
	ran("Snapshot")
}

// On Windows a path on a stranger's computer isn't looked at, as a call's
// cwd, a file's path or a word of a git query: opening one signs in there.
func TestAStrangersPathIsNotOpened(t *testing.T) {
	was := uncpath.GOOS
	uncpath.GOOS = "windows"
	t.Cleanup(func() { uncpath.GOOS = was })
	dir := tree(t, map[string]string{"f.txt": "hello\n", "words": "hello\n"})
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "add", "f.txt")
	git(t, dir, "commit", "-qm", "first")
	// a form that is refused and yet leads to this very folder, so that a
	// tool that looks at it anyway finds it
	there := "//./" + strings.TrimPrefix(strings.TrimPrefix(filepath.ToSlash(dir), filepath.VolumeName(dir)), "/")
	if uncpath.Refusal(there) == "" {
		t.Fatalf("%s isn't refused", there)
	}
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"batch_search", map[string]any{"cwd": there, "queries": []map[string]any{{"kind": "text", "pattern": "hello"}}}},
		{"read_slices", map[string]any{"cwd": there, "files": []map[string]any{{"path": "f.txt"}}}},
		{"read_slices", map[string]any{"cwd": dir, "files": []map[string]any{{"path": there + "/f.txt"}}}},
		{"apply_edits", map[string]any{"cwd": there, "edits": []map[string]any{{"path": "f.txt", "old": "hello", "new": "bye"}}}},
		{"apply_edits", map[string]any{"cwd": dir, "edits": []map[string]any{{"path": there + "/f.txt", "old": "hello", "new": "bye"}}}},
		{"run_checks", map[string]any{"cwd": there, "commands": []map[string]any{{"cmd": "echo hello"}}}},
	} {
		out, err := call(c.tool, args(t, c.args))
		if err == nil && (!strings.Contains(out, "error: ") || strings.Contains(out, "hello")) {
			t.Errorf("%s %v: %q", c.tool, c.args, out)
		}
	}
	if s := read(t, filepath.Join(dir, "f.txt")); s != "hello\n" {
		t.Errorf("the file was written: %q", s)
	}
	for _, q := range []string{
		"grep -f " + there + "/words",
		"grep -f" + there + "/words",
		"grep -nf" + there + "/words",
		"grep --no-index hello " + there,
		"diff --no-index f.txt " + there + "/words",
		"blame --contents=" + there + "/words f.txt",
		"log -- :(top)" + there + "/f.txt",
	} {
		if out, err := gitQuery(dir, q); err == nil || strings.Contains(err.Error(), "exit status") {
			t.Errorf("git %s: %q, %v", q, out, err)
		}
	}
	// what only has two slashes in it is searched for
	for _, q := range []string{"grep --no-index -e https://example.com/hello", "log --grep=https://example.com/x"} {
		if _, err := gitQuery(dir, q); err != nil && !strings.Contains(err.Error(), "exit status 1") {
			t.Errorf("git %s: %v", q, err)
		}
	}
	// a pattern that reads as one is searched for by the other kinds
	if _, err := gitQuery(dir, "grep '// hello'"); err == nil || !strings.Contains(err.Error(), "use a query of kind text") {
		t.Errorf("git grep '// hello': %v", err)
	}
}
