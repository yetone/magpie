//go:build !windows

package videoread

import (
	"os"
	"syscall"
)

// openFile opens path to read. It doesn't wait for a named pipe's writer,
// so one is opened, seen for what it is, and turned away.
func openFile(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
