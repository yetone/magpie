package agent

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The old rule's name, in every test here: this computer's user is Ada
// Lovelace, login name ada.
const autoName = `name = "Ada Lovelace"`

// systemNames has osUserName give names, and counts how often it is asked.
func systemNames(t *testing.T, sure bool, names ...string) *int {
	t.Helper()
	was, asked := osUserName, new(int)
	osUserName = func() ([]string, bool) { *asked++; return names, sure }
	t.Cleanup(func() { osUserName = was })
	return asked
}

// oldNamed leaves the config at path, and the stash, as v0.1.6364 up to
// the update left them: the table's name as given, no name judged yet.
func oldNamed(t *testing.T, path, name string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(b), `name = "magpie"`) != 1 {
		t.Fatalf("not one name of magpie's to put %s for:\n%s", name, b)
	}
	cfg := strings.Replace(string(b), `name = "magpie"`, name, 1)
	if err := os.WriteFile(path, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	for k := range stashLoad() {
		if strings.Contains(k, ".name_once.") {
			forget(k)
		}
	}
	return cfg
}

func judged() (n int) {
	for k := range stashLoad() {
		if strings.Contains(k, ".name_once.") {
			n++
		}
	}
	return n
}

func mustSync(t *testing.T, a *Agent) {
	t.Helper()
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
}

// putBack is the whole of it for one config: a, with the name the old rule
// gave, has "magpie" back at its next sync and nothing else changed, and
// the user's name is asked for that once.
func putBack(t *testing.T, a func() *Agent, asked *int) {
	t.Helper()
	path := a().Path
	mustSync(t, a()) // whatever else a sync has to say, said
	old := oldNamed(t, path, autoName+"  # shown in the app")
	*asked = 0
	mustSync(t, a())
	b, _ := os.ReadFile(path)
	const table = "[model_providers.magpie]\n"
	if want := strings.Replace(old, table+autoName, table+`name = "magpie"`, 1); string(b) != want || want == old {
		t.Fatalf("not the name alone put back:\n%s\nwant:\n%s", b, want)
	}
	if v := a().Values()["account_name"]; v != "" {
		t.Fatalf("the field reads %q, not its default", v)
	}
	mustSync(t, a())
	if *asked != 1 {
		t.Fatalf("this computer's user's name was asked for %d times", *asked)
	}
	// their own full name, written by hand afterwards, stays
	mine := strings.Replace(string(b), `name = "magpie"`, autoName, 1)
	if err := os.WriteFile(path, []byte(mine), 0o600); err != nil {
		t.Fatal(err)
	}
	mustSync(t, a())
	if b, _ := os.ReadFile(path); string(b) != mine {
		t.Fatalf("a name written by hand after it was changed:\n%s", b)
	}
	if v := a().Values()["account_name"]; v != "Ada Lovelace" {
		t.Fatalf("the hand-written name reads %q", v)
	}
	if *asked != 1 {
		t.Fatalf("asked again for a name written by hand: %d times", *asked)
	}
}

func connected(t *testing.T, a *Agent) {
	t.Helper()
	if err := a.Apply("model", "fake/m1"); err != nil {
		t.Fatal(err)
	}
}

func disconnect(t *testing.T, a *Agent) {
	t.Helper()
	if err := a.Disconnect(); err != nil && !errors.As(err, new(*FollowsError)) {
		t.Fatal(err)
	}
}

