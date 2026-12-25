//go:build !windows

package proc

import (
	"os"
	"path/filepath"
	"slices"
)

// A Node version manager keeps one folder per version, and a terminal runs
// the one it was told to use, not the one whose name sorts last. magpie
// picked nvm's "newest-looking" folder by name, and in plain string order
// v9.11.2 comes after v22.12.0: a codex, claude or gemini installed under a
// Node the terminal doesn't use was found, run and updated in place of the
// terminal's (found while answering 悠悠哥 on Discord, 9f407cafa). The
// folders are taken in the order a terminal would reach them instead: the
// manager's default first, then the highest version.

// nvmDir is nvm's folder: $NVM_DIR as the profile sets it, else ~/.nvm.
func nvmDir(home string) string {
	if d := os.Getenv("NVM_DIR"); filepath.IsAbs(d) {
		return d
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".nvm")
}

// nodeDirs are the folders this user's Nodes are in, node in each: every
// version nvm, fnm, mise, asdf, volta, n, nodenv and nodebrew keep, each
// Node of Homebrew's, linked or not (node@24 is only under opt), and the
// folders the plain installers use.
func nodeDirs() []string {
	home, _ := os.UserHomeDir()
	or := func(k string, def ...string) string {
		if d := os.Getenv(k); filepath.IsAbs(d) {
			return d
		}
		return filepath.Join(def...)
	}
	var dirs []string
	keep := func(root string) {
		if filepath.IsAbs(root) {
			dirs = append(dirs, nodeBins(root)...)
		}
	}
	keep(filepath.Join(nvmDir(home), "versions", "node"))
	data := or("XDG_DATA_HOME", home, ".local", "share")
	for _, d := range slices.Compact([]string{or("FNM_DIR", data, "fnm"), filepath.Join(home, ".local", "share", "fnm"), filepath.Join(home, "Library", "Application Support", "fnm"), filepath.Join(home, ".fnm")}) {
		if filepath.IsAbs(d) {
			dirs = append(dirs, fnmBins(d)...)
		}
	}
	keep(filepath.Join(or("MISE_DATA_DIR", data, "mise"), "installs", "node"))
	keep(filepath.Join(or("ASDF_DATA_DIR", home, ".asdf"), "installs", "nodejs"))
	keep(filepath.Join(or("VOLTA_HOME", home, ".volta"), "tools", "image", "node"))
	keep(filepath.Join(or("NODENV_ROOT", home, ".nodenv"), "versions"))
	keep(filepath.Join(or("NODEBREW_ROOT", home, ".nodebrew"), "node"))
	if d := os.Getenv("N_PREFIX"); filepath.IsAbs(d) {
		keep(filepath.Join(d, "n", "versions", "node"))
	}
	for _, d := range SystemDirs("/usr/local/n/versions/node") {
		keep(d)
	}
	for _, d := range SystemDirs("/opt/homebrew/opt", "/usr/local/opt", "/home/linuxbrew/.linuxbrew/opt") {
		dirs = append(dirs, linkedNodes(d, "node", "bin")...)
	}
	return append(dirs, SystemDirs("/opt/homebrew/bin", "/usr/local/bin", "/home/linuxbrew/.linuxbrew/bin", "/opt/local/bin", "/usr/bin")...)
}
