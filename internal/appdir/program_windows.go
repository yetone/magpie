package appdir

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// magpie can be installed on another drive (D:\magpie), and a portable one
// is wherever the user put it. A drive lets every account on the computer
// change what is made on it, so another account could put a program of its
// own in magpie.exe's place, which then ran as the user, with their keys.
// Others may still read it and start it, as they may what is in Program
// Files.

const (
	mayRun     = 0x1200a9 // read and execute, as Explorer calls it
	genericRun = windows.GENERIC_READ | windows.GENERIC_EXECUTE
	// what it takes to move a folder away and put another in its place
	mayMove = windows.DELETE | windows.WRITE_DAC | windows.WRITE_OWNER | windows.GENERIC_ALL | 0x40 // FILE_DELETE_CHILD
)

// ErrOthersFolder is a folder another account of this computer may change
// what is in, being its own or in one that is.
var ErrOthersFolder = errors.New("another account on this computer can change what is in this folder")

// OthersFolder is ErrOthersFolder when dir, or a folder it is in, is
// another account's of this computer, which may do with its own folder what
// it likes. A folder that isn't there yet is its parent's to say. What the
// user's profile is in is not asked about: all they have is there.
func OthersFolder(dir string) error {
	if remote(dir) {
		return nil
	}
	home, _ := os.UserHomeDir()
	for d := filepath.Clean(dir); filepath.Dir(d) != d && !strings.EqualFold(d, home); d = filepath.Dir(d) {
		if whose(d) == anothers {
			return fmt.Errorf("%s: %w", d, ErrOthersFolder)
		}
	}
	return nil
}

// KeepProgram has only the user change the magpie at exe, at each start:
// the folder it was installed in with all that is in it, or, of a portable
// one, in a folder the user may keep other things in, the program and the
// files magpie runs from beside it. The folders it is in stay where they
// are too (holdAbove). It is ErrOthersFolder when one of them is another
// account's, who can put another there all the same.
//
// beside are the names of more files the user's terminal runs from there.
func KeepProgram(exe string, installed bool, beside ...string) error {
	dir := filepath.Dir(exe)
	if remote(dir) {
		return nil
	}
	if installed {
		onlyMineToChange(dir)
	}
	holdAbove(exe)
	// a file moved here kept what it had where it was
	for _, name := range append([]string{filepath.Base(exe), "magpie.com", "magpie.cmd", "conpty"}, beside...) {
		onlyMineToChange(filepath.Join(dir, name))
	}
	return OthersFolder(exe)
}

// onlyMineToChange has only the user change path and, a folder, what is in
// it: what the drive gave everyone is reading and starting from now on.
// Nothing on a disk that keeps no permissions (exFAT, FAT32), and nothing
// that isn't the user's.
func onlyMineToChange(path string) {
	if whose(path) != mine {
		return
	}
	if err := rewrite(path, readOnly, true); err != nil {
		log.Printf("appdir: %s stays open to this computer's other accounts: %v", path, err)
	}
}

// mayAdd is what it takes to put a file or a folder in a folder, or to
// give oneself that.
const mayAdd = 0x2 | 0x4 | // FILE_ADD_FILE, FILE_ADD_SUBDIRECTORY
	windows.WRITE_DAC | windows.WRITE_OWNER | windows.GENERIC_WRITE | windows.GENERIC_ALL

// OthersMayAdd is whether another account of this computer can put a
// program in the folder dir: it is that account's, or lets everyone, as
// what is made at the top of a drive does. On the user's PATH, what they
// put there would run as the command it is named after.
func OthersMayAdd(dir string) bool {
	if remote(dir) {
		return false
	}
	if whose(dir) == anothers {
		return true
	}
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
		if ace.Header.AceType == windows.ACCESS_ALLOWED_ACE_TYPE && ace.Header.AceFlags&windows.INHERIT_ONLY_ACE == 0 &&
			ace.Mask&mayAdd != 0 && everyone((*windows.SID)(unsafe.Pointer(&ace.SidStart))) {
			return true
		}
	}
	return false
}