// taiyanghere and Lovislexus on X: after an update the Codex app's bottom
// left corner showed their real name where it had said "magpie". magpie
// calls its provider "magpie" again, and one it named for the computer's
// user is called so again once, at the first sync after the update, in
// each place such a table is: config.toml, the profile alone, a CODEX_HOME
// of the user's own and a WSL distro's Codex.
func TestCodexAutomaticNamePutBack(t *testing.T) {
	const mine = "# my notes\nmodel = \"gpt-5.5\"\n\n[model_providers.custom]\nname = \"Ada Lovelace\" # my relay\nbase_url = \"https://relay.example/v1\"\n"
	t.Run("config.toml", func(t *testing.T) {
		home, _ := codexHome(t, "", mine)
		asked := systemNames(t, true, "Ada Lovelace")
		connected(t, codex(home))
		if *asked != 0 {
			t.Fatal("a connect asked for this computer's user's name")
		}
		putBack(t, func() *Agent { return codex(home) }, asked)
		// and through a switch
		if err := codex(home).Fields[0].Set("fake/m2"); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(codex(home).Path); strings.Count(string(b), autoName) != 2 || *asked != 1 {
			t.Fatalf("a switch: the hand-written name not kept, or asked again (%d):\n%s", *asked, b)
		}
	})
	t.Run("the start's sync", func(t *testing.T) {
		home, read := codexHome(t, "", mine)
		asked := systemNames(t, true, "Ada Lovelace")
		connected(t, codex(home))
		SyncCatalog()
		old := oldNamed(t, codex(home).Path, autoName)
		SyncCatalog()
		if got := read(); got != strings.Replace(old, "[model_providers.magpie]\n"+autoName, "[model_providers.magpie]\nname = \"magpie\"", 1) || got == old || *asked != 1 {
			t.Fatalf("asked %d times:\n%s", *asked, got)
		}
	})
	t.Run("a switch first", func(t *testing.T) {
		home, read := codexHome(t, "", mine)
		asked := systemNames(t, true, "Ada Lovelace")
		connected(t, codex(home))
		oldNamed(t, codex(home).Path, autoName)
		if err := codex(home).Fields[0].Set("fake/m2"); err != nil {
			t.Fatal(err)
		}
		if cfg := read(); !strings.Contains(cfg, "[model_providers.magpie]\nname = \"magpie\"\n") || *asked != 1 {
			t.Fatalf("asked %d times:\n%s", *asked, cfg)
		}
	})
	t.Run("profile", func(t *testing.T) {
		home, read := codexHome(t, "", mine)
		asked := systemNames(t, true, "Ada Lovelace")
		if err := codex(home).Field("scope").Set("profile"); err != nil {
			t.Fatal(err)
		}
		connected(t, codex(home))
		if p := codex(home).Path; filepath.Base(p) != codexProfileFile {
			t.Fatal(p)
		}
		putBack(t, func() *Agent { return codex(home) }, asked)
		if read() != mine {
			t.Fatalf("config.toml was written:\n%s", read())
		}
	})
	t.Run("profile, a switch first", func(t *testing.T) {
		home, _ := codexHome(t, "", mine)
		systemNames(t, true, "Ada Lovelace")
		if err := codex(home).Field("scope").Set("profile"); err != nil {
			t.Fatal(err)
		}
		connected(t, codex(home))
		oldNamed(t, codex(home).Path, autoName)
		if err := codex(home).Apply("model", "fake/m2"); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(codex(home).Path); strings.Contains(string(b), "Ada") || !strings.Contains(string(b), `name = "magpie"`) {
			t.Fatalf("%s", b)
		}
	})
	t.Run("CODEX_HOME", func(t *testing.T) {
		home, read := codexHome(t, "", mine)
		asked := systemNames(t, true, "Ada Lovelace")
		connected(t, codex(home))
		oldNamed(t, codex(home).Path, autoName)
		// Codex moved to a folder of the user's before the first sync:
		// each config has a look of its own
		dir := filepath.Join(home, "codex-elsewhere")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("CODEX_HOME", dir)
		connected(t, codex(home))
		if p := codex(home).Path; filepath.Dir(p) != dir {
			t.Fatal(p)
		}
		putBack(t, func() *Agent { return codex(home) }, asked)
		t.Setenv("CODEX_HOME", "")
		mustSync(t, codex(home))
		if cfg := read(); !strings.Contains(cfg, "[model_providers.magpie]\nname = \"magpie\"\n") || *asked != 2 || judged() != 2 {
			t.Fatalf("asked %d times, %d judged:\n%s", *asked, judged(), cfg)
		}
	})
	t.Run("WSL", func(t *testing.T) {
		codexHome(t, "", "")
		asked := systemNames(t, true, "Ada Lovelace")
		root := t.TempDir()
		path := filepath.Join(root, "home", "me", ".codex", "config.toml")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(mine), 0o600); err != nil {
			t.Fatal(err)
		}
		defer FakeWSL(map[string]string{"Ubuntu": "home:/home/me\ndir:.codex\n"}, map[string]string{"Ubuntu": root})()
		twin := func() *Agent {
			for _, a := range All() {
				if a.ID == "codex@wsl:Ubuntu" {
					return a
				}
			}
			t.Fatal("no distro's Codex")
			return nil
		}
		connected(t, twin())
		putBack(t, twin, asked)
		for k := range stashLoad() {
			if strings.Contains(k, ".name_once.") && !strings.HasPrefix(k, "codex@wsl:Ubuntu.") {
				t.Fatalf("the distro's look is marked %s", k)
			}
		}
	})
}

