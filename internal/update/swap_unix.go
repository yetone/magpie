//go:build !windows

package update

import (
	"os"
	"path/filepath"
)

// replaceFile moves from to to over whatever is there, in one rename, and
// syncs the folder so a power cut after it finds the new file at to.
func replaceFile(from, to string) error {
	if err := os.Rename(from, to); err != nil {
		return err
	}
	syncDir(to)
	return nil
}

// syncDir has a rename to path's folder on disk.
func syncDir(path string) {
	if d, err := os.Open(filepath.Dir(path)); err == nil {
		d.Sync()
		d.Close()
	}
}
