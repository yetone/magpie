package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/edit"
	"github.com/yetone/magpie/internal/proc"
)

// omp's plugins, for the default omp and each omp#<profile> on this
// machine (KwenSiu on X). Everything is read and written as omp itself
// does it (@oh-my-pi/pi-coding-agent 19.4.5, src/extensibility/plugins):
//
//   - a profile's plugins folder is its own (agent.OmpPluginsDir);
//   - an npm, git or linked plugin is a dependency in the folder's
//     package.json, or an entry of omp-plugins.lock.json, installed in
//     node_modules/<name> (manager.ts list, #resolvePlugin); its name is
//     its package.json's;
//   - one is on unless its lock entry says "enabled": false: no entry is
//     on (#resolvePlugin, loader.ts collectPluginsAtRoot); switching it
//     sets that field (setEnabled), in a file omp writes with mode 0600
//     (runtime-config.ts writePluginRuntimeConfig);
//   - a marketplace plugin (Claude's kind, "name@marketplace") is an entry
//     of installed_plugins.json's "plugins" there; it is on unless its
//     first record says "enabled": false, and switching it sets every
//     record's, then the lock entry of each package it installed
//     (marketplace/manager.ts setPluginEnabled, #setRuntimePluginEnabled);
//     its packages, linked into node_modules, aren't listed as npm
//     plugins (manager.ts #isMarketplaceRuntimeLink);
//   - install and uninstall are `omp plugin install|uninstall`, which run
//     bun there (cli/plugin-cli.ts): magpie runs them, never bun itself.
//
// A project's plugins (<project>/.omp/plugins, plugin-overrides.json) are
// the project's, not listed here. An omp in a WSL distro isn't either.

// OmpPlugins is every omp here, with its plugins.
type OmpPlugins struct {
	Omps []OmpHere `json:"omps"`
}

// OmpHere is one omp: the default one or a profile.
type OmpHere struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Dir is its plugins folder
	Dir string `json:"dir"`
	// CLI: an omp command is here to install and uninstall with
	CLI bool `json:"cli,omitempty"`
	// Err says why a file of the folder can't be read: nothing is
	// listed, and nothing is written there, rather than taking it for
	// empty
	Err     string      `json:"err,omitempty"`
	Plugins []OmpPlugin `json:"plugins"`
}

// OmpPlugin is one installed plugin of an omp.
type OmpPlugin struct {
	// ID names it to omp: its package's name, or name@marketplace
	ID      string `json:"id"`
	Version string `json:"version,omitempty"`
	About   string `json:"about,omitempty"`
	// Marketplace: installed from a marketplace (installed_plugins.json)
	Marketplace bool `json:"marketplace,omitempty"`
	// Linked: `omp plugin link`ed from a folder, not installed
	Linked bool `json:"linked,omitempty"`
	On     bool `json:"on"`

	// pkgs are the lock's entries switched with it: its own name, or
	// the packages a marketplace plugin installed
	pkgs []string
	// lock: the lock has an entry of its own
	lock bool
}

type ompPlace struct {
	a   *agent.Agent
	dir string
}

// ompPlaces are the omps here; a var for tests.
var ompPlaces = func() []ompPlace {
	var out []ompPlace
	for _, a := range detected() {
		if a.WSL != "" || a.ID != "omp" && !strings.HasPrefix(a.ID, "omp#") {
			continue
		}
		if d := agent.OmpPluginsDir(a, home()); d != "" {
			out = append(out, ompPlace{a: a, dir: d})
		}
	}
	return out
}

// ompBin is the omp command magpie runs for p, "" when none is found; a
// profile is the same command, run with OMP_PROFILE. A var for tests.
var ompBin = func(p ompPlace) string {
	if p.a.Bin == "" {
		base := *p.a
		base.ID, base.Bin = "omp", "omp"
		return base.BinPath()
	}
	return p.a.BinPath()
}

// ompRun runs `omp plugin <args>` for p with nothing to answer it, from
// home, which omp never takes for a project (discovery/helpers.ts
// getProjectDiscoveryCeilings), so a project's plugins aren't what it
// changes. A var for tests.
var ompRun = func(bin string, p ompPlace, args ...string) (string, error) {
	const timeout = 5 * time.Minute
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := proc.CommandContext(ctx, bin, append([]string{"plugin"}, args...)...)
	cmd.Stdin = nil
	cmd.Dir = home()
	// omp is a bun script: its folder first, so its bun is found
	cmd.Env = append(os.Environ(), "PATH="+filepath.Dir(bin)+string(os.PathListSeparator)+os.Getenv("PATH"))
	if name, ok := strings.CutPrefix(p.a.ID, "omp#"); ok {
		cmd.Env = append(cmd.Env, "OMP_PROFILE="+name)
	}
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return text, fmt.Errorf("omp plugin %s didn't finish in %s", strings.Join(args, " "), timeout)
		}
		if text == "" {
			text = err.Error()
		}
		return text, fmt.Errorf("omp plugin %s: %s", strings.Join(args, " "), lastLines(text, 4))
	}
	return text, nil
}

