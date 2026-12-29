//go:build darwin || linux

package testenv

import (
	"testing"

	"golang.org/x/sys/unix"
)

func changeStamp(t *testing.T, path string) int64 {
	t.Helper()
	var st unix.Stat_t
	if err := unix.Stat(path, &st); err != nil {
		t.Fatal(err)
	}
	return st.Ctim.Nano()
}
