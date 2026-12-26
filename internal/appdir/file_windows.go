package appdir

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"

	"github.com/yetone/magpie/internal/steady"
)

func init() { steady.TempsBy(CreateBeside) }

// OpenToOthers is whether the user's own file at path is one every account
// on this computer may open, as a file made on a drive other than the
// profile's is. False when it can't be told, or can't be changed: another
// account's file, one on a share, or on a disk that keeps no permissions.
func OpenToOthers(path string) bool {
	if remote(path) {
		return false
	}
	acl, err := closedACL(path, true)
	return err == nil && acl != nil
}

// KeepFile makes the user's own file at path theirs alone to open, with the
// accounts they gave it to by name.
func KeepFile(path string) {
	if !remote(path) {
		_ = closeTo(path, true)
	}
}

// CreateBeside is os.CreateTemp for a file that is going to be renamed over
// path, or be path where there is none. A file renamed keeps its own
// permissions, so one the user had closed to the other accounts was open to
// them again once magpie had written it: this one has the permissions the
// file at path was given, its folder's when it was given none. With mine it
// is its user's alone to open, whatever those say (KeepFile).
func CreateBeside(path, pattern string, mine bool) (*os.File, error) {
	dir := filepath.Dir(path)
	if remote(dir) {
		return os.CreateTemp(dir, pattern)
	}
	given, how := givenACL(path)
	if given == nil && !mine {
		return os.CreateTemp(dir, pattern)
	}
	var f *os.File
	tmp, err := newTemp(dir, pattern, func(p string) (err error) {
		f, err = createHeld(p)
		return err
	})
	if err != nil {
		return os.CreateTemp(dir, pattern) // which says what is wrong with dir
	}
	if given != nil {
		_ = windows.SetNamedSecurityInfo(tmp, windows.SE_FILE_OBJECT, how, nil, nil, given, nil)
	}
	if mine {
		KeepFile(tmp)
	}
	return f, nil
}

// createHeld makes the file path with its folder's permissions, and opens
// it so that nobody else can until it is closed: what it is opened with
// then is what it was given meanwhile.
func createHeld(path string) (*os.File, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil,
		windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

// givenACL is the permissions the user's own file at path was given itself,
// and how to give them to another; nil when it has only its folder's.
func givenACL(path string) (*windows.ACL, windows.SECURITY_INFORMATION) {
	if mine, err := isMine(path); err != nil || !mine {
		return nil, 0
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return nil, 0
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil {
		return nil, 0
	}
	if control, _, err := sd.Control(); err != nil {
		return nil, 0
	} else if control&windows.SE_DACL_PROTECTED != 0 {
		return acl, windows.DACL_SECURITY_INFORMATION | windows.PROTECTED_DACL_SECURITY_INFORMATION
	}
	for i := range uint32(acl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, i, &ace); err != nil {
			return nil, 0
		}
		if ace.Header.AceFlags&windows.INHERITED_ACE == 0 {
			// the rest is from its folder, and comes from there again
			return acl, windows.DACL_SECURITY_INFORMATION | windows.UNPROTECTED_DACL_SECURITY_INFORMATION
		}
	}
	return nil, 0
}