var ompMu sync.Mutex

func (p ompPlace) lockPath() string     { return filepath.Join(p.dir, "omp-plugins.lock.json") }
func (p ompPlace) pkgPath() string      { return filepath.Join(p.dir, "package.json") }
func (p ompPlace) registryPath() string { return filepath.Join(p.dir, "installed_plugins.json") }

// ompJSON reads a JSON file of p's into v; a file that isn't there
// leaves v as it is.
func ompJSON(path string, v any) error {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return nil
}

type ompPkg struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Omp         *struct {
		Description string `json:"description"`
	} `json:"omp"`
	Pi *struct {
		Description string `json:"description"`
	} `json:"pi"`
}

func (k ompPkg) about() string {
	if k.Omp != nil && k.Omp.Description != "" {
		return k.Omp.Description
	}
	if k.Pi != nil && k.Pi.Description != "" {
		return k.Pi.Description
	}
	return k.Description
}

type ompLock struct {
	Plugins map[string]struct {
		Enabled *bool `json:"enabled"`
	} `json:"plugins"`
}

type ompRecord struct {
	Scope       string `json:"scope"`
	InstallPath string `json:"installPath"`
	Version     string `json:"version"`
	Enabled     *bool  `json:"enabled"`
}

// ompRegistry is installed_plugins.json, read as omp reads it
// (marketplace/registry.ts readInstalledPluginsRegistry): a numeric
// version and an object of plugins.
type ompRegistry struct {
	Version *float64               `json:"version"`
	Plugins map[string][]ompRecord `json:"plugins"`
}

