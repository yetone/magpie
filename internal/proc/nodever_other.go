//go:build !windows

package proc

import (
	"os"
	"path/filepath"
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
