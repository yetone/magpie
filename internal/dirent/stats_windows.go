//go:build windows

package dirent

import (
	"encoding/binary"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	ntdll                         = windows.NewLazySystemDLL("ntdll.dll")
	procNtQueryDirectoryFile      = ntdll.NewProc("NtQueryDirectoryFile")
	procNtQueryFullAttributesFile = ntdll.NewProc("NtQueryFullAttributesFile")
)

const (
	fileFullDirectoryInformation = 2

	statusSuccess        = 0x00000000
	statusBufferOverflow = 0x80000005
	statusNoMoreFiles    = 0x80000006
	statusNoSuchFile     = 0xC000000F

	// Windows FILETIME epoch (1601-01-01) to Unix epoch (1970-01-01) in 100ns ticks.
	winEpochDiffTicks = 116444736000000000
	ticksPerSecond    = 10_000_000

	objCaseInsensitive = 0x40

	ioReparseTagSymlink = 0xA000000C
	ioReparseTagAfUnix  = 0x80000023
	ioReparseTagDedup   = 0x80000013
)

type ioStatusBlock struct {
	status      uintptr
	information uintptr
}

// unicodeString and objectAttributes name a file by its folder's handle and
// its name in the folder, and networkOpenInfo is what NtQueryFullAttributesFile
// says of it. They live in each's pooled buffer, so what would be pointers in
// them are uintptrs, into the same buffer.
type unicodeString struct {
	length, maximumLength uint16
	buffer                uintptr
}

type objectAttributes struct {
	length             uint32
	rootDirectory      windows.Handle
	objectName         uintptr
	attributes         uint32
	securityDescriptor uintptr
	securityQoS        uintptr
}

type networkOpenInfo struct {
	creationTime, lastAccessTime, lastWriteTime, changeTime int64
	allocationSize, endOfFile                               int64
	fileAttributes                                          uint32
	_                                                       uint32
}

// fileBasicInfo mirrors FILE_BASIC_INFO for GetFileInformationByHandleEx.
type fileBasicInfo struct {
	CreationTime   int64
	LastAccessTime int64
	LastWriteTime  int64
	ChangeTime     int64
	FileAttributes uint32
	_              uint32
}

// stats reads dir's entries in bulk with NtQueryDirectoryFile
// (FileFullDirectoryInformation), capturing LastWriteTime, EndOfFile,
// FileAttributes/ReparseTag, and NTFS ChangeTime in one call per ~500 entries.
func stats(dir string, out, old Listing) (Listing, bool) {
	out = out[:0]
	ok := each(dir, func(name []byte, s Stat) bool {
		out = append(out, Entry{nameOf(name, old), s})
		return true
	})
	if !ok {
		return nil, false
	}
	return out, true
}

// eachIn is Each via NtQueryDirectoryFile.
func eachIn(dir string, f func(name string, s Stat) bool) bool {
	return each(dir, func(name []byte, s Stat) bool {
		return f(unsafe.String(&name[0], len(name)), s)
	})
}

