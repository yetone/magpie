//go:build darwin || linux

package helperexe

import (
	"os"
	"syscall"
)

// Path is the small program, written where it can be run, for a plugin
// to start a helper as (MAGPIE_HELPER_EXE, internal/plugin): "" where
// the build carries none, or it can't be written or run there (a
// temporary folder mounted noexec).
func Path() string {
	if !Carried() {
		return ""
	}
	path, err := ready(os.TempDir(), bin, sum)
	if err != nil || syscall.Access(path, 1) != nil {
		return ""
	}
	return path
}
