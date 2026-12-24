package agent

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/codexcat"
	"github.com/yetone/magpie/internal/edit"
)

const codexOwnConfig = "# mine\nmodel = \"gpt-5.4\"\n\n[mcp_servers.docs]\ncommand = \"npx\"\n"

// codexWrites are Codex's own files fn writes, in the order written, and
// what each names of magpie's lists that isn't on the disk then.
func codexWrites(t *testing.T, dir string, fn func() error) (order, missing []string) {
	t.Helper()
	if err := edit.Filtered(func(p string, data []byte) []byte {
		if filepath.Base(filepath.Dir(p)) != ".codex" {
			return data
		}
		n := filepath.Base(p)
		order = append(order, n)
		for _, list := range []string{"magpie-models.json", "magpie-desktop-models.json"} {
			if n == "config.toml" && strings.Contains(string(data), list) {
				if _, err := os.Stat(filepath.Join(dir, list)); err != nil {
					missing = append(missing, list)
				}
			}
		}
		return data
	}, fn); err != nil {
		t.Fatal(err)
	}
	return order, missing
}

// Each change to Codex's config is one write of it, and at no moment does
// it name a list that isn't there: Codex loads no config at all then. The
// lists are written before it, and go after it.
func TestCodexListsBeforeConfig(t *testing.T) {
	for _, way := range []string{"provider", "beside"} {
		t.Run(way, func(t *testing.T) {
			auth, list := `{"OPENAI_API_KEY":"sk-x"}`, "magpie-models.json"
			if way == "beside" {
				auth, list = `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`, "magpie-desktop-models.json"
			}
			home, read := codexHome(t, auth, codexOwnConfig)
			dir := filepath.Join(home, ".codex")
			app := true
			codexAppReads(t, &app)
			desk := `{"models":[{"slug":"gpt-6-sol"},{"slug":"fake/m1"}]}`
			deskListIs(t, &desk)
			cx := codex(home)

			order, missing := codexWrites(t, dir, func() error { return cx.Field("model").Set("fake/m1") })
			if !slices.Equal(order, []string{list, "config.toml"}) || missing != nil {
				t.Errorf("connecting wrote %v, naming %v not there", order, missing)
			}
			if !strings.Contains(read(), list) {
				t.Errorf("the config doesn't name %s, so this shows nothing:\n%s", list, read())
			}

			gone := false
			order, missing = codexWrites(t, dir, func() error {
				err := cx.Disconnect()
				_, serr := os.Stat(filepath.Join(dir, list))
				gone = os.IsNotExist(serr)
				return err
			})
			if !slices.Equal(order, []string{"config.toml"}) || missing != nil {
				t.Errorf("Disconnect wrote %v, naming %v not there", order, missing)
			}
			if !gone {
				t.Errorf("%s is left", list)
			}
			if read() != codexOwnConfig {
				t.Errorf("the config is\n%s", read())
			}
		})
	}
}

// A connect that can't write config.toml leaves neither magpie's list nor
// anything kept for giving the user's own back.
func TestCodexConnectFailsWhole(t *testing.T) {
	home, read := codexHome(t, `{"OPENAI_API_KEY":"sk-x"}`, codexOwnConfig)
	codexReadersAre(t, "0.163.0")
	path, list := filepath.Join(home, ".codex", "config.toml"), filepath.Join(home, ".codex", "magpie-models.json")
	stash(map[string]string{"another.agent": "kept"})
	cx := codex(home)
	injected, err := failRestoreOnce(t, path, "magpie-models.json", func() error { return cx.Field("model").Set("fake/m1") })
	if !injected || err == nil {
		t.Fatalf("the write failed: %v; the change said %v", injected, err)
	}
	if strings.Contains(err.Error(), "\x00") {
		t.Errorf("the error names a file in memory: %q", err)
	}
	if read() != codexOwnConfig {
		t.Errorf("the config is\n%s", read())
	}
	if _, err := os.Stat(list); !os.IsNotExist(err) {
		t.Errorf("magpie's list is left: %v", err)
	}
	if st := stashShared(); !maps.Equal(st, map[string]string{"another.agent": "kept"}) {
		t.Errorf("the stash holds %v", st)
	}
}

