package agent

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// YUZZ on Discord, on several computers: the account name the Codex app
// shows for magpie's provider is set in Codex's settings, Advanced ›
// Account name, as well as by hand in config.toml. The field reads the
// table's name, a hand-written one included; setting it writes that one
// key; empty is this computer's user's name. Set before the table is
// there, it names the table the next connect writes. A name written by
// hand afterwards stays, and Disconnect leaves the field as it is.
func TestCodexAccountNameField(t *testing.T) {
	named := osUserName
	osUserName = func() string { return "Ada Lovelace" }
	t.Cleanup(func() { osUserName = named })

	home, read := codexHome(t, "", "model = \"gpt-5.5\"\n")
	cx := codex(home)
	f := cx.Field("account_name")
	if f == nil || !f.Own || !f.Quiet || f.CLI || f.Live || f.Setting == nil || f.Setting.Type != "text" || !f.Setting.Advanced {
		t.Fatalf("the field is %+v", f)
	}
	if s := f.Setting; s.DefaultText() != "Ada Lovelace" || s.Label != "Account name" || s.File != "config.toml" || s.Path != "model_providers.magpie.name" {
		t.Fatalf("its setting is %+v", s)
	}
	for _, lang := range []string{"zh", "zh-TW", "ja", "de", "ko"} {
		if f.Setting.Labels[lang] == "" {
			t.Errorf("no %s label", lang)
		}
	}
	if v := cx.Values()["account_name"]; v != "" {
		t.Fatalf("empty by default, read %q", v)
	}

	// set before Codex is connected: nothing written yet, the next
	// connect's table named so
	if err := cx.Apply("account_name", "  Studio Mac "); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); strings.Contains(cfg, "model_providers") {
		t.Fatalf("written before a connect:\n%s", cfg)
	}
	if v := codex(home).Values()["account_name"]; v != "Studio Mac" {
		t.Fatalf("kept for the connect, read %q", v)
	}
	cx = codex(home)
	if err := cx.Fields[0].Set("fake/m1"); err != nil {
		t.Fatal(err)
	}
	cfg := read()
	if !strings.Contains(cfg, "[model_providers.magpie]\nname = \"Studio Mac\"\n") {
		t.Fatalf("the connect didn't take the name:\n%s", cfg)
	}

	// written by hand: the field shows it, and a switch keeps it over the
	// field's earlier name
	cfgPath := filepath.Join(home, ".codex", "config.toml")
	if err := os.WriteFile(cfgPath, []byte(strings.Replace(cfg, `name = "Studio Mac"`, `name = "YUZZ 的电脑"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	cx = codex(home)
	if v := cx.Values()["account_name"]; v != "YUZZ 的电脑" {
		t.Fatalf("the hand-written name reads %q", v)
	}
	if err := cx.Fields[0].Set("fake/m2"); err != nil {
		t.Fatal(err)
	}
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); !strings.Contains(cfg, `name = "YUZZ 的电脑"`) || strings.Contains(cfg, "Studio Mac") {
		t.Fatalf("the hand-written name not kept:\n%s", cfg)
	}

	// set in the field: that one key, the rest of the file as it was
	before := read()
	if err := cx.Apply("account_name", "Laptop"); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); cfg != strings.Replace(before, `name = "YUZZ 的电脑"`, `name = "Laptop"`, 1) {
		t.Fatalf("more than the name changed:\n%s\nwas:\n%s", cfg, before)
	}
	if v := codex(home).Values()["account_name"]; v != "Laptop" {
		t.Fatalf("set, read %q", v)
	}
	if err := cx.Sync(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(), `name = "Laptop"`) {
		t.Fatalf("a sync undid the field:\n%s", read())
	}

	// not one line: refused, nothing written
	before = read()
	if err := cx.Apply("account_name", "a\nb"); err == nil {
		t.Fatal("took a newline")
	}
	if read() != before {
		t.Fatal("a refused name was written")
	}

	// empty: this computer's user's name, which the field reads as empty
	if err := cx.Apply("account_name", ""); err != nil {
		t.Fatal(err)
	}
	if cfg := read(); !strings.Contains(cfg, `name = "Ada Lovelace"`) || strings.Contains(cfg, "Laptop") {
		t.Fatalf("empty isn't the user's name:\n%s", cfg)
	}
	if v := codex(home).Values()["account_name"]; v != "" {
		t.Fatalf("the default reads %q", v)
	}

	// Disconnect takes magpie's table out (Dx25 on Discord) and keeps
	// the name; the field still sets it, for the next connect
	if err := cx.Apply("account_name", "Desk"); err != nil {
		t.Fatal(err)
	}
	if err := codex(home).Disconnect(); err != nil && !errors.As(err, new(*FollowsError)) {
		t.Fatal(err)
	}
	if strings.Contains(read(), "[model_providers.magpie]") {
		t.Fatalf("Disconnect left magpie's table:\n%s", read())
	}
	if v := codex(home).Values()["account_name"]; v != "Desk" {
		t.Fatalf("after Disconnect, read %q", v)
	}
	if err := codex(home).Apply("account_name", "Desk 2"); err != nil {
		t.Fatal(err)
	}
	if v := codex(home).Values()["account_name"]; v != "Desk 2" {
		t.Fatalf("not set while disconnected, read %q", v)
	}
	if err := codex(home).Connect(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(), `name = "Desk 2"`) {
		t.Fatalf("connected again without the name set while disconnected:\n%s", read())
	}

	// a field typed in offers no picks: the readers of every field's
	// options (the Agents page, the TUI, OwnModels) take it as none
	cx = codex(home)
	if opts := cx.Picks(*cx.Field("account_name"), cx.Values()); opts != nil {
		t.Fatalf("picks %v", opts)
	}
	cx.OwnModels(cx.Values())
}

// The profile-only wiring's table (magpie.config.toml) takes the field's
// name too, and gets it back after a Disconnect deleted that file.
func TestCodexAccountNameFieldProfile(t *testing.T) {
	named := osUserName
	osUserName = func() string { return "Ada Lovelace" }
	t.Cleanup(func() { osUserName = named })

	home, _ := codexHome(t, "", "model = \"gpt-5.5\"\n")
	if err := codex(home).Field("scope").Set("profile"); err != nil {
		t.Fatal(err)
	}
	cx := codex(home)
	if f := cx.Field("account_name"); f == nil || f.Setting.File != codexProfileFile {
		t.Fatalf("the profile's field is %+v", f)
	}
	if err := cx.Apply("account_name", "Studio Mac"); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		cx = codex(home)
		if err := cx.Apply("model", "fake/m1"); err != nil {
			t.Fatal(err)
		}
		if prof, _ := os.ReadFile(cx.Path); !strings.Contains(string(prof), `name = "Studio Mac"`) {
			t.Fatalf("connect %d: profile table not named so:\n%s", i, prof)
		}
		if v := codex(home).Values()["account_name"]; v != "Studio Mac" {
			t.Fatalf("connect %d: read %q", i, v)
		}
		if err := codex(home).Disconnect(); err != nil && !errors.As(err, new(*FollowsError)) {
			t.Fatal(err)
		}
		if _, err := os.Stat(cx.Path); !os.IsNotExist(err) {
			t.Fatalf("Disconnect left %s", cx.Path)
		}
	}
	if cfg, _ := os.ReadFile(filepath.Join(home, ".codex", "config.toml")); strings.Contains(string(cfg), "model_providers") {
		t.Fatalf("config.toml was written:\n%s", cfg)
	}
}
