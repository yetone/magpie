package update

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// swapFiles trades what a and b name in one step (renamex_np's
// RENAME_SWAP, APFS and HFS+), so neither name is ever missing: Install
// puts the new app in place of the running one this way. errNoSwap when
// the volume can't (a share, FAT), for the caller's two renames.
func swapFiles(a, b string) error {
	err := unix.RenamexNp(a, b, unix.RENAME_SWAP)
	if errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOSYS) {
		return errNoSwap
	}
	if err != nil {
		return &os.LinkError{Op: "swap", Old: a, New: b, Err: err}
	}
	syncDir(b)
	return nil
}
