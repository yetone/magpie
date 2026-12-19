package proc

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Node version managers' folders read the same on every system: the
// version folders a manager keeps, highest first, and fnm's Windows layout
// (fnmWin*), which magpie's own PATH and FindTool use on Windows and the
// tests take on any system.

// nodeVersions are the names of the version folders under root that have
// a folder bin (root/<version>/<bin>), highest version first (nodeVersionLess); a name that is
// no version (mise's "lts", "latest") after every one that is.
func nodeVersions(root, bin string) []string {
	es, _ := os.ReadDir(root)
	var names []string
	for _, e := range es {
		if st, err := os.Stat(filepath.Join(root, e.Name(), bin)); err == nil && st.IsDir() {
			names = append(names, e.Name())
		}
	}
	slices.SortStableFunc(names, func(a, b string) int {
		switch {
		case nodeVersionLess(b, a):
			return -1
		case nodeVersionLess(a, b):
			return 1
		}
		return strings.Compare(a, b)
	})
	return names
}

// parseNodeVersion reads v22.12.0 (or 22.12.0, mise's, or 22, a partial
// one) as its numbers; false for a name that isn't one.
func parseNodeVersion(s string) ([3]int, int, bool) {
	var v [3]int
	parts := strings.Split(strings.TrimPrefix(s, "v"), ".")
	if len(parts) > 3 || parts[0] == "" {
		return v, 0, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return v, 0, false
		}
		v[i] = n
	}
	return v, len(parts), true
}

