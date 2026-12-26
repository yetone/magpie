//go:build !windows

package appdir

import "os"

// MkdirTemp is os.MkdirTemp, for a folder only the user may open: it is
// 0700 here, wherever it is made. In magpie's code it stands in for
// os.MkdirTemp, which on Windows makes a folder open to whoever may open
// the one it is in (temp_windows.go).
func MkdirTemp(dir, pattern string) (string, error) { return os.MkdirTemp(dir, pattern) }

// CreateTemp is os.CreateTemp, for a file only the user may open, 0600.
func CreateTemp(dir, pattern string) (*os.File, error) { return os.CreateTemp(dir, pattern) }
