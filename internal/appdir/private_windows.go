package appdir

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// KeepPrivate makes magpie's folders their user's alone to open, wherever
// they are. In the user's profile they are already, by the profile's own
// permissions. On another disk (moved there, a portable magpie's data
// folder, one XDG_CONFIG_HOME names) they were not: a drive lets every
// account on the computer read and change what is made on it, so another
// account read the providers' keys, and could write the settings magpie
// starts programs from. What the drive gave everyone is taken away; an
// account the user named keeps what it was given, and a folder that is
// another account's, or on a disk that keeps no permissions (exFAT), is
// left as it is.
func KeepPrivate() {
	cfg, cache := whereIs(Config()), whereIs(Cache())
	if root := filepath.Dir(cfg); filepath.Base(root) == MoveName && filepath.Base(cfg) == "config" {
		// the folder Move made: who may rename what is in it could put
		// another in its place
		_ = shutOut(root)
	}
	_ = shutOut(cfg)
	_ = shutOut(cache)
	// nor may anyone move a folder these are in away, and put another with
	// settings of theirs in its place
	holdAbove(cfg)
	holdAbove(cache)
}

// whereIs is the folder dir links to, or dir.
func whereIs(dir string) string {
	if t, ok := linkOf(dir); ok {
		return t
	}
	return dir
}

// makePrivate makes dir a folder only its user may open, as the profile is.
// One that is there already is kept when it is the user's, and made anew
// when it is another account's, which could open whatever is put in it. On
// a share or a disk that keeps no permissions (exFAT, FAT32) it is a folder
// like any other.
func makePrivate(dir string) error {
	if remote(dir) {
		return os.MkdirAll(dir, 0o755)
	}
	switch mine, err := isMine(dir); {
	case err == nil && mine:
		_ = shutOut(dir)
		return nil
	case err == nil:
		if err := os.Remove(dir); err != nil {
			return fmt.Errorf("%s belongs to another account on this computer: pick another folder", dir)
		}
	case !errors.Is(err, fs.ErrNotExist):
		return os.MkdirAll(dir, 0o755)
	}
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	return mkdirPrivate(dir)
}

