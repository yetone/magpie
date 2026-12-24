package gitrepo

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// macOS is whether this is a Mac; tests set it.
var macOS = runtime.GOOS == "darwin"

// asked are the folders of a home macOS asks the user about before a
// program may read in them, as it does of every other drive (/Volumes).
var asked = []string{"Desktop", "Documents", "Downloads", "Library/CloudStorage", "Library/Mobile Documents"}

// asks is whether reading which repository dir is in can make macOS ask the
// user to let magpie into a folder: dir, or the repository a worktree's
// .git file names, is in one it guards, by its own path or through a link.
// Only names and links outside those folders are read to tell.
func asks(dir string) bool {
	if !macOS {
		return false
	}
	if guarded(dir) {
		return true
	}
	for d := filepath.Clean(dir); ; {
		p := filepath.Join(d, ".git")
		if fi, err := os.Lstat(p); err == nil {
			switch {
			case fi.Mode()&os.ModeSymlink != 0:
				if guarded(p) {
					return true
				}
			case fi.Mode().IsRegular() && fi.Size() < 8<<10:
				b, _ := os.ReadFile(p)
				if to, ok := strings.CutPrefix(strings.TrimSpace(string(b)), "gitdir:"); ok {
					if to = strings.TrimSpace(to); !filepath.IsAbs(to) {
						to = filepath.Join(d, to)
					}
					if guarded(to) {
						return true
					}
				}
			}
		}
		up := filepath.Dir(d)
		if up == d {
			return false
		}
		d = up
	}
}

// guarded is whether p is in a folder macOS guards, or leads into one
// through a link on its way.
func guarded(p string) bool {
	home, _ := os.UserHomeDir()
	for range 40 {
		p = filepath.Clean(p)
		if under(p, "/Volumes") {
			return true
		}
		for _, a := range asked {
			if home != "" && under(p, filepath.Join(home, filepath.FromSlash(a))) {
				return true
			}
		}
		next, at := "", filepath.VolumeName(p)+string(filepath.Separator)
		rest := strings.Split(strings.TrimPrefix(p, at), string(filepath.Separator))
		for i, name := range rest {
			at = filepath.Join(at, name)
			fi, err := os.Lstat(at)
			if err != nil {
				return false // gone: a look finds nothing to read there
			}
			if fi.Mode()&os.ModeSymlink == 0 {
				continue
			}
			to, err := os.Readlink(at)
			if err != nil {
				return false
			}
			if !filepath.IsAbs(to) {
				to = filepath.Join(filepath.Dir(at), to)
			}
			next = filepath.Join(append([]string{to}, rest[i+1:]...)...)
			break
		}
		if next == "" {
			return false
		}
		p = next
	}
	return true // links in a ring
}

// under is whether p is dir or in it, however its letters are cased, and
// by the path macOS mounts the user's disk at too.
func under(p, dir string) bool {
	if in := "/System/Volumes/Data"; len(p) > len(in) && strings.EqualFold(p[:len(in)], in) {
		p = p[len(in):]
	}
	return len(p) >= len(dir) && strings.EqualFold(p[:len(dir)], dir) && (len(p) == len(dir) || os.IsPathSeparator(p[len(dir)]))
}
