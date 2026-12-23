package proc

import "os"

func openPath(path string) error   { return ran(Command("/usr/bin/open", path)) }
func revealPath(path string) error { return ran(Command("/usr/bin/open", "-R", path)) }

// trashPath uses macOS's own trash command, there since macOS 14.
func trashPath(path string) error {
	const bin = "/usr/bin/trash"
	if _, err := os.Stat(bin); err != nil {
		return ErrNoTrash
	}
	return ran(Command(bin, path))
}
