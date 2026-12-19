//go:build !unix

package agent

import (
	"errors"
	"io/fs"
	"os"
)

// statKind is what is at p, following links (statkind_unix.go).
func statKind(p string) (dir, ok bool) {
	st, err := os.Stat(p)
	if err != nil {
		return false, false
	}
	return st.IsDir(), true
}

// statGone is statKind, and whether nothing at all is at p
// (statkind_unix.go).
func statGone(p string) (dir, ok, gone bool) {
	st, err := os.Stat(p)
	if err != nil {
		return false, false, errors.Is(err, fs.ErrNotExist)
	}
	return st.IsDir(), true, false
}

// statFile is whether p, links followed, is a regular file.
func statFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}