// openDir opens dir for synchronous NtQueryDirectoryFile enumeration, using
// scratch (at least 520 bytes) to avoid heap allocation for short paths.
func openDir(dir string, scratch []byte) (windows.Handle, *os.File, error) {
	if dir == "" {
		return windows.InvalidHandle, nil, windows.ERROR_PATH_NOT_FOUND
	}
	// Long paths (>247 chars) delegate to os.Open so Go's fixLongPath handles \\?\.
	if len(dir) < 248 {
		u16 := unsafe.Slice((*uint16)(unsafe.Pointer(&scratch[0])), len(scratch)/2)
		if _, ok := encodeUTF16Path(dir, u16); ok {
			h, err := windows.CreateFile(&u16[0],
				windows.FILE_LIST_DIRECTORY|windows.SYNCHRONIZE,
				windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
				nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
			if err == nil {
				return h, nil, nil
			}
			return windows.InvalidHandle, nil, err
		}
	}
	f, err := os.Open(dir)
	if err != nil {
		return windows.InvalidHandle, nil, err
	}
	return windows.Handle(f.Fd()), f, nil
}

// encodeUTF16Path encodes s as a NUL-terminated UTF-16 slice in dst. Returns
// false if s contains NUL or does not fit in dst.
func encodeUTF16Path(s string, dst []uint16) (int, bool) {
	n := 0
	for _, r := range s {
		if r == 0 {
			return 0, false
		}
		if r <= 0xFFFF {
			if n+2 > len(dst) {
				return 0, false
			}
			dst[n] = uint16(r)
			n++
		} else {
			r1, r2 := utf16.EncodeRune(r)
			if n+3 > len(dst) {
				return 0, false
			}
			dst[n], dst[n+1] = uint16(r1), uint16(r2)
			n += 2
		}
	}
	if n+1 > len(dst) {
		return 0, false
	}
	dst[n] = 0
	return n, true
}

// onShare is whether dir is on another computer's share or in a WSL distro
// (\\wsl.localhost\…), where asking each file is a round trip of its own:
// a listing there is told as it came.
func onShare(dir string) bool {
	v := filepath.VolumeName(dir)
	if len(v) <= len("C:") {
		return false
	}
	// \\?\C:\… and \\.\C:\… are this computer's own, \\?\UNC\nas\… a share's
	if long := v[min(len(v), len(`\\?\`)):]; strings.HasPrefix(v, `\\?\`) || strings.HasPrefix(v, `\\.\`) {
		return strings.EqualFold(long, "UNC") || len(long) > 3 && strings.EqualFold(long[:4], `UNC\`)
	}
	return true
}

func each(dir string, f func(name []byte, s Stat) bool) bool {
	if procNtQueryDirectoryFile.Find() != nil {
		return false
	}
	bp := getBuf()
	defer putBuf(bp)
	buf := *bp
	// Slice the pooled 64 KiB buffer into aligned regions so each() makes zero
	// heap allocations per directory listing:
	//   [0:16)      IO_STATUS_BLOCK
	//   [16:64)     OBJECT_ATTRIBUTES of the file being asked
	//   [64:80)     UNICODE_STRING, its name
	//   [80:144)    FILE_NETWORK_OPEN_INFORMATION, what it answered
	//   [144:1168)  UTF-8 filename decode scratch (max NTFS name is 255 UTF-16 = 765 UTF-8 bytes)
	//   [1168:2192) UTF-16 directory path scratch (512 uint16)
	//   [2192:)     FILE_FULL_DIR_INFORMATION buffer (16-byte aligned, ~63 KiB)
	iosb := (*ioStatusBlock)(unsafe.Pointer(&buf[0]))
	attr := (*objectAttributes)(unsafe.Pointer(&buf[16]))
	uname := (*unicodeString)(unsafe.Pointer(&buf[64]))
	own := (*networkOpenInfo)(unsafe.Pointer(&buf[80]))
	nameScratch := buf[144:1168:1168]
	pathScratch := buf[1168:2192:2192]
	data := buf[2192:]

	h, fileObj, err := openDir(dir, pathScratch)
	if err != nil {
		return false
	}
	if fileObj != nil {
		defer fileObj.Close()
	} else {
		defer windows.CloseHandle(h)
	}

	*attr = objectAttributes{
		length:        uint32(unsafe.Sizeof(objectAttributes{})),
		rootDirectory: h,
		objectName:    uintptr(unsafe.Pointer(uname)),
		attributes:    objCaseInsensitive,
	}
	ask := procNtQueryFullAttributesFile.Find() == nil && !onShare(dir)

	addr := procNtQueryDirectoryFile.Addr()
	for {
		*iosb = ioStatusBlock{}
		r1, _, _ := syscall.SyscallN(
			addr,
			uintptr(h),
			0, // Event
			0, // ApcRoutine
			0, // ApcContext
			uintptr(unsafe.Pointer(iosb)),
			uintptr(unsafe.Pointer(&data[0])),
			uintptr(len(data)),
			fileFullDirectoryInformation,
			0, // ReturnSingleEntry = FALSE
			0, // FileName = NULL
			0, // RestartScan = FALSE
		)
		status := uint32(r1)
		switch status {
		case statusNoMoreFiles, statusNoSuchFile:
			return true
		case statusSuccess, statusBufferOverflow:
		default:
			return false
		}
		n := int(iosb.information)
		if n <= 0 || n > len(data) {
			if status == statusBufferOverflow {
				return false
			}
			return true
		}
		b := data[:n]
		for {
			if len(b) < 68 {
				return false
			}
			nextOff := int(binary.LittleEndian.Uint32(b[0:4]))
			createTicks := int64(binary.LittleEndian.Uint64(b[8:16]))
			writeTicks := int64(binary.LittleEndian.Uint64(b[24:32]))
			changeTicks := int64(binary.LittleEndian.Uint64(b[32:40]))
			endOfFile := int64(binary.LittleEndian.Uint64(b[40:48]))
			attrs := binary.LittleEndian.Uint32(b[56:60])
			nameBytes := int(binary.LittleEndian.Uint32(b[60:64]))
			eaSize := binary.LittleEndian.Uint32(b[64:68])
			if nameBytes <= 0 || nameBytes&1 != 0 || 68+nameBytes > len(b) {
				return false
			}
			rawName := b[68 : 68+nameBytes]
			if !isDotOrDotDotUTF16(rawName) {
				name := decodeUTF16LE(rawName, nameScratch[:0])
				mode := winMode(attrs, eaSize)
				var size int64
				if mode == 0 {
					// The folder's entry has the size and times the file had when it
					// was last closed: a session an agent is writing to now, held
					// open, is listed as it was when opened (#12048). The file itself
					// has them as they are, as os.Lstat gives them. One that can't be
					// asked (gone since, locked away) is told as it is listed.
					if ask && attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
						*uname = unicodeString{
							length:        uint16(nameBytes),
							maximumLength: uint16(nameBytes),
							buffer:        uintptr(unsafe.Pointer(&rawName[0])),
						}
						r1, _, _ := syscall.SyscallN(procNtQueryFullAttributesFile.Addr(),
							uintptr(unsafe.Pointer(attr)), uintptr(unsafe.Pointer(own)))
						if uint32(r1) == statusSuccess {
							createTicks, writeTicks = own.creationTime, own.lastWriteTime
							changeTicks, endOfFile = own.changeTime, own.endOfFile
						}
					}
					size = endOfFile
				}
				s := Stat{
					Size:         size,
					Mod:          filetimeToUnixNano(writeTicks),
					Mode:         mode,
					changedDelta: changedDeltaFromTicks(createTicks, writeTicks, changeTicks),
				}
				if !f(name, s) {
					return true
				}
			}
			if nextOff == 0 {
				break
			}
			if nextOff < 68 || nextOff > len(b) {
				return false
			}
			b = b[nextOff:]
		}
	}
}

func isDotOrDotDotUTF16(b []byte) bool {
	if len(b) == 2 {
		return b[0] == '.' && b[1] == 0
	}
	if len(b) == 4 {
		return b[0] == '.' && b[1] == 0 && b[2] == '.' && b[3] == 0
	}
	return false
}

// decodeUTF16LE decodes UTF-16LE bytes into UTF-8 appended to dst, handling
// surrogate pairs the same way syscall.UTF16ToString does.
func decodeUTF16LE(b, dst []byte) []byte {
	for i := 0; i+1 < len(b); i += 2 {
		u := uint16(b[i]) | uint16(b[i+1])<<8
		if u < utf8.RuneSelf {
			dst = append(dst, byte(u))
			continue
		}
		if utf16.IsSurrogate(rune(u)) && i+3 < len(b) {
			u2 := uint16(b[i+2]) | uint16(b[i+3])<<8
			if r := utf16.DecodeRune(rune(u), rune(u2)); r != utf8.RuneError {
				dst = utf8.AppendRune(dst, r)
				i += 2
				continue
			}
		}
		dst = utf8.AppendRune(dst, rune(u))
	}
	return dst
}

// winMode maps Windows FileAttributes and ReparseTag (EaSize on reparse points)
// to Go's fs.FileMode type bits, matching os.Lstat on Windows.
func winMode(attrs, reparseTag uint32) fs.FileMode {
	var m fs.FileMode
	surrogate := attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 && reparseTag&0x20000000 != 0
	if !surrogate && attrs&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
		m |= fs.ModeDir
	}
	if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		switch reparseTag {
		case ioReparseTagSymlink:
			m |= fs.ModeSymlink
		case ioReparseTagAfUnix:
			m |= fs.ModeSocket
		case ioReparseTagDedup:
		default:
			m |= fs.ModeIrregular
		}
	}
	return m
}

func filetimeToUnixNano(ticks int64) int64 {
	return (ticks - winEpochDiffTicks) * 100
}

// changedDeltaFromTicks returns whole seconds (rounded up) NTFS ChangeTime is
// past LastWriteTime, or 0 when ChangeTime is only from creating or backdating
// the file (e.g. copying with preserved mtime or os.Chtimes to an older time,
// where LastWriteTime < CreationTime and ChangeTime stays within 1s of CreationTime).
func changedDeltaFromTicks(createTicks, writeTicks, changeTicks int64) uint32 {
	if changeTicks <= writeTicks {
		return 0
	}
	if writeTicks < createTicks && changeTicks-createTicks <= ticksPerSecond {
		return 0
	}
	d := (uint64(changeTicks) - uint64(writeTicks) + ticksPerSecond - 1) / ticksPerSecond
	if d > math.MaxUint32 {
		return math.MaxUint32
	}
	return uint32(d)
}

func changedDeltaOfFile(path string, _ time.Time) uint32 {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0
	}
	h, err := windows.CreateFile(p, windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return 0
	}
	defer windows.CloseHandle(h)
	var info fileBasicInfo
	if err := windows.GetFileInformationByHandleEx(h, windows.FileBasicInfo,
		(*byte)(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		return 0
	}
	return changedDeltaFromTicks(info.CreationTime, info.LastWriteTime, info.ChangeTime)
}
