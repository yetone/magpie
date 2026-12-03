package backup

import (
	"io/fs"
	"syscall"
)

// sfDataless is SF_DATALESS in <sys/stat.h>: a file whose bytes a file
// provider (iCloud Drive's Optimize Mac Storage) took off the disk, read
// back by downloading them.
const sfDataless = 0x40000000

// dataless says the file's bytes aren't on the disk (macOS 14 on).
func dataless(fi fs.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && st.Flags&sfDataless != 0
}
