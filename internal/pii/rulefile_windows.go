//go:build windows

package pii

import (
	"io/fs"
	"os"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type ruleFileInfo struct {
	fs.FileInfo
	change time.Time
}

type ruleFileBasicInfo struct {
	CreationTime   int64
	LastAccessTime int64
	LastWriteTime  int64
	ChangeTime     int64
	FileAttributes uint32
	_              uint32
}

func ruleStat(path string, follow bool) (fs.FileInfo, error) {
	var (
		info fs.FileInfo
		err  error
	)
	if follow {
		info, err = os.Stat(path)
	} else {
		info, err = os.Lstat(path)
	}
	if err != nil || info == nil || info.Mode()&os.ModeSymlink != 0 {
		return info, err
	}
	f, err := os.Open(path)
	if err != nil {
		return info, nil
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil {
		return info, nil
	}
	if !sameRuleInfo(info, opened) {
		return nil, errRuleChanged
	}
	return ruleHandleInfo(f, opened), nil
}

func ruleChangeTime(info fs.FileInfo) time.Time {
	if stamped, ok := info.(ruleFileInfo); ok {
		return stamped.change
	}
	return time.Time{}
}

func ruleSameFile(a, b fs.FileInfo) bool {
	if stamped, ok := a.(ruleFileInfo); ok {
		a = stamped.FileInfo
	}
	if stamped, ok := b.(ruleFileInfo); ok {
		b = stamped.FileInfo
	}
	return os.SameFile(a, b)
}

func ruleHandleInfo(f *os.File, info fs.FileInfo) fs.FileInfo {
	if f == nil || info == nil {
		return info
	}
	if _, ok := info.(ruleFileInfo); ok {
		return info
	}
	var raw ruleFileBasicInfo
	if err := windows.GetFileInformationByHandleEx(
		windows.Handle(f.Fd()),
		windows.FileBasicInfo,
		(*byte)(unsafe.Pointer(&raw)),
		uint32(unsafe.Sizeof(raw)),
	); err != nil || raw.ChangeTime == 0 {
		return info
	}
	change := time.Unix(raw.ChangeTime/10_000_000-11_644_473_600, raw.ChangeTime%10_000_000*100)
	return ruleFileInfo{FileInfo: info, change: change}
}
