package library

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// What someone else's repository may make magpie hold and write. A git
// repository names a folder by its content, so a few KB can hold the same
// folder ten times in each of ten folders in each of ten more: 132 KB
// listed 57 million files and folders, 4.5 GB, in 8 seconds, and a
// checkout would have gone on writing them until gitTimeout. So a list is
// read as git prints it and given up on once it is too long, and what a
// checkout would write is counted from it first.

// Variables, for tests.
var (
	// maxFiles is the most files (or empty folders) a repository, or its
	// skills, may be written out as. The Linux kernel has about 90,000.
	maxFiles = 200_000
	// gitListMost is the most files and folders of a repository magpie
	// reads the list of, to look for its skills.
	gitListMost = 1_000_000
	// gitListHeld is the most bytes that list may come to.
	gitListHeld = 128 << 20
	// gitSaysMost is the most a git command may print otherwise: a
	// host's branches and tags.
	gitSaysMost = 64 << 20
	// checkoutLook is how often a running checkout is measured.
	checkoutLook = 500 * time.Millisecond
)

// gitPathMost is the longest path of a repository magpie looks at: no
// disk takes a longer one.
const gitPathMost = 4096

var errGitSaysMuch = errors.New("git printed too much")

// gitList reads git ls-tree -z's output as it is printed.
type gitList struct {
	entries []gitEntry
	files   int   // how many files there are
	size    int64 // what the files come to, with ls-tree's -l
	over    bool  // there was more than magpie reads
	held    int
	rec     []byte // the beginning of an entry whose end hasn't come
}

func (l *gitList) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		rec, rest, whole := bytes.Cut(p, []byte{0})
		if l.held += len(rec); l.held > gitListHeld || len(l.entries) >= gitListMost {
			l.over = true
			return 0, errGitSaysMuch // git's pipe is closed, and git ends
		}
		if !whole {
			l.rec = append(l.rec, rec...)
			break
		}
		if len(l.rec) > 0 {
			l.rec = append(l.rec, rec...)
			rec = l.rec
		}
		l.add(string(rec))
		l.rec, p = l.rec[:0], rest
	}
	return n, nil
}

// add reads one entry of the list, with -l or without: a Size of -1 is
// one not asked for, or not a file's.
func (l *gitList) add(rec string) {
	meta, path, ok := strings.Cut(rec, "\t")
	f := strings.Fields(meta)
	if !ok || len(f) < 3 || path == "" {
		return
	}
	e := gitEntry{Type: f[1], Path: path, Size: -1}
	if len(f) > 3 {
		if n, err := strconv.ParseInt(f[3], 10, 64); err == nil {
			e.Size = n
		}
	}
	if e.Type == "blob" {
		l.files++
		l.size += max(e.Size, 0)
	}
	if len(path) <= gitPathMost {
		l.entries = append(l.entries, e)
	}
}

// list is what the fetched commit holds, its folders too; the files'
// sizes with sizes, which a fetch that left their contents out would ask
// the host for one by one.
func (g *gitFetch) list(tmp string, sizes bool) (*gitList, error) {
	args := []string{"ls-tree", "-r", "-t", "-z"}
	if sizes {
		args = append(args, "-l")
	}
	l := &gitList{}
	err := runGitTo(g.ctx, g.git, g.env, tmp, g.src, l, append(args, "FETCH_HEAD")...)
	if l.over {
		return nil, &keepError{g.src.Repo + " has too many files to install from"}
	}
	return l, err
}

// gitSays holds what a git command prints, up to gitSaysMost.
type gitSays struct {
	b    []byte
	over bool
}

func (s *gitSays) Write(p []byte) (int, error) {
	if len(s.b)+len(p) > gitSaysMost {
		s.over = true
		return 0, errGitSaysMuch
	}
	s.b = append(s.b, p...)
	return len(p), nil
}

// checkoutMost is what a checkout is stopped at. What it keeps is
// maxFetch at most, but a fetch without the files' contents can't tell
// their sizes before they are there, one skill over maxFetch is left out
// rather than refused, and a filter of the user's own git (LFS) writes
// more than the list says.
func checkoutMost() int64 { return 10 * maxFetch }

// checkout runs git checkout of the fetched commit into tmp, with conf
// before it, and stops it once it has written over checkoutMost.
func (g *gitFetch) checkout(tmp string, conf ...string) error {
	ctx, stop := context.WithCancelCause(g.ctx)
	much := &keepError{"the files of " + g.src.Repo + " come to over " + mb(checkoutMost()) + ", more than magpie installs"}
	looked := make(chan struct{})
	go func() {
		defer close(looked)
		wait := checkoutLook
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			began := time.Now()
			if writtenOver(ctx, tmp, checkoutMost()) {
				stop(much)
				return
			}
			wait = max(checkoutLook, 4*time.Since(began)) // of many files, a look takes a while
		}
	}()
	args := append(conf, "-c", "advice.detachedHead=false", "checkout", "-q", "FETCH_HEAD")
	_, err := runGit(ctx, g.git, g.env, tmp, g.src, args...)
	stop(nil)
	<-looked
	if context.Cause(ctx) == error(much) {
		return much
	}
	return err
}

// writtenOver is whether the files under dir, but git's own, come to over
// most bytes; it stops looking when ctx ends.
func writtenOver(ctx context.Context, dir string, most int64) bool {
	total := int64(0)
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		switch {
		case ctx.Err() != nil:
			return fs.SkipAll
		case err != nil:
			return nil // gone, or not there yet
		case d.IsDir() && p == filepath.Join(dir, ".git"):
			return fs.SkipDir
		}
		if d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				total += fi.Size()
			}
		}
		if total > most {
			return fs.SkipAll
		}
		return nil
	})
	return total > most
}
