//go:build !darwin && !linux && !windows

package pii

import (
	"io/fs"
	"os"
	"time"
)

func ruleStat(path string, follow bool) (fs.FileInfo, error) {
	if follow {
		return os.Stat(path)
	}
	return os.Lstat(path)
}

func ruleChangeTime(fs.FileInfo) time.Time { return time.Time{} }

func ruleSameFile(a, b fs.FileInfo) bool { return os.SameFile(a, b) }

func ruleHandleInfo(_ *os.File, info fs.FileInfo) fs.FileInfo { return info }
