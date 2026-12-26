package proc

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/appdir"
	"github.com/yetone/magpie/internal/lazyre"
)

// A program someone only ever starts with npx (npx @deepseek-ai/dsh@alpha
// web) is on no PATH and in no folder a tool is installed in: npm keeps it
// in its cache, _npx/<hash>/node_modules, one folder for each set of
// packages asked for, and puts that folder's .bin on PATH for that run
// alone (libnpmexec).

// NpxTool is a package npx ran here, as npm's cache holds it.
type NpxTool struct {
	Package, Version string
	Bin              string // its command: node_modules/.bin/<name>, <name>.cmd on Windows
}

// NpxTools are the copies npx fetched of any of pkgs whose command is name,
// in no order, on goos. A copy counts only where npx was asked for the
// package itself, not where another package brought it, and only when the
// folder is that package, whole: another package's command of the same name,
// and a folder an npx cut short left, are not it. Nothing is run.
func NpxTools(goos, name string, pkgs ...string) (out []NpxTool) {
	if name == "" || len(pkgs) == 0 {
		return nil
	}
	root := filepath.Join(NPMCache(goos), "_npx")
	if hungDirs([]string{root})[root] {
		return nil
	}
	runs, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	for _, r := range runs {
		dir := filepath.Join(root, r.Name())
		for _, pkg := range npxAsked(dir) {
			if !slices.Contains(pkgs, pkg) {
				continue
			}
			mods := filepath.Join(dir, "node_modules")
			v, ok := npmCommand(filepath.Join(mods, filepath.FromSlash(pkg)), pkg, name)
			bin := filepath.Join(mods, ".bin", name)
			if goos == "windows" {
				bin += ".cmd"
			}
			if st, err := os.Stat(bin); !ok || err != nil || !st.Mode().IsRegular() {
				continue
			}
			out = append(out, NpxTool{Package: pkg, Version: v, Bin: bin})
		}
	}
	return out
}

// npxRuns keeps what each folder of npx's cache was asked for. A folder is
// named by a hash of those packages, so once read it stays true, and a look
// costs one listing however many folders there are.
var npxRuns struct {
	sync.Mutex
	m map[string][]string
}

// npxAsked are the packages the npx run kept in dir was asked for: what npm
// wrote as the folder's own dependencies, none while it hasn't yet.
func npxAsked(dir string) []string {
	npxRuns.Lock()
	pkgs, ok := npxRuns.m[dir]
	npxRuns.Unlock()
	if ok {
		return pkgs
	}
	var m struct {
		Dependencies map[string]string `json:"dependencies"`
	}
	b, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil || json.Unmarshal(b, &m) != nil || len(m.Dependencies) == 0 {
		return nil
	}
	for p := range m.Dependencies {
		pkgs = append(pkgs, p)
	}
	npxRuns.Lock()
	if npxRuns.m == nil {
		npxRuns.m = map[string][]string{}
	}
	npxRuns.m[dir] = pkgs
	npxRuns.Unlock()
	return pkgs
}

// npmCommand is the version of the npm package pkg in dir; ok is false when
// dir isn't that package or the package has no command called name.
func npmCommand(dir, pkg, name string) (version string, ok bool) {
	var m struct {
		Name    string          `json:"name"`
		Version string          `json:"version"`
		Bin     json.RawMessage `json:"bin"`
	}
	b, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil || json.Unmarshal(b, &m) != nil || m.Name != pkg || m.Version == "" {
		return "", false
	}
	var one string
	if json.Unmarshal(m.Bin, &one) == nil {
		// a single command has the package's name, its scope left out
		return m.Version, one != "" && pkg[strings.LastIndex(pkg, "/")+1:] == name
	}
	var cmds map[string]string
	return m.Version, json.Unmarshal(m.Bin, &cmds) == nil && cmds[name] != ""
}

// NPMCache is npm's cache folder on goos: $npm_config_cache, else the cache
// the user's npmrc sets, else %LOCALAPPDATA%\npm-cache on Windows and ~/.npm
// elsewhere.
func NPMCache(goos string) string {
	home, _ := os.UserHomeDir()
	set := []func() string{
		func() string { return appdir.Getenv("NPM_CONFIG_CACHE") },
		func() string { return os.Getenv("npm_config_cache") },
		func() string {
			rc := filepath.Join(home, ".npmrc")
			for _, k := range []string{"npm_config_userconfig", "NPM_CONFIG_USERCONFIG"} {
				if f := os.Getenv(k); filepath.IsAbs(f) {
					rc = f
				}
			}
			return NPMRC(rc, "cache", os.Getenv)
		},
	}
	for _, f := range set {
		v := f()
		if rest, ok := strings.CutPrefix(filepath.ToSlash(v), "~/"); ok {
			return filepath.Join(home, filepath.FromSlash(rest))
		}
		if filepath.IsAbs(v) {
			return filepath.Clean(v)
		}
	}
	if goos != "windows" {
		return filepath.Join(home, ".npm")
	}
	if d := appdir.Getenv("LOCALAPPDATA"); d != "" {
		return filepath.Join(d, "npm-cache")
	}
	return filepath.Join(home, "npm-cache")
}

// NPMRC is what an npmrc file sets key to, "" when it doesn't or can't be
// read: ini lines, ; and # comments, a quoted value unquoted, ${VAR} taken
// from env as npm does.
func NPMRC(f, key string, env func(string) string) string {
	b, err := os.ReadFile(f)
	if err != nil {
		return ""
	}
	v := ""
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == ';' || line[0] == '#' || line[0] == '[' {
			continue
		}
		k, val, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(k) != key {
			continue
		}
		val = strings.TrimSpace(val)
		if len(val) >= 2 && (val[0] == '"' || val[0] == '\'') && val[len(val)-1] == val[0] {
			val = val[1 : len(val)-1]
		}
		v = val // the last one wins, as in an ini file
	}
	return npmrcVars.ReplaceAllStringFunc(v, func(m string) string {
		return env(strings.TrimSuffix(m[2:len(m)-1], "?"))
	})
}

// npmrcVars are the references npm replaces in an npmrc value: ${VAR},
// and ${VAR?}, which is empty when VAR isn't set.
var npmrcVars = lazyre.New(`\$\{[^${}]+\}`)
