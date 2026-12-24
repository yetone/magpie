package plugin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/lastgood"
)

// gitToken is the token typed as an address's user name: letters only, so
// nothing escapes or splits it on its way into a file.
const gitToken = "ghpQwErTyTokenZz"

// tokenGit is a git that fetches https://git.example.test/… from local
// bare repositories under root, and the same address with the token from
// a folder that isn't there: a fetch that kept the token fails. Nothing
// leaves the machine. Neither the system's nor the user's git config is
// read, so no credential helper of theirs is asked.
func tokenGit(t *testing.T, root string) {
	t.Helper()
	empty := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	noProxy(t)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", empty)
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	t.Setenv("GIT_CONFIG_COUNT", "2")
	t.Setenv("GIT_CONFIG_KEY_0", "url.file://"+filepath.ToSlash(root)+"/.insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://git.example.test/")
	t.Setenv("GIT_CONFIG_KEY_1", "url.file://"+filepath.ToSlash(filepath.Join(root, "not-there"))+"/.insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_1", "https://"+gitToken+"@git.example.test/")
}

// noProxy has git ask a host of the test's own directly, never through
// a proxy the machine's environment names.
func noProxy(t *testing.T) {
	t.Helper()
	for _, k := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
		t.Setenv(k, "")
	}
	t.Setenv("NO_PROXY", "*")
	t.Setenv("no_proxy", "*")
}

// noTokenUnder fails the test for every file under dir that holds the
// token.
func noTokenUnder(t *testing.T, dir string) {
	t.Helper()
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if b, err := os.ReadFile(p); err == nil && strings.Contains(string(b), gitToken) {
			t.Errorf("%s keeps the token:\n%s", p, b)
		}
		return nil
	})
}

// A plugin typed as git+https://<token>@host/… is installed, kept,
// updated, switched off and removed from the address without the token
// (#8194): no file magpie or bun writes holds it, bun is never given it,
// and a fetch that used it would fail. A password in the address is
// refused without naming it; an SSH address keeps its user.
func TestGitPluginLeavesTheTypedTokenOut(t *testing.T) {
	_, log := gitSandbox(t)
	home := os.Getenv("HOME")
	hosted := filepath.Join(home, "hosted")
	newGitRepo(t, filepath.Join(hosted, "team", "plug.git"))
	tokenGit(t, hosted)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	const clean = "git+https://git.example.test/team/plug.git"
	typed := "  git+https://" + gitToken + "@git.example.test/team/plug.git "
	e, err := Add(ctx, typed)
	if err != nil {
		t.Fatal(err)
	}
	if e.Spec != clean {
		t.Fatalf("added as %q, want %q", e.Spec, clean)
	}
	if n := Name(clean); n != "my-oc-plugin" {
		t.Fatalf("Name = %q", n)
	}
	if n := Name(strings.TrimSpace(typed)); n != "my-oc-plugin" {
		t.Fatalf("Name of the typed spec = %q", n)
	}
	// added again as typed: the same plugin, not a second one
	if _, err := Add(ctx, typed); err != nil {
		t.Fatal(err)
	}
	if err := Prefer(strings.TrimSpace(typed), "some-provider"); err != nil {
		t.Fatal(err)
	}
	if err := SetOff(strings.TrimSpace(typed), true); err != nil {
		t.Fatal(err)
	}
	if err := SetOff(strings.TrimSpace(typed), false); err != nil {
		t.Fatal(err)
	}
	if err := Update(ctx); err != nil {
		t.Fatal(err)
	}
	if err := Upgrade(ctx, strings.TrimSpace(typed)); err != nil {
		t.Fatal(err)
	}
	l := Load()
	if len(l.Plugins) != 1 || l.Plugins[0].Spec != clean || l.Prefer["some-provider"] != clean {
		t.Fatalf("plugins.json is %+v", l)
	}
	if _, err := AddExact(ctx, typed); err != nil {
		t.Fatal(err)
	}
	if got := EntriesWithoutUsers([]Entry{{Spec: strings.TrimSpace(typed)}, {Spec: clean}}); len(got) != 1 || got[0].Spec != clean {
		t.Fatalf("EntriesWithoutUsers = %+v", got)
	}
	noTokenUnder(t, home)
	if b, _ := os.ReadFile(log); !strings.Contains(string(b), clean) {
		t.Fatalf("bun was never given the address:\n%s", b)
	}

	// a password is refused, and the error doesn't name it
	_, err = Add(ctx, "git+https://me:"+gitToken+"@git.example.test/team/plug.git")
	if err == nil || strings.Contains(err.Error(), gitToken) || !strings.Contains(err.Error(), "leave the password or token out") {
		t.Fatalf("a password in the address: %v", err)
	}
	// a fetch that fails says the token wasn't used or kept, and
	// doesn't name it
	_, err = Add(ctx, "git+https://"+gitToken+"@git.example.test/team/missing.git")
	if err == nil || strings.Contains(err.Error(), gitToken) || !strings.Contains(err.Error(), "isn't used or kept") {
		t.Fatalf("a repository that isn't there: %v", err)
	}
	if got := WithoutUser("git+ssh://git@github.com/owner/repo.git"); got != "git+ssh://git@github.com/owner/repo.git" {
		t.Fatalf("an SSH address lost its user: %q", got)
	}

	if err := Remove(ctx, strings.TrimSpace(typed)); err != nil {
		t.Fatal(err)
	}
	if l := Load(); len(l.Plugins) != 0 {
		t.Fatalf("still listed: %+v", l)
	}
	noTokenUnder(t, home)
}