// MkdirProgram makes the folder dir, for a program: only the user may
// change what is put in it, from the first moment, and whoever may start
// what is beside it may start that too. One that is there already is made
// so; ErrOthersFolder when it is another account's.
func MkdirProgram(dir string) error {
	above := filepath.Dir(dir)
	if err := os.MkdirAll(above, 0o755); err != nil {
		return err
	}
	if remote(dir) {
		return os.MkdirAll(dir, 0o755)
	}
	holdAbove(dir)
	if Shared(above) {
		sa, err := programAccess("OICI")
		if err != nil {
			return err
		}
		if err := mkdirWith(dir, sa); err == nil || !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if whose(dir) == anothers {
		return fmt.Errorf("%s: %w", dir, ErrOthersFolder)
	}
	onlyMineToChange(dir)
	return nil
}

// CreateProgram is os.CreateTemp for a program that is going to be moved
// into place in dir: a file moved keeps its permissions, and made there
// like any other, it would be everyone's to change.
func CreateProgram(dir, pattern string) (*os.File, error) {
	if remote(dir) || !Shared(dir) {
		return os.CreateTemp(dir, pattern)
	}
	sa, err := programAccess("")
	if err != nil {
		return nil, err
	}
	var f *os.File
	_, err = newTemp(dir, pattern, func(p string) (err error) {
		f, err = createWith(p, sa)
		return err
	})
	if err != nil {
		return nil, err
	}
	return f, nil
}

// programAccess is the permissions of a program in a folder everyone may
// look in: its user's, and everyone's to read and start.
func programAccess(flags string) (*windows.SecurityAttributes, error) {
	return onlyUser(flags, "(A;"+flags+";0x1200a9;;;BU)")
}

// TrustBeside is whether what is at path, beside the magpie at exe, may say
// how magpie runs. On a drive every account may put things in the folder a
// portable magpie is in: what another account of this computer put there
// is not followed, unless the program is that account's too, which could
// have it do anything then.
func TrustBeside(exe, path string) bool {
	if remote(path) {
		return true
	}
	switch whose(path) {
	case anothers:
		a, err := ownerOf(path)
		if err != nil {
			return false
		}
		b, err := ownerOf(exe)
		return err == nil && a.Equals(b)
	case hidden:
		return false
	}
	return true
}

// whose is who owns path, itself and not what it links to: an account that
// owns a link can point it elsewhere at any time.
func whose(path string) owner {
	sid, err := ownerOf(path)
	switch {
	case errors.Is(err, fs.ErrPermission):
		return hidden
	case err != nil:
		return noOnes // not there, or on a disk that keeps no owners
	}
	me, err := userSID()
	if err != nil {
		return hidden
	}
	if ours(sid, me) {
		return mine
	}
	if everyone(sid) {
		return noOnes
	}
	// the owner a Windows that was here before left, or another computer's
	// on a disk that came from it, is no account of this one
	_, _, use, err := sid.LookupAccount("")
	if errors.Is(err, windows.ERROR_NONE_MAPPED) {
		return noOnes
	}
	if err == nil && use != windows.SidTypeUser {
		return noOnes // TrustedInstaller, a service, a group
	}
	return anothers
}

type owner int

const (
	noOnes   owner = iota // none that is an account of this computer
	mine                  // the user's, the administrators' or Windows'
	anothers              // another account's of this computer
	hidden                // not for the user to know
)

func ownerOf(path string) (*windows.SID, error) {
	h, err := openItself(path, windows.READ_CONTROL)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(h)
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return nil, err
	}
	sid, _, err := sd.Owner()
	if err != nil {
		return nil, err
	}
	if sid == nil {
		return nil, errNoOwner
	}
	return sid.Copy()
}

