package proc

import "os"

func openPath(path string) error   { return ran(Command("/usr/bin/open", path)) }
func revealPath(path string) error { return ran(Command("/usr/bin/open", "-R", path)) }

// trashPath uses macOS's own trash command, there since macOS 14.
func trashPath(path string) error {
	if !hasTrash() {
		return ErrNoTrash
	}
	return ran(Command(trashBin, path))
}

const trashBin = "/usr/bin/trash"

func hasTrash() bool {
	_, err := os.Stat(trashBin)
	return err == nil
}