// What a version before #8194 kept with a token is kept without it:
// plugins.json and its .bak (the plugin's spec and the provider it was
// picked for), package.json and bun.lock, and bun's cache's clone, whose
// origin had the token. A plugin's own options keep the address they
// have, user and all: they are its, not an address magpie installs from.
func TestOldPluginTokensLeftOut(t *testing.T) {
	gitSandbox(t)
	home := os.Getenv("HOME")
	const clean = "git+https://git.example.test/team/plug.git"
	old := "git+https://" + gitToken + "@git.example.test/team/plug.git"
	proxy := "http://me:pw@proxy.example.test:3128"
	if err := os.MkdirAll(filepath.Join(Dir(), "node_modules", "my-oc-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(p, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	list := fmt.Sprintf(`{"plugins": [{"spec": %q, "options": {"proxy": %q}}, {"spec": %q}], "prefer": {"some-provider": %q}}`, old, proxy, clean, old)
	write(listPath(), list)
	write(lastgood.Bak(listPath()), list)
	write(filepath.Join(Dir(), "package.json"), fmt.Sprintf("{\n  \"name\": \"magpie-plugins\",\n  \"private\": true,\n  \"dependencies\": {\n    \"my-oc-plugin\": %q,\n    \"other\": \"^1.0.0\"\n  }\n}\n", old))
	write(filepath.Join(Dir(), "node_modules", "my-oc-plugin", "package.json"), `{"name": "my-oc-plugin", "version": "1.0.0", "main": "index.js"}`)
	write(filepath.Join(Dir(), "bun.lock"), fmt.Sprintf("{\n  \"lockfileVersion\": 1,\n  \"workspaces\": {\n    \"\": {\n      \"name\": \"magpie-plugins\",\n      \"dependencies\": {\n        \"my-oc-plugin\": %q,\n      },\n    },\n  },\n  \"packages\": {\n    \"my-oc-plugin\": [\"my-oc-plugin@%s#0123456789abcdef\", {}, \"0123456789abcdef\"],\n  }\n}\n", old, old))
	clone := func(name, origin string) string {
		t.Helper()
		dir := filepath.Join(installCacheDir(), name)
		if out, err := exec.Command("git", "init", "-q", "--bare", dir).CombinedOutput(); err != nil {
			t.Fatalf("git init: %v: %s", err, out)
		}
		if out, err := exec.Command("git", "-C", dir, "remote", "add", "origin", origin).CombinedOutput(); err != nil {
			t.Fatalf("git remote add: %v: %s", err, out)
		}
		return dir
	}
	withToken := clone("aaa.git", strings.TrimPrefix(old, "git+"))
	without := clone("bbb.git", strings.TrimPrefix(clean, "git+"))

	// read without it before anything is written, and still known by
	// the dependency bun added with it
	l := Load()
	if len(l.Plugins) != 1 || l.Plugins[0].Spec != clean || l.Prefer["some-provider"] != clean || l.Plugins[0].Options["proxy"] != proxy {
		t.Fatalf("read as %+v", l)
	}
	if n := Name(clean); n != "my-oc-plugin" {
		t.Fatalf("Name = %q before package.json is mended", n)
	}
	if need, ok := needed(map[string]string{"my-oc-plugin": old}); !ok || !need["my-oc-plugin"] {
		t.Fatalf("the plugin's dependency is taken for a leftover: %v %v", need, ok)
	}

	LeaveUsersOut()
	noTokenUnder(t, home)
	if _, err := os.Stat(withToken); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the clone with the token is still there: %v", err)
	}
	if _, err := os.Stat(without); err != nil {
		t.Fatalf("a clone without one went too: %v", err)
	}
	b, _ := os.ReadFile(listPath())
	var saved List
	if err := json.Unmarshal(b, &saved); err != nil || len(saved.Plugins) != 1 || saved.Plugins[0].Spec != clean || saved.Plugins[0].Options["proxy"] != proxy || saved.Prefer["some-provider"] != clean {
		t.Fatalf("plugins.json is %s (%v)", b, err)
	}
	b, _ = os.ReadFile(filepath.Join(Dir(), "package.json"))
	if !strings.Contains(string(b), `"my-oc-plugin": "`+clean+`"`) || !strings.Contains(string(b), `"other": "^1.0.0"`) {
		t.Fatalf("package.json is %s", b)
	}
	b, _ = os.ReadFile(filepath.Join(Dir(), "bun.lock"))
	if !strings.Contains(string(b), `"my-oc-plugin@`+clean+`#0123456789abcdef"`) {
		t.Fatalf("bun.lock is %s", b)
	}
	if n := Name(clean); n != "my-oc-plugin" {
		t.Fatalf("Name = %q", n)
	}
}

// A git host that asks for a sign-in is never sent the token typed as
// the address's user name, by the install or by asking where the
// repository is at; git's credential helper is what signs in. The helper
// here gives a password only, so a git that kept the typed user would
// send it as the user name.
func TestGitPluginSignInLeavesTheTypedTokenOut(t *testing.T) {
	gitSandbox(t)
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.URL.String()+" "+r.Header.Get("Authorization"))
		mu.Unlock()
		w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
		http.Error(w, "sign in", http.StatusUnauthorized)
	}))
	defer srv.Close()
	empty := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	noProxy(t)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", empty)
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	// the empty helper first drops those git brings along (Apple's names
	// osxkeychain in a file of its own): only the test's is asked
	t.Setenv("GIT_CONFIG_COUNT", "2")
	t.Setenv("GIT_CONFIG_KEY_0", "credential.helper")
	t.Setenv("GIT_CONFIG_VALUE_0", "")
	t.Setenv("GIT_CONFIG_KEY_1", "credential.helper")
	t.Setenv("GIT_CONFIG_VALUE_1", "!f() { echo password=helper-pw; }; f")
	host := strings.TrimPrefix(srv.URL, "http://")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	_, addErr := Add(ctx, "git+http://"+gitToken+"@"+host+"/team/plug.git")
	_, headErr := GitHead(ctx, WithoutUser("git+http://"+gitToken+"@"+host+"/team/plug.git"), true)
	mu.Lock()
	defer mu.Unlock()
	if len(seen) == 0 {
		t.Fatal("git never asked the host")
	}
	for _, s := range seen {
		url, auth, _ := strings.Cut(s, " ")
		dec, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(auth, "Basic "))
		if strings.Contains(url, gitToken) || strings.Contains(auth, gitToken) || strings.Contains(string(dec), gitToken) {
			t.Fatalf("the host was sent the token: %s (%s)", s, dec)
		}
	}
	if addErr == nil {
		t.Fatal("added from a host that signs no one in")
	}
	if strings.Contains(addErr.Error(), gitToken) || !strings.Contains(addErr.Error(), "isn't used or kept") {
		t.Fatalf("the error: %v", addErr)
	}
	if headErr == nil {
		t.Fatal("a head from a host that signs no one in")
	}
	noTokenUnder(t, os.Getenv("HOME"))
}
