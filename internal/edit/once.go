package edit

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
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
	return OnceEach([]string{path}, func(files []string) error { return fn(files[0]) }, nil)
}

// OnceEach is Once for a change to several files: fn makes its edits on
// files, the text of each of paths in the same order, and each file it
// edited is written once, in that order; what RemoveLast takes away goes
// after them, the last of paths first. So a file that names another comes
// after it in paths: it never names one that isn't there. still, unless
// nil, is asked right before the i-th of paths is written, and its error
// ends the change there.
//
// When one can't be written, those written before it are put back, the last
// first, each only while it holds what it was just given: one another app
// has written since stays as that app left it (LeftError), and with it
// those before it, which it may name.
func OnceEach(paths []string, fn func(files []string) error, still func(i int) error) error {
	ds, files := make([]*draft, len(paths)), make([]string, len(paths))
	for i, path := range paths {
		raw, err := readNow(path)
		if err != nil {
			return err
		}
		ds[i] = &draft{path: path, was: raw, data: raw, there: raw != nil}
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
	var made []*change
	for i, d := range ds {
		if !d.edited || d.last || !d.there && d.was == nil && !d.name { // made and taken away again
			continue
		}
		var err error
		if still != nil {
			err = still(i)
		}
		if err == nil {
			var c *change
			if c, err = changeOf(paths[i], d); err == nil {
				made = append(made, c)
				err = c.make(paths[i], d)
			}
		}
		if err == nil {
			continue
		}
		for _, c := range slices.Backward(made) {
			if left := c.takeBack(); left != nil {
				left.Path, left.Cause = c.name, err
				return left
			}
		}
		return err
	}
	for i, d := range slices.Backward(ds) {
		if d.last {
			_ = RemoveLast(paths[i])
		}
	}
	return nil
}

// change is a file OnceEach writes, to put back when a later one can't be.
type change struct {
	name   string // the file as OnceEach was given it
	path   string // the file itself, a link's target
	link   string // what a link RemoveName takes away points to
	was    bool   // there was one
	had    []byte
	mode   fs.FileMode
	gone   bool   // the change takes it away
	wrote  []byte // or gives it this
	failed bool   // and couldn't
}

// changeOf is the change d makes of the file at path, not made yet.
func changeOf(path string, d *draft) (*change, error) {
	c := &change{name: path, path: path, gone: !d.there}
	if draftOf(path) != nil {
		return c, nil // of a change going on, which writes nothing if this one fails
	}
	if d.name {
		c.link, _ = os.Readlink(path)
	} else if to, err := Target(path); err == nil {
		c.path = to
	}
	st, err := os.Stat(c.path)
	if err == nil {
		c.was, c.mode = true, st.Mode().Perm()
		c.had, err = os.ReadFile(c.path)
		c.mode = ownModeOf(c.path, st, c.had) // one with a key in it goes back its user's alone
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return c, nil
}

func (c *change) make(path string, d *draft) (err error) {
	switch {
	case d.there:
		if d.private && !c.was {
			Private(path) // a change made within another
		}
		who := asItIs
		if d.private {
			who = newMine
		}
		c.wrote, err = writeReap(path, d.data, who)
	case d.name:
		err = RemoveName(path)
	default:
		err = Remove(path)
	}
	c.failed = err != nil
	return err
}

// takeBack gives the file what it had before the change, when what it
// holds is what the change gave it. It answers nil when it is as it was.
func (c *change) takeBack() *LeftError {
	if draftOf(c.path) != nil || c.was && !c.gone && bytes.Equal(c.had, c.wrote) {
		return nil
	}
	if c.link != "" {
		if _, err := os.Lstat(c.path); err == nil {
			return nil // not taken away, or made again since
		}
		return left(os.Symlink(c.link, c.path))
	}
	now, err := os.ReadFile(c.path)
	is := err == nil
	switch {
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		if c.failed {
			return nil // can't be written nor read: as it was
		}
		return left(err)
	case is == c.was && bytes.Equal(now, c.had):
		return nil
	case c.failed:
		if !is || !bytes.Equal(now, c.wrote) && !partWritten(now, c.wrote, c.had) {
			return nil // another's, with nothing of the change
		}
	case c.gone && len(now) > 0, !c.gone && (!is || !bytes.Equal(now, c.wrote)):
		return &LeftError{}
	}
	if !c.was {
		return left(RemoveName(c.path))
	}
	if err := WriteAtomic(c.path, c.had); err != nil {
		return left(err)
	}
	return left(os.Chmod(c.path, c.mode))
}

// partWritten says now is what a write of data over had in place
// (writeInPlace) leaves when it stops part way: data's head and the rest of
// had.
func partWritten(now, data, had []byte) bool {
	n := 0
	for n < len(now) && n < len(data) && now[n] == data[n] {
		n++
	}
	return bytes.Equal(now[n:], had[min(n, len(had)):])
}

// LeftError says a change that failed part way isn't taken back out of the
// file at Path: another app has written it since, and its text stands, or
// it couldn't be (Err). Cause is what the change failed at.
type LeftError struct {
	Path       string
	Cause, Err error
}

func (e *LeftError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("the change didn't finish: %v; put %s back: %v", e.Cause, e.Path, e.Err)
	}
	return fmt.Sprintf("the change didn't finish: %v; another app saved %s meanwhile, so it is left as it is", e.Cause, e.Path)
}

func (e *LeftError) Unwrap() []error { return []error{e.Cause, e.Err} }

// left is the error of a file that couldn't be put back, nil for one that was.
func left(err error) *LeftError {
	if err == nil {
		return nil
	}
	return &LeftError{Err: err}
}

// RemoveLast deletes the file at path, one of magpie's own that another
// file names: a link itself, not what it points to (Remove). Of a file
// OnceEach edits it is gone from the disk only once the others are written:
// gone before the config that names it, Codex loads no config at all. One
// that can't be deleted then fails nothing, as nothing names it any more.
func RemoveLast(path string) error {
	if d := draftOf(path); d != nil {
		d.remove()
		d.last = true
		return nil
	}
	return RemoveName(path)
}

// RemoveName deletes the file at path, when there is one: a link itself,
// not what it points to (Remove).
func RemoveName(path string) error {
	if d := draftOf(path); d != nil {
		d.remove()
		d.name = true
		return nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Gone says the file at path is known not to be there: one that can't be
// looked at isn't.
func Gone(path string) bool {
	if d := draftOf(path); d != nil {
		return !d.there
	}
	_, err := os.Stat(path)
	return errors.Is(err, fs.ErrNotExist)
}

// Private keeps file, one of Once's, to its user when the change makes it:
// it and a folder made for it are the user's alone to read, as an app keeps
// the file it puts a key in. One that is there keeps its mode, unless a key
// to magpie's gateway, or a secret, is written into it (keyed.go).
func Private(file string) {
	if d := draftOf(file); d != nil {
		d.private = true
	}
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
	path   string // the file it is of
	was    []byte // its text as read, nil for none there; shared, so read only
	data   []byte // and as the edits leave it, read only too
	there  bool   // the file is one, with or without text
	edited bool

	last    bool           // removed, and after the others are written (RemoveLast)
	name    bool           // removed by its name (RemoveName)
	private bool           // its user's alone when it is made (Private)
	parsed  map[string]any // what readKept made of data, by kind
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

func (d *draft) write(data []byte) {
	if !d.there || !bytes.Equal(d.data, data) {
		d.parsed = nil
	}
	d.data, d.there, d.edited, d.last, d.name = data, true, true, false, false
}

func (d *draft) remove() {
	d.data, d.there, d.edited, d.last, d.name, d.parsed = nil, false, true, false, false, nil
}

// readNow is Read of a caller that only reads what it is given, so it is
// shared, not copied.
func readNow(path string) ([]byte, error) {
	if d := draftOf(path); d != nil {
		if d.there && d.data == nil {
			return []byte{}, nil
		}
		return d.data, nil
	}
	return readShared(path, filememo.ReadNow[[]byte])
}

// WrittenSince says the file that file, one of OnceEach's, is the text of
// has been written since it was read: made, taken away or given another
// text. One that can't be read now isn't known to be.
func WrittenSince(file string) bool {
	d := draftOf(file)
	if d == nil {
		return false
	}
	now, err := readNow(d.path)
	return err == nil && !sameText(now, d.was)
}

// sameText says a and b, texts as readNow gives them, are one, no file not
// being an empty one.
func sameText(a, b []byte) bool { return bytes.Equal(a, b) && (a == nil) == (b == nil) }

// ReadNow is filememo.ReadNow, and the same of a file Once edits.
func ReadNow[T any](kind, path string, parse func([]byte) (T, error)) (T, error) {
	if d := draftOf(path); d != nil {
		return readDraft(d, kind, path, parse)
	}
	return filememo.ReadNow(kind, path, parse)
}

// readKept is filememo.Read, and the same of a file Once edits.
func readKept[T any](kind, path string, parse func([]byte) (T, error)) (T, error) {
	if d := draftOf(path); d != nil {
		return readDraft(d, kind, path, parse)
	}
	return filememo.Read(kind, path, parse)
}

// readDraft is parse of d's text, made once each time that changes, and
// not at all where filememo has the file's own and the text is still that:
// a sync with nothing to change parsed Codex's config of 11k projects each
// time.
func readDraft[T any](d *draft, kind, path string, parse func([]byte) (T, error)) (T, error) {
	var zero T
	if !d.there {
		return zero, &fs.PathError{Op: "open", Path: path, Err: fs.ErrNotExist}
	}
	if v, ok := d.parsed[kind].(T); ok {
		return v, nil
	}
	v, ok := parsedOnDisk(d, kind, parse)
	if !ok {
		var err error
		if v, err = parse(d.data); err != nil {
			return zero, err
		}
	}
	if d.parsed == nil {
		d.parsed = map[string]any{}
	}
	d.parsed[kind] = v
	return v, nil
}

// parsedOnDisk is what filememo has or makes of the file d is of, and
// whether that is of d's text: not once an edit changed it, nor when the
// file has been written since.
func parsedOnDisk[T any](d *draft, kind string, parse func([]byte) (T, error)) (v T, ok bool) {
	if !sameText(d.data, d.was) {
		return v, false
	}
	v, err := ReadNow(kind, d.path, parse)
	if err != nil {
		return v, false
	}
	now, err := readNow(d.path)
	return v, err == nil && sameText(now, d.was)
}

// draftError is an edit's error saying the file's own path, not its draft's.
type draftError struct {
	err        error
	file, path string
}

func (e *draftError) Error() string { return strings.ReplaceAll(e.err.Error(), e.file, e.path) }
func (e *draftError) Unwrap() error { return e.err }
