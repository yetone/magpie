package library

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// ompHome is a machine with omp and its profile "work": their plugins
// folders, ~/.omp/plugins and ~/.omp/profiles/work/plugins.
func ompHome(t *testing.T) (def, work string) {
	t.Helper()
	h := sandbox(t)
	for _, k := range []string{"OMP_PROFILE", "PI_PROFILE", "PI_CONFIG_DIR", "PI_CODING_AGENT_DIR", "XDG_DATA_HOME"} {
		t.Setenv(k, "")
	}
	os.Unsetenv("OMP_PROFILE")
	os.Unsetenv("PI_PROFILE")
	testenv.Program(t, filepath.Join(h, "bin", "omp"), "#!/bin/sh\n")
	write(t, filepath.Join(h, "bin", "omp.exe"), "")
	write(t, filepath.Join(h, ".omp", "agent", "config.yml"), "{}\n")
	write(t, filepath.Join(h, ".omp", "profiles", "work", "agent", "config.yml"), "{}\n")
	return filepath.Join(h, ".omp", "plugins"), filepath.Join(h, ".omp", "profiles", "work", "plugins")
}

func ompOf(t *testing.T, v *OmpPlugins, id string) OmpHere {
	t.Helper()
	for _, o := range v.Omps {
		if o.ID == id {
			return o
		}
	}
	t.Fatalf("no %s in %+v", id, v.Omps)
	return OmpHere{}
}

func ompPluginOf(t *testing.T, o OmpHere, id string) OmpPlugin {
	t.Helper()
	for _, x := range o.Plugins {
		if x.ID == id {
			return x
		}
	}
	t.Fatalf("%s has no %s: %+v", o.ID, id, o.Plugins)
	return OmpPlugin{}
}

func ompIDs(o OmpHere) []string {
	var out []string
	for _, x := range o.Plugins {
		out = append(out, x.ID)
	}
	return out
}

