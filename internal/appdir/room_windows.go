//go:build windows

package appdir

import "golang.org/x/sys/windows"

// DiskFree is how many bytes dir's disk has free for this user, false when
// that can't be told.
func DiskFree(dir string) (int64, bool) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, false
	}
	var avail uint64
	if windows.GetDiskFreeSpaceEx(p, &avail, nil, nil) != nil {
		return 0, false
	}
	return int64(avail), true
}