// A Disconnect first, before any sync of the new magpie: the name magpie
// gave by itself isn't kept as the user's (codex.name), and the next
// connect's table is "magpie". So is one whose table stayed behind for a
// thread on it, which loses the name at the next sync, disconnected.
func TestCodexAutomaticNameNotKeptByDisconnect(t *testing.T) {
	home, read := codexHome(t, "", "model = \"gpt-5.5\"\n")
	asked := systemNames(t, true, "Ada Lovelace")
	dir := filepath.Join(home, ".codex")
	codexThreads(t, dir, "openai")
	connected(t, codex(home))
	oldNamed(t, codex(home).Path, autoName)
	disconnect(t, codex(home))
	if cfg := read(); strings.Contains(cfg, "[model_providers.magpie]") || *asked != 1 {
		t.Fatalf("asked %d times:\n%s", *asked, cfg)
	}
	if v := stashLoad()["codex.name"]; v != "" {
		t.Fatalf("kept as the user's: %q", v)
	}
	if v := codex(home).Values()["account_name"]; v != "" {
		t.Fatalf("the field reads %q", v)
	}
	connected(t, codex(home))
	if cfg := read(); !strings.Contains(cfg, "[model_providers.magpie]\nname = \"magpie\"\n") || *asked != 1 {
		t.Fatalf("asked %d times:\n%s", *asked, cfg)
	}

	// a name written by hand now, the user's own: a Disconnect keeps it
	oldCfg := strings.Replace(read(), `name = "magpie"`, autoName, 1)
	if err := os.WriteFile(codex(home).Path, []byte(oldCfg), 0o600); err != nil {
		t.Fatal(err)
	}
	disconnect(t, codex(home))
	connected(t, codex(home))
	if cfg := read(); !strings.Contains(cfg, autoName) || *asked != 1 {
		t.Fatalf("a hand-written name lost by a Disconnect (asked %d times):\n%s", *asked, cfg)
	}

	// disconnected, its table left for a thread that can't move
	home, read = codexHome(t, chatGPTAuth, "model = \"gpt-5.5\"\n\n"+strings.Replace(dx25MagpieTable, `name = "magpie"`, autoName, 1))
	codexThreads(t, filepath.Join(home, ".codex"), "magpie")
	stash(map[string]string{"codex" + disconnectedKey: "1"})
	mustSync(t, codex(home))
	if cfg := read(); !strings.Contains(cfg, dx25MagpieTable) {
		t.Fatalf("disconnected, the table that stays keeps the name:\n%s", cfg)
	}
}

