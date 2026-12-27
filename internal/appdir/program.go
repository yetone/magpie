//go:build !windows

package appdir

import (
	"errors"
	"os"
)

// ErrOthersFolder is a folder another account of this computer may change
// what is in. Only Windows' check says it (program_windows.go).
var ErrOthersFolder = errors.New("another account on this computer can change what is in this folder")

// OthersFolder says nothing here: a file's mode says who may change it.
func OthersFolder(dir string) error { return nil }

// KeepProgram has nothing to keep here.
func KeepProgram(exe string, installed bool, beside ...string) error { return nil }

// OthersMayAdd says nothing here: a file's mode says who may change it.
func OthersMayAdd(dir string) bool { return false }

// MkdirProgram is os.MkdirAll.
func MkdirProgram(dir string) error { return os.MkdirAll(dir, 0o755) }

// CreateProgram is os.CreateTemp.
func CreateProgram(dir, pattern string) (*os.File, error) { return os.CreateTemp(dir, pattern) }

// TrustBeside is whether what is at path, beside the magpie at exe, may
// say how magpie runs: here it always may.
func TrustBeside(exe, path string) bool { return true }
