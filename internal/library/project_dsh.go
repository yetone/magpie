package library

import (
	"os"
	"path/filepath"
)

// dshProjectRoot names the ancestor dsh uses instead of this project folder
// for skills (#5172). Its findProjectRoot checks .git's existence alone,
// including worktree files; without one it uses the starting folder
func dshProjectRoot(dir string) string {
	for d := filepath.Clean(dir); ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			if d != filepath.Clean(dir) {
				return d
			}
			return ""
		}
		if filepath.Dir(d) == d {
			return ""
		}
	}
}
