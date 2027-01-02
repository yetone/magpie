package agent

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/filelock"
)

// codexProfileOf writes <name>.config.toml in a Codex folder.
func codexProfileOf(t *testing.T, dir, name, text string) string {
	t.Helper()
	p := filepath.Join(dir, name+".config.toml")
	if err := edit.WriteAtomic(p, []byte(text)); err != nil {
		t.Fatal(err)
	}
	return p
}

const (
	onRelay  = "[model_providers.custom]\nname = \"custom\"\nbase_url = \"https://relay.example/v1\"\nwire_api = \"responses\"\n"
	onMagpie = "model_provider = \"magpie\"\nmodel = \"fake/m1\"\n\n[model_providers.magpie]\nname = \"magpie\"\nbase_url = \"http://127.0.0.1:3425/v1\"\nwire_api = \"responses\"\n"
)

// #12190 (noho): config.toml on ChatGPT, and `codex -p mg` on magpie from
// mg.config.toml. magpie saw no profile in config.toml, moved the
// profile's threads to openai at each Sync, and the next resume sent what
// was said on a magpie model to ChatGPT. They stay while a profile file
// names magpie, and while one can't be read.
func TestCodexProfileFileKeepsItsThreads(t *testing.T) {
	const id = "019a0000-0000-7000-8000-0000000000f1"
	for name, text := range map[string]string{
		"own table":     onMagpie,
		"no table":      "model_provider = \"magpie\"\n",
		"table alone":   strings.TrimPrefix(onMagpie, "model_provider = \"magpie\"\n"),
		"broken":        "model_provider = \n",
		"being written": "",
	} {
		t.Run(name, func(t *testing.T) {
			home, _ := codexHome(t, chatGPTAuth, "model = \"gpt-5.4\"\n")
			dir := filepath.Join(home, ".codex")
			path := codexThreadOn(t, dir, id, "magpie")
			stash(map[string]string{"codex" + disconnectedKey: "1"}) // magpie had connected it
			file := codexProfileOf(t, dir, "mg", text)
			if err := codex(home).Sync(); err != nil {
				t.Fatal(err)
			}
			if p := codexRowOn(t, dir, id); p != "magpie" {
				t.Fatalf("a profile file's thread moved to %q", p)
			}
			if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"model_provider":"magpie"`) {
				t.Fatalf("rollout:\n%s", b)
			}
			// none of its files is a profile of Codex's any more
			if err := os.Rename(file, filepath.Join(dir, "mg.old.config.toml")); err != nil {
				t.Fatal(err)
			}
			if err := codex(home).Sync(); err != nil {
				t.Fatal(err)
			}
			if p := codexRowOn(t, dir, id); p != "openai" {
				t.Fatalf("with no profile on magpie its thread is on %q, want openai", p)
			}
		})
	}
	// a launcher that gives Codex the provider on its command line
	t.Run("never connected", func(t *testing.T) {
		home, _ := codexHome(t, chatGPTAuth, "model = \"gpt-5.4\"\n")
		dir := filepath.Join(home, ".codex")
		codexThreadOn(t, dir, id, "magpie")
		if err := codex(home).Sync(); err != nil {
			t.Fatal(err)
		}
		if p := codexRowOn(t, dir, id); p != "magpie" {
			t.Fatalf("a thread magpie never had a part in moved to %q", p)
		}
	})
	// empty for good, not just being written: it names nothing
	t.Run("empty", func(t *testing.T) {
		home, _ := codexHome(t, chatGPTAuth, "model = \"gpt-5.4\"\n")
		dir := filepath.Join(home, ".codex")
		codexThreadOn(t, dir, id, "magpie")
		stash(map[string]string{"codex" + disconnectedKey: "1"})
		file, old := codexProfileOf(t, dir, "mg", ""), time.Now().Add(-time.Hour)
		if err := os.Chtimes(file, old, old); err != nil {
			t.Fatal(err)
		}
		if err := codex(home).Sync(); err != nil {
			t.Fatal(err)
		}
		if p := codexRowOn(t, dir, id); p != "openai" {
			t.Fatalf("an empty profile file keeps a thread on %q", p)
		}
	})
	t.Run("disconnect", func(t *testing.T) {
		home, _ := codexHome(t, "", "model = \"gpt-5.4\"\n")
		dir := filepath.Join(home, ".codex")
		cx := codex(home)
		if err := cx.Fields[0].Set("fake/m1"); err != nil {
			t.Fatal(err)
		}
		codexThreadOn(t, dir, id, "magpie")
		codexProfileOf(t, dir, "mg", onMagpie)
		if err := cx.Unwire(); err != nil {
			t.Fatal(err)
		}
		if p := codexRowOn(t, dir, id); p != "magpie" {
			t.Fatalf("a profile file's thread moved to %q at the Disconnect", p)
		}
	})
	// the chat the Codex app has open, as its app-server is ended
	t.Run("open", func(t *testing.T) {
		home, _ := codexHome(t, chatGPTAuth, "model = \"gpt-5.4\"\n")
		dir := filepath.Join(home, ".codex")
		codexThreadOn(t, dir, id, "magpie")
		locks := filepath.Join(dir, "thread-writer-locks")
		os.MkdirAll(locks, 0o755)
		lf, err := os.OpenFile(filepath.Join(locks, id+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer lf.Close()
		if got, err := filelock.TryLock(lf); !got {
			t.Fatal("lock:", err)
		}
		defer filelock.Unlock(lf)
		file := codexProfileOf(t, dir, "mg", onMagpie)
		codexRetagOpenThreads(dir)
		if p := codexRowOn(t, dir, id); p != "magpie" {
			t.Fatalf("a profile file's open thread moved to %q", p)
		}
		os.Remove(file)
		codexRetagOpenThreads(dir)
		if p := codexRowOn(t, dir, id); p != "openai" {
			t.Fatalf("with no profile on magpie the open thread is on %q, want openai", p)
		}
	})
}

// The threads a magpie before #12190 moved to openai come back to magpie
// once, known by their model. One on a model of OpenAI's stays, and so
// does one the user moves to openai afterwards.
func TestCodexProfileFileGetsItsThreadsBack(t *testing.T) {
	const (
		mine  = "019a0000-0000-7000-8000-0000000000f2"
		gpt   = "019a0000-0000-7000-8000-0000000000f3"
		later = "019a0000-0000-7000-8000-0000000000f4"
	)
	setup := func(t *testing.T, cfg string) (string, string) {
		home, _ := codexHome(t, chatGPTAuth, cfg)
		dir := filepath.Join(home, ".codex")
		codexThreadOn(t, dir, mine, "openai")
		codexThreadOn(t, dir, gpt, "openai")
		db, err := sql.Open("sqlite", filepath.Join(dir, "state_5.sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err := db.Exec(`UPDATE threads SET model = 'gpt-5.4' WHERE id = ?`, gpt); err != nil {
			t.Fatal(err)
		}
		return home, dir
	}
	check := func(t *testing.T, home, dir string, want map[string]string) {
		t.Helper()
		if err := codex(home).Sync(); err != nil {
			t.Fatal(err)
		}
		for id, p := range want {
			if got := codexRowOn(t, dir, id); got != p {
				t.Errorf("thread %s on %q, want %q", id, got, p)
			}
		}
	}
	t.Run("a profile on magpie", func(t *testing.T) {
		home, dir := setup(t, "model = \"gpt-5.4\"\n")
		check(t, home, dir, map[string]string{mine: "openai", gpt: "openai"}) // no profile file yet
		codexProfileOf(t, dir, "mg", onMagpie)
		check(t, home, dir, map[string]string{mine: "magpie", gpt: "openai"})
		codexThreadOn(t, dir, later, "openai")
		check(t, home, dir, map[string]string{mine: "magpie", gpt: "openai", later: "openai"})
	})
	// openai is a relay there, whose models have a / too
	t.Run("openai_base_url", func(t *testing.T) {
		home, dir := setup(t, "model = \"gpt-5.4\"\nopenai_base_url = \"https://relay.example/v1\"\n")
		codexProfileOf(t, dir, "mg", onMagpie)
		check(t, home, dir, map[string]string{mine: "openai", gpt: "openai"})
	})
	// started beside the sign-in, or brought back by a Disconnect: on
	// openai by right
	for name, auth := range map[string]string{"signed in": chatGPTAuth, "signed out": ""} {
		t.Run("connected before, "+name, func(t *testing.T) {
			home, _ := codexHome(t, auth, "model = \"gpt-5.4\"\n")
			dir := filepath.Join(home, ".codex")
			cx := codex(home)
			if err := cx.Fields[0].Set("fake/m1"); err != nil {
				t.Fatal(err)
			}
			if err := cx.Unwire(); err != nil {
				t.Fatal(err)
			}
			codexThreadOn(t, dir, mine, "openai")
			codexProfileOf(t, dir, "mg", onMagpie)
			check(t, home, dir, map[string]string{mine: "openai"})
		})
	}
	t.Run("a profile of another provider", func(t *testing.T) {
		home, dir := setup(t, "model = \"gpt-5.4\"\n")
		codexProfileOf(t, dir, "mg", "model_provider = \"custom\"\n\n"+onRelay)
		check(t, home, dir, map[string]string{mine: "openai", gpt: "openai"})
	})
}

// Every other move of threads leaves a profile file's provider alone, as
// it does one a [profiles.<name>] of config.toml names.
func TestCodexProfileFileProvidersAreTheUsers(t *testing.T) {
	const id = "019a0000-0000-7000-8000-0000000000f5"
	official := "[model_providers.cc-switch-official]\nname = \"OpenAI\"\nrequires_openai_auth = true\nwire_api = \"responses\"\n"
	for name, c := range map[string]struct {
		auth, cfg, on string // the thread's provider
		stash         map[string]string
		set           bool // Codex put on a magpie model
		profile       string
	}{
		"onto magpie": {cfg: "model = \"m\"\nmodel_provider = \"custom\"\n\n" + onRelay, on: "custom", set: true, profile: "model_provider = \"custom\"\n"},
		"CC Switch's official route": {auth: chatGPTAuth, cfg: "model = \"gpt-5.4\"\n\n" + official, on: "cc-switch-official", set: true,
			profile: "model_provider = \"cc-switch-official\"\n"},
		"beside the sign-in": {auth: chatGPTAuth, cfg: "model = \"fake/m1\"\nopenai_base_url = \"BASE\"\n\n" + onRelay, on: "custom",
			stash: map[string]string{"codex.provider": "custom", "codex.model": "gpt-5.5", "codex.beside": "1"}, profile: "model_provider = \"custom\"\n"},
		"lent to the user's provider": {auth: chatGPTAuth, cfg: "model_provider = \"custom\"\n\n" + onRelay, on: "openai", profile: "model_provider = \"openai\"\n"},
	} {
		for _, file := range []bool{false, true} {
			home, _ := codexHome(t, c.auth, "")
			dir := filepath.Join(home, ".codex")
			cfg := strings.ReplaceAll(c.cfg, "BASE", here(home).codexURL())
			if err := edit.WriteAtomic(filepath.Join(dir, "config.toml"), []byte(cfg)); err != nil {
				t.Fatal(err)
			}
			if c.stash != nil {
				stash(c.stash)
			}
			codexThreadOn(t, dir, id, c.on)
			if file {
				codexProfileOf(t, dir, "mine", c.profile)
			}
			cx := codex(home)
			if c.set {
				if err := cx.Fields[0].Set("fake/m1"); err != nil {
					t.Fatal(err)
				}
			}
			if err := cx.Sync(); err != nil {
				t.Fatal(err)
			}
			if p := codexRowOn(t, dir, id); (p == c.on) != file {
				t.Errorf("%s, a profile file %v: thread on %q, started on %q", name, file, p, c.on)
			}
		}
	}
}

// config.toml's tables, with a profile file beside it: one it names isn't
// pointed at magpie, magpie writes none for a provider the file has a
// table of its own for (Codex lays the two over each other, so magpie's
// key went to the relay), one written there before goes, and magpie's own
// stays while the file needs it.
func TestCodexProfileFileTables(t *testing.T) {
	table := func(t *testing.T, dir, id string) map[string]string {
		t.Helper()
		tb, err := edit.GetTOMLTable(filepath.Join(dir, "config.toml"), "model_providers."+id)
		if err != nil {
			t.Fatal(err)
		}
		return tb
	}
	own := "model_provider = \"custom\"\n\n" + onRelay
	t.Run("the user's", func(t *testing.T) {
		mirror := "[model_providers.cc-switch-3]\nname = \"OpenAI\"\nrequires_openai_auth = true\nwire_api = \"responses\"\n"
		home, read := codexHome(t, chatGPTAuth, "model = \"gpt-5.4\"\n\n"+onRelay+"\n"+mirror)
		dir := filepath.Join(home, ".codex")
		codexThreads(t, dir, "custom")
		codexProfileOf(t, dir, "mine", "model_provider = \"custom\"\n")
		codexProfileOf(t, dir, "cc", "model_provider = \"cc-switch-3\"\n")
		if err := codex(home).Fields[0].Set("fake/m1"); err != nil {
			t.Fatal(err)
		}
		if u := table(t, dir, "custom")["base_url"]; u != "https://relay.example/v1" {
			t.Fatalf("a profile file's table on %q:\n%s", u, read())
		}
		if u := table(t, dir, "cc-switch-3")["base_url"]; u != "" {
			t.Fatalf("a profile file's mirror on %q:\n%s", u, read())
		}
	})
	t.Run("none written", func(t *testing.T) {
		home, read := codexHome(t, chatGPTAuth, "model = \"gpt-5.4\"\n")
		dir := filepath.Join(home, ".codex")
		codexThreads(t, dir, "custom")
		cx := codex(home)
		if err := cx.Fields[0].Set("fake/m1"); err != nil {
			t.Fatal(err)
		}
		if u := table(t, dir, "custom")["base_url"]; u != here(home).v1() {
			t.Fatalf("no table for the thread's provider (%q):\n%s", u, read())
		}
		// a profile file with none of its own runs on it, thread or not
		os.Remove(filepath.Join(dir, "state_5.sqlite"))
		codexThreads(t, dir, "openai")
		codexProfileOf(t, dir, "mine", "model_provider = \"custom\"\n")
		if err := cx.Sync(); err != nil {
			t.Fatal(err)
		}
		if table(t, dir, "custom") == nil {
			t.Fatalf("the table a profile file runs on went:\n%s", read())
		}
		codexProfileOf(t, dir, "mine", own)
		if err := cx.Sync(); err != nil {
			t.Fatal(err)
		}
		if tb := table(t, dir, "custom"); tb != nil {
			t.Fatalf("magpie's table stays under the profile file's:\n%s", read())
		}
	})
	t.Run("magpie's own", func(t *testing.T) {
		home, read := codexHome(t, chatGPTAuth, "model = \"gpt-5.5\"\n\n"+dx25MagpieTable)
		dir := filepath.Join(home, ".codex")
		stash(map[string]string{"codex" + disconnectedKey: "1"})
		file := codexProfileOf(t, dir, "mg", "model_provider = \"magpie\"\n")
		if err := codex(home).Sync(); err != nil {
			t.Fatal(err)
		}
		if table(t, dir, "magpie") == nil {
			t.Fatalf("the table a profile file needs went:\n%s", read())
		}
		if err := edit.WriteAtomic(file, []byte(onMagpie)); err != nil {
			t.Fatal(err)
		}
		if err := codex(home).Sync(); err != nil {
			t.Fatal(err)
		}
		if table(t, dir, "magpie") != nil {
			t.Fatalf("magpie's table stays with nothing on it:\n%s", read())
		}
	})
}