// What Codex saves in its config while magpie makes a change (a model
// picked in it, a folder trusted) is kept.
func TestCodexWriteDuringAChangeIsKept(t *testing.T) {
	home, read := codexHome(t, `{"OPENAI_API_KEY":"sk-x"}`, codexOwnConfig)
	path := filepath.Join(home, ".codex", "config.toml")
	was := codexReaders
	t.Cleanup(func() { codexReaders = was })
	cx := codex(home)
	saves := true
	codexReaders = func(place) []CodexReader { // asked in the middle of a change
		if saves {
			saves = false
			writeFile(t, path, codexOwnConfig+"\n[projects.\"/work\"]\ntrust_level = \"trusted\"\n")
		}
		return []CodexReader{{Kind: "cli", Version: "0.163.0"}}
	}
	if err := cx.Field("model").Set("fake/m1"); err != nil {
		t.Fatal(err)
	}
	if saves {
		t.Fatal("Codex saved nothing meanwhile, so this shows nothing")
	}
	if v, _ := edit.GetTOMLTop(path, "model"); v != "fake/m1" || !strings.Contains(read(), `trust_level = "trusted"`) {
		t.Errorf("the config is\n%s", read())
	}
}

// So is what it saves while Disconnect is at it.
func TestCodexWriteDuringDisconnectIsKept(t *testing.T) {
	home, read := codexHome(t, `{"OPENAI_API_KEY":"sk-x"}`, codexOwnConfig)
	path := filepath.Join(home, ".codex", "config.toml")
	cx := codex(home)
	if err := cx.Field("model").Set("fake/m1"); err != nil {
		t.Fatal(err)
	}
	whole, saves := cx.whole, 0
	cx.whole = func(do func(in *Agent) error) error {
		return whole(func(in *Agent) error {
			if saves++; saves == 1 {
				writeFile(t, path, read()+"\n[projects.\"/work\"]\ntrust_level = \"trusted\"\n")
			}
			return do(in)
		})
	}
	if err := cx.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if saves != 2 {
		t.Errorf("the change was made %d times, want again on what Codex saved", saves)
	}
	if want := codexOwnConfig + "\n[projects.\"/work\"]\ntrust_level = \"trusted\"\n"; read() != want {
		t.Errorf("the config is\n%s\nwant\n%s", read(), want)
	}
}

// A Disconnect that can't write config.toml puts nothing back over what
// Codex saved there in the meantime: it stays, the row stays connected, and
// the next Disconnect takes magpie out of it.
func TestCodexSavedWhileDisconnectFails(t *testing.T) {
	const trust = "\n[projects.\"/work\"]\ntrust_level = \"trusted\"\n"
	home, read := codexHome(t, `{"OPENAI_API_KEY":"sk-x"}`, codexOwnConfig)
	path := filepath.Join(home, ".codex", "config.toml")
	cx := codex(home)
	if err := cx.Field("model").Set("fake/m1"); err != nil {
		t.Fatal(err)
	}
	on := read()
	injected, err := failWriteWhile(t, path, "# mine", func() { writeFile(t, path, on+trust) }, cx.Disconnect)
	if !injected || err == nil {
		t.Fatalf("the write failed: %v; Disconnect said %v", injected, err)
	}
	if read() != on+trust {
		t.Errorf("the config is\n%s\nCodex saved\n%s", read(), on+trust)
	}
	if !cx.Wired() {
		t.Error("the row says it is disconnected")
	}
	if err := cx.Disconnect(); err != nil {
		t.Fatal(err)
	}
	if read() != codexOwnConfig+trust {
		t.Errorf("after the next Disconnect the config is\n%s", read())
	}
}

// codexWays are the sign-ins Codex's row offers, by the value of each.
var codexWays = map[string]string{"ChatGPT": "", "ChatGPT, magpie at the limit": codexSwitchLogin, "keep ChatGPT": "chatgpt", "magpie API": "api", "always magpie": codexGatewayLogin}

// auth.json is Codex's: it writes it anew at each refresh of its sign-in,
// and one magpie wrote, put back or took away would sign it out. No way of
// signing in, at the limit or not, has magpie touch it.
func TestCodexSignInFileIsCodexs(t *testing.T) {
	for name, way := range codexWays {
		for kind, auth := range map[string]string{"account": `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`, "key": `{"OPENAI_API_KEY":"sk-x"}`} {
			t.Run(name+"/"+kind, func(t *testing.T) {
				home, read := codexHome(t, auth, codexOwnConfig)
				authPath := filepath.Join(home, ".codex", "auth.json")
				was, err := os.Stat(authPath)
				if err != nil {
					t.Fatal(err)
				}
				same := func(did string) {
					t.Helper()
					now, err := os.Stat(authPath)
					if err != nil || !os.SameFile(was, now) || !now.ModTime().Equal(was.ModTime()) || readFile(authPath) != auth {
						t.Errorf("%s: auth.json isn't the file it was (%v):\n%s", did, err, readFile(authPath))
					}
				}
				cx := codex(home)
				up := false
				codexUsedUp = func() bool { return up }
				for _, step := range []struct {
					did string
					fn  func() error
				}{
					{"the sign-in set", func() error { return cx.Apply("login", way) }},
					{"connect", cx.Connect},
					{"a model", func() error { return cx.Apply("model", "fake/m1") }},
					{"sync", cx.Sync},
					{"at the limit", func() error { up = true; return cx.Sync() }},
					{"with room again", func() error { up = false; return cx.Sync() }},
					{"disconnect", cx.Disconnect},
				} {
					if err := edit.Filtered(func(p string, data []byte) []byte {
						if filepath.Base(p) == "auth.json" {
							t.Errorf("%s writes %s", step.did, p)
						}
						return data
					}, step.fn); err != nil {
						t.Errorf("%s: %v", step.did, err)
					}
					same(step.did)
				}
				if read() != codexOwnConfig {
					t.Errorf("after Disconnect the config is\n%s", read())
				}
			})
		}
	}
}

