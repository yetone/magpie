//go:build windows

package usage

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// fileBasicInfo mirrors FILE_BASIC_INFO as returned by
// GetFileInformationByHandleEx(FileBasicInfo). All four times are FILETIME
// values (int64, 100ns since 1601) and FileAttributes is followed by explicit
// padding so the structure stays 40 bytes on every architecture.
type fileBasicInfo struct {
	CreationTime   int64
	LastAccessTime int64
	LastWriteTime  int64
	ChangeTime     int64
	FileAttributes uint32
	_              uint32
}

// statLogFile opens the log for attribute access only, allowing concurrent
// writers and rotation to rename or delete it while the handle is open. The
// returned FileInfo preserves the underlying os.FileInfo (inode/size/mtime
// semantics) and carries the change-time stamp.
func statLogFile(path string) (os.FileInfo, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(
		p,
		windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil,
		windows.OPEN_EXISTING,
		windows.FILE_ATTRIBUTE_NORMAL,
		0,
	)
	if err != nil {
		// Go's opener handles long paths on Windows versions where the raw
		// API requires an extended path prefix. Keep the same-handle stamp.
		f, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return statLogHandle(f)
	}
	f := os.NewFile(uintptr(h), path)
	if f == nil {
		windows.CloseHandle(h)
		return nil, os.ErrInvalid
	}
	info, err := statLogHandle(f)
	// The caller owns the snapshot FileInfo, not the handle. Close our own.
	f.Close()
	return info, err
}

// statLogHandle stamps the FileInfo reported by the caller's open handle. The
// same handle is used for both the portable stat and the change-time query so
// the two can never observe different files. A handle that does not support
// the attribute query yields the plain FileInfo with an empty stamp rather
// than a stat error, keeping the fingerprint fallback intact.
func statLogHandle(f *os.File) (os.FileInfo, error) {
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return stampLogHandle(f, info), nil
}

func stampLogHandle(f *os.File, info os.FileInfo) os.FileInfo {
	if f == nil || info == nil {
		return info
	}
	var raw fileBasicInfo
	if err := windows.GetFileInformationByHandleEx(
		windows.Handle(f.Fd()),
		windows.FileBasicInfo,
		(*byte)(unsafe.Pointer(&raw)),
		uint32(unsafe.Sizeof(raw)),
	); err != nil {
		return info
	}
	if raw.ChangeTime == 0 {
		return info
	}
	changed := time.Unix(raw.ChangeTime/10_000_000-11_644_473_600, raw.ChangeTime%10_000_000*100)
	return logFileInfo{FileInfo: info, changeTime: changed}
}

// nativeLogChangeTime extracts the time captured at snapshot time. It never
// re-opens or re-stats the path: an old snapshot must keep its old stamp even
// after the log has been rewritten or appended to.
func nativeLogChangeTime(info os.FileInfo) time.Time {
	if stamped, ok := info.(logFileInfo); ok {
		return stamped.changeTime
	}
	return time.Time{}
}

// log-v1.bin read into the heap stayed there for good: 45 MB of a 418 MB
// magpie, and the collector let the heap grow by as much again
// (#8258, unscientific-9 on Discord). Mapped, its blocks are the file's
// pages, as elsewhere.
//
// It is set from here, a file of logSource already: one of its own would
// have to be named in request_disk.go, which is rowSource's, and an edit
// there has every user's requests-v1.bin read again.
func init() {
	mapLogFile, logFileRead, replaceLogFile = mapFile, dropPages, renameOver
}

// mapFile maps the file at path read-only. The file is only ever replaced
// by a rename (renameOver), never written in place, so what is mapped stays
// as it was read while the mapping lives.
func mapFile(path string) (*diskMapping, bool) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, false
	}
	// shared for delete, so a save meanwhile can rename its file over it
	f, err := windows.CreateFile(p, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, false
	}
	defer windows.CloseHandle(f)
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(f, &info); err != nil {
		return nil, false
	}
	size := int64(info.FileSizeHigh)<<32 | int64(info.FileSizeLow)
	if size <= 0 || size != int64(int(size)) {
		return nil, false
	}
	section, err := windows.CreateFileMapping(f, nil, windows.PAGE_READONLY, 0, 0, nil)
	if err != nil {
		return nil, false
	}
	// the view holds the section, and the section the file
	defer windows.CloseHandle(section)
	at, err := windows.MapViewOfFile(section, windows.FILE_MAP_READ, 0, 0, uintptr(size))
	if err != nil {
		return nil, false
	}
	// at is the system's, not the Go heap's: read as a pointer where it is
	m := &diskMapping{data: unsafe.Slice(*(**byte)(unsafe.Pointer(&at)), int(size))}
	runtime.AddCleanup(m, func(at uintptr) {
		windows.UnmapViewOfFile(at)
		if f := diskUnmapped.Load(); f != nil {
			(*f)()
		}
	}, at)
	return m, true
}

// dropPages lets the system drop the pages a read of every entry touched:
// they are the file's, and read again from it when a block is decoded.
// Unlocking pages that aren't locked takes them out of the working set.
func dropPages(m *diskMapping) {
	windows.VirtualUnlock(uintptr(unsafe.Pointer(unsafe.SliceData(m.data))), uintptr(len(m.data)))
}

// renameFile is os.Rename; a test has it refuse as an older Windows does.
var renameFile = os.Rename

// renameOver renames tmp over path, a file that may be mapped, here or in
// another magpie. Windows 11 and Server 2022 replace a mapped file as any
// other; where one is refused, it is set aside.
func renameOver(tmp, path string) error {
	err := renameFile(tmp, path)
	if err == nil {
		return nil
	}
	return renameAside(tmp, path, err)
}

// renameAside puts tmp at path where path, mapped, can't be replaced
// (refused): it can still be renamed, so it is set aside first. What is
// set aside goes once nothing maps it, tried now and at each later one.
func renameAside(tmp, path string, refused error) error {
	aside := fmt.Sprintf("%s.old-%d", path, time.Now().UnixNano())
	if renameFile(path, aside) != nil {
		return refused
	}
	if err := renameFile(tmp, path); err != nil {
		renameFile(aside, path)
		return err
	}
	left, _ := filepath.Glob(path + ".old-*")
	for _, p := range left {
		os.Remove(p)
	}
	return nil
}
