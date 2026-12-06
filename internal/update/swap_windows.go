package update

import (
	"os"

	"golang.org/x/sys/windows"
)

// replaceFile moves from to to over whatever is there, in one rename that
// is on disk when it returns (MOVEFILE_WRITE_THROUGH): a power cut after it
// finds the new file at to, never a name with nothing behind it. Errors are
// os.Rename's, an *os.LinkError.
func replaceFile(from, to string) error {
	f, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
	}
	t, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
	}
	if err := windows.MoveFileEx(f, t, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH); err != nil {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: err}
	}
	return nil
}

// syncDir does nothing: MOVEFILE_WRITE_THROUGH has the rename on disk.
func syncDir(string) {}

// swapFiles is never one step here (see the darwin build).
func swapFiles(a, b string) error { return errNoSwap }
