package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/provider"
)

// airHome is a sandbox home with Air's config folder and an OpenCode at a
// known place.
func airHome(t *testing.T, bin string) (home, dir string) {
	home, _ = codexHome(t, "", "")
	dir = airDir(home, filepath.Join(home, ".config"))
	airOpenCodeAt(t, home, bin)
	return home, dir
}

// airOpenCodeAt makes bin the OpenCode Air finds, in place of whatever
// this computer has on PATH or in its IDEs' folders: a test of every
// agent passed where OpenCode was installed and was red on CI where it
// wasn't (#8984).
func airOpenCodeAt(t *testing.T, home, bin string) {
	was, sys, ver := airOpenCode, openCodeSystemDir, runVersion
	airOpenCode = func(string) string { return bin }
	// OpenCode's system folder is this computer's, outside the sandbox
	openCodeSystemDir = func() string { return filepath.Join(home, "system", "opencode") }
	runVersion = func(string) string { return "" }
	t.Cleanup(func() { airOpenCode, openCodeSystemDir, runVersion = was, sys, ver })
}

// Air's model menu is the ACP agent's: magpie adds one, Magpie, to
// acp.json beside the user's own agents — OpenCode's ACP server on a config
// of magpie's that has magpie's provider alone — and taking it off takes
// out that entry and that file, the user's agents kept.
func TestAirAddsMagpieAgent(t *testing.T) {
	home, dir := airHome(t, "/opt/bin/opencode")
	acp := filepath.Join(dir, "acp.json")
	writeFile(t, acp, `{
    "agent_servers": {
        "Goose": {"command": "goose", "args": ["acp"], "env": {}}
    }
}
`)
	a := air(home, filepath.Join(home, ".config"))
	if !a.Detected() || a.Path != acp {
		t.Fatalf("detected %v, path %s", a.Detected(), a.Path)
	}
	if v := a.Field("model").Get(); v != "" {
		t.Fatalf("model before = %q", v)
	}
	opts := a.Field("model").Options(nil)
	want := ""
	for _, o := range opts {
		if o.Ref == "fake/m1" {
			want = o.Value
		}
	}
	if want != "magpie/fake/m1" {
		t.Fatalf("options: %+v", opts)
	}
	if err := a.Apply("model", want); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(dir, "magpie-opencode.json")
	for k, v := range map[string]string{
		"agent_servers.Goose.command":              "goose",
		"agent_servers.Magpie.command":             "/opt/bin/opencode",
		"agent_servers.Magpie.args.0":              "acp",
		"agent_servers.Magpie.env.OPENCODE_CONFIG": cfg,
	} {
		if got, _ := edit.GetJSON(acp, k); got != v {
			t.Fatalf("%s = %q, want %q\n%s", k, got, v, readFile(acp))
		}
	}
	for k, v := range map[string]string{
		"model":                           "magpie/fake/m1",
		"small_model":                     "magpie/fake/m1",
		"enabled_providers":               `["magpie"]`,
		"provider.magpie.options.baseURL": gatewayV1(),
		"provider.magpie.options.apiKey":  "magpie",
		"provider.magpie.npm":             "@ai-sdk/openai-compatible",
	} {
		if got, _ := edit.GetJSON(cfg, k); strings.Join(strings.Fields(got), "") != v {
			t.Fatalf("%s = %q, want %q\n%s", k, got, v, readFile(cfg))
		}
	}
	if _, ok := edit.GetJSON(cfg, `provider.magpie.models.fake/m1`); !ok {
		t.Fatalf("no fake/m1 in magpie's models: %s", readFile(cfg))
	}
	if v := a.Field("model").Get(); v != want {
		t.Fatalf("model = %q", v)
	}
	if d := a.Drift(); d != nil {
		t.Fatalf("drift: %+v", d)
	}
	if n := a.Notice(); !strings.Contains(n, "pick Magpie") {
		t.Fatalf("notice: %q", n)
	}
	// one of Air's own agents isn't set from here
	if err := a.Apply("model", "anthropic/claude-sonnet-5"); err == nil {
		t.Fatal("took a model that isn't magpie's")
	}
	if err := a.Apply("model", ""); err != nil {
		t.Fatal(err)
	}
	if _, ok := edit.GetJSON(acp, "agent_servers.Magpie"); ok {
		t.Fatalf("Magpie still in acp.json: %s", readFile(acp))
	}
	if v, _ := edit.GetJSON(acp, "agent_servers.Goose.command"); v != "goose" {
		t.Fatalf("the user's agent went: %s", readFile(acp))
	}
	if _, err := os.Stat(cfg); !os.IsNotExist(err) {
		t.Fatalf("magpie's OpenCode config left: %v", err)
	}
	if v := a.Field("model").Get(); v != "" {
		t.Fatalf("model after = %q", v)
	}
}

