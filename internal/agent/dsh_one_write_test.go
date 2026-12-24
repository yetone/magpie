package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/settings"
)

// dshTwoProfiles is a dsh home with a web profile started on a model of the
// user's own (dshOwnConfig) and a headless one.
func dshTwoProfiles(t *testing.T) (a *Agent, dir, web string) {
	t.Helper()
	home, dir, web := dshRouteHome(t)
	t.Setenv(dshWebSearchEnv, "")
	writeFile(t, web, dshOwnConfig)
	writeFile(t, filepath.Join(dir, "profiles", "headless", "cordis.patch.yml"), "# mine too\n[]\n")
	return dsh(home), dir, web
}

// dsh reads its patch lists and its key store as they change, and a turn on
// a route it has no key for fails ("no credential for provider route"): the
// key goes in before the lists that name it, and out after them.
func TestDshKeyIsThereWhileAListNamesIt(t *testing.T) {
	a, _, _ := dshTwoProfiles(t)
	names := []string{"cordis.patch.yml", ".credentials.yaml", ".env"}
	on := writeOrder(t, func() error { return a.Field("model").Set("magpie/deepseek/pro") }, names...)
	if want := []string{".credentials.yaml", ".env", "cordis.patch.yml", "cordis.patch.yml"}; !slices.Equal(on, want) {
		t.Errorf("connect wrote %q, want %q", on, want)
	}
	off := writeOrder(t, a.Disconnect, names...)
	if len(off) < 3 || off[0] != "cordis.patch.yml" || off[1] != "cordis.patch.yml" || slices.Contains(off[2:], "cordis.patch.yml") {
		t.Errorf("disconnect wrote %q, want both lists first", off)
	}
}

