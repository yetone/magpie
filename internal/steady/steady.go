// Package steady reads and replaces files that another process may be
// replacing at that moment. On Windows a file being renamed over refuses
// to open, and one held open refuses to be renamed over, both for a
// moment ("Access is denied"): read as none, a file of accounts is no
// accounts, and the next write leaves them out. A file being renamed over
// is also, for a moment (two milliseconds seen), not there at all, to
// another process or thread: Stat and ReadThere wait that out for a file
// that was there. Elsewhere a rename is atomic and these are os.Stat,
// os.ReadFile and os.Rename.
package steady

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

// tries and pause bound the wait to half a second: what holds the file is
// another read or rename, done in milliseconds.
const (
	tries = 50
	pause = 10 * time.Millisecond
)

// goneTries and gonePause bound the wait on a file not there to 15ms or
// so: the moment a rename over it leaves is a couple of milliseconds, and
// a file that is really not there is waited on that long.
const (
	goneTries = 15
	gonePause = time.Millisecond
)

// errPathNotFound is Windows' ERROR_PATH_NOT_FOUND: a folder on the way to
// the file isn't there (ERROR_FILE_NOT_FOUND, 2, is the file alone).
const errPathNotFound = syscall.Errno(3)

// windows is whether files behave as Windows' do; a test sets it.
var windows = runtime.GOOS == "windows"

// stat, readFile and rename are os.Stat, os.ReadFile and os.Rename; a test
// stands in for them.
var (
	stat     = os.Stat
	readFile = os.ReadFile
	rename   = os.Rename
)

// gate keeps this process's own readers of a file and its own rename over
// it apart. On Windows the rename is refused for as long as any reader has
// the file open, and with requests reading it one after another it can be
// refused every time it tries: a sign-in's renewed tokens were then not
// saved. A rename waiting at the gate goes before the readers that come
// after it. It is held for one try at a time, never while a try's pause
// lasts, so another program holding the file keeps nobody here waiting.
type gate struct {
	sync.RWMutex
	users int // at the gate now; it goes with the last (gatesMu)
}

var (
	gatesMu sync.Mutex
	gates   = map[string]*gate{}
)

// at is the gate of the file at p, and what lets go of it.
func at(p string) (*gate, func()) {
	p = filepath.Clean(p)
	gatesMu.Lock()
	defer gatesMu.Unlock()
	g := gates[p]
	if g == nil {
		g = &gate{}
		gates[p] = g
	}
	g.users++
	return g, func() {
		gatesMu.Lock()
		defer gatesMu.Unlock()
		if g.users--; g.users == 0 {
			delete(gates, p)
		}
	}
}

// reading is one try at reading p, at its gate.
func reading(p string, f func() error) error {
	if !windows {
		return f()
	}
	g, leave := at(p)
	defer leave()
	g.RLock()
	defer g.RUnlock()
	return f()
}

// renaming is one try at a rename over p, at its gate.
func renaming(p string, f func() error) error {
	if !windows {
		return f()
	}
	g, leave := at(p)
	defer leave()
	g.Lock()
	defer g.Unlock()
	return f()
}

func retry(f func() error) error {
	err := f()
	for i := 0; err != nil && windows && !errors.Is(err, fs.ErrNotExist) && i < tries; i++ {
		time.Sleep(pause)
		err = f()
	}
	return err
}

// retryGone is retry, waiting out a moment of the file not there too,
// unless its folder isn't there either: nothing is being renamed into it.
// Most agents aren't installed, and the first look at each of their files
// waited the whole 15ms (#1665: ~22ms an agent each catalog sync, 2.6s a
// round of 116 on Windows).
func retryGone(f func() error) error {
	err := retry(f)
	for i := 0; err != nil && windows && errors.Is(err, fs.ErrNotExist) && !errors.Is(err, errPathNotFound) && i < goneTries; i++ {
		time.Sleep(gonePause)
		err = retry(f)
	}
	return err
}

// Stat is os.Stat of a file that was there: one being replaced is waited
// for, so it isn't taken for gone. A file not there costs the wait, so a
// caller asking again remembers it gone (filememo does).
func Stat(p string) (fs.FileInfo, error) {
	var fi fs.FileInfo
	err := retryGone(func() (err error) {
		fi, err = stat(p)
		return err
	})
	return fi, err
}

// ReadThere is ReadFile of a file just found there (Stat): not there now is
// it being replaced, waited out.
func ReadThere(p string) ([]byte, error) {
	var b []byte
	err := retryGone(func() error {
		return reading(p, func() (err error) {
			b, err = readFile(p)
			return err
		})
	})
	return b, err
}

// ReadThereInto is ReadThere into buf's room, grown when the file needs
// more: for a caller that reads one file again and again only to compare
// it, which a new buffer each time made the bulk of what magpie allocated
// as it started (a 1.5 MB config.toml read 150 times over).
func ReadThereInto(p string, buf []byte) ([]byte, error) {
	var b []byte
	err := retryGone(func() error {
		return reading(p, func() (err error) {
			b, err = readInto(p, buf[:0])
			return err
		})
	})
	return b, err
}

