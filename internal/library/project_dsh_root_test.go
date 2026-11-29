package library

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// #5172: dsh reads project skills at its nearest .git, unlike Codex,
// which also reads the folders below it. The project card must say when
// the chosen folder's skills cannot reach dsh, without writing above it.
func TestProjectDshSkillsRootNotice(t *testing.T) {
	h := sandbox(t)
	repo := filepath.Join(h, "repo")
	sub := filepath.Join(repo, "packages", "app")
	plain := filepath.Join(h, "plain")
	worktree := filepath.Join(h, "worktree")
	nested := filepath.Join(sub, "nested")
	for _, dir := range []string{sub, plain, worktree, nested} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	gitInit(t, repo)
	// dsh checks existence alone, so even an opaque worktree marker is a root
	write(t, filepath.Join(worktree, ".git"), "gitdir: elsewhere\n")
	gitInit(t, nested)
	for _, tc := range []struct {
		name, dir, root string
	}{
		{"repository root", repo, ""},
		{"repository child", sub, repo},
		{"no repository", plain, ""},
		{"worktree root", worktree, ""},
		{"worktree child", filepath.Join(worktree, "sub"), worktree},
		{"nested repository", nested, ""},
		{"nested child", filepath.Join(nested, "child"), nested},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.MkdirAll(tc.dir, 0o755); err != nil {
				t.Fatal(err)
			}
			l := &Library{Projects: []*Project{{Dir: tc.dir, Skills: map[string][]string{"pdf": {"codex", "dsh"}}}}}
			views := projectViews(l, nil)
			b, err := json.Marshal(views)
			if err != nil {
				t.Fatal(err)
			}
			var got []map[string]any
			if err := json.Unmarshal(b, &got); err != nil || len(got) != 1 {
				t.Fatalf("project response: %s, %v", b, err)
			}
			root, _ := got[0]["dshRoot"].(string)
			if root != tc.root {
				t.Errorf("dsh skills root notice = %q, want %q", root, tc.root)
			}
			if len(views[0].Skills["pdf"]) != 2 {
				t.Error("reading the root notice changed the saved agents")
			}
			gone(t, filepath.Join(tc.dir, ".agents"))
			t.Logf("dsh_root_consumer_fixture=%s", b)
		})
	}
}
