package uncpath

import (
	"os"
	"path/filepath"
	"testing"
)

// A path that a file in a folder names is refused as one a model gives is,
// but for one on the computer the folder is on.
func TestLedAway(t *testing.T) {
	was := GOOS
	t.Cleanup(func() { GOOS = was })
	GOOS = "windows"
	for _, c := range []struct {
		p, from string
		away    bool
	}{
		{`\\evil.example\share\x`, `C:\work\app`, true},
		{`//evil.example/share/x`, `C:\work\app`, true},
		{`//evil.example/share/x`, `\\files.example\work\app`, true},
		{`\\?\UNC\evil.example\share\x`, `C:\work\app`, true},
		{`\\.\pipe\x`, `\\files.example\work\app`, true},
		{`//FILES.example/work/main/.git`, `\\files.example\work\app`, false},
		{`//nas/work/main/.git`, `C:\work\app`, false},
		{`C:/work/main/.git/worktrees/app`, `C:\work\app`, false},
		{`../main/.git/worktrees/app`, `\\files.example\work\app`, false},
		{``, `C:\work\app`, false},
	} {
		if why := LedAway(c.p, c.from); (why != "") != c.away {
			t.Errorf("LedAway(%q, %q) = %q, want one %v", c.p, c.from, why, c.away)
		}
	}
	GOOS = "linux"
	if why := LedAway(`//evil.example/share/x`, `/work/app`); why != "" {
		t.Errorf("elsewhere than on Windows: %q", why)
	}
}

// git is asked about from any folder in a checkout: the nearest .git that is
// a repository says where git goes.
func TestGitLedAway(t *testing.T) {
	was := GOOS
	t.Cleanup(func() { GOOS = was })
	GOOS = "windows"
	const away = "//evil.example/share/x"
	for _, c := range []struct {
		name  string
		files map[string]string
		away  bool
	}{
		{"no repository", nil, false},
		{"a repository here", map[string]string{".git/HEAD": "ref: refs/heads/x\n"}, false},
		{"a .git file", map[string]string{".git": "gitdir: " + away + "\n"}, true},
		{"a .git file further up", map[string]string{"../.git": "gitdir: " + away + "\r\n"}, true},
		{"one further up that git doesn't reach", map[string]string{".git/HEAD": "ref: refs/heads/x\n", "../.git": "gitdir: " + away}, false},
		{"one above a .git folder that is none", map[string]string{".git/x": "", "../.git": "gitdir: " + away}, true},
		{"a .git folder's commondir", map[string]string{".git/HEAD": "ref: refs/heads/x\n", ".git/commondir": away + "\n"}, true},
		{"the commondir of the folder a .git file names", map[string]string{".git": "gitdir: ../own\n", "../own/commondir": away + "\n"}, true},
		{"a worktree here", map[string]string{".git": "gitdir: ../own\n", "../own/commondir": "../main/.git\n"}, false},
		{"a .git file that names nothing", map[string]string{".git": away + "\n", "../.git": "gitdir: " + away}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			app := filepath.Join(t.TempDir(), "top", "app")
			sub := filepath.Join(app, "src", "pkg")
			if err := os.MkdirAll(sub, 0o755); err != nil {
				t.Fatal(err)
			}
			for f, s := range c.files {
				p := filepath.Join(app, filepath.FromSlash(f))
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			for _, dir := range []string{app, sub} {
				if why := GitLedAway(dir); (why != "") != c.away {
					t.Errorf("from %s: %q, want one %v", filepath.Base(dir), why, c.away)
				}
			}
		})
	}
}