// A name the user gave is theirs: typed in the Account name field, also
// where it is the very name this computer has for them; another written by
// hand; and one in a provider table of their own, before magpie's took its
// place.
func TestCodexUsersNameNotPutBack(t *testing.T) {
	for name, c := range map[string]struct {
		field, name string
		asked       int
	}{
		"typed, the computer's own": {"Ada Lovelace", autoName, 0},
		"typed":                     {"Studio Mac", `name = "Studio Mac"`, 0},
		"by hand":                   {"", `name = "Studio Mac"`, 1},
	} {
		t.Run(name, func(t *testing.T) {
			home, read := codexHome(t, "", "model = \"gpt-5.5\"\n")
			asked := systemNames(t, true, "Ada Lovelace")
			connected(t, codex(home))
			if c.field != "" {
				if err := codex(home).Apply("account_name", c.field); err != nil {
					t.Fatal(err)
				}
				for k := range stashLoad() {
					if strings.Contains(k, ".name_once.") {
						forget(k)
					}
				}
			} else {
				oldNamed(t, codex(home).Path, c.name)
			}
			for range 2 {
				mustSync(t, codex(home))
				if cfg := read(); !strings.Contains(cfg, "[model_providers.magpie]\n"+c.name+"\n") {
					t.Fatalf("the user's name changed:\n%s", cfg)
				}
			}
			if *asked != c.asked || judged() != 1 {
				t.Fatalf("asked %d times, %d judged", *asked, judged())
			}
			disconnect(t, codex(home))
			connected(t, codex(home))
			if cfg := read(); !strings.Contains(cfg, "[model_providers.magpie]\n"+c.name+"\n") {
				t.Fatalf("lost by a Disconnect:\n%s", cfg)
			}
		})
	}

	t.Run("a table of their own", func(t *testing.T) {
		user := "[model_providers.magpie]\n" + autoName + "\nbase_url = \"https://relay.example/v1\"\n"
		home, read := codexHome(t, "", "model = \"gpt-5.5\"\n\n"+user)
		asked := systemNames(t, true, "Ada Lovelace")
		mustSync(t, codex(home))
		connected(t, codex(home))
		for k := range stashLoad() { // as an older magpie wired it
			if strings.Contains(k, ".name_once.") {
				forget(k)
			}
		}
		mustSync(t, codex(home))
		if cfg := read(); !strings.Contains(cfg, autoName) || *asked != 0 {
			t.Fatalf("asked %d times:\n%s", *asked, cfg)
		}
	})
}

// A magpie whose port changed took its own table for one of the user's and
// kept it for the Disconnect (codex.table_was), the name it gave with it:
// neither the sync nor the Disconnect brings that name back.
func TestCodexAutomaticNameInOldSnapshot(t *testing.T) {
	home, read := codexHome(t, "", "model = \"gpt-5.5\"\n")
	systemNames(t, true, "Ada Lovelace")
	codexThreads(t, filepath.Join(home, ".codex"), "openai")
	connected(t, codex(home))
	oldNamed(t, codex(home).Path, autoName)
	was, _ := json.Marshal(strings.NewReplacer(`name = "magpie"`, autoName, "3425", "4567").Replace(dx25MagpieTable))
	stash(map[string]string{codexTableWasKey: string(was)})
	mustSync(t, codex(home))
	disconnect(t, codex(home))
	if cfg := read(); strings.Contains(cfg, "Ada Lovelace") {
		t.Fatalf("back with the Disconnect:\n%s", cfg)
	}
	connected(t, codex(home))
	if cfg := read(); strings.Contains(cfg, "Ada Lovelace") || !strings.Contains(cfg, `name = "magpie"`) {
		t.Fatalf("back with the next connect:\n%s", cfg)
	}
}

