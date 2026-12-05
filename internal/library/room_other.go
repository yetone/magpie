//go:build !windows

package library

import (
	"errors"
	"syscall"

	"golang.org/x/sys/unix"
)

// noSpace is whether err is a write the disk had no room for, or one over
// the user's quota there.
func noSpace(err error) bool {
	return errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT)
}

// diskFree is how many bytes dir's disk has free for this user.
func diskFree(dir string) (int64, bool) {
	var st unix.Statfs_t
	if unix.Statfs(dir, &st) != nil {
		return 0, false
	}
	return int64(st.Bavail) * int64(st.Bsize), true
}
