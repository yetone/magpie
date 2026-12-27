package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The Codex app shows the name of magpie's [model_providers.magpie] as the
// account when no ChatGPT account is signed in. It is "magpie", never a
// name this computer has for its user (taiyanghere and Lovislexus on X).
// A name the user gave the table was written back to "magpie" on the next
// switch (YUZZ on Discord): it is kept through every write (a switch, a
// sync, the profile-only wiring), and the provider's id stays "magpie".
func TestCodexProviderNamedMagpie(t *testing.T) {
	asked := systemNames(t, true, "Ada Lovelace")

	home, read := codexHome(t, "", "model = \"gpt-5.5\"\n\n[model_providers.magpie]\nname = \"magpie\"\nbase_url = \"http://127.0.0.1:1/v1\"\nwire_api = \"responses\"\n")
	cx := codex(home)
	if err := cx.Fields[0].Set("fake/m1"); err != nil {
		t.Fatal(err)
	}
	cfg := read()
	if !strings.Contains(cfg, "[model_providers.magpie]\nname = \"magpie\"\n") || !strings.Contains(cfg, `model_provider = "magpie"`) {
		t.Fatalf("not named magpie:\n%s", cfg)
	}
	if c := cx.Check(); c != "" {
		t.Fatal(c)
	}

	// the user's own name for it, through a switch and a sync
	if err := os.WriteFile(filepath.Join(home, ".codex", "config.toml"), []byte(strings.Replace(cfg, `name = "magpie"`, `name = "YUZZ 的电脑"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	cx = codex(home)
	if err := cx.Fields[0].Set("fake/m2"); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); !strings.Contains(cfg, `name = "YUZZ 的电脑"`) || strings.Contains(cfg, `name = "magpie"`) || !strings.Contains(cfg, `model = "fake/m2"`) {
		t.Fatalf("a switch: the user's name not kept:\n%s", cfg)
	}
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); !strings.Contains(cfg, `name = "YUZZ 的电脑"`) || strings.Contains(cfg, `name = "magpie"`) {
		t.Fatalf("a sync: the user's name not kept:\n%s", cfg)
	}
	if c := cx.Check(); c != "" {
		t.Fatal(c)
	}
	if d := cx.Drift(); d != nil {
		t.Fatalf("drift %+v", d)
	}

	// the profile-only wiring names its table the same way
	home, _ = codexHome(t, "", "model = \"gpt-5.5\"\n")
	cx = codex(home)
	if err := cx.Field("scope").Set("profile"); err != nil {
		t.Fatal(err)
	}
	cx = codex(home)
	if err := cx.Apply("model", "fake/m1"); err != nil {
		t.Fatal(err)
	}
	prof, _ := os.ReadFile(cx.Path)
	if !strings.Contains(string(prof), `name = "magpie"`) {
		t.Fatalf("profile table not named magpie:\n%s", prof)
	}
	if err := os.WriteFile(cx.Path, []byte(strings.Replace(string(prof), `name = "magpie"`, `name = "mine"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := cx.Apply("model", "fake/m2"); err != nil {
		t.Fatal(err)
	}
	if prof, _ := os.ReadFile(cx.Path); !strings.Contains(string(prof), `name = "mine"`) {
		t.Fatalf("profile: the user's name not kept:\n%s", prof)
	}
	if *asked != 0 {
		t.Fatalf("this computer's user's name was asked for %d times", *asked)
	}
}

func TestUserNameOf(t *testing.T) {
	for _, c := range []struct{ full, login, goos, want string }{
		{"Ada Lovelace", "ada", "darwin", "Ada Lovelace"},
		{"Ada Lovelace,,,", "ada", "linux", "Ada Lovelace"},
		{",,,", "ada", "linux", "ada"},
		{"", "ada", "linux", "ada"},
		{"", `WORKGROUP\ada`, "windows", "ada"},
		{"Ada, Countess", `WORKGROUP\ada`, "windows", "Ada, Countess"},
		{" ", "", "darwin", "magpie"},
	} {
		if got := userNameOf(c.full, c.login, c.goos); got != c.want {
			t.Errorf("userNameOf(%q, %q, %s) = %q, want %q", c.full, c.login, c.goos, got, c.want)
		}
	}
}