// ompPlugins lays out a plugins folder as omp 19.4.5 leaves it: two npm
// plugins (one switched off), a lock entry whose package is gone, and a
// marketplace plugin with its package linked into node_modules.
func ompPlugins(t *testing.T, dir string) (market string) {
	t.Helper()
	write(t, filepath.Join(dir, "package.json"), `{"name":"omp-plugins","private":true,"dependencies":{"omp-lsp":"^1.2.0","@me/pi-tools":"^0.3.0"}}`)
	write(t, filepath.Join(dir, "node_modules", "omp-lsp", "package.json"), `{"name":"omp-lsp","version":"1.2.0","description":"npm's words","omp":{"description":"Language servers"}}`)
	write(t, filepath.Join(dir, "node_modules", "@me", "pi-tools", "package.json"), `{"name":"@me/pi-tools","version":"0.3.1","pi":{"description":"Pi tools"}}`)
	write(t, filepath.Join(dir, "omp-plugins.lock.json"), `{
  "plugins": {
    "omp-lsp": {
      "version": "1.2.0",
      "enabledFeatures": null,
      "enabled": false
    },
    "gone-one": {
      "version": "1.0.0",
      "enabledFeatures": null,
      "enabled": true
    }
  },
  "settings": {
    "omp-lsp": {
      "port": 1
    }
  }
}`)
	market = filepath.Join(dir, "cache", "mk", "review")
	write(t, filepath.Join(market, "package.json"), `{"name":"review-pkg","version":"2.0.0","description":"Reviews"}`)
	write(t, filepath.Join(dir, "installed_plugins.json"), `{
  "version": 2,
  "plugins": {
    "review@mk": [
      {
        "scope": "user",
        "installPath": `+jsonString(market)+`,
        "version": "2.0.0",
        "installedAt": "2026-12-01T00:00:00.000Z",
        "lastUpdated": "2026-12-01T00:00:00.000Z"
      }
    ],
    "proj@mk": [
      {
        "scope": "project",
        "installPath": "/nowhere",
        "version": "1.0.0",
        "installedAt": "2026-12-01T00:00:00.000Z",
        "lastUpdated": "2026-12-01T00:00:00.000Z"
      }
    ]
  }
}`)
	return market
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// KwenSiu on X: omp's plugins, for omp and each of its profiles, read
// from each one's own plugins folder as omp lists them: an npm plugin is
// on unless its lock entry says off, one whose package is gone isn't
// listed, a project's marketplace plugin isn't this omp's.
func TestOmpPluginsListed(t *testing.T) {
	def, work := ompHome(t)
	ompPlugins(t, def)
	write(t, filepath.Join(work, "package.json"), `{"dependencies":{"omp-work":"1.0.0"}}`)
	write(t, filepath.Join(work, "node_modules", "omp-work", "package.json"), `{"name":"omp-work","version":"1.0.0"}`)
	// an entry with no "enabled" is off to omp (manager.ts #resolvePlugin)
	write(t, filepath.Join(work, "omp-plugins.lock.json"), `{"plugins":{"omp-work":{"version":"1.0.0"}},"settings":{}}`)

	v := ReadOmpPlugins()
	o := ompOf(t, v, "omp")
	if o.Dir != def || o.Err != "" || !o.CLI {
		t.Fatalf("omp = %+v", o)
	}
	if got, want := ompIDs(o), []string{"@me/pi-tools", "omp-lsp", "review@mk"}; !slices.Equal(got, want) {
		t.Fatalf("plugins = %v, want %v", got, want)
	}
	if x := ompPluginOf(t, o, "omp-lsp"); x.On || x.Version != "1.2.0" || x.About != "Language servers" || x.Marketplace {
		t.Errorf("omp-lsp = %+v", x)
	}
	if x := ompPluginOf(t, o, "@me/pi-tools"); !x.On || x.About != "Pi tools" || x.Version != "0.3.1" {
		t.Errorf("pi-tools = %+v, want on (no lock entry)", x)
	}
	if x := ompPluginOf(t, o, "review@mk"); !x.On || !x.Marketplace || x.Version != "2.0.0" || x.About != "Reviews" {
		t.Errorf("review@mk = %+v", x)
	}
	w := ompOf(t, v, "omp#work")
	if w.Dir != work || !slices.Equal(ompIDs(w), []string{"omp-work"}) || w.Plugins[0].On {
		t.Errorf("omp#work = %+v, want omp-work off", w)
	}
}

// A marketplace plugin's package, linked into node_modules with a lock
// entry of its own, is the marketplace plugin, not an npm one too; a
// plugin `omp plugin link`ed from a folder is listed as linked.
func TestOmpPluginsLinked(t *testing.T) {
	def, _ := ompHome(t)
	market := ompPlugins(t, def)
	src := filepath.Join(t.TempDir(), "mine")
	write(t, filepath.Join(src, "package.json"), `{"name":"mine","version":"0.0.1"}`)
	if err := os.Symlink(market, filepath.Join(def, "node_modules", "review-pkg")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	if err := os.Symlink(src, filepath.Join(def, "node_modules", "mine")); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(def, "omp-plugins.lock.json"))
	s := strings.Replace(string(raw), `"plugins": {`, `"plugins": {
    "review-pkg": {"version": "2.0.0", "enabledFeatures": null, "enabled": true},
    "mine": {"version": "0.0.1", "enabledFeatures": null, "enabled": true},`, 1)
	write(t, filepath.Join(def, "omp-plugins.lock.json"), s)

	o := ompOf(t, ReadOmpPlugins(), "omp")
	if got, want := ompIDs(o), []string{"@me/pi-tools", "mine", "omp-lsp", "review@mk"}; !slices.Equal(got, want) {
		t.Fatalf("plugins = %v, want %v", got, want)
	}
	if x := ompPluginOf(t, o, "mine"); !x.Linked {
		t.Errorf("mine = %+v, want linked", x)
	}
	if x := ompPluginOf(t, o, "omp-lsp"); x.Linked {
		t.Errorf("omp-lsp = %+v, a dependency isn't linked", x)
	}

	// switching the marketplace plugin off switches its package's entry
	if _, err := SetOmpPlugin("omp", "review@mk", false); err != nil {
		t.Fatal(err)
	}
	var lock struct {
		Plugins map[string]struct{ Enabled bool } `json:"plugins"`
	}
	raw, _ = os.ReadFile(filepath.Join(def, "omp-plugins.lock.json"))
	if err := json.Unmarshal(raw, &lock); err != nil {
		t.Fatal(err)
	}
	if lock.Plugins["review-pkg"].Enabled || !lock.Plugins["mine"].Enabled {
		t.Errorf("lock = %s", raw)
	}
}

// Switching writes what `omp plugin enable|disable` writes: the lock
// entry's "enabled", and an npm plugin with no entry gets the one omp
// gives it; a marketplace plugin's every record. Nothing else in the
// files changes, and a lock magpie makes is its owner's alone.
func TestSetOmpPlugin(t *testing.T) {
	def, work := ompHome(t)
	ompPlugins(t, def)
	lockPath := filepath.Join(def, "omp-plugins.lock.json")

	v, err := SetOmpPlugin("omp", "omp-lsp", true)
	if err != nil {
		t.Fatal(err)
	}
	if !ompPluginOf(t, ompOf(t, v, "omp"), "omp-lsp").On {
		t.Error("omp-lsp still off")
	}
	if _, err := SetOmpPlugin("omp", "@me/pi-tools", false); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(lockPath)
	var lock map[string]map[string]json.RawMessage
	if err := json.Unmarshal(raw, &lock); err != nil {
		t.Fatalf("%v: %s", err, raw)
	}
	if got := string(lock["plugins"]["omp-lsp"]); !strings.Contains(got, `"enabled": true`) || !strings.Contains(got, `"version": "1.2.0"`) {
		t.Errorf("omp-lsp entry = %s", got)
	}
	var tools struct {
		Version         string    `json:"version"`
		EnabledFeatures *[]string `json:"enabledFeatures"`
		Enabled         *bool     `json:"enabled"`
	}
	if err := json.Unmarshal(lock["plugins"]["@me/pi-tools"], &tools); err != nil || tools.Version != "0.3.1" || tools.EnabledFeatures != nil || tools.Enabled == nil || *tools.Enabled {
		t.Errorf("pi-tools entry = %s", lock["plugins"]["@me/pi-tools"])
	}
	if !strings.Contains(string(lock["settings"]["omp-lsp"]), `"port": 1`) || lock["plugins"]["gone-one"] == nil {
		t.Errorf("other entries changed: %s", raw)
	}
	if o := ompOf(t, ReadOmpPlugins(), "omp"); ompPluginOf(t, o, "@me/pi-tools").On {
		t.Error("pi-tools still on")
	}

	// the marketplace's: every record, its package's lock entry only if
	// it has one
	if _, err := SetOmpPlugin("omp", "review@mk", false); err != nil {
		t.Fatal(err)
	}
	reg, _ := os.ReadFile(filepath.Join(def, "installed_plugins.json"))
	var r ompRegistry
	if err := json.Unmarshal(reg, &r); err != nil {
		t.Fatal(err)
	}
	if e := r.Plugins["review@mk"][0].Enabled; e == nil || *e {
		t.Errorf("review@mk = %s", reg)
	}
	if e := r.Plugins["proj@mk"][0].Enabled; e != nil || !strings.Contains(string(reg), `"lastUpdated": "2026-12-01T00:00:00.000Z"`) {
		t.Errorf("registry = %s", reg)
	}
	if after, _ := os.ReadFile(lockPath); strings.Contains(string(after), "review") {
		t.Errorf("lock got a marketplace entry: %s", after)
	}
	if ompPluginOf(t, ompOf(t, ReadOmpPlugins(), "omp"), "review@mk").On {
		t.Error("review@mk still on")
	}

	// a profile with no lock yet gets one, mode 0600, as omp writes it
	write(t, filepath.Join(work, "package.json"), `{"dependencies":{"omp-work":"1.0.0"}}`)
	write(t, filepath.Join(work, "node_modules", "omp-work", "package.json"), `{"name":"omp-work","version":"1.0.0"}`)
	if _, err := SetOmpPlugin("omp#work", "omp-work", false); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(filepath.Join(work, "omp-plugins.lock.json"))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Errorf("lock mode = %v, want 0600", st.Mode().Perm())
	}
	if ompPluginOf(t, ompOf(t, ReadOmpPlugins(), "omp#work"), "omp-work").On {
		t.Error("omp-work still on")
	}
	if _, err := SetOmpPlugin("omp", "nope", false); err == nil {
		t.Error("a plugin omp hasn't got was switched")
	}
}

