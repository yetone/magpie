package appdir

import (
	"errors"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The temporary folder is in the user's profile, where no other account
// may look, until they move it (TEMP=D:\Temp, to keep the system disk
// free). A drive lets every account on the computer read and change what is
// made on it, and Go gives a folder's or a file's mode no meaning on
// Windows: what os.MkdirTemp makes there is everyone's. magpie puts the
// tokens its runs of Claude Code call back with there, whole requests, and
// scripts it starts, one of them as administrator. So these are made with
// their own permissions, there from the first moment: given after, another
// account could have opened them before.

// MkdirTemp is os.MkdirTemp, for a folder only the user may open. On a
// share, or a disk that keeps no permissions (exFAT, FAT32), it is a folder
// like any other.
func MkdirTemp(dir, pattern string) (string, error) {
	p, err := newTemp(dir, pattern, mkdirPrivate)
	if err != nil {
		return os.MkdirTemp(dir, pattern)
	}
	return p, nil
}

// CreateTemp is os.CreateTemp, for a file only the user may open.
func CreateTemp(dir, pattern string) (*os.File, error) {
	var f *os.File
	_, err := newTemp(dir, pattern, func(p string) (err error) {
		f, err = createPrivate(p)
		return err
	})
	if err != nil {
		return os.CreateTemp(dir, pattern)
	}
	return f, nil
}

// heldTemps are the temporary folders kept where they are (holdAbove), once
// a run each.
var heldTemps sync.Map

// newTemp makes a new name in dir as os.MkdirTemp does, a number where
// pattern's last * is or at its end.
func newTemp(dir, pattern string, create func(string) error) (string, error) {
	if dir == "" {
		dir = os.TempDir()
	}
	if strings.ContainsAny(pattern, `\/`) {
		return "", errors.New("pattern contains path separator") // os says so
	}
	if remote(dir) {
		return "", errors.ErrUnsupported // its accounts aren't this computer's
	}
	if dir == os.TempDir() {
		// who may move it away could put another in its place
		if _, held := heldTemps.LoadOrStore(dir, true); !held {
			holdAbove(filepath.Join(dir, "x"))
		}
	}
	before, after := pattern, ""
	if i := strings.LastIndexByte(pattern, '*'); i >= 0 {
		before, after = pattern[:i], pattern[i+1:]
	}
	for try := 0; ; try++ {
		p := filepath.Join(dir, before+strconv.FormatUint(uint64(rand.Uint32()), 10)+after)
		if err := create(p); err == nil || !errors.Is(err, fs.ErrExist) || try > 10000 {
			return p, err
		}
	}
}

// onlyUser is the permissions of a folder in the user's profile: theirs,
// the computer's administrators' and Windows' own; and more's.
func onlyUser(flags string, more ...string) (*windows.SecurityAttributes, error) {
	me, err := userSID()
	if err != nil {
		return nil, err
	}
	aces := "D:P"
	for _, who := range []string{"SY", "BA", me.String()} {
		aces += "(A;" + flags + ";FA;;;" + who + ")"
	}
	sd, err := windows.SecurityDescriptorFromString(aces + strings.Join(more, ""))
	if err != nil {
		return nil, err
	}
	sa := &windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	return sa, nil
}

// mkdirPrivate makes the folder dir, its user's alone from the start.
func mkdirPrivate(dir string) error {
	sa, err := onlyUser("OICI")
	if err != nil {
		return err
	}
	return mkdirWith(dir, sa)
}

// mkdirWith makes the folder dir with the permissions sa.
func mkdirWith(dir string, sa *windows.SecurityAttributes) error {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	if err := windows.CreateDirectory(p, sa); err != nil {
		return &os.PathError{Op: "mkdir", Path: dir, Err: err}
	}
	return nil
}

// createPrivate makes the file path, its user's alone from the start, and
// opens it as os.CreateTemp does.
func createPrivate(path string) (*os.File, error) {
	sa, err := onlyUser("")
	if err != nil {
		return nil, err
	}
	return createWith(path, sa)
}

// createWith makes the file path with the permissions sa, and opens it.
func createWith(path string, sa *windows.SecurityAttributes) (*os.File, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, sa,
		windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

// UserID is the last number of the account magpie runs as, what tells one
// account of this computer from another, as a uid does elsewhere.
func UserID() (string, error) {
	me, err := userSID()
	if err != nil {
		return "", err
	}
	s := me.String()
	return s[strings.LastIndexByte(s, '-')+1:], nil
}

// MkdirPrivate makes the folder dir, at a name another account can guess,
// for its user alone. One there already is kept as it is: OnlyMine says
// whether it may be used.
func MkdirPrivate(dir string) error {
	if remote(dir) {
		return os.MkdirAll(dir, 0o700)
	}
	if err := mkdirPrivate(dir); err != nil {
		return os.MkdirAll(dir, 0o700) // there already, or its parent isn't
	}
	return nil
}

// OnlyMine is whether the folder dir is the user's and no other account
// was let in it. On a share or a disk that keeps no permissions there is
// no telling, and it is true.
func OnlyMine(dir string) bool {
	if remote(dir) {
		return true
	}
	switch mine, err := isMine(dir); {
	case errors.Is(err, errNoOwner):
		return true
	case err != nil || !mine:
		return false
	}
	return !Shared(dir)
}

// Shared is whether dir lets in accounts of this computer the user didn't
// name, as a drive's own folders do.
func Shared(dir string) bool {
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return false
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return false
	}
	if acl == nil {
		return true // no list: everyone may do anything
	}
	for i := range uint32(acl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if windows.GetAce(acl, i, &ace) != nil {
			return true
		}
		if ace.Header.AceType == windows.ACCESS_ALLOWED_ACE_TYPE && everyone((*windows.SID)(unsafe.Pointer(&ace.SidStart))) {
			return true
		}
	}
	return false
}