// With no acp.json yet (Air makes it on the first "Edit ACP JSON File"),
// magpie writes one; without OpenCode found it names it by its command and
// the notice says to install it.
func TestAirWithoutOpenCode(t *testing.T) {
	home, dir := airHome(t, "")
	os.MkdirAll(dir, 0o755)
	a := air(home, filepath.Join(home, ".config"))
	if err := a.Apply("model", "magpie/fake/m1"); err != nil {
		t.Fatal(err)
	}
	acp := filepath.Join(dir, "acp.json")
	if v, _ := edit.GetJSON(acp, "agent_servers.Magpie.command"); v != "opencode" {
		t.Fatalf("command = %q\n%s", v, readFile(acp))
	}
	if n := a.Notice(); !strings.Contains(n, "install OpenCode") {
		t.Fatalf("notice: %q", n)
	}
}

// A model picked while no OpenCode was found wrote the bare "opencode",
// which an IDE started from the Dock or Start has no PATH to find, and
// nothing wrote it again once OpenCode was installed (0xt7ink on X: Air
// listed no models). The row says to install it while there is none; once
// there is, the row says where it is and the next sync points the entry at
// it, as it does when the OpenCode it named is gone (an update, the IDE's
// registry agent removed). A command of another name is the user's.
func TestAirMendsAGoneOpenCode(t *testing.T) {
	home, dir := airHome(t, "")
	a := air(home, filepath.Join(home, ".config"))
	if err := a.Apply("model", "magpie/fake/m1"); err != nil {
		t.Fatal(err)
	}
	acp := filepath.Join(dir, "acp.json")
	cmd := func() string { v, _ := edit.GetJSON(acp, "agent_servers.Magpie.command"); return v }
	if cmd() != "opencode" {
		t.Fatalf("command = %q", cmd())
	}
	if d := a.Drift(); d == nil || d.Kind != "outside" || !strings.Contains(d.Detail, "install OpenCode") {
		t.Fatalf("drift with no OpenCode: %+v", d)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if cmd() != "opencode" {
		t.Fatalf("sync with no OpenCode wrote %q", cmd())
	}

	// OpenCode installed after the pick
	bin := filepath.Join(home, ".opencode", "bin", "opencode")
	writeFile(t, bin, "#!/bin/sh\n")
	airOpenCode = func(string) string { return bin }
	if d := a.Drift(); d == nil || d.Kind != "unwired" || !strings.Contains(d.Detail, bin) {
		t.Fatalf("drift with OpenCode found: %+v", d)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if cmd() != bin {
		t.Fatalf("sync left command %q, want %q\n%s", cmd(), bin, readFile(acp))
	}
	if v, _ := edit.GetJSON(acp, "agent_servers.Magpie.args.0"); v != "acp" {
		t.Fatalf("args: %s", readFile(acp))
	}
	if d := a.Drift(); d != nil {
		t.Fatalf("drift after sync: %+v", d)
	}

	// the IDE removed the OpenCode it named, another is found
	os.Remove(bin)
	moved := filepath.Join(home, "Library", "Caches", "JetBrains", "IntelliJIdea2026.3", "acp-agents", "opencode-v2", "2.4.4", "opencode")
	writeFile(t, moved, "#!/bin/sh\n")
	airOpenCode = func(string) string { return moved }
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if cmd() != moved {
		t.Fatalf("sync left a gone command %q, want %q", cmd(), moved)
	}

	// a command of the user's own stays, whatever is found
	if err := edit.SetJSON(acp, edit.KV{Path: "agent_servers.Magpie.command", Value: "bunx"}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if cmd() != "bunx" {
		t.Fatalf("sync wrote over the user's command: %q", cmd())
	}
}

// An OpenCode path the stat of which fails for another reason than not
// being there (a folder it can't read) is unknown, never gone: the user's
// command stays, whatever OpenCode is found elsewhere. One not there, or a
// folder, is gone.
func TestAirKeepsAnOpenCodeItCantStat(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a folder this user can't search")
	}
	home, dir := airHome(t, "")
	a := air(home, filepath.Join(home, ".config"))
	if err := a.Apply("model", "magpie/fake/m1"); err != nil {
		t.Fatal(err)
	}
	acp := filepath.Join(dir, "acp.json")
	cmd := func() string { v, _ := edit.GetJSON(acp, "agent_servers.Magpie.command"); return v }
	found := filepath.Join(home, ".opencode", "bin", "opencode")
	writeFile(t, found, "#!/bin/sh\n")
	airOpenCode = func(string) string { return found }
	locked := filepath.Join(home, "locked")
	mine := filepath.Join(locked, "bin", "opencode")
	writeFile(t, mine, "#!/bin/sh\n")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	if _, err := os.Stat(mine); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Skipf("stat through a 000 folder: %v", err)
	}
	if err := edit.SetJSON(acp, edit.KV{Path: "agent_servers.Magpie.command", Value: mine}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if cmd() != mine {
		t.Fatalf("an OpenCode that couldn't be read was written over with %q", cmd())
	}
	for _, gone := range []string{filepath.Join(home, "gone", "opencode"), filepath.Join(home, "opencode")} {
		os.MkdirAll(filepath.Join(home, "opencode"), 0o755)
		if err := edit.SetJSON(acp, edit.KV{Path: "agent_servers.Magpie.command", Value: gone}); err != nil {
			t.Fatal(err)
		}
		if err := a.Sync(); err != nil {
			t.Fatal(err)
		}
		if cmd() != found {
			t.Fatalf("a gone OpenCode %s left as %q", gone, cmd())
		}
	}
}

// OpenCode 2 reads the user's own config before the one Air's Magpie
// agent is started on, and an enabled_providers there without magpie
// denies magpie's provider: Air's session/new gets "No models are
// available" and Air lists none (0xt7ink on X; run with OpenCode 2.4.4).
// The row says which file and what to add, and the file stays as the user
// wrote it. A disabled_providers naming magpie does the same on any
// OpenCode; OpenCode 1 lets magpie's own list stand. A file magpie can't
// read or parse is said too, never taken as letting magpie in.
func TestAirSaysOpenCodeShutsMagpieOut(t *testing.T) {
	home, _ := airHome(t, "")
	bin := filepath.Join(home, ".opencode", "bin", "opencode")
	writeFile(t, bin, "#!/bin/sh\n")
	airOpenCode = func(string) string { return bin }
	one := filepath.Join(home, "old", "opencode")
	writeFile(t, one, "#!/bin/sh\n")
	runVersion = func(b string) string {
		if b == one {
			return "1.19.6"
		}
		return "2.4.4"
	}
	a := air(home, filepath.Join(home, ".config"))
	if err := a.Apply("model", "magpie/fake/m1"); err != nil {
		t.Fatal(err)
	}
	if d := a.Drift(); d != nil {
		t.Fatalf("drift with no config of the user's: %+v", d)
	}
	global := filepath.Join(home, ".config", "opencode", "opencode.json")
	system := filepath.Join(home, "system", "opencode", "opencode.jsonc")
	for _, c := range []struct {
		name, file, body, says string
	}{
		{"enabled without magpie", global, `{"enabled_providers": ["anthropic"]}`, `add "magpie" to enabled_providers`},
		{"enabled empty", global, `{"enabled_providers": []}`, `add "magpie" to enabled_providers`},
		{"enabled with magpie, JSONC", global, "// mine\n{\"enabled_providers\": [\"anthropic\", \"magpie\",],}", ""},
		{"no list", global, `{"model": "anthropic/claude"}`, ""},
		{"empty file", global, "", ""},
		{"disabled", global, `{"disabled_providers": ["magpie"]}`, `take "magpie" out of disabled_providers`},
		{"not parsed", global, `{"enabled_providers": [`, "couldn't read"},
		{"not a list of names", global, `{"enabled_providers": "anthropic"}`, "couldn't read"},
		{"system folder's", system, `{"enabled_providers": ["openai"]}`, `add "magpie" to enabled_providers`},
	} {
		os.Remove(global)
		os.Remove(system)
		writeFile(t, c.file, c.body)
		d := a.Drift()
		switch {
		case c.says == "" && d != nil:
			t.Errorf("%s: drift %+v", c.name, d)
		case c.says != "" && (d == nil || d.Kind != "outside" || !strings.Contains(d.Detail, c.says) || !strings.Contains(d.Detail, c.file)):
			t.Errorf("%s: drift %+v, want outside saying %q of %s", c.name, d, c.says, c.file)
		}
		if err := a.Sync(); err != nil {
			t.Fatal(err)
		}
		if got := readFile(c.file); got != c.body {
			t.Errorf("%s: the user's file was written: %q", c.name, got)
		}
	}
	os.Remove(global)
	os.Remove(system)

	// a file that can't be read is unknown, not fine
	if err := os.MkdirAll(global, 0o755); err != nil {
		t.Fatal(err)
	}
	if d := a.Drift(); d == nil || d.Kind != "outside" || !strings.Contains(d.Detail, "couldn't read") {
		t.Fatalf("unreadable config: drift %+v", d)
	}
	os.Remove(global)

	// OpenCode 1 keeps magpie's own list; a disabled magpie is still off
	if err := edit.SetJSON(a.Path, edit.KV{Path: "agent_servers.Magpie.command", Value: one}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, global, `{"enabled_providers": ["anthropic"]}`)
	if d := a.Drift(); d != nil {
		t.Fatalf("OpenCode 1 with its own list: drift %+v", d)
	}
	writeFile(t, global, `{"disabled_providers": ["magpie"]}`)
	if d := a.Drift(); d == nil || d.Kind != "outside" || !strings.Contains(d.Detail, "disabled_providers") {
		t.Fatalf("OpenCode 1, magpie disabled: drift %+v", d)
	}
}

// Magpie's entry taken out of acp.json by hand while its config still
// names one of magpie's models is wiring gone, which setting it again puts
// back; providers added later reach the config's model list, and Sync
// writes no config magpie never set up.
func TestAirCheckAndSync(t *testing.T) {
	home, dir := airHome(t, "/opt/bin/opencode")
	a := air(home, filepath.Join(home, ".config"))
	acp, cfg := filepath.Join(dir, "acp.json"), filepath.Join(dir, "magpie-opencode.json")
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cfg); !os.IsNotExist(err) {
		t.Fatal("Sync wrote a config magpie never set up")
	}
	if err := a.Apply("model", "magpie/fake/m1"); err != nil {
		t.Fatal(err)
	}
	if err := provider.Save(provider.Provider{ID: "fake2", Name: "Fake 2", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m2"}}); err != nil {
		t.Fatal(err)
	}
	if err := a.Sync(); err != nil {
		t.Fatal(err)
	}
	if _, ok := edit.GetJSON(cfg, `provider.magpie.models.fake2/m2`); !ok {
		t.Fatalf("a provider added later isn't listed: %s", readFile(cfg))
	}
	if err := edit.DelJSON(acp, "agent_servers.Magpie"); err != nil {
		t.Fatal(err)
	}
	if d := a.Drift(); d == nil || d.Kind != "unwired" || !strings.Contains(d.Detail, "agent_servers.Magpie") {
		t.Fatalf("drift: %+v", d)
	}
	if err := a.Reapply(); err != nil {
		t.Fatal(err)
	}
	if v, _ := edit.GetJSON(acp, "agent_servers.Magpie.env.OPENCODE_CONFIG"); v != cfg {
		t.Fatalf("not put back: %s", readFile(acp))
	}
	if d := a.Drift(); d != nil {
		t.Fatalf("drift after setting it again: %+v", d)
	}
}

// Sync and a model pick keep the user's provider fields, while magpie's
// endpoint, key and complete model list still follow the gateway.
func TestAirProviderWritesKeepCustomFields(t *testing.T) {
	for _, action := range []string{"sync", "pick"} {
		t.Run(action, func(t *testing.T) {
			home, dir := airHome(t, "/opt/bin/opencode")
			a := air(home, filepath.Join(home, ".config"))
			cfg := filepath.Join(dir, "magpie-opencode.json")
			if err := a.Apply("model", "magpie/fake/m1"); err != nil {
				t.Fatal(err)
			}
			writeFile(t, cfg, `{
  // the user's configuration
  "theme": "dark",
  "model": "magpie/fake/m1",
  "provider": {
    "mine": {"name": "mine"},
    "magpie": {
      "name": "old",
      "npm": "old",
      "options": {
        "baseURL": "http://127.0.0.1:1/v1",
        "apiKey": "old-key",
        "timeout": 12345,
        "headers": {"z": "last", "a": "first"}
      },
      "compat": {"sendSessionAffinityHeaders": true, "supportsLongCacheRetention": false},
      "marker": {"z": 9007199254740993, "a": null},
      "models": {"fake/m1": {"obsolete": true}, "removed/m0": {}}
    }
  }
}
`)
			kept := map[string]string{}
			for _, field := range []string{"compat", "marker", "options.timeout", "options.headers"} {
				kept[field], _ = edit.GetJSON(cfg, "provider.magpie."+field)
			}
			check := func() {
				t.Helper()
				for field, was := range kept {
					if v, ok := edit.GetJSON(cfg, "provider.magpie."+field); !ok || !sameOrder(v, json.RawMessage(was)) {
						t.Errorf("custom %s lost or changed: got %q, want %q", field, v, was)
					}
				}
				if !strings.Contains(readFile(cfg), "// the user's configuration") {
					t.Error("the user's comment was removed")
				}
				for k, want := range map[string]string{"theme": "dark", "provider.mine.name": "mine"} {
					if got, _ := edit.GetJSON(cfg, k); got != want {
						t.Errorf("%s = %q, want %q", k, got, want)
					}
				}
				want := magpieProviderJSONFor("opencode", "air").(map[string]any)
				for k, v := range want["options"].(map[string]any) {
					// a string as it is, any other value as its JSON
					if got, _ := edit.GetJSON(cfg, "provider.magpie.options."+k); got != fmt.Sprint(v) {
						t.Errorf("options.%s = %q, want %v", k, got, v)
					}
				}
				for _, k := range []string{"name", "npm", "models"} {
					got, _ := edit.GetJSON(cfg, "provider.magpie."+k)
					if k != "models" {
						b, _ := json.Marshal(got)
						got = string(b)
					}
					if !sameOrder(got, want[k]) {
						t.Errorf("managed %s is stale: %s", k, got)
					}
				}
			}
			if action == "sync" {
				if err := a.Sync(); err != nil {
					t.Fatal(err)
				}
			} else if err := a.Apply("model", "magpie/fake/m1"); err != nil {
				t.Fatal(err)
			}
			check()
			// The old catalog entry must go when the provider changes.
			if err := provider.Save(provider.Provider{ID: "fake", Name: "Fake", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"m2"}}); err != nil {
				t.Fatal(err)
			}
			if err := a.Sync(); err != nil {
				t.Fatal(err)
			}
			check()
			before := readFile(cfg)
			stamp := time.Unix(1000000000, 0)
			if err := os.Chtimes(cfg, stamp, stamp); err != nil {
				t.Fatal(err)
			}
			if err := a.Sync(); err != nil {
				t.Fatal(err)
			}
			stat, err := os.Stat(cfg)
			if err != nil {
				t.Fatal(err)
			}
			if readFile(cfg) != before || !stat.ModTime().Equal(stamp) {
				t.Error("unchanged provider was rewritten")
			}
		})
	}
}

// An OpenCode a JetBrains IDE or Zed installed from the ACP registry, in
// the editor's own folder and on no PATH, is the one Air starts (#2423,
// whiteS18: IDEA 2026.2's on macOS); the newest of several.
func TestAirFindsACPRegistryOpenCode(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	put := func(p string, age time.Duration) string {
		writeFile(t, p, "#!/bin/sh\n")
		when := time.Now().Add(-age)
		if err := os.Chtimes(p, when, when); err != nil {
			t.Fatal(err)
		}
		return p
	}
	for _, c := range []struct {
		goos, name  string
		older, want string
	}{
		{"darwin", "opencode",
			filepath.Join(home, "Library", "Application Support", "Zed", "external_agents", "registry", "opencode", "v_1.18.11_c8581a12e4e7afe7_fd7ca24743b4ae6b", "opencode"),
			filepath.Join(home, "Library", "Caches", "JetBrains", "IntelliJIdea2026.2", "acp-agents", "opencode", "1.19.0", "opencode")},
		{"linux", "opencode",
			filepath.Join(home, ".local", "share", "zed", "external_agents", "registry", "opencode", "v_1.18.11", "opencode"),
			filepath.Join(home, ".cache", "JetBrains", "IntelliJIdea2026.2", "acp-agents", "opencode", "1.19.0", "opencode")},
		{"windows", "opencode.exe",
			filepath.Join(home, "AppData", "Local", "JetBrains", "IntelliJIdea2026.2", "acp-agents", "opencode", "1.18.0", "opencode.exe"),
			filepath.Join(home, "AppData", "Local", "Zed", "external_agents", "registry", "opencode", "v_1.19.0", "opencode.exe")},
	} {
		if got := acpOpenCode(home, c.name, c.goos); got != "" {
			t.Fatalf("%s: none installed, got %q", c.goos, got)
		}
		put(c.older, time.Hour)
		put(c.want, time.Minute)
		if got := acpOpenCode(home, c.name, c.goos); got != c.want {
			t.Fatalf("%s: got %q, want %q", c.goos, got, c.want)
		}
	}
}

// The ACP registry lists OpenCode under a legacy id too, opencode-v2
// ("OpenCode (legacy ID)", the same archives), and an IDE that installed
// that one unpacked it into acp-agents/opencode-v2: Air's Magpie agent got
// a bare "opencode" on a computer with OpenCode only there (0xt7ink on X,
// Air listed no models).
func TestAirFindsACPRegistryOpenCodeUnderItsLegacyID(t *testing.T) {
	home := t.TempDir()
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	for _, c := range []struct{ goos, name, want string }{
		{"darwin", "opencode", filepath.Join(home, "Library", "Caches", "JetBrains", "IntelliJIdea2026.3", "acp-agents", "opencode-v2", "2.4.4", "opencode")},
		{"linux", "opencode", filepath.Join(home, ".cache", "JetBrains", "PyCharm2026.3", "acp-agents", "opencode-v2", "2.4.4", "opencode")},
		{"windows", "opencode.exe", filepath.Join(home, "AppData", "Local", "JetBrains", "GoLand2026.3", "acp-agents", "opencode-v2", "2.4.4", "opencode.exe")},
		{"darwin", "opencode", filepath.Join(home, "Library", "Application Support", "Zed", "external_agents", "registry", "opencode-v2", "v_2.4.4", "opencode")},
	} {
		writeFile(t, c.want, "#!/bin/sh\n")
		if got := acpOpenCode(home, c.name, c.goos); got != c.want {
			t.Fatalf("%s: got %q, want %q", c.goos, got, c.want)
		}
		os.RemoveAll(filepath.Dir(filepath.Dir(c.want)))
	}
}
