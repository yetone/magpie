package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/proc"
	"github.com/yetone/magpie/internal/provider"
	"gopkg.in/yaml.v3"
)

// Which of several omps magpie's models.yml is written for: they all read
// it, an old one turns the whole file away over a max (#11351, TomXPRIME).
func TestOmpDecides(t *testing.T) {
	tern := ompFound{"tern", "19.8.14"}
	old := ompFound{"old", "16.3.5"}
	mid := ompFound{"mid", "17.0.0"}
	mute := ompFound{"mute", ""}
	for _, c := range []struct {
		name string
		all  []ompFound
		ran  string
		path *ompFound // the login PATH's first; nil none
		want ompFound
	}{
		{"none installed, none run", nil, "", nil, ompFound{}},
		{"none found, one run", nil, "19.8.14", nil, ompFound{"", "19.8.14"}},
		{"one, whatever was run", []ompFound{old}, "19.8.14", &old, old},
		{"one that says nothing", []ompFound{mute}, "", &mute, mute},
		{"one that says nothing, one run", []ompFound{mute}, "18.0.0", &mute, ompFound{"mute", "18.0.0"}},

		// the marker's, and the one a terminal runs: the older
		{"Tern's run and on PATH", []ompFound{old, tern}, "19.8.14", &tern, tern},
		{"Tern's run, no omp on PATH", []ompFound{old, tern}, "19.8.14", nil, tern},
		{"Tern's run, the old on PATH", []ompFound{old, tern}, "19.8.14", &old, old},
		{"the old run and on PATH", []ompFound{old, tern}, "16.3.5", &old, old},
		{"the old run, Tern's on PATH", []ompFound{old, tern}, "16.3.5", &tern, old},
		{"Tern's updated, not opened since", []ompFound{old, tern}, "19.8.2", &tern, tern},
		{"opened by one between, gone since", []ompFound{tern, old, mid}, "16.9.0", &tern, mid},
		{"opened by a newer one, gone since", []ompFound{old, tern}, "20.0.0", nil, tern},

		// none opened: the one a terminal runs, else the oldest
		{"not run, Tern's on PATH", []ompFound{old, tern}, "", &tern, tern},
		{"not run, the old on PATH", []ompFound{tern, old}, "", &old, old},
		{"not run, none on PATH", []ompFound{tern, old}, "", nil, old},

		// one that says no version counts only when a terminal runs it
		{"mute on PATH", []ompFound{mute, tern}, "19.8.14", &mute, mute},
		{"mute off PATH", []ompFound{tern, mute}, "19.8.14", &tern, tern},
		{"mute off PATH, none on it", []ompFound{mute, tern}, "", nil, tern},
	} {
		got := ompDecides(c.all, c.ran, func() (ompFound, bool) {
			if c.path == nil {
				return ompFound{}, false
			}
			return *c.path, true
		})
		if got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
	// one omp, or several of one version, is no reason to start the shell
	for _, all := range [][]ompFound{nil, {tern}, {tern, {"tern too", "19.8.14"}}, {mute}} {
		ompDecides(all, "", func() (ompFound, bool) { t.Errorf("%v: the login PATH was asked", all); return ompFound{}, false })
	}
}

// ompHome is a home with an npm-installed omp at old in a folder on
// magpie's PATH, and the login PATH a test sets.
func ompHome(t *testing.T, old string) (home, mine string) {
	t.Helper()
	home = t.TempDir()
	for k, v := range map[string]string{
		"HOME": home, "XDG_CONFIG_HOME": filepath.Join(home, ".config"), "XDG_CACHE_HOME": filepath.Join(home, ".cache"),
		"XDG_DATA_HOME": "", "XDG_STATE_HOME": "", "USERPROFILE": home,
		"APPDATA": filepath.Join(home, "AppData", "Roaming"), "LOCALAPPDATA": filepath.Join(home, "AppData", "Local"),
	} {
		t.Setenv(k, v)
	}
	return home, ompOwnAt(t, home, old)
}

// ompOwnAt installs omp at v under home as npm does, in the one folder of
// magpie's PATH: a link into its package, or on Windows an omp.cmd beside it.
func ompOwnAt(t *testing.T, home, v string) (mine string) {
	t.Helper()
	const pkg = "node_modules/@oh-my-pi/pi-coding-agent"
	bin := filepath.Join(home, "bin")
	if runtime.GOOS == "windows" {
		bin = filepath.Join(home, "AppData", "Roaming", "npm")
	}
	t.Setenv("PATH", bin)
	t.Setenv("TERN_CONFIG_DIR", "")
	at := filepath.Join(home, "npm")
	if runtime.GOOS == "windows" {
		at = bin
	}
	writeAll(t, map[string]string{
		filepath.Join(at, pkg, "package.json"): `{"name":"@oh-my-pi/pi-coding-agent","version":"` + v + `"}`,
		filepath.Join(at, pkg, "dist/cli.js"):  "#!/usr/bin/env bun\n",
	})
	if runtime.GOOS == "windows" {
		mine = filepath.Join(bin, "omp.cmd")
		writeAll(t, map[string]string{mine: "@ECHO off\r\nSET dp0=%~dp0\r\n\"%dp0%\\node_modules\\@oh-my-pi\\pi-coding-agent\\dist\\cli.js\" %*\r\n"})
	} else {
		mine = filepath.Join(bin, "omp")
		linkTo(t, filepath.Join(at, pkg, "dist/cli.js"), mine)
	}
	proc.Forget()
	t.Cleanup(proc.Forget)
	return mine
}

func writeAll(t *testing.T, files map[string]string) {
	t.Helper()
	for path, text := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func linkTo(t *testing.T, to, at string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	// installed over an older one, as npm does
	if err := os.Remove(at); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if err := os.Symlink(to, at); err != nil {
		t.Fatal(err)
	}
}

// ternOmpAt lays Tern's omp folder out under home on this system, v in use:
// bin/omp is a link to its build, or on Windows a copy, whose version
// state.json says.
func ternOmpAt(t *testing.T, home, v string) (bin string) {
	t.Helper()
	root := filepath.Join(home, ".local/share/tern/omp")
	switch runtime.GOOS {
	case "darwin":
		root = filepath.Join(home, "Library/Application Support/Tern/omp")
	case "windows":
		root = filepath.Join(home, "AppData", "Local", "Tern", "omp")
	}
	files := map[string]string{
		filepath.Join(root, "manager.json"): `{"manager":"tern","name":"Tern"}`,
		filepath.Join(root, "state.json"):   `{"managed":true,"installed":{"version":"` + v + `"},"path_entry":true}`,
	}
	const build = "#!/bin/sh\nexit 3\n"
	if runtime.GOOS == "windows" {
		bin = filepath.Join(root, "bin", "omp.exe")
		files[filepath.Join(root, "versions", v+".exe")] = build
		files[bin] = build
		writeAll(t, files)
	} else {
		bin = filepath.Join(root, "bin/omp")
		files[filepath.Join(root, "versions", v)] = build
		writeAll(t, files)
		linkTo(t, filepath.Join("..", "versions", v), bin)
	}
	proc.Forget()
	return bin
}

// An omp Tern installed beside an older one of the user's own: its models
// offer max once it is the one opened, or the one a terminal runs, and not
// while the older is run too (#11351, TomXPRIME: an omp 19.8.14 of Tern's
// had no max for GPT-6.3 Astra).
func TestOmpTernBesideAnOlder(t *testing.T) {
	home, mine := ompHome(t, "16.3.5")
	bin := filepath.Dir(mine)
	tern := ternOmpAt(t, home, "19.8.14")
	was := loginPath
	t.Cleanup(func() { loginPath = was })
	if err := provider.Save(provider.Provider{ID: "a", Name: "A", Key: "k", Chat: "http://127.0.0.1:1/v1", Models: []string{"astra"}}); err != nil {
		t.Fatal(err)
	}
	if err := provider.SetModelEfforts("a/astra", []string{"low", "high", "xhigh", "max"}); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(home, ".omp/agent", ompMarkerFile)
	const with, without = "[low high xhigh max]", "[low high xhigh]"
	for _, c := range []struct {
		name string
		path []string // a terminal's
		ran  string
		want string
	}{
		{"Tern's first on PATH, not opened yet", []string{filepath.Dir(tern), bin}, "", with},
		{"Tern's opened, on no PATH", []string{home}, "19.8.14", with},
		{"Tern's updated since", []string{filepath.Dir(tern), bin}, "19.8.2", with},
		{"Tern's opened, the older a terminal's", []string{bin}, "19.8.14", without},
		{"the older opened", []string{filepath.Dir(tern), bin}, "16.3.5", without},
		{"neither opened, neither on PATH", []string{home}, "", without},
		// magpie's own PATH has the older one alone
		{"a shell that doesn't say its PATH", nil, "19.8.14", without},
	} {
		loginPath = func() []string { return c.path }
		os.Remove(marker)
		if c.ran != "" {
			writeAll(t, map[string]string{marker: c.ran + "\n"})
		}
		got := ""
		for _, m := range ompProvider().Models {
			if m.ID == "a/astra" && m.Thinking != nil {
				got = fmt.Sprint(m.Thinking.Efforts)
			}
		}
		if got != c.want {
			t.Errorf("%s: efforts %s, want %s", c.name, got, c.want)
		}
	}
	// the user's own removed, Tern's is found on no PATH at all
	os.Remove(mine)
	os.Remove(marker)
	proc.Forget()
	loginPath = func() []string { return []string{home} }
	if v := ompVersion(); v != "19.8.14" {
		t.Errorf("Tern's omp alone: version %q, want 19.8.14", v)
	}
	// Tern updates it: magpie offers no update of its own
	c, ok := (&Agent{ID: "omp", Bin: "omp"}).CLI()
	if !ok || c.Version != "19.8.14" || c.Command != "" || c.Update || c.Uninstall != "" {
		t.Errorf("Tern's omp in its row: %+v", c)
	}
}

// TomXPRIME's computer (#11363): omp on magpie, codex/gpt-6.3-astra of the
// ChatGPT account, Tern's omp 19.8.14 beside an older one of the user's own,
// "Codex compacts natively on this provider" switched on. The older one
// decided, and its models.yml has no remoteCompaction, nor max. The switch
// alone, saved as the window and the CLI save it, brings and takes the
// lines: nothing else has omp's file written.
func TestOmpTernNativeCompaction(t *testing.T) {
	auth, _ := json.Marshal(codexChatGPTAuth("me@example.com", "acct-1"))
	home, _ := codexHome(t, string(auth), "")
	// as the backend lists it
	writeAll(t, map[string]string{filepath.Join(home, ".codex", "models_cache.json"): `{"models":[{"slug":"gpt-6.3-astra","display_name":"GPT-6.3-Astra","visibility":"list","priority":1,` +
		`"supported_reasoning_levels":[{"effort":"low"},{"effort":"medium"},{"effort":"high"},{"effort":"xhigh"},{"effort":"max"}]}]}`})
	mine := ompOwnAt(t, home, "16.2.12")
	tern := ternOmpAt(t, home, "19.8.14")
	was := loginPath
	t.Cleanup(func() { loginPath = was })
	loginPath = func() []string { return []string{filepath.Dir(mine)} }
	if err := omp(home).Apply("model", "magpie/codex/gpt-6.3-astra"); err != nil {
		t.Fatal(err)
	}
	catalog.Changed = SyncCatalog
	t.Cleanup(func() { catalog.Changed = nil })

	marker := filepath.Join(home, ".omp/agent", ompMarkerFile)
	// what models.yml says of Astra: its levels, and what follows for
	// native compaction
	astra := func() (efforts string, native any) {
		t.Helper()
		var file struct {
			Providers map[string]struct {
				Models []struct {
					ID       string
					Thinking struct{ Efforts []string }
					Native   any `yaml:"remoteCompaction"`
				}
			}
		}
		if err := yaml.Unmarshal([]byte(readFile(filepath.Join(home, ".omp/agent/models.yml"))), &file); err != nil {
			t.Fatal(err)
		}
		for _, m := range file.Providers["magpie"].Models {
			if m.ID == "codex/gpt-6.3-astra" {
				return fmt.Sprint(m.Thinking.Efforts), m.Native
			}
		}
		t.Fatalf("no codex/gpt-6.3-astra in %+v", file)
		return "", nil
	}
	both := map[string]any{"enabled": true, "v2StreamingEnabled": true}
	for _, c := range []struct {
		name    string
		path    []string // a terminal's
		ran     string
		efforts string
		native  any
	}{
		{"Tern's a terminal's, not opened yet", []string{filepath.Dir(tern), filepath.Dir(mine)}, "", "[low medium high xhigh max]", both},
		{"Tern's opened, on no PATH", []string{home}, "19.8.14", "[low medium high xhigh max]", both},
		{"Tern's opened, the older a terminal's", []string{filepath.Dir(mine)}, "19.8.14", "[low medium high xhigh]", nil},
		{"the older opened", []string{filepath.Dir(tern)}, "16.2.12", "[low medium high xhigh]", nil},
	} {
		loginPath = func() []string { return c.path }
		os.Remove(marker)
		if c.ran != "" {
			writeAll(t, map[string]string{marker: c.ran})
		}
		for _, on := range []bool{true, false} {
			if err := provider.SetNativeCompaction("codex", on); err != nil {
				t.Fatal(err)
			}
			want := c.native
			if !on {
				want = nil
			}
			if efforts, native := astra(); efforts != c.efforts || !reflect.DeepEqual(native, want) {
				t.Errorf("%s, the switch %v: efforts %s, remoteCompaction %v; want %s, %v", c.name, on, efforts, native, c.efforts, want)
			}
		}
	}
}

// The newest version any of omp's folders says was opened: the agent
// folder's, a profile's, and $XDG_STATE_HOME/omp's (pi-utils dirs.ts).
func TestOmpRan(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_STATE_HOME", "")
	if v := ompRan(home); v != "" {
		t.Errorf("none opened: %q", v)
	}
	agent, work := filepath.Join(home, ".omp/agent", ompMarkerFile), filepath.Join(home, ".omp/profiles/work/agent", ompMarkerFile)
	for _, c := range []struct{ text, want string }{
		{"16.4.0", "16.4.0"}, {"v17.0.0\n", "17.0.0"}, {"18.1.0-rc.1", "18.1.0-rc.1"},
		{"", ""}, {"latest", ""}, {"16", ""}, {"16.4.0 and more", ""},
	} {
		writeAll(t, map[string]string{agent: c.text})
		if v := ompRan(home); v != c.want {
			t.Errorf("marker %q read as %q, want %q", c.text, v, c.want)
		}
	}
	writeAll(t, map[string]string{agent: "18.9.0", work: "18.10.0"})
	if v := ompRan(home); v != "18.10.0" {
		t.Errorf("the profile's isn't the newest: %q", v)
	}
	if runtime.GOOS == "windows" {
		return
	}
	state := filepath.Join(home, "state")
	t.Setenv("XDG_STATE_HOME", state)
	writeAll(t, map[string]string{filepath.Join(state, "omp", ompMarkerFile): "19.0.0"})
	if v := ompRan(home); v != "19.0.0" {
		t.Errorf("$XDG_STATE_HOME/omp's isn't read: %q", v)
	}
	writeAll(t, map[string]string{filepath.Join(state, "omp/profiles/work", ompMarkerFile): "19.2.0"})
	if v := ompRan(home); v != "19.2.0" {
		t.Errorf("a profile's there isn't read: %q", v)
	}
}

// An omp in a WSL distro whose version its probe couldn't tell is the one
// its own folder says was opened; the version the probe told stays.
func TestOmpInWSLByItsMarker(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".omp", "agent")
	at := place{home: home}
	if v := at.ompVersion(dir); v != "" {
		t.Errorf("nothing known: %q", v)
	}
	writeAll(t, map[string]string{filepath.Join(dir, ompMarkerFile): "19.8.14"})
	if v := at.ompVersion(dir); v != "19.8.14" {
		t.Errorf("by its marker: %q", v)
	}
	at.version = "16.3.5"
	if v := at.ompVersion(dir); v != "16.3.5" {
		t.Errorf("the probe's: %q", v)
	}
	at.version, at.cold = "", true
	if v := at.ompVersion(dir); v != "" {
		t.Errorf("a stopped distro was read: %q", v)
	}
	if !strings.Contains(wslProbeScript(), `"${XDG_DATA_HOME:-$HOME/.local/share}/tern/omp/bin"`) {
		t.Error("the probe doesn't look in Tern's folder")
	}
	if i := slices.IndexFunc(wslKinds, func(k wslKind) bool { return k.id == "omp" }); i < 0 || !wslKinds[i].version {
		t.Error("the probe doesn't ask omp its version")
	}
}
