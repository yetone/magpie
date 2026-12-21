//go:build linux

package netfs

import (
	"os"
	"syscall"
)

func init() {
	statfs = func(path string) (uint32, error) {
		var st syscall.Statfs_t
		if err := syscall.Statfs(path, &st); err != nil {
			return 0, err
		}
		// f_type is int64, int32 or uint32 by architecture: its low 32
		// bits are the magic either way
		return uint32(st.Type), nil
	}
	mountinfo = func() ([]byte, error) { return os.ReadFile("/proc/self/mountinfo") }
}
