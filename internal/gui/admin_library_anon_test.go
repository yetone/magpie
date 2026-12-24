package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/library"
)

// A key that may write the Library installs over https only, and over
// https as anyone: git is not let sign in with the user's credential
// helper, so a private repository the user's own git can read is no
// more the key's than one over SSH (library.Anonymous).
func TestAdminAPILibraryInstallSignsInAsNobody(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	sandboxHome(t)
	t.Setenv("PATH", filepath.Dir(git)) // the sandbox's empty PATH is a machine without git
	// the empty helper first drops those git brings along (Apple's names
	// osxkeychain in a file of its own): only the test's is asked
	cfg := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(cfg, []byte("[credential]\n\thelper =\n\thelper = \"!f() { test \\\"$1\\\" = get && echo username=me && echo password=helper-canary; }; f\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	// the computer's own helper (macOS's git asks the keychain) stays out of
	// it: with no one at the screen it waits until the probe gives up
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_SSL_NO_VERIFY", "1") // the test server's own certificate
	var mu sync.Mutex
	var sent []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	if _, err := library.ProbeSkills(srv.URL + "/team/mine.git"); err == nil {
		t.Fatal("the user's probe of a host that refuses everyone passed")
	}
	if asked, signed := authed(); asked == 0 || signed == 0 {
		t.Fatalf("the user's own fetch: %d asked, %d signed in: the helper isn't in use, so this test tests nothing", asked, signed)
	}

	lib := access.Identity{KeyID: "k-lib", KeyName: "Provision", Library: access.AdminAny}
	body, _ := json.Marshal(map[string]any{"source": srv.URL + "/team/theirs.git", "paths": []string{"a"}, "agents": []string{"claude"}})
	if w := adminAs(t, lib, "POST", "/library/skills/install", string(body)); w.Code == http.StatusOK {
		t.Fatalf("install from a host that refuses everyone: %d %s", w.Code, w.Body)
	}
	if asked, signed := authed(); asked == 0 || signed != 0 {
		t.Errorf("the key's install: %d asked, %d with the user's credentials", asked, signed)
	}
}
