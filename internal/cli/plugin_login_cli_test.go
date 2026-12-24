package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/testenv"
)

// magpie accounts add, signing in to a plugin's provider removed from
// magpie, brings it back, as the window's sign-in and a built-in's do.
func TestAccountsAddBringsBackARemovedPlugin(t *testing.T) {
	ctx := fakeCoHome(t)
	if _, err := provider.PluginAPIKey(ctx, "fakeco", 0, nil, "sk-one-key-1111"); err != nil {
		t.Fatal(err)
	}
	if err := provider.Delete("fakeco"); err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Find("fakeco"); err == nil {
		t.Fatal("removed provider still listed")
	}
	// the API key way (1), then the key
	piped(t, "1", "sk-two-key-2222")
	if out, err := said(t, func() error { return accountsCmd([]string{"accounts", "add", "fakeco"}) }); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if _, err := provider.Find("fakeco"); err != nil {
		t.Fatalf("signed in again, but not listed: %v", err)
	}
}

// magpie plugin login, signing in again to an account whose sign-in the
// vendor turned away, takes its lapsed mark off, as the window's sign-in
// does, rather than the account saying "sign in again" until a request or
// a usage read goes through.
func TestPluginLoginTakesTheLapseOff(t *testing.T) {
	ctx := fakeCoHome(t)
	noBrowser(t)
	// the browser's way (2), at work (2) on the team "gone", whose usage
	// says its sign-in has expired, then the code the page shows
	login := func() {
		t.Helper()
		piped(t, "2", "2", "gone", "good")
		if out, err := said(t, func() error { return pluginCmd([]string{"plugin", "login", "fakeco"}) }); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	login()
	provider.LoginUsage(ctx, "fakeco")
	if ls := provider.Logins("fakeco"); len(ls) != 1 || ls[0].Lapsed == "" {
		t.Fatalf("the vendor's refusal didn't mark the account: %+v", ls)
	}
	login()
	if ls := provider.Logins("fakeco"); len(ls) != 1 || ls[0].Lapsed != "" {
		t.Fatalf("signed in again, but still lapsed: %+v", ls)
	}
}

// An account signed in again is read afresh: the reading kept from the
// sign-in the vendor refused doesn't answer for the new one, saying its
// sign-in has expired for up to a minute after it was renewed.
func TestPluginLoginReadsUsageAfresh(t *testing.T) {
	var status atomic.Int32
	status.Store(http.StatusUnauthorized)
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(int(status.Load()))
		fmt.Fprint(w, "Fake Pro")
	}))
	defer vendor.Close()
	t.Setenv("FAKE_USAGE", vendor.URL)
	ctx := fakeCoHome(t)
	noBrowser(t)
	login := func() {
		t.Helper()
		piped(t, "2", "2", "team", "good")
		if out, err := said(t, func() error { return pluginCmd([]string{"plugin", "login", "fakeco"}) }); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	login()
	if q := provider.LoginUsage(ctx, "fakeco")["team@fake"]; q.Error == "" {
		t.Fatalf("the vendor's 401 read clean: %+v", q)
	}
	status.Store(http.StatusOK)
	login()
	if q := provider.LoginUsage(ctx, "fakeco")["team@fake"]; q.Error != "" || q.Plan != "Fake Pro" {
		t.Fatalf("signed in again, but the usage is the old sign-in's: %+v", q)
	}
}

