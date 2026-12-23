//go:build !darwin || !cgo

package dirent

import (
	"os"
	"time"
)

// startWatch is false where the system has no watch magpie uses: every
// Stats lists its folder.
func startWatch([]string) bool { return false }

func devOf(os.FileInfo) uint64 { return 0 }

func changeTime(fi os.FileInfo) time.Time { return time.Now() }
