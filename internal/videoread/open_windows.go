package videoread

import (
	"context"
	"errors"
	"os"

	"golang.org/x/sys/windows"

	"github.com/yetone/magpie/internal/proc"
)

// openFile opens path to read, and lets no one write, move or delete the
// file while it is open: that is what keeps its path naming it.
func openFile(path string) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil,
		windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		return nil, errors.New("another app is writing to it: try again when that has finished")
	}
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

// pin names the opened file by the path Windows has for it, its links
// followed, so a link pointed elsewhere since is not.
func (s *source) pin(context.Context) (err error) {
	s.path, err = proc.HandlePath(windows.Handle(s.file.Fd()))
	return err
}
