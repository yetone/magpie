//go:build !darwin && !linux && !windows

package proc

import "path/filepath"

func openPath(path string) error   { return ran(Command("xdg-open", path)) }
func revealPath(path string) error { return openPath(filepath.Dir(path)) }
func trashPath(string) error       { return ErrNoTrash }
func hasTrash() bool               { return false }
