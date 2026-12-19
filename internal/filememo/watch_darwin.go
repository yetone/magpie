package filememo

import (
	"context"
	"errors"
	"io/fs"
	"log"
	"path/filepath"
	"sync"

	"golang.org/x/sys/unix"
)

// watcher tells of changes to the followed files of its folders, through
// a kqueue of its own. fsnotify's kqueue watcher opened and watched every
// file of a folder it watched, and on each change to the folder listed it
// and lstat'd every file again: ~/.config/magpie holds over a hundred, and
// magpie writes one of them every few seconds (affinity, warm-ups,
// balances), so each of those writes cost a listing and two hundred
// lstats to find that none of the half dozen followed files had changed.
// This one watches each folder and each followed file alone, and a change
// to a folder stats only its followed files.
type watcher struct {
	kq     int
	dirs   map[int]string      // a folder's descriptor: its path
	files  map[int]string      // a followed file's descriptor: its path
	fdOf   map[string]int      // a followed file's path: its descriptor
	was    map[string]fileID   // a followed file as last looked at
	ofDir  map[string][]string // a folder: its followed files
	mu     sync.Mutex          // guards closed, for a stop racing Close
	closed bool
	seen   func(string) // a followed file changed
	tell   func()       // after the changes a wake-up found, or the watch lost
}

// fileID is what tells a file's change: another file put in its place, or
// its bytes or times changed. ok is false for no file.
type fileID struct {
	ok           bool
	dev          int32
	ino          uint64
	size         int64
	mtime, ctime unix.Timespec
}

const (
	dirNotes  = unix.NOTE_WRITE | unix.NOTE_DELETE | unix.NOTE_RENAME | unix.NOTE_REVOKE
	fileNotes = unix.NOTE_WRITE | unix.NOTE_EXTEND | unix.NOTE_ATTRIB | unix.NOTE_DELETE | unix.NOTE_RENAME | unix.NOTE_REVOKE
	goneNotes = unix.NOTE_DELETE | unix.NOTE_RENAME | unix.NOTE_REVOKE
)

// watchDirs is a watcher of dirs telling of ours, or the folder it
// couldn't watch ("" for none: no watcher) and why.
func watchDirs(dirs, ours map[string]bool, seen func(string), tell func()) (*watcher, string, error) {
	kq, err := unix.Kqueue()
	if err != nil {
		return nil, "", err
	}
	unix.CloseOnExec(kq)
	w := &watcher{kq: kq, dirs: map[int]string{}, files: map[int]string{}, fdOf: map[string]int{}, was: map[string]fileID{}, ofDir: map[string][]string{}, seen: seen, tell: tell}
	// the stop's wake-up (run)
	if err := w.register(0, unix.EVFILT_USER, 0); err != nil {
		w.Close()
		return nil, "", err
	}
	for d := range dirs {
		fd, err := unix.Open(d, unix.O_EVTONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
		if err == nil {
			err = w.register(fd, unix.EVFILT_VNODE, dirNotes)
			if err != nil {
				unix.Close(fd)
			}
		}
		if err != nil {
			w.Close()
			return nil, d, &fs.PathError{Op: "watch", Path: d, Err: err}
		}
		w.dirs[fd] = d
	}
	for p := range ours {
		d := filepath.Dir(p)
		w.ofDir[d] = append(w.ofDir[d], p)
		w.relook(p)
	}
	return w, "", nil
}

func (w *watcher) register(fd int, filter int, notes uint32) error {
	ev := []unix.Kevent_t{{}}
	unix.SetKevent(&ev[0], fd, filter, unix.EV_ADD|unix.EV_CLEAR)
	ev[0].Fflags = notes
	_, err := unix.Kevent(w.kq, ev, nil, nil)
	return err
}

// idOf is the file at p as it is now.
func idOf(p string) fileID {
	var st unix.Stat_t
	if unix.Stat(p, &st) != nil {
		return fileID{}
	}
	return fileID{ok: true, dev: st.Dev, ino: st.Ino, size: st.Size, mtime: st.Mtim, ctime: st.Ctim}
}

// relook has the followed file at p looked at again: whether it changed
// since last, and, when it is another file now (or none, or one where
// there was none), that one followed instead.
func (w *watcher) relook(p string) bool {
	id, was := idOf(p), w.was[p]
	w.was[p] = id
	fd, following := w.fdOf[p]
	if following && (!id.ok || id.dev != was.dev || id.ino != was.ino) {
		w.unfollow(p, fd)
		following = false
	}
	if id.ok && !following {
		// a file gone again before it is opened is told by its folder
		if fd, err := unix.Open(p, unix.O_EVTONLY|unix.O_CLOEXEC, 0); err == nil {
			if w.register(fd, unix.EVFILT_VNODE, fileNotes) != nil {
				unix.Close(fd)
			} else {
				w.files[fd], w.fdOf[p] = p, fd
			}
		}
	}
	return id != was
}

func (w *watcher) unfollow(p string, fd int) {
	unix.Close(fd) // its kevent goes with it
	delete(w.files, fd)
	delete(w.fdOf, p)
}

// run has each change to a followed file seen at once, until ctx ends or
// the watch can't go on.
func (w *watcher) run(ctx context.Context) {
	defer context.AfterFunc(ctx, w.stop)()
	evs := make([]unix.Kevent_t, 32)
	for {
		n, err := unix.Kevent(w.kq, nil, evs, nil)
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			log.Printf("filememo: watching for changes: %v", err)
			w.tell()
			return
		}
		changed := false
		for _, e := range evs[:n] {
			fd := int(e.Ident)
			if e.Filter == unix.EVFILT_USER {
				continue
			}
			if d, ok := w.dirs[fd]; ok {
				if e.Fflags&goneNotes != 0 {
					// the folder itself went: what is in its place is
					// looked for every few seconds from here
					log.Printf("filememo: %s went while watched", d)
					w.tell()
					return
				}
				for _, p := range w.ofDir[d] {
					if w.relook(p) {
						w.seen(p)
						changed = true
					}
				}
				continue
			}
			if p, ok := w.files[fd]; ok {
				// written in place, or gone: either is told, as fsnotify
				// told every change to a followed file
				if e.Fflags&goneNotes != 0 {
					w.unfollow(p, fd)
				}
				w.relook(p)
				w.seen(p)
				changed = true
			}
		}
		if changed {
			w.tell()
		}
	}
}

// stop wakes run to see its ctx ended.
func (w *watcher) stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return
	}
	ev := []unix.Kevent_t{{}}
	unix.SetKevent(&ev[0], 0, unix.EVFILT_USER, 0)
	ev[0].Fflags = unix.NOTE_TRIGGER
	unix.Kevent(w.kq, ev, nil, nil)
}

// Close lets go of the kqueue and every descriptor watched.
func (w *watcher) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil
	}
	w.closed = true
	for fd := range w.dirs {
		unix.Close(fd)
	}
	for fd := range w.files {
		unix.Close(fd)
	}
	return unix.Close(w.kq)
}
