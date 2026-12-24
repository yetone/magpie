package proc

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ErrNoTrash is TrashPath's when this system has no trash magpie can put a
// file in.
var ErrNoTrash = errors.New("this system has no trash magpie can use")

// OpenPath opens a file or a folder, by its absolute path, in the app this
// system has for it: a program runs. OpenBrowser is for an address.
func OpenPath(path string) error {
	if err := onDisk(path); err != nil {
		return err
	}
	return openPath(path)
}

// RevealPath shows a file or a folder in the file manager, where it is,
// and opens nothing.
func RevealPath(path string) error {
	if err := onDisk(path); err != nil {
		return err
	}
	return revealPath(path)
}

// TrashPath moves a file or a folder to the system's trash, where its
// owner can take it back from. It never deletes: with no trash it is
// ErrNoTrash.
func TrashPath(path string) error {
	if err := onDisk(path); err != nil {
		return err
	}
	return trashPath(path)
}

// HasTrash is whether this system has a trash for TrashPath at all. A
// single file can still be refused: a disk of its own may have none.
func HasTrash() bool { return hasTrash() }

// onDisk: path is absolute, so no opener takes it for an option or an
// address, and there.
func onDisk(path string) error {
	if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
		return fmt.Errorf("%q isn't an absolute path", path)
	}
	_, err := os.Lstat(path)
	return err
}

// ran runs cmd to its end, its error with what it said.
func ran(cmd *exec.Cmd) error {
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	if said := strings.TrimSpace(string(out)); said != "" {
		return fmt.Errorf("%s: %w: %s", filepath.Base(cmd.Path), err, said)
	}
	return fmt.Errorf("%s: %w", filepath.Base(cmd.Path), err)
}
