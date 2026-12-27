//go:build linux && (amd64 || arm64 || loong64 || ppc64le || s390x || riscv64 || 386 || arm)

package sqlitedb

import (
	"sync"
	_ "unsafe" // go:linkname

	_ "modernc.org/libc"
	"modernc.org/memory"
)

// libc exports neither its allocator nor a way to trim it. On these systems
// it is modernc's musl, with a lock of another name.
//
//go:linkname allocator modernc.org/libc.allocator
var allocator memory.Allocator

//go:linkname allocatorMu modernc.org/libc.allocatorMu
var allocatorMu sync.Mutex

func allocLock() *sync.Mutex { return &allocatorMu }
