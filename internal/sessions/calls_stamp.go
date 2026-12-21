package sessions

import (
	"encoding/binary"
	"hash/maphash"
)

// callsSeed is this process's seed for CallsStamp: a stamp is only ever
// held against another of the same process.
var callsSeed = maphash.MakeSeed()

// CallsStamp is a number for what Calls would read now: every session file
// it reads, as listed (path, size, modification and change time, whether
// it may be opened), the kept calls' month files and the folders Cindy
// runs agents in. Calls of the same stamp are the same calls, so a reader
// that holds what it worked out from them can keep it while the stamp
// stays: an open Usage page summed the day's calls again at every poll,
// with nothing written since. It lists the files as Calls does, without
// opening any.
func CallsStamp() uint64 {
	var h maphash.Hash
	h.SetSeed(callsSeed)
	var b [8]byte
	num := func(v uint64) {
		binary.LittleEndian.PutUint64(b[:], v)
		h.Write(b[:])
	}
	str := func(s string) {
		num(uint64(len(s)))
		h.WriteString(s)
	}
	fs := callSources()
	num(uint64(len(fs)))
	for i := range fs {
		f := &fs[i]
		str(f.agent)
		str(f.path)
		num(uint64(f.size))
		num(uint64(f.mod))
		flags := uint64(f.changedDelta)
		if f.cold {
			flags |= 1 << 32
		}
		if f.readOnly {
			flags |= 1 << 33
		}
		num(flags)
	}
	kept := keptMonthFiles()
	num(uint64(len(kept)))
	for _, k := range kept {
		str(k.path)
		num(uint64(k.size))
		num(uint64(k.mod.UnixNano()))
	}
	roots := cindyRoots()
	num(uint64(len(roots)))
	for _, r := range roots {
		str(r)
	}
	return h.Sum64()
}
