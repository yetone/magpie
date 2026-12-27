// Package heaprate has Go sample magpie's heap once in 1 MB allocated, not
// in 512 KB, before the other packages' inits allocate.
//
// Go keeps each stack it ever sampled for as long as the process runs. In
// a window that had been open for days that table was 31.8 MB, 68,000
// stacks: memory taken for a profile that is read only when somebody runs
// `magpie heap` or opens Settings › About. Counted from that same table, a
// sample a megabyte and at most 20 frames a stack make it 14.2 MB, and 3
// of the 180 MB live no longer name the package of magpie that made them.
// The frames are HEAPDEPTH in the Makefile: Go reads that limit before any
// init, so it can't be set here.
//
// The rate is for setting once, as early as can be: what was sampled
// before is scaled by the new rate too. This imports nothing but runtime,
// so its init is among the first (internal/onep says how Go orders them).
package heaprate

import "runtime"

// Rate is how many bytes are allocated between two samples, on average.
const Rate = 1 << 20

func init() { runtime.MemProfileRate = Rate }