// readInto is os.ReadFile into buf; a test stands in for it.
var readInto = func(p string, buf []byte) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	for {
		if len(buf) == cap(buf) {
			buf = append(buf, 0)[:len(buf)]
		}
		n, err := f.Read(buf[len(buf):cap(buf)])
		buf = buf[:len(buf)+n]
		if err == io.EOF {
			return buf, nil
		}
		if err != nil {
			return nil, err
		}
	}
}

// ReadFile is os.ReadFile, waiting out a file being replaced.
func ReadFile(p string) ([]byte, error) {
	var b []byte
	err := retry(func() error {
		return reading(p, func() (err error) {
			b, err = readFile(p)
			return err
		})
	})
	return b, err
}

// Rename is os.Rename, waiting out a reader holding newpath open: this
// process's own let it by (gate), another's is tried again.
func Rename(oldpath, newpath string) error {
	return retry(func() error {
		return renaming(newpath, func() error { return rename(oldpath, newpath) })
	})
}

// Sync is (*os.File).Sync; a test stands in for it to make a flush fail.
var Sync = (*os.File).Sync

// createBeside makes the temp file that is renamed over path, its user's
// alone to open with mine.
var createBeside = func(path, pattern string, _ bool) (*os.File, error) {
	return os.CreateTemp(filepath.Dir(path), pattern)
}

// TempsBy has WriteFile make its temp files with f. On Windows a mode says
// nothing of who may read a file, and appdir, which knows what does, is
// built on this package.
func TempsBy(f func(path, pattern string, mine bool) (*os.File, error)) { createBeside = f }

// WriteFile replaces p with b, mode perm, through a temp file beside it
// that is flushed to the disk before it is renamed over p. A rename reaches
// the disk on its own schedule and the data behind it later: a Windows
// machine that went down between the two left logins.json and
// plugin-auth.json at their full length with every byte zero (#1505). A
// write or flush that fails removes the temp file and leaves p as it was.
// A write that is served takes the stale temps earlier writes left beside
// p when they died (RemoveStaleTemps) along with it.
func WriteFile(p string, b []byte, perm fs.FileMode) error {
	return WriteFrom(p, bytes.NewReader(b), perm)
}

// WriteFrom is WriteFile for what r reads, which needn't be held whole. A
// read that fails leaves p as it was.
func WriteFrom(p string, r io.Reader, perm fs.FileMode) error {
	tmp, err := createBeside(p, "."+filepath.Base(p)+".*", perm&0o077 == 0)
	if err != nil {
		return err
	}
	_, err = io.Copy(tmp, r)
	if err == nil {
		err = tmp.Chmod(perm)
	}
	if err == nil {
		err = Sync(tmp)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = Rename(tmp.Name(), p)
	}
	if err != nil {
		os.Remove(tmp.Name())
		return err
	}
	RemoveStaleTemps(p)
	return nil
}

// staleTemps is how long a temp file beside a file goes untouched before
// the next write of that file takes it for one a crash left. A write takes
// milliseconds, so a temp file that old belongs to no write still going on.
const staleTemps = 10 * time.Minute

// RemoveStaleTemps removes the temp files that earlier writes of path left
// beside it when they died or failed part way, once a later write has gone
// through: the file then holds newer text than any of them (#4938 — a
// start-up that exits mid-write left hundreds beside magpie's own files,
// and every file descriptor a directory watcher holds on them with it).
// One younger than staleTemps stays, as another write may still be using
// it. Should a write stall longer than that (a laptop asleep mid-write)
// and lose its temp file here, its rename fails and leaves the file as it
// was, or, writing in place, it only loses the spare copy of its text.
//
// Given several paths, it lists each folder once.
func RemoveStaleTemps(paths ...string) {
	bases := map[string]map[string]bool{}
	for _, p := range paths {
		dir := filepath.Dir(p)
		if bases[dir] == nil {
			bases[dir] = map[string]bool{}
		}
		bases[dir][filepath.Base(p)] = true
	}
	for dir, of := range bases {
		es, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range es {
			// ".<base>.<mid>": os.CreateTemp puts digits for the *: this
			// package's temps are digits alone, edit.WriteAtomic's digits
			// and ".tmp" (which the reaping of one file's temps takes with
			// the other's, the two writers sharing the folder); anything
			// else is another file's, say .models.yml.bak.1.tmp is
			// models.yml.bak's
			rest, ok := strings.CutPrefix(e.Name(), ".")
			if !ok {
				continue
			}
			rest, _ = strings.CutSuffix(rest, ".tmp")
			base := strings.TrimRight(rest, "0123456789")
			if len(base) == len(rest) || !strings.HasSuffix(base, ".") || !of[base[:len(base)-1]] {
				continue
			}
			if fi, err := e.Info(); err == nil && time.Since(fi.ModTime()) > staleTemps {
				_ = os.Remove(filepath.Join(dir, e.Name()))
			}
		}
	}
}