// A key that can't be put in dsh's store leaves dsh as it was: its lists
// were on magpie by then, every session of it on a route with no key.
func TestDshKeyNotWrittenLeavesTheLists(t *testing.T) {
	a, dir, web := dshTwoProfiles(t)
	if err := os.Mkdir(filepath.Join(dir, ".credentials.yaml"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := a.Field("model").Set("magpie/deepseek/pro"); err == nil {
		t.Fatal("no word of the key store that can't be read")
	}
	if s := readFile(web); s != dshOwnConfig {
		t.Errorf("the list was changed with no key to go with it:\n%s", s)
	}
	if a.Wired() {
		t.Error("dsh reads as connected")
	}
}

// A list that can't be read stops a change before any of it is made: the
// profiles before it were on magpie, and it wasn't.
func TestDshUnreadableListStopsTheChange(t *testing.T) {
	a, dir, web := dshTwoProfiles(t)
	bad := filepath.Join(dir, "profiles", "headless", "cordis.patch.yml")
	if err := os.Remove(bad); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(bad, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := a.Field("model").Set("magpie/deepseek/pro"); err == nil {
		t.Fatal("no word of the list that can't be read")
	}
	if s := readFile(web); s != dshOwnConfig {
		t.Errorf("web was changed:\n%s", s)
	}
}

// The user's start goes back in with the write of the list, and is kept
// until then: a list that couldn't be written lost it, and the next
// Disconnect left dsh with no start of theirs. dsh reads as connected
// whichever list stopped it, and disconnecting again finishes it: the row
// said it wasn't, and the next Disconnect took nothing out.
func TestDshOwnStartOutlivesAFailedDisconnect(t *testing.T) {
	for _, stop := range []string{"web", "headless"} {
		t.Run(stop, func(t *testing.T) {
			a, dir, web := dshTwoProfiles(t)
			headless := filepath.Join(dir, "profiles", "headless", "cordis.patch.yml")
			writeFile(t, headless, dshOwnConfig)
			if err := a.Connect(); err != nil {
				t.Fatal(err)
			}
			injected, err := failRestoreOnce(t, filepath.Join(dir, "profiles", stop, "cordis.patch.yml"), "model: glm-4.6", a.Disconnect)
			if !injected || err == nil {
				t.Fatalf("injected %v, err %v", injected, err)
			}
			if !a.Wired() || !usesMagpie(dshGet(dir, "web")) {
				t.Errorf("after the failed one: connected %v, on %q", a.Wired(), dshGet(dir, "web"))
			}
			if err := a.Disconnect(); err != nil {
				t.Fatal(err)
			}
			for _, f := range []string{web, headless} {
				if s := readFile(f); s != dshOwnConfig {
					t.Errorf("the user's list %s didn't come back:\n%s", f, s)
				}
			}
			if a.Wired() {
				t.Error("still connected")
			}
		})
	}
}

// A model of dsh's own picked before Connect, with its effort, is back in
// the write that takes magpie out: dsh had no start of the user's in
// between, and a second write could fail with magpie out already.
func TestDshModelBackInOneWrite(t *testing.T) {
	a, dir, web := dshTwoProfiles(t)
	headless := filepath.Join(dir, "profiles", "headless", "cordis.patch.yml")
	writeFile(t, web, "# mine\n[]\n")
	for _, effort := range []string{"", "low"} {
		if err := a.Field("model").Set("deepseek-v4-pro"); err != nil {
			t.Fatal(err)
		}
		if err := a.Field("effort").Set(effort); err != nil {
			t.Fatal(err)
		}
		was := map[string]string{web: readFile(web), headless: readFile(headless)}
		if err := a.Connect(); err != nil {
			t.Fatal(err)
		}
		if !a.Wired() {
			t.Fatalf("not connected:\n%s", readFile(web))
		}
		if off := writeOrder(t, a.Disconnect, "cordis.patch.yml"); len(off) != 2 {
			t.Errorf("effort %q: disconnect wrote the two lists %d times", effort, len(off))
		}
		for f, s := range was {
			if got := readFile(f); got != s {
				t.Errorf("effort %q: %s is\n%s\nwant\n%s", effort, f, got, s)
			}
		}
	}
}

// A dsh an older magpie wired (DeepSeek's own route at the gateway), with a
// model picked in dsh that magpie doesn't list, reads as magpie's on that
// model. Connected and disconnected again, it is off magpie and Disconnect
// says so. It failed on that model, "unknown model".
func TestDshDisconnectsFromAModelGone(t *testing.T) {
	a, dir, web := dshTwoProfiles(t)
	writeFile(t, web, "# mine\n- id: llm-deepseek # magpie\n  config:\n    apiKeyEnv: MAGPIE_API_KEY\n    baseURL: \""+gatewayV1()+"\"\n    models:\n      - id: \"deepseek/pro\"\n        name: \"pro\"\n"+
		"- id: agent-default-model # magpie\n  config:\n    provider: deepseek-official\n    model: deepseek-v4-pro\n")
	if err := a.Connect(); err != nil {
		t.Fatal(err)
	}
	if was := a.wasOn(); !a.Wired() || was["model"] != "magpie/deepseek-v4-pro" {
		t.Fatalf("connected %v, from %v", a.Wired(), was)
	}
	if off := writeOrder(t, a.Disconnect, "cordis.patch.yml"); len(off) != 2 {
		t.Errorf("disconnect wrote the two lists %d times", len(off))
	}
	if v := dshGet(dir, "web"); a.Wired() || v != "" {
		t.Errorf("after Disconnect: connected %v, on %q", a.Wired(), v)
	}
	if got := readFile(web); strings.Contains(got, "magpie") {
		t.Errorf("magpie is still in the list:\n%s", got)
	}
}

// A dsh whose own model was picked in dsh after Connect is still connected
// (Joined). Its Disconnect takes the route out of each list in one write,
// and the pick stays.
func TestDshDisconnectOnAnOwnPickIsOneWrite(t *testing.T) {
	a, dir, web := dshTwoProfiles(t)
	writeFile(t, web, "# mine\n[]\n")
	if err := a.Field("model").Set("magpie/deepseek/pro"); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{web, filepath.Join(dir, "profiles", "headless", "cordis.patch.yml")} {
		s := readFile(f)
		picked := strings.Replace(s, "provider: magpie\n    model: \"deepseek/pro\"", "provider: deepseek-official\n    model: deepseek-v4-pro", 1)
		if picked == s {
			t.Fatalf("no start of magpie's:\n%s", s)
		}
		writeFile(t, f, picked)
	}
	if !a.Wired() || dshGet(dir, "web") != "deepseek-v4-pro" {
		t.Fatalf("connected %v, on %q", a.Wired(), dshGet(dir, "web"))
	}
	if off := writeOrder(t, a.Disconnect, "cordis.patch.yml"); len(off) != 2 {
		t.Errorf("disconnect wrote the two lists %d times", len(off))
	}
	if v := dshGet(dir, "web"); a.Wired() || v != "deepseek-v4-pro" {
		t.Errorf("after Disconnect: connected %v, on %q", a.Wired(), v)
	}
}

// The files that hold the key are their user's alone from the write that
// puts it there, before a list names it, one others could read included,
// and stay so.
func TestDshKeyFilesAreTheUsersAlone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("files have no such modes there")
	}
	a, dir, _ := dshTwoProfiles(t)
	t.Setenv("MAGPIE_ADDR", "")
	setPort(t, 3591)
	if err := settings.SetLocalKey(true); err != nil {
		t.Fatal(err)
	}
	creds, env := filepath.Join(dir, ".credentials.yaml"), filepath.Join(dir, ".env")
	writeFile(t, creds, "version: 1\nrefs:\n  MINE_API_KEY: sk-mine\n")
	writeFile(t, env, "OTHER=1\n")
	alone := func(when string) {
		t.Helper()
		for _, f := range []string{creds, env} {
			fi, err := os.Stat(f)
			if err != nil {
				t.Fatalf("%s: %v", when, err)
			}
			if fi.Mode().Perm() != 0o600 {
				t.Errorf("%s: %s is %v", when, filepath.Base(f), fi.Mode().Perm())
			}
		}
	}
	key := gateway.LocalKey()
	listed := false
	if err := edit.Filtered(func(p string, data []byte) []byte {
		if filepath.Base(p) == "cordis.patch.yml" && !listed {
			listed = true
			alone("as the first list is written")
		}
		return data
	}, func() error { return a.Field("model").Set("magpie/deepseek/pro") }); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{creds, env} {
		if !strings.Contains(readFile(f), key) {
			t.Errorf("%s hasn't the key %q:\n%s", filepath.Base(f), key, readFile(f))
		}
	}
	if !listed {
		t.Error("no list written")
	}
	if err := a.Field("model").Set("magpie/deepseek/flash"); err != nil {
		t.Fatal(err)
	}
	alone("another model")
	if err := a.Disconnect(); err != nil {
		t.Fatal(err)
	}
	alone("disconnected")
	if s := readFile(creds) + readFile(env); strings.Contains(s, key) || !strings.Contains(s, "sk-mine") || !strings.Contains(s, "OTHER=1") {
		t.Errorf("disconnected:\n%s", s)
	}
}

// magpie's note that its web row was in a list is made with the row: one
// made for a list that couldn't be written read as the user having taken
// the row out ("Automatic" on dsh's Web search page), and it never went in.
func TestDshWebPinNotNotedWithoutTheRow(t *testing.T) {
	a, _, web := dshTwoProfiles(t)
	set := func() error { return a.Field("model").Set("magpie/deepseek/pro") }
	injected, err := failRestoreOnce(t, web, "searchProvider: "+dshWebSearch, set)
	if !injected || err == nil {
		t.Fatalf("injected %v, err %v", injected, err)
	}
	if err := set(); err != nil {
		t.Fatal(err)
	}
	if s := readFile(web); !strings.Contains(s, strings.Join(dshWebLines(), "\n")) {
		t.Errorf("no web row:\n%s", s)
	}
}

// dsh saves its patch lists itself (a model picked with /model, its Models
// page). What it saves while magpie makes a change is kept, and the change
// made on it.
func TestDshSaveDuringAChangeIsKept(t *testing.T) {
	_, _, web := dshTwoProfiles(t)
	saved := strings.Replace(dshOwnConfig, "displayName: Mine", "displayName: Mine 2", 1)
	times := 0
	if err := dshChange(here(""), web, func(_ place, items []dshItem) ([]dshItem, bool, error) {
		if times++; times == 1 {
			writeFile(t, web, saved)
		}
		i := dshFindStartConfig(items)
		return append(items[:i:i], items[i+1:]...), true, nil
	}); err != nil {
		t.Fatal(err)
	}
	if times != 2 {
		t.Errorf("the change was made %d times, want twice", times)
	}
	if s := readFile(web); !strings.Contains(s, "displayName: Mine 2") || strings.Contains(s, "agent-default-model") {
		t.Errorf("not dsh's save with the change on it:\n%s", s)
	}
}
