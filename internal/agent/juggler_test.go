package agent

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/gateway"
)

// jugglerUser is accounts.json of a Juggler whose user signed in to Claude
// and added an endpoint of their own, as core.writeAccounts writes it
// (MarshalIndent with two spaces, then a newline), with a key a newer
// Juggler wrote that this one doesn't know.
const jugglerUser = `{
  "version": 1,
  "accounts": {
    "claude": {
      "type": "claude",
      "displayName": "Claude"
    },
    "custom-ollama": {
      "type": "openai-compatible",
      "displayName": "Ollama",
      "settings": {
        "baseURL": "http://localhost:11434/v1",
        "headers": {
          "X-Team": "a"
        }
      }
    }
  },
  "switchedOff": {},
  "defaults": {
    "claude": "claude"
  },
  "future": true
}
`

// jugglerCreds is credentials.json beside it: the endpoint's key and a
// provider's, flat strings.
const jugglerCreds = `{
  "anthropic_api_key": "sk-ant-user",
  "custom_ollama_api_key": "ollama-key"
}
`

// jugglerSandbox is a home with Juggler's config folder where this OS's
// Juggler keeps it, holding accounts and creds ("" for no file), each
// owner-only as Juggler writes them.
func jugglerSandbox(t *testing.T, accounts, creds string) (home, dir string) {
	t.Helper()
	home = syncHome(t)
	dir = jugglerDir(home, filepath.Join(home, ".config"))
	os.MkdirAll(dir, 0o700)
	for name, body := range map[string]string{"accounts.json": accounts, "credentials.json": creds} {
		if body != "" {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	return home, dir
}

func jugglerRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// ownerOnly fails unless path is 0600, as Juggler keeps both its files
// (Windows has no such modes).
func jugglerOwnerOnly(t *testing.T, path string) {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("%s is %v, not owner-only", path, fi.Mode().Perm())
	}
}

// Juggler (asked for on X): Connect adds the openai-compatible account
// custom-magpie at the gateway's /v1, and its key, beside the user's
// accounts and keys kept byte for byte; a sync with nothing new writes
// nothing; Disconnect takes both out and leaves the files as they were.
func TestJugglerProvider(t *testing.T) {
	home, dir := jugglerSandbox(t, jugglerUser, jugglerCreds)
	if !slices.ContainsFunc(All(), func(x *Agent) bool {
		return x.ID == "juggler" && x.Name == "Juggler" && x.Icon == "juggler" && x.ListsModels
	}) {
		t.Fatal("Juggler is not among the agents")
	}
	a := juggler(home, filepath.Join(home, ".config"))
	acc, creds := filepath.Join(dir, "accounts.json"), filepath.Join(dir, "credentials.json")
	if a.Path != acc || a.Dir != dir {
		t.Fatalf("path %s, dir %s", a.Path, a.Dir)
	}
	if !a.Detected() {
		t.Fatal("Juggler not found by its config folder")
	}
	f := a.Field("provider")
	if f.Get() != "" {
		t.Fatal("connected before Connect")
	}
	if err := f.Set(magpieID); err != nil {
		t.Fatal(err)
	}
	gw := gateway.URL()
	got := jugglerRead(t, acc)
	e := gjson.Get(got, "accounts.custom-magpie")
	if e.Get("type").String() != "openai-compatible" || e.Get("displayName").String() != "magpie" ||
		e.Get("settings.baseURL").String() != strings.TrimRight(gw, "/")+"/v1" {
		t.Fatalf("magpie's account: %s", e.Raw)
	}
	if k := gjson.Get(jugglerRead(t, creds), "custom_magpie_api_key").String(); k != agentKeyAt("juggler", gw) || k == "" {
		t.Fatalf("magpie's key %q", k)
	}
	for _, p := range []string{"accounts.claude", "accounts.custom-ollama", "switchedOff", "defaults", "future", "version"} {
		if gjson.Get(got, p).Raw != gjson.Get(jugglerUser, p).Raw {
			t.Fatalf("%s changed:\n%s", p, got)
		}
	}
	for _, p := range []string{"anthropic_api_key", "custom_ollama_api_key"} {
		if gjson.Get(jugglerRead(t, creds), p).String() != gjson.Get(jugglerCreds, p).String() {
			t.Fatalf("the key %s changed", p)
		}
	}
	jugglerOwnerOnly(t, acc)
	jugglerOwnerOnly(t, creds)
	if f.Get() != magpieID {
		t.Fatal("not connected after Connect")
	}

	// a sync with nothing new writes nothing
	stamp := time.Now().Add(-time.Hour)
	os.Chtimes(acc, stamp, stamp)
	os.Chtimes(creds, stamp, stamp)
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{acc, creds} {
		if fi, _ := os.Stat(p); !fi.ModTime().Equal(stamp) {
			t.Fatalf("a sync with nothing new wrote %s", p)
		}
	}

	// a gateway on another address: the sync follows it
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:43999")
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if b := gjson.Get(jugglerRead(t, acc), "accounts.custom-magpie.settings.baseURL").String(); b != strings.TrimRight(gateway.URL(), "/")+"/v1" {
		t.Fatalf("after the gateway moved: %s", b)
	}

	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if got := jugglerRead(t, acc); got != jugglerUser {
		t.Fatalf("after Disconnect:\n%s\nwant\n%s", got, jugglerUser)
	}
	if got := jugglerRead(t, creds); got != jugglerCreds {
		t.Fatalf("credentials after Disconnect:\n%s\nwant\n%s", got, jugglerCreds)
	}
	if f.Get() != "" {
		t.Fatal("connected after Disconnect")
	}
	jugglerOwnerOnly(t, acc)
	jugglerOwnerOnly(t, creds)
}

// A Juggler that never added an account has no accounts.json: magpie makes
// it owner-only, as Juggler would, and credentials.json too; but while an
// older Juggler's endpoints wait to be moved into it, magpie making it
// would lose them, so it asks to open Juggler once.
func TestJugglerFirstAccount(t *testing.T) {
	home, dir := jugglerSandbox(t, "", "")
	a := juggler(home, filepath.Join(home, ".config"))
	acc, creds := filepath.Join(dir, "accounts.json"), filepath.Join(dir, "credentials.json")
	if err := a.Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if v := gjson.Get(jugglerRead(t, acc), "version").Int(); v != 1 {
		t.Fatalf("version %d", v)
	}
	if gjson.Get(jugglerRead(t, acc), "accounts.custom-magpie.type").String() != "openai-compatible" {
		t.Fatal("no account")
	}
	jugglerOwnerOnly(t, acc)
	jugglerOwnerOnly(t, creds)
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if gjson.Get(jugglerRead(t, acc), "accounts.custom-magpie").Exists() || gjson.Get(jugglerRead(t, creds), "custom_magpie_api_key").Exists() {
		t.Fatal("magpie's account or key left after Disconnect")
	}

	for name, body := range map[string]string{
		"custom-providers.json": `{"version":2,"providers":[{"id":"x","baseURL":"http://h/v1"}]}`,
		"credentials.json":      `{"openai_compatible_base_url": "http://h/v1", "openai_compatible_api_key": "k"}`,
	} {
		os.RemoveAll(dir)
		home, dir = jugglerSandbox(t, "", "")
		os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600)
		a = juggler(home, filepath.Join(home, ".config"))
		if err := a.Field("provider").Set(magpieID); !errors.Is(err, errJugglerMove) {
			t.Fatalf("%s waiting to be moved: %v", name, err)
		}
		if _, err := os.Stat(filepath.Join(dir, "accounts.json")); err == nil {
			t.Fatalf("magpie made accounts.json before Juggler moved %s", name)
		}
		if name == "credentials.json" && jugglerRead(t, filepath.Join(dir, name)) != body {
			t.Fatal("credentials.json changed")
		}
	}
}