// remote is whether dir is on another computer, which has accounts of its
// own.
func remote(dir string) bool {
	p, err := windows.UTF16PtrFromString(filepath.VolumeName(dir) + `\`)
	return err == nil && windows.GetDriveType(p) == windows.DRIVE_REMOTE
}

// errNoOwner is what a folder on a disk that keeps no permissions answers:
// it is everyone's.
var errNoOwner = errors.New("this disk keeps no owners")

func userSID() (*windows.SID, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	return u.User.Sid, nil
}

// isMine says whether dir is the user's: theirs, or made by a program they
// ran as an administrator.
func isMine(dir string) (bool, error) {
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return false, err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return false, err
	}
	me, err := userSID()
	if err != nil {
		return false, err
	}
	if owner == nil || owner.IsWellKnown(windows.WinWorldSid) {
		return false, errNoOwner
	}
	return ours(owner, me), nil
}

// ours is whether sid has everything in a user's profile too: the user, the
// computer's administrators and Windows itself.
func ours(sid, me *windows.SID) bool {
	return sid.Equals(me) || sid.IsWellKnown(windows.WinBuiltinAdministratorsSid) || sid.IsWellKnown(windows.WinLocalSystemSid)
}

// everyone is whether sid is not an account but whoever uses the computer
// (or its domain), as a drive's own permissions name them.
func everyone(sid *windows.SID) bool {
	switch s := sid.String(); s {
	case "S-1-1-0", // Everyone
		"S-1-2-0", "S-1-2-1", // Local, Console logon
		"S-1-5-2", "S-1-5-3", "S-1-5-4", "S-1-5-7", // Network, Batch, Interactive, Anonymous
		"S-1-5-11", "S-1-5-13", "S-1-5-14", "S-1-5-15", // Authenticated Users, Terminal Server Users, Remote Interactive, This Organization
		"S-1-5-113",                    // Local account
		"S-1-5-32-545", "S-1-5-32-546", // Users, Guests
		"S-1-5-32-547",             // Power Users
		"S-1-15-2-1", "S-1-15-2-2": // every app package
		return true
	default: // a domain's Users, Guests, Computers
		return strings.HasPrefix(s, "S-1-5-21-") &&
			(strings.HasSuffix(s, "-513") || strings.HasSuffix(s, "-514") || strings.HasSuffix(s, "-515"))
	}
}

// shutOut takes from dir, and from all that is in it, what it has from the
// folder above it for everyone. It changes nothing when that is nothing,
// so what the user gives by hand after stays.
func shutOut(dir string) error { return closeTo(dir, false) }

// closeTo leaves path to its user and the accounts they named: a folder
// (shutOut), or one file, which loses all it lets everyone do, whoever
// gave them that.
func closeTo(path string, file bool) error {
	acl, err := closedACL(path, file)
	if err != nil || acl == nil {
		return err
	}
	// protected: the folder above has no more say, and what is in path and
	// had its permissions from there has them from path now
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}

// closedACL is what closeTo gives path, nil when everyone has nothing
// there already.
func closedACL(path string, file bool) (*windows.ACL, error) {
	if mine, err := isMine(path); err != nil || !mine {
		return nil, err
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return nil, err
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil {
		return nil, err // no permissions kept here
	}
	me, err := userSID()
	if err != nil {
		return nil, err
	}
	var deny, allow [][]byte
	open := false
	for i := range uint32(acl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, i, &ace); err != nil {
			return nil, err
		}
		b := append([]byte(nil), unsafe.Slice((*byte)(unsafe.Pointer(ace)), ace.Header.AceSize)...)
		switch ace.Header.AceType {
		case windows.ACCESS_ALLOWED_ACE_TYPE:
			sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
			given := ace.Header.AceFlags&windows.INHERITED_ACE == 0
			if everyone(sid) && (file || !given) {
				open = true
				continue
			}
			if ours(sid, me) && (file || !given) {
				continue // given below
			}
			allow = append(allow, b)
		case windows.ACCESS_DENIED_ACE_TYPE:
			deny = append(deny, b)
		default:
			allow = append(allow, b)
		}
	}
	if !open {
		return nil, nil
	}
	flags := "OICI"
	if file {
		flags = ""
	}
	base, err := windows.SecurityDescriptorFromString("D:(A;" + flags + ";FA;;;SY)(A;" + flags + ";FA;;;BA)(A;" + flags + ";FA;;;" + me.String() + ")")
	if err != nil {
		return nil, err
	}
	full, _, err := base.DACL()
	if err != nil {
		return nil, err
	}
	for i := range uint32(full.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(full, i, &ace); err != nil {
			return nil, err
		}
		allow = append(allow, append([]byte(nil), unsafe.Slice((*byte)(unsafe.Pointer(ace)), ace.Header.AceSize)...))
	}
	return newACL(append(deny, allow...))
}

// newACL is the list of aces, each its folder's own now.
func newACL(aces [][]byte) (*windows.ACL, error) {
	const header = 8 // ACL: revision, a zero, size, count, a zero
	size := header
	for _, a := range aces {
		size += len(a)
	}
	if size > 0xffff {
		return nil, windows.ERROR_INVALID_ACL
	}
	// uint32s: an ACL starts on a 4-byte boundary, and each ACE's size is
	// a multiple of it
	buf := make([]uint32, (size+3)/4)
	b := unsafe.Slice((*byte)(unsafe.Pointer(&buf[0])), size)
	b[0] = 4 // ACL_REVISION_DS, which may hold every kind
	b[2], b[3] = byte(size), byte(size>>8)
	b[4], b[5] = byte(len(aces)), byte(len(aces)>>8)
	at := header
	for _, a := range aces {
		n := copy(b[at:], a)
		b[at+1] &^= windows.INHERITED_ACE
		at += n
	}
	return (*windows.ACL)(unsafe.Pointer(&buf[0])), nil
}