// openItself opens the file or folder at path, a link as the link.
func openItself(path string, access uint32) (windows.Handle, error) {
	if len(path) >= 248 && filepath.IsAbs(path) && !strings.HasPrefix(path, `\\`) {
		path = `\\?\` + filepath.Clean(path) // longer than Windows takes otherwise
	}
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	return windows.CreateFile(p, access,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
}

// readOnly leaves of what everyone has the reading and starting.
func readOnly(mask windows.ACCESS_MASK, flags uint8) []grant {
	keep := mask & (mayRun | genericRun)
	if mask&windows.GENERIC_ALL != 0 {
		keep |= genericRun
	}
	if keep == mask {
		return nil
	}
	return []grant{{keep, flags}}
}

// stayPut takes from what everyone has on a folder what it takes to move
// it away. What is in it goes on having from it what it had.
func stayPut(mask windows.ACCESS_MASK, flags uint8) []grant {
	if mask&mayMove == 0 || flags&windows.INHERIT_ONLY_ACE != 0 {
		return nil
	}
	keep := mask &^ mayMove
	if mask&windows.GENERIC_ALL != 0 {
		keep |= genericRun | windows.GENERIC_WRITE
	}
	const down = windows.OBJECT_INHERIT_ACE | windows.CONTAINER_INHERIT_ACE
	out := []grant{{keep, flags &^ (down | windows.NO_PROPAGATE_INHERIT_ACE)}}
	if flags&down != 0 {
		out = append(out, grant{mask, flags | windows.INHERIT_ONLY_ACE})
	}
	return out
}

// holdAbove keeps the folders path is in where they are: who may rename
// D:\Apps could put another in its place, with a magpie of its own in it.
// Only the user's own folders, and only what the drive gave everyone;
// making files in them goes on as before.
func holdAbove(path string) {
	if remote(path) {
		return
	}
	for d := filepath.Dir(filepath.Clean(path)); filepath.Dir(d) != d; d = filepath.Dir(d) {
		if whose(d) == mine {
			_ = rewrite(d, stayPut, false)
		}
	}
}

// grant is one entry of a list of permissions: what, and for which of the
// folder and the things in it.
type grant struct {
	mask  windows.ACCESS_MASK
	flags uint8
}

// rewrite changes what path has from the folder above it for everyone to
// what as makes of it (nil leaves it), and gives the user, who may have had
// their own part from everyone's, all of it. below has what is in the
// folder path follow; without it, that keeps what it has. When all is left as
// it is nothing is written, so a start after the first only reads, and what
// the user gave by hand stays.
func rewrite(path string, as func(mask windows.ACCESS_MASK, flags uint8) []grant, below bool) error {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil {
		return err // no permissions kept here
	}
	aces, err := acesOf(acl)
	if err != nil {
		return err
	}
	var deny, allow [][]byte
	changed := false
	for _, b := range aces {
		ace := (*windows.ACCESS_ALLOWED_ACE)(unsafe.Pointer(&b[0]))
		if ace.Header.AceType == windows.ACCESS_DENIED_ACE_TYPE {
			deny = append(deny, b)
			continue
		}
		if ace.Header.AceType == windows.ACCESS_ALLOWED_ACE_TYPE && ace.Header.AceFlags&windows.INHERITED_ACE != 0 &&
			everyone((*windows.SID)(unsafe.Pointer(&ace.SidStart))) {
			if gs := as(ace.Mask, ace.Header.AceFlags); gs != nil {
				changed = true
				for _, g := range gs {
					if g.mask == 0 {
						continue
					}
					c := append([]byte(nil), b...)
					e := (*windows.ACCESS_ALLOWED_ACE)(unsafe.Pointer(&c[0]))
					e.Mask, e.Header.AceFlags = g.mask, g.flags
					allow = append(allow, c)
				}
				continue
			}
		}
		allow = append(allow, b)
	}
	if !changed {
		return nil
	}
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	me, err := userSID()
	if err != nil {
		return err
	}
	flags := ""
	if fi.IsDir() && below {
		flags = "OICI"
	}
	own, err := windows.SecurityDescriptorFromString("D:(A;" + flags + ";FA;;;" + me.String() + ")")
	if err != nil {
		return err
	}
	all, _, err := own.DACL()
	if err != nil {
		return err
	}
	first, err := acesOf(all)
	if err != nil {
		return err
	}
	now, err := newACL(append(append(deny, first...), allow...))
	if err != nil {
		return err
	}
	if below {
		return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
			windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, now, nil)
	}
	return setOnly(path, now)
}

// acesOf is a copy of each entry of acl.
func acesOf(acl *windows.ACL) ([][]byte, error) {
	var out [][]byte
	for i := range uint32(acl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, i, &ace); err != nil {
			return nil, err
		}
		out = append(out, append([]byte(nil), unsafe.Slice((*byte)(unsafe.Pointer(ace)), ace.Header.AceSize)...))
	}
	return out, nil
}

// setOnly gives the folder path the permissions acl and leaves what is in
// it alone: SetNamedSecurityInfo goes through all of it, which in a folder
// the user keeps a disk's worth of things in takes minutes.
func setOnly(path string, acl *windows.ACL) error {
	h, err := openItself(path, windows.READ_CONTROL|windows.WRITE_DAC)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	sd, err := windows.NewSecurityDescriptor()
	if err != nil {
		return err
	}
	if err := sd.SetDACL(acl, true, false); err != nil {
		return err
	}
	if err := sd.SetControl(windows.SE_DACL_PROTECTED, windows.SE_DACL_PROTECTED); err != nil {
		return err
	}
	err = windows.SetKernelObjectSecurity(h, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, sd)
	runtime.KeepAlive(acl)
	return err
}
