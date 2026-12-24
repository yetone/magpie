package library

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// A Library key's install (Anonymous) reaches a private repository the
// user's GitHub token can read no more than one over SSH: GitHub is asked
// without the token, and a probe the user's token made isn't taken. A
// public repository installs as before.
func TestAnonymousInstallTakesNoGitHubToken(t *testing.T) {
	sandbox(t)
	t.Setenv("GITHUB_TOKEN", "")
	t.Setenv("GH_TOKEN", "")
	files := map[string]string{"skills/pdf/SKILL.md": "---\nname: pdf\ndescription: PDFs\n---\n"}
	tar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/tar/owner/public-skills" || strings.HasPrefix(r.URL.Path, "/signed/") {
			w.Write(tarball(t, files))
			return
		}
		http.NotFound(w, r) // codeload has no private repository without a token
	}))
	t.Cleanup(tar.Close)
	var mu sync.Mutex
	signed := 0
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer ghp_reads" || !strings.HasPrefix(r.URL.Path, "/repos/owner/private-skills/tarball") {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		signed++
		mu.Unlock()
		http.Redirect(w, r, tar.URL+"/signed/owner/private-skills?token=signed", http.StatusFound)
	}))
	t.Cleanup(api.Close)
	oldT, oldA := tarballURL, githubAPI
	tarballURL = func(repo, ref string) string { return tar.URL + "/tar/" + repo }
	githubAPI = strings.Replace(api.URL, "127.0.0.1", "localhost", 1)
	t.Cleanup(func() { tarballURL, githubAPI = oldT, oldA })
	setGitHubToken(t, "ghp_reads")
	anon := Anonymous(context.Background())

	_, err := InstallSkillsCtx(anon, "owner/private-skills", []string{"skills/pdf"}, []string{"claude"})
	if err == nil || !strings.Contains(err.Error(), "no public repository") {
		t.Fatalf("an anonymous install of a private repository: %v", err)
	}
	// the user's own probe of it, kept, is no way in either
	if _, err := ProbeSkills("owner/private-skills"); err != nil {
		t.Fatalf("the user's probe: %v", err)
	}
	mu.Lock()
	byUser := signed
	mu.Unlock()
	if byUser == 0 {
		t.Fatal("the user's probe never used the token")
	}
	if _, err := InstallSkillsCtx(anon, "owner/private-skills", []string{"skills/pdf"}, []string{"claude"}); err == nil {
		t.Fatal("an anonymous install took the user's probe of a private repository")
	}
	mu.Lock()
	if signed != byUser {
		t.Errorf("an anonymous install asked GitHub with the token (%d times)", signed-byUser)
	}
	mu.Unlock()
	if v, _ := Read(nil); v != nil {
		for _, s := range v.Skills {
			t.Errorf("installed: %s", s.Name)
		}
	}
	ok(t)(InstallSkillsCtx(anon, "owner/public-skills", []string{"skills/pdf"}, []string{"claude"}))
}

// An anonymous install's git runs with none of the user's credential
// helpers: the host is never sent what one hands out. The same fetch for
// the user signs in with it, as before.
func TestAnonymousGitFetchTakesNoCredentials(t *testing.T) {
	git := realGit
	if git == "" {
		t.Skip("git isn't installed")
	}
	sandbox(t)
	old := gitPath
	gitPath = func() string { return git }
	t.Cleanup(func() { gitPath = old })
	// the empty helper first drops those git brings along (Apple's names
	// osxkeychain in a file of its own): only the test's is asked
	cfg := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(cfg, []byte("[credential]\n\thelper =\n\thelper = \"!f() { test \\\"$1\\\" = get && echo username=me && echo password=helper-canary; }; f\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	// the computer's own helper (macOS's git asks the keychain) stays out of
	// it: with no one at the screen it waits until git is given up on
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	var mu sync.Mutex
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		sent = append(sent, r.Header.Get("Authorization"))
		mu.Unlock()
		w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
		w.WriteHeader(401)
	}))
	t.Cleanup(srv.Close)
	authed := func() (asked, signed int) {
		mu.Lock()
		defer mu.Unlock()
		for _, a := range sent {
			if a != "" {
				signed++
			}
		}
		asked, sent = len(sent), nil
		return asked, signed
	}

	if _, err := ProbeSkills(srv.URL + "/team/mine.git"); err == nil {
		t.Fatal("the user's probe of a host that refuses everyone passed")
	}
	if asked, signed := authed(); asked == 0 || signed == 0 {
		t.Fatalf("the user's own fetch: %d asked, %d signed in: the helper isn't in use, so this test tests nothing", asked, signed)
	}
	_, err := InstallSkillsCtx(Anonymous(context.Background()), srv.URL+"/team/theirs.git", []string{"a"}, []string{"claude"})
	if err == nil {
		t.Fatal("an anonymous install from a host that refuses everyone passed")
	}
	if asked, signed := authed(); asked == 0 || signed != 0 {
		t.Errorf("the anonymous fetch: %d asked, %d with the user's credentials", asked, signed)
	}
}
