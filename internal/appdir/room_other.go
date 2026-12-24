//go:build !windows

package appdir

import "golang.org/x/sys/unix"

// DiskFree is how many bytes dir's disk has free for this user, false when
// that can't be told.
func DiskFree(dir string) (int64, bool) {
	var st unix.Statfs_t
	if unix.Statfs(dir, &st) != nil {
		return 0, false
	}
	return int64(st.Bavail) * int64(st.Bsize), true
}
