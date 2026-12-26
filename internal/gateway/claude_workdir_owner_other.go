//go:build !windows

package gateway

import (
	"os"
	"strconv"
	"syscall"
)

// mkWorkDir makes the work folder, for the user alone.
func mkWorkDir(dir string) error { return os.MkdirAll(dir, 0o700) }

// ownedByMe says the folder belongs to the user magpie runs as.
func ownedByMe(_ string, fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}

// othersCanWrite says the group or anyone else may write in the folder.
func othersCanWrite(fi os.FileInfo) bool { return fi.Mode().Perm()&0o022 != 0 }

// claudeWorkName is the work folder's name in the temp folder, which on
// Linux every user shares.
func claudeWorkName() string { return "claude-work-" + strconv.Itoa(os.Getuid()) }