// magpie plugin login --account signs in to that account again, and
// --no-open prints the link without opening a browser: a browser signed
// in to another account took each sign-in's code at once, and four
// sign-ins meant for four accounts all landed on one (#8763). One that
// lands on another account says so, and leaves the asked one as it was.
func TestPluginLoginToAnAccount(t *testing.T) {
	fakeCoHome(t)
	var opened atomic.Int32
	old := openInBrowser
	openInBrowser = func(string) { opened.Add(1) }
	t.Cleanup(func() { openInBrowser = old })
	login := func(team string, args ...string) (string, error) {
		t.Helper()
		piped(t, "2", "2", team, "good")
		return said(t, func() error { return pluginCmd(append([]string{"plugin", "login", "fakeco"}, args...)) })
	}
	for _, team := range []string{"alpha", "beta"} {
		if out, err := login(team); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	opened.Store(0)

	// the browser is signed in to alpha: the sign-in meant for beta lands there
	out, err := login("alpha", "--account", "BETA@fake", "--no-open")
	if err == nil || !strings.Contains(err.Error(), "alpha@fake") || !strings.Contains(err.Error(), "beta@fake") {
		t.Fatalf("a sign-in that landed on another account read as done: %v\n%s", err, out)
	}
	if !strings.Contains(out, "https://fake.invalid/auth") {
		t.Errorf("--no-open didn't print the link:\n%s", out)
	}
	if n := opened.Load(); n != 0 {
		t.Errorf("--no-open opened the browser %d times", n)
	}
	if ls := provider.Logins("fakeco"); len(ls) != 2 {
		t.Fatalf("a sign-in that landed on another account changed the accounts: %+v", ls)
	}

	// signed in as beta, it is beta's
	if out, err := login("beta", "--account=beta@fake"); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if n := opened.Load(); n != 1 {
		t.Errorf("without --no-open the browser opened %d times, want 1", n)
	}

	// an account it hasn't: said, with the ones it has, before any sign-in
	_, err = said(t, func() error { return pluginCmd([]string{"plugin", "login", "fakeco", "--account", "nobody@fake"}) })
	if err == nil || !strings.Contains(err.Error(), "alpha@fake, beta@fake") {
		t.Fatalf("an unknown account: %v", err)
	}
}

// fakeCoHome is a HOME of the test's own with the plugin host's test
// plugin (FakeCo) added, as TestAccountsOfAPlugin sets one up.
func fakeCoHome(t *testing.T) context.Context {
	t.Helper()
	bun := testenv.Bun(t)
	home := testenv.TempDir(t)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
	t.Setenv("MAGPIE_BUN", bun)
	t.Cleanup(plugin.Settle)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	t.Cleanup(cancel)
	abs, _ := filepath.Abs("../plugin/testdata/fake/index.js")
	if _, err := plugin.Add(ctx, abs); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	return ctx
}

// noBrowser has the sign-in pages magpie opens go nowhere. It swaps the
// opener rather than putting a do-nothing open first on PATH: a script
// written now is a program macOS checks on its first run, which took 25 to
// 55 seconds while other test binaries ran, and ate the minute the plugin
// calls have (#1284).
func noBrowser(t *testing.T) {
	t.Helper()
	old := openInBrowser
	openInBrowser = func(string) {}
	t.Cleanup(func() { openInBrowser = old })
}

// magpie plugin login installs the CLI a plugin signs in through before
// the sign-in, as the window's does, and a failed install stops it there
// rather than the plugin saying "install Grok Build first: curl … | bash",
// which magpie's Docker image has no curl to run (#2223, evier12345).
func TestPluginLoginInstallsItsCLIFirst(t *testing.T) {
	fakeCoHome(t)
	noBrowser(t)
	var installed []string
	missing := "Fake CLI"
	fail := error(nil)
	old := pluginSignInCLI
	pluginSignInCLI.missing = func(id string) string { return missing }
	pluginSignInCLI.install = func(ctx context.Context, id string) error {
		installed = append(installed, id)
		if fail == nil {
			missing = ""
			if f := provider.InstallProgress(ctx); f != nil {
				for _, done := range []int64{0, 50_000_000, 56_000_000, 113_215_689} {
					f(done, 113_215_689)
				}
			}
		}
		return fail
	}
	t.Cleanup(func() { pluginSignInCLI = old })

	fail = fmt.Errorf("installing Fake CLI failed")
	piped(t, "2", "2", "team", "good")
	if out, err := said(t, func() error { return pluginCmd([]string{"plugin", "login", "fakeco"}) }); err == nil || err != fail {
		t.Fatalf("a failed install went on: %v: %s", err, out)
	}
	if ls := provider.Logins("fakeco"); len(ls) != 0 {
		t.Fatalf("signed in without its CLI: %+v", ls)
	}
	fail = nil
	piped(t, "2", "2", "team", "good")
	out, err := said(t, func() error { return pluginCmd([]string{"plugin", "login", "fakeco"}) })
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	// how far the download is, a line a tenth (tmr11235 on X: magpie
	// in Docker, OpenCode's 113 MB)
	if !strings.Contains(out, "0 B of 113 MB") || !strings.Contains(out, "50 MB of 113 MB") || strings.Contains(out, "56 MB") || !strings.Contains(out, "113 MB of 113 MB") {
		t.Fatalf("the install's progress isn't told: %s", out)
	}
	if len(installed) != 2 || installed[1] != "fakeco" {
		t.Fatalf("installed %v", installed)
	}
	if ls := provider.Logins("fakeco"); len(ls) != 1 {
		t.Fatalf("not signed in after the install: %+v", ls)
	}
	// an API key's way runs no CLI: nothing is installed for it
	missing = "Fake CLI"
	piped(t, "1", "sk-one-key-1111")
	if out, err := said(t, func() error { return pluginCmd([]string{"plugin", "login", "fakeco"}) }); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if len(installed) != 2 {
		t.Fatalf("installed for a key: %v", installed)
	}
}

// A sign-in to a provider the user switched off keeps it off, and says so
// with the command that turns it on (Atlas: WorkBuddy AI signed in, then
// "○ switched off" with nothing saying why or how). One that is on says
// nothing of it. magpie providers says the same command beside the row.
func TestPluginLoginSaysItIsSwitchedOff(t *testing.T) {
	fakeCoHome(t)
	noBrowser(t)
	login := func() string {
		t.Helper()
		piped(t, "1", "sk-one-key-1111")
		out, err := said(t, func() error { return pluginCmd([]string{"plugin", "login", "fakeco"}) })
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return out
	}
	if out := login(); strings.Contains(out, "switched off") {
		t.Fatalf("a provider that is on said switched off:\n%s", out)
	}
	if err := provider.SetOff("fakeco", true); err != nil {
		t.Fatal(err)
	}
	out := login()
	if !strings.Contains(out, "switched off") || !strings.Contains(out, "magpie provider on fakeco") {
		t.Fatalf("signed in to a switched-off provider, and nothing said how to turn it on:\n%s", out)
	}
	if p, err := provider.Find("fakeco"); err != nil || !p.Off {
		t.Fatalf("the sign-in turned the user's switch over: %+v %v", p, err)
	}
	// magpie accounts add, the same sign-in, says it too
	piped(t, "1", "sk-two-key-2222")
	if out, err := said(t, func() error { return accountsCmd([]string{"accounts", "add", "fakeco"}) }); err != nil || !strings.Contains(out, "magpie provider on fakeco") {
		t.Fatalf("accounts add: %v\n%s", err, out)
	}
	out, err := printed(t, providers)
	if err != nil {
		t.Fatal(err)
	}
	if row := lineWith(out, "fakeco"); !strings.Contains(row, "switched off") || !strings.Contains(row, "magpie provider on fakeco") {
		t.Errorf("magpie providers, off: %q", row)
	}
}

// magpie plugin login --account signs in to that account again when its
// vendor named it another way since (WorkBuddy's nickname, where it was
// named by its phone): the sign-in is that account's, under the name it
// had, and the row it was added as twice before goes (Yanzhongixuy on X).
func TestPluginLoginToAnAccountRenamed(t *testing.T) {
	t.Setenv("FAKE_SAME", "1")
	ctx := fakeCoHome(t)
	noBrowser(t)
	old := map[string]any{
		"fakeco":        map[string]any{"type": "oauth", "refresh": "r-dead1", "access": "a", "expires": 0, "accountId": "17100571056", "uid": "u1"},
		"fakeco#bbbbbb": map[string]any{"type": "oauth", "refresh": "r-31", "access": "a", "expires": 0, "accountId": "31@fake", "uid": "u1"},
	}
	b, _ := json.Marshal(old)
	if err := os.WriteFile(plugin.AuthPath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := plugin.Providers(ctx); err != nil {
		t.Fatal(err)
	}
	piped(t, "2", "2", "nick/u1", "good")
	out, err := said(t, func() error {
		return pluginCmd([]string{"plugin", "login", "fakeco", "--account", "31@fake", "--no-open"})
	})
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var m map[string]map[string]any
	b, _ = os.ReadFile(plugin.AuthPath())
	json.Unmarshal(b, &m)
	if len(m) != 1 || m["fakeco#bbbbbb"]["refresh"] != "r-nick/u1" || m["fakeco#bbbbbb"]["accountId"] != "31@fake" {
		t.Fatalf("saved %v", m)
	}
}
