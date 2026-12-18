//go:build darwin

package pii

import (
	"io/fs"
	"os"
	"syscall"
	"time"
)

func ruleStat(path string, follow bool) (fs.FileInfo, error) {
	if follow {
		return os.Stat(path)
	}
	return os.Lstat(path)
}

func ruleChangeTime(info fs.FileInfo) time.Time {
	if info == nil {
		return time.Time{}
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return time.Time{}
	}
	return time.Unix(stat.Ctimespec.Sec, stat.Ctimespec.Nsec)
}

func ruleSameFile(a, b fs.FileInfo) bool { return os.SameFile(a, b) }

func ruleHandleInfo(_ *os.File, info fs.FileInfo) fs.FileInfo { return info }
