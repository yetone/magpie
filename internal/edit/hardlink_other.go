//go:build !windows

package edit

import (
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// ownMode is the mode of the file at st with everyone but its user left
// out. A group it was given to, one that isn't the user's own (Aside's
// group-writable models.json, #1499), keeps what it had: every other file
// has the user's own group, which on a Mac is every account's.
func ownMode(st os.FileInfo) fs.FileMode {
	mode := st.Mode().Perm() &^ 0o007
	if sys, ok := st.Sys().(*syscall.Stat_t); !ok || int(sys.Gid) == os.Getgid() {
		mode &^= 0o070
	}
	return mode
}

// othersRead reports whether others may read the file at st.
func othersRead(_ string, st os.FileInfo) bool { return ownMode(st) != st.Mode().Perm() }

// tighten takes the file at path, there as st says, from everyone but its
// user (ownMode). One that isn't this user's can't be, and stays.
func tighten(path string, st os.FileInfo) {
	if othersRead(path, st) {
		_ = os.Chmod(path, ownMode(st))
	}
}

// createTemp makes the temp file that is renamed over path. It is its
// user's alone until it is given the mode it is to have.
func createTemp(path string, _ bool) (*os.File, error) {
	return os.CreateTemp(filepath.Dir(path), tempPattern(path))
}

// makeDir makes dir, a private one its user's alone to open.
func makeDir(dir string, private bool) error {
	if private {
		return os.MkdirAll(dir, 0o700)
	}
	return os.MkdirAll(dir, 0o755)
}

// hardLinked reports whether the file at path has other names too. Where
// the system gives no link count it is taken to have none.
func hardLinked(path string) bool {
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && st.Nlink > 1
}

// keepGroup gives the temp file that replaces the file at st the group
// that file had: a new file takes its folder's group, so a config shared
// with a group (Aside's group-writable models.json, #1499) would lose it on
// the rename. A group the user can't give is left as it was made.
func keepGroup(tmp *os.File, st os.FileInfo) {
	old, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return
	}
	now, err := tmp.Stat()
	if err != nil {
		return
	}
	if cur, ok := now.Sys().(*syscall.Stat_t); ok && cur.Gid != old.Gid {
		_ = tmp.Chown(-1, int(old.Gid))
	}
}
