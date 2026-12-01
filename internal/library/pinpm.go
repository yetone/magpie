package library

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/proc"
)

// Pi finds a user package of settings.json's `npm:<name>` in its own npm
// folder (<agentDir>/npm/node_modules), else where `npm root -g` points
// (getNpmInstallPath and getLegacyGlobalNpmInstallPath in
// dist/core/package-manager.js, @earendil-works/pi-coding-agent 0.99 to
// 1.7): a package installed with npm install -g beside it is used as it
// is, and Pi installs no copy of its own. `npm root -g` is the global
// folder of the Node a terminal runs, and with a Node version manager
// that folder is the manager's: billion-context installed with fnm's npm
// is in ~/.local/share/fnm/node-versions/<v>/installation/lib/node_modules
// (macOS: ~/Library/Application Support/fnm/…), where Pi loads it, while
// magpie looked only in npm's default folders and the Library showed it
// not installed (@wangdepan on X). So the Nodes of every manager magpie
// knows are read, each as npm reads where its global folder is
// (npmGlobalRoot), without running npm.

// npmRootsIn are the global node_modules folders of the Nodes in dirs
// (bin folders, or on Windows the folders node.exe is in), the first
// one's first: each Node's npmGlobalRoot. A dir with no Node, or whose
// node is a version manager's shim (mise's link to mise, asdf's script),
// gives none: the shim's own folder is no Node's.
func npmRootsIn(dirs []string, home string, windows bool, env func(string) string, at func(string) string) []string {
	var out []string
	for _, d := range dirs {
		if p := nodePrefix(d, windows); p != "" {
			if r := npmGlobalRoot(p, home, windows, env, at); r != "" {
				out = append(out, r)
			}
		}
	}
	return out
}

// nodePrefix is the prefix of the Node in the folder d, as npm computes
// it from node's own path (process.execPath, links followed): the folder
// above its bin, or on Windows the folder node.exe is in. "" when d has
// no node, or one that is a link to another program (a shim).
func nodePrefix(d string, windows bool) string {
	name := "node"
	if windows {
		name = "node.exe"
	}
	if d == "" || !filepath.IsAbs(d) {
		return ""
	}
	real, err := proc.RealPath(filepath.Join(d, name))
	if err != nil || !strings.EqualFold(filepath.Base(real), name) {
		return ""
	}
	if st, err := os.Stat(real); err != nil || !st.Mode().IsRegular() {
		return ""
	}
	if windows {
		return filepath.Dir(real)
	}
	bin := filepath.Dir(real)
	if filepath.Base(bin) != "bin" {
		return ""
	}
	return filepath.Dir(bin)
}

// npmGlobalRoot is where `npm root -g` points for the Node at prefix:
// npm's prefix setting, read in npm's order (@npmcli/config: the
// environment's npm_config_prefix, the user's ~/.npmrc or
// $npm_config_userconfig, the global <prefix>/etc/npmrc or
// $npm_config_globalconfig, npm's own npmrc beside it, which Homebrew's
// Node and Node.js's Windows installer set), else prefix itself; then its
// lib/node_modules, node_modules on Windows. home is the home the files
// are read in, env its variables, and at maps an absolute path a file
// names to where magpie opens it (a WSL distro's / from Windows), ""
// when it can't, and then there is no root: "".
func npmGlobalRoot(prefix, home string, windows bool, env func(string) string, at func(string) string) string {
	npmDir := filepath.Join(prefix, "lib", "node_modules", "npm")
	if windows {
		npmDir = filepath.Join(prefix, "node_modules", "npm")
	}
	set := envOr(env, "npm_config_prefix")
	if set == "" {
		var files []string
		if f := envOr(env, "npm_config_userconfig"); f != "" {
			files = append(files, at(f))
		} else if home != "" {
			files = append(files, filepath.Join(home, ".npmrc"))
		}
		if f := envOr(env, "npm_config_globalconfig"); f != "" {
			files = append(files, at(f))
		} else if prefix != "" {
			files = append(files, filepath.Join(prefix, "etc", "npmrc"))
		}
		if prefix != "" {
			files = append(files, filepath.Join(npmDir, "npmrc"))
		}
		for _, f := range files {
			if set = npmrcPrefix(f, env); set != "" {
				break
			}
		}
	}
	p := prefix
	if set != "" {
		if rest, ok := strings.CutPrefix(set, "~/"); ok {
			p = filepath.Join(home, filepath.FromSlash(rest))
		} else if filepath.IsAbs(set) || strings.HasPrefix(set, "/") {
			// a folder magpie can't open (a WSL distro's, named from
			// outside it) is no root at all, never the Node's own
			if p = at(set); p == "" {
				return ""
			}
		}
	}
	if windows {
		return filepath.Join(p, "node_modules")
	}
	return filepath.Join(p, "lib", "node_modules")
}

// envOr is the variable k of env, upper or lower case as npm takes it.
func envOr(env func(string) string, k string) string {
	if v := env(k); v != "" {
		return v
	}
	return env(strings.ToUpper(k))
}

// npmrcPrefix is the prefix an npmrc file sets, "" when it sets none or
// can't be read: ini lines, ; and # comments, a quoted value unquoted,
// ${VAR} taken from env as npm does.
func npmrcPrefix(f string, env func(string) string) string {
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
		if !ok || strings.TrimSpace(k) != "prefix" {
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

// localNpmRoots are the global folders of this machine's Nodes, in the
// order a terminal reaches them: PATH's, then the folders a user's tools
// are installed in (proc.UserBinDirs: Homebrew's, each Node of nvm, fnm
// and mise, a manager's default first), then on macOS and Linux asdf's
// Nodes too (proc.UnixNodeBins).
func localNpmRoots() []string {
	h := home()
	win := runtime.GOOS == "windows"
	dirs := filepath.SplitList(os.Getenv("PATH"))
	dirs = append(dirs, proc.UserBinDirs()...)
	if !win {
		dirs = append(dirs, proc.UnixNodeBins(h)...)
	}
	dirs = compactRoots(dirs)
	same := func(p string) string { return p }
	out := npmRootsIn(dirs, h, win, os.Getenv, same)
	// a prefix the user set is npm's global folder with no Node found too
	if r := npmGlobalRoot("", h, win, os.Getenv, same); filepath.IsAbs(r) && !slices.Contains(out, r) {
		out = append(out, r)
	}
	return out
}
