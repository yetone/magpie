package main

import (
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

// The image is built from the tree without what .dockerignore leaves out.
// internal/artifact came to import site, which was left out whole, and every
// image failed for a run of releases while every other build passed.
func TestDockerImageHasWhatItBuildsFrom(t *testing.T) {
	b, err := os.ReadFile(".dockerignore")
	if err != nil {
		t.Fatal(err)
	}
	ignore := string(b)
	if strings.Contains(ignore, "**") {
		t.Fatal("dockerIgnores doesn't read the ** in .dockerignore")
	}
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if root, err = filepath.EvalSymlinks(root); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("go", "list", "-deps", "-tags", "nogui,grpcnotrace", "-f",
		`{{if not .Standard}}{{$d := .Dir}}{{range .GoFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}`+
			`{{range .SFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}{{range .EmbedFiles}}{{$d}}/{{.}}{{"\n"}}{{end}}{{end}}`, ".")
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0", "GOPROXY=off", "GOFLAGS=-mod=readonly")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		skipOffline(t, stderr.String())
		t.Fatalf("go list: %v\n%s", err, stderr.String())
	}

	files := []string{"go.mod", "go.sum"}
	for f := range strings.Lines(string(out)) {
		if f = strings.TrimSpace(f); f == "" {
			continue
		}
		// A module's own files are in the module cache, not in the tree.
		if rel, err := filepath.Rel(root, f); err == nil && filepath.IsLocal(rel) {
			files = append(files, filepath.ToSlash(rel))
		}
	}
	if len(files) < 500 {
		t.Fatalf("go list named %d files of the tree", len(files))
	}
	for _, f := range files {
		if dockerIgnores(ignore, f) {
			t.Errorf(".dockerignore leaves out %s, which the image's build needs", f)
		}
	}
}

func TestDockerIgnores(t *testing.T) {
	const ignore = "# a comment\n.git\nsite/*\n!site/embed.go\n/*.md\n"
	for f, want := range map[string]bool{
		".git/config":             true,
		"site/worker.js":          true,
		"site/public/index.html":  true,
		"site/embed.go":           false,
		"README.md":               true,
		"internal/agent/notes.md": false,
		"internal/site/x.go":      false,
		"main.go":                 false,
	} {
		if got := dockerIgnores(ignore, f); got != want {
			t.Errorf("dockerIgnores(%s) = %v, want %v", f, got, want)
		}
	}
}

// dockerIgnores is whether a .dockerignore leaves file out: the last line
// that names it, or a folder it is in, decides. It doesn't read "**".
func dockerIgnores(ignore, file string) bool {
	out := false
	for l := range strings.Lines(ignore) {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		pat, keep := strings.CutPrefix(l, "!")
		pat = strings.Trim(pat, "/")
		for p := file; p != "."; p = path.Dir(p) {
			ok, err := path.Match(pat, p)
			if ok || err != nil {
				out = !keep
				break
			}
		}
	}
	return out
}