// A file of the folder that can't be read lists nothing and changes
// nothing: not taken for empty.
func TestOmpPluginsUnreadable(t *testing.T) {
	for _, f := range []string{"package.json", "omp-plugins.lock.json", "installed_plugins.json"} {
		t.Run(f, func(t *testing.T) {
			def, _ := ompHome(t)
			ompPlugins(t, def)
			write(t, filepath.Join(def, f), `{"plugins": {`)
			before := ompFiles(t, def)
			o := ompOf(t, ReadOmpPlugins(), "omp")
			if o.Err == "" || len(o.Plugins) != 0 {
				t.Errorf("omp = %+v, want an error and no plugins", o)
			}
			if _, err := SetOmpPlugin("omp", "omp-lsp", true); err == nil {
				t.Error("switched with a file unread")
			}
			if _, err := InstallOmpPlugin("omp", "omp-x"); err == nil {
				t.Error("installed with a file unread")
			}
			if after := ompFiles(t, def); !maps.Equal(before, after) {
				t.Error("files changed")
			}
		})
	}
}

func ompFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, f := range []string{"package.json", "omp-plugins.lock.json", "installed_plugins.json"} {
		raw, _ := os.ReadFile(filepath.Join(dir, f))
		out[f] = string(raw)
	}
	return out
}