// plugins reads p's plugins; an error is a file that can't be read.
func (p ompPlace) plugins() ([]OmpPlugin, error) {
	var pkg struct {
		Dependencies map[string]string `json:"dependencies"`
	}
	var lock ompLock
	var reg ompRegistry
	for _, f := range []struct {
		path string
		v    any
	}{{p.pkgPath(), &pkg}, {p.lockPath(), &lock}, {p.registryPath(), &reg}} {
		if err := ompJSON(f.path, f.v); err != nil {
			return nil, err
		}
	}
	if _, err := os.Stat(p.registryPath()); err == nil && (reg.Version == nil || reg.Plugins == nil) {
		return nil, fmt.Errorf("installed_plugins.json has no version or plugins")
	}
	nm := filepath.Join(p.dir, "node_modules")
	var out []OmpPlugin

	// the marketplace's: each user record's package, and the folder
	// it is linked from (manager.ts #collectMarketplaceRuntimePackageRealpaths)
	market := map[string][]string{}
	var mkts []OmpPlugin
	ids := mapsKeys(reg.Plugins)
	slices.Sort(ids)
	for _, id := range ids {
		var recs []ompRecord
		for _, r := range reg.Plugins[id] {
			if r.Scope == "" || r.Scope == "user" {
				recs = append(recs, r)
			}
		}
		if len(recs) == 0 {
			continue
		}
		x := OmpPlugin{ID: id, Version: recs[0].Version, Marketplace: true, On: recs[0].Enabled == nil || *recs[0].Enabled}
		for _, r := range recs {
			name := ompIDName(id)
			var k ompPkg
			if err := ompJSON(filepath.Join(r.InstallPath, "package.json"), &k); err == nil {
				if k.Name != "" {
					name = k.Name
				}
				if x.About == "" {
					x.About = k.about()
				}
			}
			if !slices.Contains(x.pkgs, name) {
				x.pkgs = append(x.pkgs, name)
			}
			if real, err := filepath.EvalSymlinks(r.InstallPath); err == nil {
				market[name] = append(market[name], real)
			}
		}
		mkts = append(mkts, x)
	}

	names := mapsKeys(pkg.Dependencies)
	for n := range lock.Plugins {
		if _, ok := pkg.Dependencies[n]; !ok {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	seen := map[string]bool{}
	for _, n := range names {
		if !ompNameOK(n) {
			continue
		}
		at := filepath.Join(nm, filepath.FromSlash(n))
		_, dep := pkg.Dependencies[n]
		if !dep && len(market[n]) > 0 {
			if real, err := filepath.EvalSymlinks(at); err == nil && slices.Contains(market[n], real) {
				continue
			}
		}
		var k ompPkg
		raw, err := os.ReadFile(filepath.Join(at, "package.json"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &k); err != nil {
			return nil, fmt.Errorf("%s's package.json: %w", n, err)
		}
		name := n
		if k.Name != "" {
			name = k.Name
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		x := OmpPlugin{ID: name, Version: k.Version, About: k.about(), On: true, pkgs: []string{name}}
		if e, ok := lock.Plugins[name]; ok {
			// an entry is on only when it says so: omp 19.4.5's
			// manager.ts #resolvePlugin and loader.ts read
			// `runtimeState.enabled`, and a missing one is off
			x.lock = true
			x.On = e.Enabled != nil && *e.Enabled
		}
		if st, err := os.Lstat(at); err == nil && st.Mode()&fs.ModeSymlink != 0 && !dep {
			x.Linked = true
		}
		out = append(out, x)
	}
	for i := range mkts {
		for _, n := range mkts[i].pkgs {
			if _, ok := lock.Plugins[n]; ok {
				mkts[i].lock = true
			}
		}
	}
	return append(out, mkts...), nil
}

// ompNameOK is a package name that stays in node_modules: no "..",
// nothing absolute.
func ompNameOK(n string) bool {
	if n == "" || strings.HasPrefix(n, "-") || filepath.IsAbs(n) || strings.ContainsAny(n, `\`) {
		return false
	}
	return !slices.Contains(strings.Split(n, "/"), "..") && !slices.Contains(strings.Split(n, "/"), ".")
}

// ompIDName is a marketplace id's plugin name, the part before its last
// "@" (marketplace/types.ts parsePluginId).
func ompIDName(id string) string {
	if i := strings.LastIndex(id, "@"); i > 0 && i < len(id)-1 {
		return id[:i]
	}
	return id
}

func mapsKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// ReadOmpPlugins lists every omp here with its plugins.
func ReadOmpPlugins() *OmpPlugins {
	v := &OmpPlugins{Omps: []OmpHere{}}
	for _, p := range ompPlaces() {
		h := OmpHere{ID: p.a.ID, Name: p.a.Name, Dir: p.dir, CLI: ompBin(p) != "", Plugins: []OmpPlugin{}}
		if xs, err := p.plugins(); err != nil {
			h.Err = err.Error()
		} else if xs != nil {
			h.Plugins = xs
		}
		v.Omps = append(v.Omps, h)
	}
	return v
}

func ompPlaceOf(id string) (ompPlace, error) {
	for _, p := range ompPlaces() {
		if p.a.ID == id {
			return p, nil
		}
	}
	return ompPlace{}, fmt.Errorf("%s isn't installed", id)
}

// ompPlugin is p's plugin id, read now; a file that can't be read
// changes nothing.
func (p ompPlace) plugin(id string) (OmpPlugin, error) {
	xs, err := p.plugins()
	if err != nil {
		return OmpPlugin{}, err
	}
	for _, x := range xs {
		if x.ID == id {
			return x, nil
		}
	}
	return OmpPlugin{}, fmt.Errorf("%s has no plugin %s", p.a.Name, id)
}

// SetOmpPlugin switches one of an omp's plugins on or off, as `omp plugin
// enable|disable` does; omp loads the change when it next starts.
func SetOmpPlugin(omp, id string, on bool) (*OmpPlugins, error) {
	ompMu.Lock()
	defer ompMu.Unlock()
	p, err := ompPlaceOf(omp)
	if err != nil {
		return nil, err
	}
	x, err := p.plugin(id)
	if err != nil {
		return nil, err
	}
	b := newBackups()
	if x.Marketplace {
		// every record of it (setPluginEnabled), each as it is written
		var recs []json.RawMessage
		raw, err := os.ReadFile(p.registryPath())
		if err != nil {
			return nil, err
		}
		for _, r := range gjson.GetBytes(raw, "plugins."+gjson.Escape(id)).Array() {
			next, err := edit.PatchJSON([]byte(r.Raw), []edit.KV{{Path: "enabled", Value: on}}, nil)
			if err != nil {
				return nil, err
			}
			recs = append(recs, json.RawMessage(next))
		}
		if err := b.keep(p.a.ID, p.registryPath()); err != nil {
			return nil, err
		}
		if err := edit.SetJSON(p.registryPath(), edit.KV{Path: "plugins." + gjson.Escape(id), Value: recs}); err != nil {
			return nil, err
		}
	}
	if x.lock || !x.Marketplace {
		if err := b.keep(p.a.ID, p.lockPath()); err != nil {
			return nil, err
		}
		if err := ompSetLock(p, x, on); err != nil {
			return nil, err
		}
	}
	return ReadOmpPlugins(), nil
}

// ompSetLock sets "enabled" in the lock entry of each of x's packages
// that has one; an npm plugin with none (installed without omp) gets the
// entry omp gives one (manager.ts #resolvePlugin's default).
func ompSetLock(p ompPlace, x OmpPlugin, on bool) error {
	if _, err := os.Stat(p.lockPath()); errors.Is(err, fs.ErrNotExist) {
		// made as omp makes it: only its owner reads it
		if err := os.MkdirAll(p.dir, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p.lockPath(), []byte("{\n  \"plugins\": {},\n  \"settings\": {}\n}"), 0o600); err != nil {
			return err
		}
	}
	var kvs []edit.KV
	for _, n := range x.pkgs {
		key := "plugins." + gjson.Escape(n)
		if _, ok := edit.GetJSONRaw(p.lockPath(), key); ok {
			kvs = append(kvs, edit.KV{Path: key + ".enabled", Value: on})
		} else if !x.Marketplace {
			kvs = append(kvs, edit.KV{Path: key, Value: struct {
				Version         string   `json:"version"`
				EnabledFeatures []string `json:"enabledFeatures"`
				Enabled         bool     `json:"enabled"`
			}{x.Version, nil, on}})
		}
	}
	if len(kvs) == 0 {
		return nil
	}
	return edit.SetJSON(p.lockPath(), kvs...)
}

// ompSpecOK is a source omp takes: none of a shell's characters
// (plugin-cli.ts validatePackageName's) and no blanks, past its
// [features].
func ompSpecOK(s string) bool {
	s = ompNoFeatures(s)
	return s != "" && !strings.HasPrefix(s, "-") && !strings.ContainsAny(s, ";&|`$(){}[]<>\\") && strings.IndexFunc(s, unicode.IsSpace) < 0
}

// InstallOmpPlugin installs a plugin into an omp by `omp plugin install
// <source>`: an npm package (with a version, or [features]), a git
// repository, or name@marketplace.
func InstallOmpPlugin(omp, source string) (*OmpPlugins, error) {
	source = strings.TrimSpace(source)
	if !ompSpecOK(source) {
		return nil, fmt.Errorf("%q isn't a plugin omp can install", source)
	}
	ompMu.Lock()
	defer ompMu.Unlock()
	p, err := ompPlaceOf(omp)
	if err != nil {
		return nil, err
	}
	before, err := p.plugins()
	if err != nil {
		return nil, err
	}
	bin := ompBin(p)
	if bin == "" {
		return nil, fmt.Errorf("magpie can't find the omp command to install %s with", source)
	}
	b := newBackups()
	for _, f := range []string{p.pkgPath(), p.lockPath(), p.registryPath()} {
		if err := b.keep(p.a.ID, f); err != nil {
			return nil, err
		}
	}
	if _, err := ompRun(bin, p, "install", source); err != nil {
		return nil, err
	}
	after, err := p.plugins()
	if err != nil {
		return nil, err
	}
	had := map[string]bool{}
	for _, x := range before {
		had[x.ID] = true
	}
	name := ompSpecName(source)
	if !slices.ContainsFunc(after, func(x OmpPlugin) bool { return !had[x.ID] || x.ID == name }) {
		return nil, fmt.Errorf("omp plugin install %s finished, but %s lists no plugin it installed", source, p.a.Name)
	}
	return ReadOmpPlugins(), nil
}

// ompNoFeatures is a source without its [features] (parser.ts
// parsePluginSpec): the brackets are omp's, not a shell's.
func ompNoFeatures(s string) string {
	if i, j := strings.LastIndex(s, "["), strings.LastIndex(s, "]"); i >= 0 && j > i {
		return s[:i] + s[j+1:]
	}
	return s
}

// ompSpecName is the package an npm source names, without its version:
// "@scope/name@1.2" is "@scope/name".
func ompSpecName(s string) string {
	s = ompNoFeatures(s)
	if i := strings.LastIndex(s, "@"); i > 0 {
		s = s[:i]
	}
	return s
}

// RemoveOmpPlugin uninstalls one of an omp's plugins by `omp plugin
// uninstall`, which takes it out of package.json, node_modules and the
// lock, or out of installed_plugins.json for a marketplace one.
func RemoveOmpPlugin(omp, id string) (*OmpPlugins, error) {
	ompMu.Lock()
	defer ompMu.Unlock()
	p, err := ompPlaceOf(omp)
	if err != nil {
		return nil, err
	}
	if _, err := p.plugin(id); err != nil {
		return nil, err
	}
	bin := ompBin(p)
	if bin == "" {
		return nil, fmt.Errorf("magpie can't find the omp command to uninstall %s with", id)
	}
	b := newBackups()
	for _, f := range []string{p.pkgPath(), p.lockPath(), p.registryPath()} {
		if err := b.keep(p.a.ID, f); err != nil {
			return nil, err
		}
	}
	if _, err := ompRun(bin, p, "uninstall", id); err != nil {
		return nil, err
	}
	if _, err := p.plugin(id); err == nil {
		return nil, fmt.Errorf("omp plugin uninstall %s finished, but %s still lists it", id, p.a.Name)
	}
	return ReadOmpPlugins(), nil
}
