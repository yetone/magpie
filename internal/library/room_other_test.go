//go:build !windows

package library

import "syscall"

// errDiskFull is what a write the disk has no room for fails with.
var errDiskFull error = syscall.ENOSPC