// ompFake stands for the omp command: what it was run with, and the
// plugins folder changed as `omp plugin install|uninstall` change it.
func ompFake(t *testing.T) *[][]string {
	t.Helper()
	runs := &[][]string{}
	wasBin, wasRun := ompBin, ompRun
	ompBin = func(ompPlace) string { return "/fake/omp" }
	ompRun = func(bin string, p ompPlace, args ...string) (string, error) {
		*runs = append(*runs, append([]string{bin, p.a.ID}, args...))
		name := ompSpecName(args[1])
		nm := filepath.Join(p.dir, "node_modules", filepath.FromSlash(name))
		switch args[0] {
		case "install":
			write(t, filepath.Join(nm, "package.json"), `{"name":`+jsonString(name)+`,"version":"1.0.0"}`)
			pkgPath := filepath.Join(p.dir, "package.json")
			var pkg map[string]any
			raw, err := os.ReadFile(pkgPath)
			if err == nil {
				_ = json.Unmarshal(raw, &pkg)
			} else {
				pkg = map[string]any{}
			}
			deps, _ := pkg["dependencies"].(map[string]any)
			if deps == nil {
				deps = map[string]any{}
			}
			deps[name] = "1.0.0"
			pkg["dependencies"] = deps
			b, _ := json.Marshal(pkg)
			write(t, pkgPath, string(b))
		case "uninstall":
			os.RemoveAll(nm)
		}
		return "", nil
	}
	t.Cleanup(func() { ompBin, ompRun = wasBin, wasRun })
	return runs
}