// nodeVersionLess says a is a lower version than b, by number: v9 before
// v22. A name that is no version is lower than one that is.
func nodeVersionLess(a, b string) bool {
	va, _, oka := parseNodeVersion(a)
	vb, _, okb := parseNodeVersion(b)
	if oka != okb {
		return okb
	}
	return oka && slices.Compare(va[:], vb[:]) < 0
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// fnm on Windows (#2685). A version's programs are in its installation
// folder itself — node-versions\<v>\installation\node.exe, npx.cmd — with
// no bin under it as on macOS and Linux, and aliases\default is a junction
// to the default version's installation folder (fnm's symlink_dir is
// junction::create there). A terminal set up with `fnm env` has its own
// link to aliases\default first on PATH, so its node, npx and the npm
// shims beside them are found; magpie, started from the Start menu, has
// the registry's PATH only and had none of them. An npx.cmd run by its
// full path started too, but the package it fetched runs `node` from
// PATH, and the server died with cmd's "'node' is not recognized".

// fnmWinRoots are the folders fnm keeps its Node versions in on Windows
// that exist here, the one fnm uses first: FNM_DIR, else its default,
// the data folder's fnm (etcetera's Windows data_dir, home\AppData\Roaming,
// which APPDATA names), else the legacy ~\.fnm.
func fnmWinRoots(home, appdata, fnmDir string) []string {
	var roots []string
	if filepath.IsAbs(fnmDir) {
		roots = append(roots, fnmDir)
	}
	if filepath.IsAbs(appdata) {
		roots = append(roots, filepath.Join(appdata, "fnm"))
	}
	if filepath.IsAbs(home) {
		roots = append(roots, filepath.Join(home, "AppData", "Roaming", "fnm"), filepath.Join(home, ".fnm"))
	}
	var have []string
	for _, r := range roots {
		if isDir(r) && !slices.ContainsFunc(have, func(h string) bool { return strings.EqualFold(h, r) }) {
			have = append(have, r)
		}
	}
	return have
}

// fnmWinBins are the folders of the Node versions fnm keeps in dir on
// Windows: the default alias's (aliases\default, as it stands: a junction
// Stat follows) first, then each installation folder, newest first.
func fnmWinBins(dir string) []string {
	var bins []string
	if def := filepath.Join(dir, "aliases", "default"); isDir(def) {
		bins = append(bins, def)
	}
	root := filepath.Join(dir, "node-versions")
	for _, n := range nodeVersions(root, "installation") {
		bins = append(bins, filepath.Join(root, n, "installation"))
	}
	return bins
}

// fnmWinUse is the folder of fnm's Node in dir a terminal gets on Windows:
// the default alias's; with no default alias, the highest installed. ""
// when the default leads nowhere: fnm's "system" alias points at a folder
// that can't exist (Z:\_fnm_\...), and such a terminal runs the system's
// Node, which PATH has already.
func fnmWinUse(dir string) string {
	def := filepath.Join(dir, "aliases", "default")
	if isDir(def) {
		return def
	}
	if _, err := os.Lstat(def); err == nil {
		return ""
	}
	root := filepath.Join(dir, "node-versions")
	if ns := nodeVersions(root, "installation"); len(ns) > 0 {
		return filepath.Join(root, ns[0], "installation")
	}
	return ""
}

// fnmWinPath is the folder of fnm's Node a terminal gets, in the root fnm
// uses (fnmWinRoots, fnmWinUse); none when fnm isn't here.
func fnmWinPath(home, appdata, fnmDir string) []string {
	if roots := fnmWinRoots(home, appdata, fnmDir); len(roots) > 0 {
		if d := fnmWinUse(roots[0]); d != "" {
			return []string{d}
		}
	}
	return nil
}

// addPath adds the folders PATH lacks, after the ones it has.
func addPath(dirs []string) {
	cur := filepath.SplitList(os.Getenv("PATH"))
	seen := map[string]bool{}
	for _, d := range cur {
		seen[d] = true
	}
	for _, d := range dirs {
		if d != "" && filepath.IsAbs(d) && !seen[d] {
			seen[d] = true
			cur = append(cur, d)
		}
	}
	os.Setenv("PATH", strings.Join(cur, string(os.PathListSeparator)))
}

// nvmBins are the bin folders of the Node versions nvm keeps in dir, the
// one a terminal gets first (nvmDefault), then the rest newest first.
// system is true when nvm's default is the system's Node, which a
// terminal then runs, and none of these.
func nvmBins(dir string) (bins []string, def string, system bool) {
	root := filepath.Join(dir, "versions", "node")
	names := nodeVersions(root, "bin")
	def, system = nvmDefault(dir, names)
	for _, n := range names {
		bins = append(bins, filepath.Join(root, n, "bin"))
	}
	if def != "" {
		def = filepath.Join(root, def, "bin")
		bins = slices.DeleteFunc(bins, func(b string) bool { return b == def })
		bins = append([]string{def}, bins...)
	}
	return bins, def, system
}

// nvmDefault is the installed version (one of names, highest first) nvm's
// default alias resolves to, as nvm.sh does when a shell loads it
// (nvm_auto use → nvm_resolve_local_alias default): alias/default, then
// each alias it names in turn (lts/* → lts/jod → v22.20.0, node, stable),
// a cycle being none; "node" and "stable" the highest installed; a partial
// version (22, v22.1) the highest installed that it starts; a full one
// itself when it is installed (its bin/node there). "" when the default
// isn't set or names nothing installed (nvm then puts no Node on PATH), or
// is the system's Node, which system says.
func nvmDefault(dir string, names []string) (string, bool) {
	alias := filepath.Join(dir, "alias")
	cur, seen := "default", map[string]bool{"default": true}
	for {
		next := nvmAlias(alias, cur)
		if next == "" {
			break
		}
		if seen[next] {
			return "", false // nvm's ∞
		}
		seen[next] = true
		cur = next
	}
	if cur == "default" {
		return "", false
	}
	installed := func(n string) bool {
		st, err := os.Stat(filepath.Join(dir, "versions", "node", n, "bin", "node"))
		return err == nil && !st.IsDir() && st.Mode()&0o111 != 0
	}
	switch cur {
	case "system":
		return "", true
	case "node", "stable":
		for _, n := range names {
			if _, _, ok := parseNodeVersion(n); ok && strings.HasPrefix(n, "v") {
				return n, false
			}
		}
		return "", false
	}
	// nvm_ensure_version_prefix: 22 → v22
	if cur[0] >= '0' && cur[0] <= '9' {
		cur = "v" + cur
	}
	if _, parts, ok := parseNodeVersion(cur); !ok || !strings.HasPrefix(cur, "v") {
		return "", false // iojs, unstable, N/A, ∞: no Node of versions/node
	} else if parts == 3 {
		if installed(cur) {
			return cur, false
		}
		return "", false
	}
	// nvm_ls v22 matches v22.*, v22.1 matches v22.1.*, newest last
	for _, n := range names {
		if strings.HasPrefix(n, strings.TrimSuffix(cur, ".")+".") {
			return n, false
		}
	}
	return "", false
}

// nvmAlias is what nvm's alias name holds, nvm_alias: the first line of
// alias/<name> with something on it, after nvm_normalize_lts turns
// lts/-1 into the LTS line before the newest. "" when there is no such
// alias.
func nvmAlias(alias, name string) string {
	if n, ok := strings.CutPrefix(name, "lts/-"); ok {
		k, err := strconv.Atoi(n)
		if err != nil || k < 1 {
			return ""
		}
		es, _ := os.ReadDir(filepath.Join(alias, "lts"))
		var ls []string
		for _, e := range es {
			ls = append(ls, e.Name())
		}
		slices.Sort(ls) // `ls`, whose order nvm takes
		i := len(ls) - (k + 1)
		if i < 0 {
			i = 0
		}
		if len(ls) == 0 || ls[i] == "*" {
			return ""
		}
		name = "lts/" + ls[i]
	}
	if name == "" || strings.Contains(name, "..") {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(alias, filepath.FromSlash(name)))
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}

// fnmBins are the bin folders of the Node versions fnm keeps in dir, the
// default alias's (aliases/default, a link to the version's folder) first,
// then the rest newest first.
func fnmBins(dir string) []string {
	root := filepath.Join(dir, "node-versions")
	if _, err := os.Stat(root); errors.Is(err, fs.ErrNotExist) {
		// no fnm here: nothing to list, and the default alias is under
		// root or not taken. Resolving it walked every folder up to dir,
		// ~12 lstats a look stamp for the two folders fnm may use.
		return nil
	}
	var bins []string
	for _, n := range nodeVersions(root, filepath.Join("installation", "bin")) {
		bins = append(bins, filepath.Join(root, n, "installation", "bin"))
	}
	if to, err := filepath.EvalSymlinks(filepath.Join(dir, "aliases", "default")); err == nil {
		if real, err := filepath.EvalSymlinks(root); err == nil {
			if rel, err := filepath.Rel(real, to); err == nil && !strings.HasPrefix(rel, "..") {
				def := filepath.Join(root, rel, "bin")
				if isDir(def) {
					bins = slices.DeleteFunc(bins, func(b string) bool { return b == def })
					bins = append([]string{def}, bins...)
				}
			}
		}
	}
	return bins
}

// nodeBins are the bin folders of a manager that keeps each version as
// root/<version>/bin (mise's installs), newest first.
func nodeBins(root string) []string {
	var bins []string
	for _, n := range nodeVersions(root, "bin") {
		bins = append(bins, filepath.Join(root, n, "bin"))
	}
	return bins
}

// UnixNodeBins are the bin folders of the Node versions the managers in a
// Linux or macOS home keep, read from any system (a WSL distro's home from
// Windows): nvm's (~/.nvm), fnm's (~/.local/share/fnm, macOS's
// ~/Library/Application Support/fnm, the legacy ~/.fnm), mise's and
// asdf's. Each manager's default comes first where it names one, then the
// highest version.
func UnixNodeBins(home string) []string {
	if home == "" {
		return nil
	}
	bins, _, _ := nvmBins(filepath.Join(home, ".nvm"))
	for _, d := range []string{".local/share/fnm", "Library/Application Support/fnm", ".fnm"} {
		bins = append(bins, fnmBins(filepath.Join(home, filepath.FromSlash(d)))...)
	}
	bins = append(bins, nodeBins(filepath.Join(home, ".local", "share", "mise", "installs", "node"))...)
	return append(bins, nodeBins(filepath.Join(home, ".asdf", "installs", "nodejs"))...)
}