// A sign-in Codex refreshes while a change of magpie's fails stays the
// refreshed one: what is put back is what magpie wrote, never auth.json.
func TestCodexSignInRefreshedMeanwhileStays(t *testing.T) {
	const auth, fresh = `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`, `{"tokens":{"access_token":"y","id_token":"y.e30.y"}}`
	for name, way := range codexWays {
		t.Run(name, func(t *testing.T) {
			home, read := codexHome(t, auth, codexOwnConfig)
			dir := filepath.Join(home, ".codex")
			path, authPath := filepath.Join(dir, "config.toml"), filepath.Join(dir, "auth.json")
			cx := codex(home)
			if err := cx.Apply("login", way); err != nil {
				t.Fatal(err)
			}
			if err := cx.Apply("model", "fake/m1"); err != nil {
				t.Fatal(err)
			}
			on := read()
			injected, err := failWriteWhile(t, path, "# mine", func() { writeFile(t, authPath, fresh) }, cx.Disconnect)
			if !injected || err == nil {
				t.Fatalf("the write failed: %v; Disconnect said %v", injected, err)
			}
			if got := readFile(authPath); got != fresh {
				t.Errorf("auth.json is\n%s", got)
			}
			if read() != on {
				t.Errorf("the config is\n%s\nwas\n%s", read(), on)
			}
			if !cx.Wired() {
				t.Error("the row says it is disconnected")
			}
			if err := cx.Disconnect(); err != nil {
				t.Fatal(err)
			}
			if read() != codexOwnConfig || readFile(authPath) != fresh {
				t.Errorf("after the next Disconnect the config is\n%s\nand auth.json\n%s", read(), readFile(authPath))
			}
		})
	}
}

// A list of magpie's that can't be deleted, which nothing names any more,
// doesn't fail the Disconnect that is done by then.
func TestCodexListThatCantBeDeleted(t *testing.T) {
	home, read := codexHome(t, `{"OPENAI_API_KEY":"sk-x"}`, codexOwnConfig)
	list := filepath.Join(home, ".codex", "magpie-models.json")
	cx := codex(home)
	if err := cx.Field("model").Set("fake/m1"); err != nil {
		t.Fatal(err)
	}
	if err := edit.Filtered(func(p string, data []byte) []byte {
		if filepath.Base(p) == "config.toml" {
			if err := os.Remove(list); err != nil { // there till the config is written
				t.Error(err)
			}
			writeFile(t, filepath.Join(list, "held"), "x") // os.Remove takes no folder with a file in it
		}
		return data
	}, cx.Disconnect); err != nil {
		t.Errorf("Disconnect: %v", err)
	}
	if read() != codexOwnConfig || cx.Wired() {
		t.Errorf("not disconnected; the config is\n%s", read())
	}
}

// The Codex app's list, whose default efforts are the one new sessions
// start at, is of the effort the same change sets.
func TestCodexDesktopListOfTheEffortSet(t *testing.T) {
	home, _ := codexHome(t, `{"tokens":{"access_token":"x","id_token":"x.e30.x"}}`, codexOwnConfig)
	app := true
	codexAppReads(t, &app)
	was := CodexDesktopList
	t.Cleanup(func() { CodexDesktopList = was })
	CodexDesktopList = func() ([]byte, bool) {
		return []byte(`{"models":[{"slug":"gpt-5.4","default_reasoning_level":"` + codexcat.NewSessionEffort() + `"},{"slug":"fake/m1"}]}`), true
	}
	cx := codex(home)
	if err := cx.Field("model").Set("fake/m1"); err != nil {
		t.Fatal(err)
	}
	for _, e := range []string{"low", "high"} {
		if err := cx.Field("effort").Set(e); err != nil {
			t.Fatal(err)
		}
		b, _ := os.ReadFile(filepath.Join(home, ".codex", "magpie-desktop-models.json"))
		if !strings.Contains(string(b), `"default_reasoning_level":"`+e+`"`) {
			t.Errorf("at %s the app's list is %s", e, b)
		}
	}
}