// An endpoint the user added in Juggler themselves at custom-magpie: one
// at the gateway already is magpie connected; one pointing elsewhere is
// pointed at the gateway with its name and headers kept, and Disconnect
// gives it back with its key.
func TestJugglerUsersOwnMagpie(t *testing.T) {
	const theirs = `{
  "version": 1,
  "accounts": {
    "custom-magpie": {
      "type": "openai-compatible",
      "displayName": "My magpie",
      "settings": {
        "baseURL": "http://192.168.1.9:3425/v1",
        "headers": {
          "X-A": "1"
        }
      }
    }
  }
}
`
	const theirCreds = `{
  "custom_magpie_api_key": "their-key"
}
`
	home, dir := jugglerSandbox(t, theirs, theirCreds)
	a := juggler(home, filepath.Join(home, ".config"))
	acc, creds := filepath.Join(dir, "accounts.json"), filepath.Join(dir, "credentials.json")
	if a.Field("provider").Get() != "" {
		t.Fatal("their endpoint elsewhere read as magpie connected")
	}
	if err := a.Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	gw := gateway.URL()
	e := gjson.Get(jugglerRead(t, acc), "accounts.custom-magpie")
	if e.Get("displayName").String() != "My magpie" || e.Get("settings.headers.X-A").String() != "1" ||
		e.Get("settings.baseURL").String() != strings.TrimRight(gw, "/")+"/v1" {
		t.Fatalf("their endpoint after Connect: %s", e.Raw)
	}
	if gjson.Get(jugglerRead(t, creds), "custom_magpie_api_key").String() != agentKeyAt("juggler", gw) {
		t.Fatal("key not magpie's")
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if got := jugglerRead(t, acc); got != theirs {
		t.Fatalf("after Disconnect:\n%s\nwant\n%s", got, theirs)
	}
	if got := jugglerRead(t, creds); got != theirCreds {
		t.Fatalf("credentials after Disconnect:\n%s", got)
	}

	// one at the gateway already, a trailing slash and all
	at := strings.Replace(theirs, "http://192.168.1.9:3425/v1", strings.TrimRight(gw, "/")+"/v1/", 1)
	os.WriteFile(acc, []byte(at), 0o600)
	if a.Field("provider").Get() != magpieID {
		t.Fatal("their endpoint at the gateway not read as connected")
	}
}

// Files magpie can't read as Juggler's format 1 are left alone.
func TestJugglerUnknownIsLeftAlone(t *testing.T) {
	for name, c := range map[string]struct{ accounts, creds string }{
		"newer":           {`{"version": 2, "accounts": {}}`, ""},
		"not JSON":        {`{"version": 1,`, ""},
		"accounts a list": {`{"version": 1, "accounts": []}`, ""},
		"creds not flat":  {`{"version": 1, "accounts": {}}`, `{"a": {"b": 1}}`},
	} {
		t.Run(name, func(t *testing.T) {
			home, dir := jugglerSandbox(t, c.accounts, c.creds)
			a := juggler(home, filepath.Join(home, ".config"))
			if err := a.Field("provider").Set(magpieID); !errors.Is(err, errJugglerUnknown) {
				t.Fatalf("set: %v", err)
			}
			if got := jugglerRead(t, filepath.Join(dir, "accounts.json")); got != c.accounts {
				t.Fatalf("accounts.json written: %s", got)
			}
			if c.creds != "" && jugglerRead(t, filepath.Join(dir, "credentials.json")) != c.creds {
				t.Fatal("credentials.json written")
			}
			if _, err := os.Stat(filepath.Join(dir, "credentials.json")); c.creds == "" && err == nil {
				t.Fatal("magpie made credentials.json")
			}
		})
	}
}

// Juggler's config folder: ~/.juggler on macOS and Windows, the XDG
// config folder's juggler elsewhere, and $JUGGLER_CONFIG_DIR when it is
// an absolute folder (userpaths.ConfigDir).
func TestJugglerDir(t *testing.T) {
	home := syncHome(t)
	cfg := filepath.Join(home, "xdg")
	want := filepath.Join(cfg, "juggler")
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		want = filepath.Join(home, ".juggler")
	}
	if got := jugglerDir(home, cfg); got != want {
		t.Fatalf("dir %s, want %s", got, want)
	}
	own := filepath.Join(home, "elsewhere")
	t.Setenv("JUGGLER_CONFIG_DIR", own)
	if got := jugglerDir(home, cfg); got != own {
		t.Fatalf("with JUGGLER_CONFIG_DIR: %s", got)
	}
	t.Setenv("JUGGLER_CONFIG_DIR", "rel")
	if got := jugglerDir(home, cfg); got != want {
		t.Fatalf("with a relative JUGGLER_CONFIG_DIR: %s", got)
	}
}

