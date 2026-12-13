package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// YUZZ on Discord: the Codex app showed the account of a Codex on magpie
// as "magpie", the name of magpie's [model_providers.magpie], which it
// shows in its profile menu when no ChatGPT account is signed in; and a
// name YUZZ gave the table in config.toml was written back to "magpie" on
// the next switch. The table is named for this computer's user, a name
// the user gave it is kept through every write (a switch, a sync, the
// profile-only wiring), and the provider's id stays "magpie".
func TestCodexProviderNamedForTheUser(t *testing.T) {
	named := osUserName
	osUserName = func() string { return "Ada Lovelace" }
	t.Cleanup(func() { osUserName = named })

	// an old wiring's "magpie" gives way to the user's name
	home, read := codexHome(t, "", "model = \"gpt-5.5\"\n\n[model_providers.magpie]\nname = \"magpie\"\nbase_url = \"http://127.0.0.1:1/v1\"\nwire_api = \"responses\"\n")
	cx := codex(home)
	if err := cx.Fields[0].Set("fake/m1"); err != nil {
		t.Fatal(err)
	}
	cfg := read()
	if !strings.Contains(cfg, "[model_providers.magpie]\nname = \"Ada Lovelace\"\n") || !strings.Contains(cfg, `model_provider = "magpie"`) {
		t.Fatalf("not named for the user:\n%s", cfg)
	}
	if c := cx.Check(); c != "" {
		t.Fatal(c)
	}

	// the user's own name for it, through a switch and a sync
	if err := os.WriteFile(filepath.Join(home, ".codex", "config.toml"), []byte(strings.Replace(cfg, `name = "Ada Lovelace"`, `name = "YUZZ 的电脑"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	cx = codex(home)
	if err := cx.Fields[0].Set("fake/m2"); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); !strings.Contains(cfg, `name = "YUZZ 的电脑"`) || strings.Contains(cfg, "Ada Lovelace") || !strings.Contains(cfg, `model = "fake/m2"`) {
		t.Fatalf("a switch: the user's name not kept:\n%s", cfg)
	}
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); !strings.Contains(cfg, `name = "YUZZ 的电脑"`) || strings.Contains(cfg, "Ada Lovelace") {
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
	if !strings.Contains(string(prof), `name = "Ada Lovelace"`) {
		t.Fatalf("profile table not named for the user:\n%s", prof)
	}
	if err := os.WriteFile(cx.Path, []byte(strings.Replace(string(prof), `name = "Ada Lovelace"`, `name = "mine"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := cx.Apply("model", "fake/m2"); err != nil {
		t.Fatal(err)
	}
	if prof, _ := os.ReadFile(cx.Path); !strings.Contains(string(prof), `name = "mine"`) {
		t.Fatalf("profile: the user's name not kept:\n%s", prof)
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