// Installing runs `omp plugin install <source>` for that omp, and a
// profile's is run as that profile; removing runs `omp plugin uninstall`.
// A source that isn't one omp takes is refused before anything runs.
func TestOmpInstallAndRemove(t *testing.T) {
	def, work := ompHome(t)
	ompPlugins(t, def)
	runs := ompFake(t)

	v, err := InstallOmpPlugin("omp#work", "  omp-new@1.0.0[lsp]  ")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ompIDs(ompOf(t, v, "omp#work")), []string{"omp-new"}) {
		t.Errorf("omp#work = %+v", ompOf(t, v, "omp#work"))
	}
	if _, err := os.Stat(filepath.Join(work, "node_modules", "omp-new")); err != nil {
		t.Error(err)
	}
	if _, err := RemoveOmpPlugin("omp", "omp-lsp"); err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"/fake/omp", "omp#work", "install", "omp-new@1.0.0[lsp]"},
		{"/fake/omp", "omp", "uninstall", "omp-lsp"},
	}
	if !slices.EqualFunc(*runs, want, slices.Equal) {
		t.Errorf("runs = %q, want %q", *runs, want)
	}
	for _, bad := range []string{"", "-g", "a b", "x;rm -rf ~", "$(id)", "a|b", "`id`", "a&&b", "a>b"} {
		if _, err := InstallOmpPlugin("omp", bad); err == nil {
			t.Errorf("%q was installed", bad)
		}
	}
	if _, err := RemoveOmpPlugin("omp", "not-here"); err == nil {
		t.Error("removed a plugin omp hasn't got")
	}
	if len(*runs) != 2 {
		t.Errorf("runs = %q, want nothing more run", *runs)
	}

	// omp that exits 0 and installs nothing, or leaves it, is an error
	ompRun = func(string, ompPlace, ...string) (string, error) { return "", nil }
	if _, err := InstallOmpPlugin("omp", "omp-ghost"); err == nil || !strings.Contains(err.Error(), "lists no plugin") {
		t.Errorf("err = %v", err)
	}
	if _, err := RemoveOmpPlugin("omp", "@me/pi-tools"); err == nil || !strings.Contains(err.Error(), "still lists") {
		t.Errorf("err = %v", err)
	}

	// with no omp command, nothing runs
	ompBin = func(ompPlace) string { return "" }
	if _, err := InstallOmpPlugin("omp", "omp-x"); err == nil {
		t.Error("installed without omp")
	}
}

// The real run: from home (never a project's folder), with nothing to
// answer it, and a profile's with OMP_PROFILE.
func TestOmpRunGivesProfile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a shell script stands for omp")
	}
	h, _ := ompHome(t)
	h = filepath.Dir(filepath.Dir(h))
	out := filepath.Join(t.TempDir(), "ran")
	bin := filepath.Join(t.TempDir(), "omp")
	testenv.Program(t, bin, "#!/bin/sh\necho \"${OMP_PROFILE-none}|$(pwd -P)|$*\" >> "+out+"\nread x && echo stdin >> "+out+"\nexit 0\n")
	places := ompPlaces()
	for _, id := range []string{"omp", "omp#work"} {
		i := slices.IndexFunc(places, func(p ompPlace) bool { return p.a.ID == id })
		if i < 0 {
			t.Fatalf("no %s", id)
		}
		if _, err := ompRun(bin, places[i], "install", "omp-x"); err != nil {
			t.Fatal(err)
		}
	}
	raw, _ := os.ReadFile(out)
	real, _ := filepath.EvalSymlinks(h)
	if want := "none|" + real + "|plugin install omp-x\nwork|" + real + "|plugin install omp-x\n"; string(raw) != want {
		t.Errorf("omp ran as %q, want %q", raw, want)
	}
	testenv.Program(t, bin, "#!/bin/sh\necho 'error: 404 Not Found' >&2\nexit 1\n")
	if _, err := ompRun(bin, places[0], "install", "nope"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("err = %v, want omp's own words", err)
	}
}