// What can't be read is unknown: the config, the stash or the user's name.
// The file is left as it is and nothing is marked, so a later sync judges
// the name.
func TestCodexAutomaticNameUnknown(t *testing.T) {
	old := func(t *testing.T) (home string, read func() string, cfg string) {
		home, read = codexHome(t, "", "model = \"gpt-5.5\"\n")
		connected(t, codex(home))
		mustSync(t, codex(home))
		return home, read, oldNamed(t, codex(home).Path, autoName)
	}
	then := func(t *testing.T, home string, read func() string, cfg string) {
		t.Helper()
		systemNames(t, true, "Ada Lovelace")
		mustSync(t, codex(home))
		if got := read(); got != strings.Replace(cfg, autoName, `name = "magpie"`, 1) || judged() != 1 {
			t.Fatalf("not judged once it can be read (%d):\n%s", judged(), got)
		}
	}
	for name, names := range map[string][]string{"no user": nil, "a domain out of reach": {"ada"}} {
		t.Run(name, func(t *testing.T) {
			home, read, cfg := old(t)
			systemNames(t, false, names...)
			mustSync(t, codex(home))
			if read() != cfg || judged() != 0 {
				t.Fatalf("%d judged:\n%s", judged(), read())
			}
			// a Disconnect meanwhile leaves the table, not the name as
			// the user's
			codexThreads(t, filepath.Join(home, ".codex"), "openai")
			disconnect(t, codex(home))
			if stashLoad()["codex.name"] != "" || !strings.Contains(read(), autoName) || judged() != 0 {
				t.Fatalf("kept as %q, %d judged:\n%s", stashLoad()["codex.name"], judged(), read())
			}
			systemNames(t, true, "Ada Lovelace")
			mustSync(t, codex(home))
			if strings.Contains(read(), "Ada") || stashLoad()["codex.name"] != "" {
				t.Fatalf("kept as %q:\n%s", stashLoad()["codex.name"], read())
			}
		})
	}
	t.Run("the file", func(t *testing.T) {
		home, read, cfg := old(t)
		asked := systemNames(t, true, "Ada Lovelace")
		broken := cfg + "\n[half\n"
		if err := os.WriteFile(codex(home).Path, []byte(broken), 0o600); err != nil {
			t.Fatal(err)
		}
		if known, err := codexNameBack(place{}, codex(home).Path, "model_providers.magpie", false); known || err != nil {
			t.Fatal(known, err)
		}
		codex(home).Sync() // may say it can't be parsed
		if read() != broken || judged() != 0 || *asked != 0 {
			t.Fatalf("asked %d times, %d judged:\n%s", *asked, judged(), read())
		}
		if err := os.WriteFile(codex(home).Path, []byte(cfg), 0o600); err != nil {
			t.Fatal(err)
		}
		then(t, home, read, cfg)
	})
	t.Run("the stash", func(t *testing.T) {
		home, read, cfg := old(t)
		asked := systemNames(t, true, "Ada Lovelace")
		aside := stashPath() + ".aside"
		if err := os.Rename(stashPath(), aside); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(stashPath(), 0o700); err != nil {
			t.Fatal(err)
		}
		if known, err := codexNameBack(place{}, codex(home).Path, "model_providers.magpie", false); known || err != nil {
			t.Fatal(known, err)
		}
		codex(home).Sync() // may say the stash can't be written
		if read() != cfg || *asked != 0 {
			t.Fatalf("asked %d times:\n%s", *asked, read())
		}
		if err := os.Remove(stashPath()); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(aside, stashPath()); err != nil {
			t.Fatal(err)
		}
		then(t, home, read, cfg)
	})
}

// With no table of magpie's in the config there is nothing to judge: a
// sync neither asks for the user's name nor marks the config, and a
// provider of the user's own under the id stays as it is.
func TestCodexNothingToPutBack(t *testing.T) {
	for _, cfg := range []string{"", "model = \"gpt-5.5\"\n", "[model_providers.magpie]\n" + autoName + "\nbase_url = \"https://relay.example/v1\"\n"} {
		home, read := codexHome(t, chatGPTAuth, cfg)
		asked := systemNames(t, true, "Ada Lovelace")
		mustSync(t, codex(home))
		if read() != cfg || *asked != 0 || judged() != 0 {
			t.Fatalf("asked %d times, %d judged:\n%s\nwas:\n%s", *asked, judged(), read(), cfg)
		}
	}
}

// The names the old rule may have given, and whether they are known: a
// Windows domain's account reads as its login name while the domain is out
// of reach.
func TestUserNamesOf(t *testing.T) {
	for _, c := range []struct {
		full, login, goos string
		names             []string
		sure              bool
	}{
		{"Ada Lovelace", "ada", "darwin", []string{"Ada Lovelace"}, true},
		{"Ada Lovelace,,,", "ada", "linux", []string{"Ada Lovelace"}, true},
		{"", "ada", "linux", []string{"ada"}, true},
		{"Ada Lovelace", `DESK\ada`, "windows", []string{"Ada Lovelace"}, true},
		{"ada", `desk\ada`, "windows", []string{"ada"}, true},
		{"", `DESK\ada`, "windows", []string{"ada"}, true},
		{"Ada Lovelace", `CORP\ada`, "windows", []string{"Ada Lovelace", "ada"}, true},
		{"ada", `CORP\ada`, "windows", []string{"ada", "ada"}, false},
		{"AdaLovelace", `AzureAD\AdaLovelace`, "windows", []string{"AdaLovelace"}, true},
	} {
		if names, sure := userNamesOf(c.full, c.login, c.goos, "DESK"); !slices.Equal(names, c.names) || sure != c.sure {
			t.Errorf("userNamesOf(%q, %q, %s) = %q, %v, want %q, %v", c.full, c.login, c.goos, names, sure, c.names, c.sure)
		}
	}
}
