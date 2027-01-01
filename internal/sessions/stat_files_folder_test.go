package sessions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// statFiles tells a file's folder from the file before it when they share
// one, not by filepath.Dir, which allocates on Windows (#6071). A folder
// told so, of those filepath.Dir can give, is the one it gives the path,
// whatever the path looks like.
func TestDirectlyInIsFilepathDir(t *testing.T) {
	paths := []string{
		"/a/b/c.jsonl", "/a/b/d.jsonl", "/a/bc/d.jsonl", "/a/b/s/t.jsonl",
		"/x.jsonl", "a//b/c.jsonl", "a/./b/c.jsonl", "a/b/../c.jsonl",
		"./x.jsonl", "../x.jsonl", "x.jsonl", "/a/b/", "/a/b/..",
		`C:\a\b.jsonl`, `C:\a/b.jsonl`, `C:\x.jsonl`, `C:x.jsonl`,
		`\\host\share\x.jsonl`, `\\host\share\a\x.jsonl`, `\\host\share`, `\\host\x`,
		`\x.jsonl`, `\\x`, "//x", "/a/b/c/../../d.jsonl",
	}
	dirs := []string{"", ".", "..", "/", `\`, "/a", "/a/b", "/a/bc", "a", "a/b", `C:`, `C:\`, `C:\a`, `\\host`, `\\host\share`, `\\host\share\`}
	for _, p := range paths {
		dirs = append(dirs, filepath.Dir(p))
	}
	for _, p := range paths {
		for _, d := range dirs {
			if filepath.Clean(d) != d {
				continue // no folder filepath.Dir gives
			}
			if directlyIn(p, d) && filepath.Dir(p) != d {
				t.Errorf("directlyIn(%q, %q), but its folder is %q", p, d, filepath.Dir(p))
			}
		}
	}
	// a listing's paths take the quick way
	for _, p := range []string{filepath.Join(t.TempDir(), "projects", "p", "x.jsonl"), filepath.Join("a", "b", "c.jsonl")} {
		if !directlyIn(p, filepath.Dir(p)) {
			t.Errorf("%q is not directly in %q", p, filepath.Dir(p))
		}
	}
}

// Files of several folders, in any order, are each read from their own.
func TestStatFilesFolderOfEach(t *testing.T) {
	dir := t.TempDir()
	rels := []string{"a/1.jsonl", "b/22.jsonl", "a/333.jsonl", "a/s/4444.jsonl", "b/55555.jsonl", "a/666666.jsonl"}
	var files []file
	for _, rel := range rels {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		size := len(strings.TrimSuffix(filepath.Base(rel), ".jsonl"))
		if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
		files = append(files, file{agent: "claude", key: "claude:" + rel, path: p})
	}
	got := statFiles(files, false)
	if len(got) != len(rels) {
		t.Fatalf("%d files, want %d", len(got), len(rels))
	}
	for i, f := range got {
		if want := int64(len(strings.TrimSuffix(filepath.Base(rels[i]), ".jsonl"))); f.key != "claude:"+rels[i] || f.size != want {
			t.Errorf("%s: size %d, want %s's %d", f.key, f.size, rels[i], want)
		}
	}
}