// While Juggler runs on the accounts it listed at start, the row says to
// restart it and offers a Restart on macOS; a change of its own, or of
// magpie's address it reads on each request, doesn't.
func TestJugglerRestart(t *testing.T) {
	home := restartSandbox(t)
	dir := jugglerDir(home, filepath.Join(home, ".config"))
	os.MkdirAll(dir, 0o700)
	acc := filepath.Join(dir, "accounts.json")
	os.WriteFile(acc, []byte(jugglerUser), 0o600)
	apps := filepath.Join(home, "Applications")
	bundle := macApp(t, apps, "Juggler.app", "studio.juggler.juggler", "juggler-app")
	restartOnMac = true
	appFolders = func() []string { return []string{apps} }
	start := time.Now().Add(-time.Hour)
	exe := filepath.Join(bundle, "Contents", "MacOS", "juggler-app")
	running = func(pat string) []runningProc {
		if regexp.MustCompile(pat).MatchString(exe) {
			return []runningProc{{time.Since(start), exe}}
		}
		return nil
	}
	open := true
	wasRunning := Running
	Running = func(pats ...string) bool {
		for _, p := range pats {
			if open && regexp.MustCompile(p).MatchString(bundle+"/Contents/Helpers/JugglerServer.app/Contents/MacOS/juggler serve --port 3939") {
				return true
			}
		}
		return false
	}
	t.Cleanup(func() { Running = wasRunning })
	for _, cmd := range []string{
		"/Applications/Juggler.app/Contents/MacOS/juggler-app",
		"/Applications/Juggler.app/Contents/Helpers/JugglerServer.app/Contents/MacOS/juggler",
		"/Applications/Juggler.app/Contents/Helpers/juggler --session-child abc",
		"/home/u/juggler-linux-amd64/juggler-app",
		"juggler serve",
	} {
		if !slices.ContainsFunc(jugglerProc, func(p string) bool { return regexp.MustCompile(p).MatchString(cmd) }) {
			t.Fatalf("%s doesn't read as Juggler", cmd)
		}
	}
	for _, cmd := range []string{"/usr/bin/jugglers", "/home/u/.juggler/bin/x", "/home/u/juggler/run.sh", "/opt/myjuggler"} {
		if slices.ContainsFunc(jugglerProc, func(p string) bool { return regexp.MustCompile(p).MatchString(cmd) }) {
			t.Fatalf("%s reads as Juggler", cmd)
		}
	}

	a := juggler(home, filepath.Join(home, ".config"))
	if a.AppBehind() != nil || a.Notice() != "" {
		t.Fatal("a Restart or notice before magpie changed anything")
	}
	if err := a.Field("provider").Set(magpieID); err != nil {
		t.Fatal(err)
	}
	if a.Notice() != noticeJuggler.String() {
		t.Fatalf("notice: %q", a.Notice())
	}
	open = false
	if a.Notice() != "" {
		t.Fatal("the restart notice with Juggler closed")
	}
	open = true
	wrote := time.Now().Add(-30 * time.Minute)
	os.Chtimes(acc, wrote, wrote)
	if a.AppBehind() == nil {
		t.Fatal("no Restart for Juggler started before magpie added its account")
	}

	// restarted, then Juggler writes a default of its own, and magpie's
	// address moves
	start = time.Now().Add(-10 * time.Second)
	b := strings.Replace(jugglerRead(t, acc), `"claude": "claude"`, `"claude": "claude-2"`, 1)
	os.WriteFile(acc, []byte(b), 0o600)
	t.Setenv("MAGPIE_ADDR", "127.0.0.1:43998")
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if got := a.AppBehind(); got != nil {
		t.Fatalf("a change Juggler reads live read as one it needs a restart for: behind since %v", got.Since)
	}
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if a.AppBehind() == nil {
		t.Fatal("no Restart after magpie took its account out")
	}
	if r := restartApps["juggler"]; r.mac.id != "studio.juggler.juggler" {
		t.Fatalf("restartable: %+v", r)
	}
}
