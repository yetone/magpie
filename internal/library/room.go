package library

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"github.com/yetone/magpie/internal/appdir"
)

// A repository is downloaded and unpacked in the library's own folder, on
// the disk its skills go to, and never in the system's temp folder: that
// can be a small tmpfs or a quota'd folder, where a repository of a few
// tens of MB ran out of space with gigabytes free on the user's disk, and
// the error named a file deep in the tarball (atongrun on X:
// "no space left on device" on crates/live/assets/…).

// downloadsDir holds the downloads in use: a probe's, kept for the install
// that follows it, and a fetch's while it runs.
func downloadsDir() string { return filepath.Join(Dir(), ".downloads") }

// freeSpace is how many bytes dir's disk has free; a variable for tests.
var freeSpace = appdir.DiskFree

// createFile makes the file p of a download for writing, emptied; a
// variable for tests, which run out of space there.
var createFile = func(p string, mode os.FileMode) (io.WriteCloser, error) {
	return os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
}

// newDownload is a new, empty folder for a download in downloadsDir.
func newDownload() (string, error) {
	if err := os.MkdirAll(downloadsDir(), 0o755); err != nil {
		return "", roomFor("", err, 0)
	}
	tmp, err := os.MkdirTemp(downloadsDir(), skillTemp)
	if err != nil {
		return "", roomFor("", err, 0)
	}
	return tmp, nil
}

// NoRoomError is a download or an install that ran out of space on the
// disk of the library's folder: what it was, where, what it needed when
// that is known, and what is free.
type NoRoomError struct {
	What string // a repository, or "" for the library's files
	Dir  string // the folder written in
	Need int64  // bytes the whole needs, 0 when not known
	// AtLeast: Need is what was known when the space ran out, not the
	// whole
	AtLeast bool
	Free    int64 // bytes free there, -1 when not known
}

func (e *NoRoomError) Error() string {
	what := "the download"
	if e.What != "" {
		what = e.What
	}
	s := fmt.Sprintf("there isn't enough space on the disk for %s in %s", what, e.Dir)
	need := size(e.Need)
	if e.AtLeast {
		need = "at least " + need
	}
	switch {
	case e.Need > 0 && e.Free >= 0:
		s += fmt.Sprintf(": it needs %s, and %s is free", need, size(e.Free))
	case e.Need > 0:
		s += fmt.Sprintf(": it needs %s", need)
	case e.Free >= 0:
		s += fmt.Sprintf(": %s is free", size(e.Free))
	}
	return s + ". Free some space there and try again"
}

// roomFor is err as a NoRoomError for what in the library's folder when
// it is a disk that is full (or a quota spent), else err as it is. One
// that is a NoRoomError already is named what, and its free space is
// measured again: what was written is removed by then.
func roomFor(what string, err error, need int64) error {
	return roomIn(Dir(), what, err, need)
}

// roomIn is roomFor for the folder dir.
func roomIn(dir, what string, err error, need int64) error {
	var nr *NoRoomError
	if errors.As(err, &nr) {
		if nr.Dir != "" {
			dir = nr.Dir
		}
		again := noRoomIn(dir, what, nr.Need)
		again.AtLeast = nr.AtLeast
		return again
	}
	if err == nil || !noSpace(err) {
		return err
	}
	return noRoomIn(dir, what, need)
}

// noRoom is a NoRoomError for what in the library's folder, with the
// space free there now.
func noRoom(what string, need int64) *NoRoomError { return noRoomIn(Dir(), what, need) }

func noRoomIn(dir, what string, need int64) *NoRoomError {
	free := int64(-1)
	// the folder, or the nearest one above it there is yet
	for d := dir; ; d = filepath.Dir(d) {
		if n, ok := freeSpace(d); ok {
			free = n
			break
		}
		if filepath.Dir(d) == d {
			break
		}
	}
	return &NoRoomError{What: what, Dir: dir, Need: need, Free: free}
}

// size is n bytes as a person reads it: KB under a MB, one decimal under
// 10 MB.
func size(n int64) string {
	switch {
	case n < 1<<20:
		return strconv.FormatInt((n+1023)>>10, 10) + " KB"
	case n < 10<<20:
		return strconv.FormatFloat(float64(n)/(1<<20), 'f', 1, 64) + " MB"
	case n < 10<<30:
		return strconv.FormatInt((n+1<<19)>>20, 10) + " MB"
	}
	return strconv.FormatFloat(float64(n)/(1<<30), 'f', 1, 64) + " GB"
}
