package sqlitedb

import "os"

// KeepPrivate makes path, a database of magpie's own about to be opened, its
// user's alone to read: before SQLite makes it, as SQLite gives the -wal and
// -shm files beside a database the mode it has when they are made, and what
// is written first is in the -wal. A mode set after the database was opened
// left those two for every account to read until its last connection closed.
// One that is there already is closed to the others, with the files beside it.
func KeepPrivate(path string) {
	// only ever a new file: closing one that SQLite has open in this
	// process would let go of the locks it holds on it
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600); err == nil {
		f.Close()
	}
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if fi, err := os.Stat(p); err == nil && fi.Mode().Perm()&0o077 != 0 {
			_ = os.Chmod(p, 0o600)
		}
	}
}
