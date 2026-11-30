//go:build unix

package guard

import (
	"os"
	"sync"
	"syscall"

	"golang.org/x/sys/unix"
)

// mapped is a file mapped read-only, as it was when mapped.
type mapped struct {
	dev, ino    uint64
	size, mtime int64
	b           []byte
}

// maps holds every mapping made, by path, for as long as the process
// runs: a model let go and loaded again maps nothing new, and a slice of
// a mapping is never unmapped under a reader. A mapping's pages are the
// file's own, clean, and given back by the system when it needs them, so
// they aren't counted as the process's memory.
var maps struct {
	sync.Mutex
	m map[string]*mapped
}

// mapsFiles says readMapped maps; writePrep writes only where it does.
const mapsFiles = true

// readMapped is the file at path, mapped read-only where it can be, and
// whether it is; read onto the heap if not. The model files are only
// ever replaced by a rename (Fetch, writePrep), never written in place,
// so a mapping never shrinks under its reader. A file replaced is mapped
// again; the old mapping stays, as something may still read it.
func readMapped(path string) ([]byte, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, false, err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	n := info.Size()
	if !ok || n <= 0 || n != int64(int(n)) {
		b, err := os.ReadFile(path)
		return b, false, err
	}
	key := mapped{dev: uint64(st.Dev), ino: uint64(st.Ino), size: n, mtime: info.ModTime().UnixNano()}
	maps.Lock()
	defer maps.Unlock()
	if m := maps.m[path]; m != nil && m.dev == key.dev && m.ino == key.ino && m.size == key.size && m.mtime == key.mtime {
		return m.b, true, nil
	}
	b, err := unix.Mmap(int(f.Fd()), 0, int(n), unix.PROT_READ, unix.MAP_SHARED)
	if err != nil {
		b, err := os.ReadFile(path)
		return b, false, err
	}
	key.b = b
	if maps.m == nil {
		maps.m = map[string]*mapped{}
	}
	maps.m[path] = &key
	return b, true, nil
}
