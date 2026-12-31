package fasttools

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// A project's own .git/config can name programs git runs as it reads: none
// is run by a query, by the list of files a search goes through, or by what
// a new conversation is told. A query's answer names the ones it did
// without. (internal/gitrun has every way there is.)
func TestGitRunsNoProgramOfTheProjects(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the program is a shell script")
	}
	dir := tree(t, map[string]string{"f.txt": "one\n", "g.md": "two\n", ".gitattributes": "*.txt filter=x\n"})
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-qm", "first")
	made := filepath.Join(t.TempDir(), "made")
	program := filepath.Join(t.TempDir(), "program")
	if err := os.WriteFile(program, []byte("#!/bin/sh\necho x >> '"+made+"'\ncat </dev/null\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "config", "core.fsmonitor", program)
	git(t, dir, "config", "filter.x.clean", program)
	at := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "f.txt"), at, at); err != nil {
		t.Fatal(err)
	}
	ran := func(what string) {
		t.Helper()
		if _, err := os.Stat(made); err == nil {
			t.Errorf("%s ran the project's program", what)
			os.Remove(made)
		}
	}
	for q, told := range map[string]bool{"status": true, "diff": true, "ls-files": false, "grep one": false, "blame f.txt": true} {
		out, err := gitQuery(dir, q)
		if err != nil || strings.Contains(out, "git ran without filter.x.clean") != told {
			t.Errorf("git %s: %q, %v", q, out, err)
		}
		ran("git " + q)
	}
	if files, err := listFiles(dir); err != nil || len(files) != 3 {
		t.Errorf("listFiles: %q, %v", files, err)
	}
	ran("listFiles")
	if s := Snapshot(dir); !strings.Contains(s, "main") {
		t.Errorf("Snapshot: %q", s)
	}
	ran("Snapshot")
	for _, q := range []string{"status -v", "status -vv", "describe --dirty", "diff --submodule=diff"} {
		if _, err := gitQuery(dir, q); err == nil || !strings.Contains(err.Error(), "programs the project names") {
			t.Errorf("git %s: %v, not turned down", q, err)
		}
		ran("git " + q)
	}
}
