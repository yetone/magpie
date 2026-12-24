package edit

import (
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/yetone/magpie/internal/filememo"
)

// Once runs fn, which makes one change to the file at path in several
// edits, and writes the file once, holding all of them. Written edit by
// edit the file is, in between, one nobody asked for: an agent that reads
// or saves it then (Droid saves its settings.json as it runs) takes half
// the change, a model with no provider, say, and keeps it (#11288).
//
// fn makes its edits on file, a copy of path's text in memory under a name
// of its own, with this package's functions: what one writes the next
// reads, and with Remove the file goes. Anything else reading path
// meanwhile sees it as it was. Nothing is written when fn fails, or edits
// nothing. fn is short and on one goroutine: what another app writes to
// path while it runs is written over, as it is between any edit's read and
// its write.
//
// file names nothing on the disk, so os.Stat and the like don't find it,
// and what is kept by path (the stash) is kept by path, not file.
func Once(path string, fn func(file string) error) error {
	return OnceEach([]string{path}, func(files []string) error { return fn(files[0]) })
}

// OnceEach is Once for a change to several files: fn makes its edits on
// files, the text of each of paths in the same order, and each file it
// edited is written once, in that order. When one can't be written, those
// written before it are put back.
func OnceEach(paths []string, fn func(files []string) error) error {
	ds, files := make([]*draft, len(paths)), make([]string, len(paths))
	for i, path := range paths {
		raw, err := Read(path)
		if err != nil {
			return err
		}
		ds[i] = &draft{data: raw, there: raw != nil, was: raw != nil}
		files[i] = filepath.Join(filepath.Dir(path), draftMark+strconv.FormatUint(draftN.Add(1), 10), filepath.Base(path))
		drafts.Store(files[i], ds[i])
		defer drafts.Delete(files[i])
	}
	if err := fn(files); err != nil {
		for i, file := range files {
			if strings.Contains(err.Error(), file) {
				err = &draftError{err, file, paths[i]}
			}
		}
		return err
	}
	var edited []string
	for i, d := range ds {
		if d.edited {
			edited = append(edited, paths[i])
		}
	}
	save := func() error {
		for i, d := range ds {
			if err := d.save(paths[i]); err != nil {
				return err
			}
		}
		return nil
	}
	if len(edited) < 2 {
		return save()
	}
	return Atomically(save, edited...)
}

// save writes what fn made of the file at path.
func (d *draft) save(path string) error {
	switch {
	case !d.edited:
		return nil
	case d.there:
		return WriteAtomic(path, d.data)
	case d.was:
		return Remove(path)
	}
	return nil // made and taken away again
}

// draftMark begins the folder of every file Once edits in memory, and no
// folder's on a disk: no system takes a NUL in a path.
const draftMark = "\x00once-"

var (
	drafts sync.Map // the files Once is editing: name to *draft
	draftN atomic.Uint64
)

// draft is a file's text while Once's fn edits it.
type draft struct {
	data   []byte
	there  bool // the file is one, with or without text
	was    bool // and was one before
	edited bool
	parsed map[string]any // what readKept made of data, by kind
}

// draftOf is the draft path names, nil for a file on the disk.
func draftOf(path string) *draft {
	if !strings.Contains(path, draftMark) {
		return nil
	}
	d, _ := drafts.Load(path)
	of, _ := d.(*draft)
	return of
}

// read is the text, as Read has it: nil for a file not there, not nil for
// an empty one, and the caller's own to change.
func (d *draft) read() []byte {
	if !d.there {
		return nil
	}
	return append([]byte{}, d.data...)
}

func (d *draft) write(data []byte) { d.data, d.there, d.edited, d.parsed = data, true, true, nil }

func (d *draft) remove() { d.data, d.there, d.edited, d.parsed = nil, false, true, nil }

// readKept is filememo.Read, and the same of a draft: parse of its text,
// made once each time that changes.
func readKept[T any](kind, path string, parse func([]byte) (T, error)) (T, error) {
	d := draftOf(path)
	if d == nil {
		return filememo.Read(kind, path, parse)
	}
	var zero T
	if !d.there {
		return zero, &fs.PathError{Op: "open", Path: path, Err: fs.ErrNotExist}
	}
	if v, ok := d.parsed[kind].(T); ok {
		return v, nil
	}
	v, err := parse(d.data)
	if err != nil {
		return zero, err
	}
	if d.parsed == nil {
		d.parsed = map[string]any{}
	}
	d.parsed[kind] = v
	return v, nil
}

// draftError is an edit's error saying the file's own path, not its draft's.
type draftError struct {
	err        error
	file, path string
}

func (e *draftError) Error() string { return strings.ReplaceAll(e.err.Error(), e.file, e.path) }
func (e *draftError) Unwrap() error { return e.err }
