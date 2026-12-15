//go:build darwin || windows

package dirent

import (
	"slices"
	"strings"
	"sync"
	"unsafe"
)

// bufs are bulk-listing answers, one a folder being read, kept for
// the next of a poll's few hundred Codex day folders and Claude Code
// projects (#2278). Nothing is kept of one once its folder's entries are
// read: each name is copied. They are kept the way listings are, not in
// a sync.Pool: a collection empties a pool, a Get on another P doesn't
// take the buffer the last Put left on this one, and -race drops one Put
// in four, so a poll made a new 64 KiB buffer after each (#5990).
var bufs struct {
	sync.Mutex
	free []*[]byte
}

// keptBufs is how many read buffers are kept: as many as folders read at
// once in a poll, give or take.
const keptBufs = 4

func getBuf() *[]byte {
	bufs.Lock()
	defer bufs.Unlock()
	if n := len(bufs.free); n > 0 {
		b := bufs.free[n-1]
		bufs.free[n-1] = nil
		bufs.free = bufs.free[:n-1]
		return b
	}
	b := make([]byte, 64<<10)
	return &b
}

func putBuf(b *[]byte) {
	bufs.Lock()
	defer bufs.Unlock()
	if len(bufs.free) < keptBufs {
		bufs.free = append(bufs.free, b)
	}
}

// nameOf is b as a string, old's where old has it.
func nameOf(b []byte, old Listing) string {
	if len(b) > 0 && len(old) > 0 {
		v := unsafe.String(&b[0], len(b)) // compared only, never kept
		if i, ok := slices.BinarySearchFunc(old, v, func(e Entry, v string) int { return strings.Compare(e.Name, v) }); ok {
			return old[i].Name
		}
	}
	return string(b)
}
