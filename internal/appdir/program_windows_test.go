package appdir

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/yetone/magpie/internal/testenv"
)

// othersMay is what whoever uses the computer may do with p itself, by the
// entries that say it.
func othersMay(t *testing.T, p string) (mask windows.ACCESS_MASK) {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatalf("%s: %v", p, err)
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil {
		t.Fatalf("%s: no list of permissions: %v", p, err)
	}
	for i := range uint32(acl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, i, &ace); err != nil {
			t.Fatal(err)
		}
		if ace.Header.AceType == windows.ACCESS_ALLOWED_ACE_TYPE && ace.Header.AceFlags&windows.INHERIT_ONLY_ACE == 0 &&
			everyone((*windows.SID)(unsafe.Pointer(&ace.SidStart))) {
			mask |= ace.Mask
		}
	}
	return mask
}

const (
	change = windows.FILE_WRITE_DATA | windows.FILE_APPEND_DATA | mayMove
	start  = windows.FILE_READ_DATA | windows.FILE_EXECUTE
)

// named is whether an entry of p's own, not one for the things in it, gives
// the account of that number all of access.
func named(t *testing.T, p string, sid *windows.SID, access windows.ACCESS_MASK) bool {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatalf("%s: %v", p, err)
	}
	acl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	for i := range uint32(acl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, i, &ace); err != nil {
			t.Fatal(err)
		}
		if ace.Header.AceType == windows.ACCESS_ALLOWED_ACE_TYPE && ace.Header.AceFlags&windows.INHERIT_ONLY_ACE == 0 &&
			ace.Mask&access == access && sid.Equals((*windows.SID)(unsafe.Pointer(&ace.SidStart))) {
			return true
		}
	}
	return false
}

// onlyStarted fails when others may change p, or may not start it, and when
// the user, who had it from everyone's, may not change it themselves.
func onlyStarted(t *testing.T, ps ...string) {
	t.Helper()
	me, err := userSID()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ps {
		if !named(t, p, me, start|windows.FILE_WRITE_DATA|windows.DELETE) {
			t.Errorf("the user can't change %s: %s", p, aclOf(t, p))
		}
		if m := othersMay(t, p); m&change != 0 {
			t.Errorf("every account may change %s: %s", p, aclOf(t, p))
		} else if m&start != start {
			t.Errorf("the other accounts can't start %s any more: %s", p, aclOf(t, p))
		}
	}
}

// guest makes ps another account's of this computer.
func guest(t *testing.T, ps ...string) {
	t.Helper()
	testenv.GiveToGuest(t, ps...)
	for _, p := range ps {
		if whose(p) != anothers {
			t.Fatalf("%s: its owner is %d", p, whose(p))
		}
	}
}

// magpie installed on another drive is its user's to change: no other
// account can put a program of its own in its place, or move the folder it
// is in away and put one there. They can start it, the user can update and
// remove it, and what else is on the drive stays as it was.
func TestProgramOnAnotherDrive(t *testing.T) {
	d := drive(t)
	dir := filepath.Join(d, "Apps", "magpie")
	exe, com := filepath.Join(dir, "magpie.exe"), filepath.Join(dir, "magpie.com")
	beside := filepath.Join(d, "Apps", "game", "game.exe")
	put(t, exe, com, beside)
	was := aclOf(t, beside)
	for _, p := range []string{dir, exe, com} {
		if othersMay(t, p)&change == 0 {
			t.Fatalf("%s isn't everyone's to begin with: %s", p, aclOf(t, p))
		}
	}

	if err := KeepProgram(exe, true); err != nil {
		t.Fatal(err)
	}
	onlyStarted(t, dir, exe, com)
	if m := othersMay(t, filepath.Dir(dir)); m&mayMove != 0 {
		t.Errorf("every account may move %s away: %s", filepath.Dir(dir), aclOf(t, filepath.Dir(dir)))
	} else if m&windows.FILE_WRITE_DATA == 0 {
		t.Errorf("nobody else can make a file in %s any more: %s", filepath.Dir(dir), aclOf(t, filepath.Dir(dir)))
	}
	if a := aclOf(t, beside); a != was {
		t.Errorf("%s, not magpie's, was changed: %s, was %s", beside, a, was)
	}
	later := filepath.Join(d, "Apps", "later.txt")
	put(t, later)
	if othersMay(t, later)&windows.FILE_WRITE_DATA == 0 {
		t.Errorf("a file made beside it after isn't as the drive makes them: %s", aclOf(t, later))
	}

	// a start after changes nothing, what was given by hand included
	setACL(t, exe, strings.TrimLeft(aclOf(t, exe), "D:PARI")+"(A;;0x1301bf;;;BU)")
	given := []string{aclOf(t, dir), aclOf(t, exe), aclOf(t, filepath.Dir(dir))}
	if err := KeepProgram(exe, true); err != nil {
		t.Fatal(err)
	}
	for i, p := range []string{dir, exe, filepath.Dir(dir)} {
		if a := aclOf(t, p); a != given[i] {
			t.Errorf("%s changed at the next start: %s, was %s", p, a, given[i])
		}
	}

	// an update, and its removal
	f, err := CreateProgram(dir, ".magpie-install-*")
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err := os.Rename(exe, exe+".old"); err != nil {
		t.Error(err)
	}
	if err := os.Rename(f.Name(), exe); err != nil {
		t.Error(err)
	}
	onlyStarted(t, exe)
	if err := os.RemoveAll(dir); err != nil {
		t.Error(err)
	}
	if err := os.Rename(filepath.Dir(dir), filepath.Join(d, "Programs")); err != nil {
		t.Errorf("the user can't rename their own folder: %v", err)
	}
}

// A portable magpie is in a folder the user keeps other things in: the
// program is theirs alone to change, and the rest there stays as it was.
func TestProgramPortableOnAnotherDrive(t *testing.T) {
	d := drive(t)
	exe := filepath.Join(d, "Tools", "magpie.exe")
	com, con := filepath.Join(d, "Tools", "magpie.com"), filepath.Join(d, "Tools", "conpty", "conpty.dll")
	notes := filepath.Join(d, "Tools", "notes.txt")
	put(t, exe, com, con, notes)
	was := aclOf(t, notes)
	if err := KeepProgram(exe, false); err != nil {
		t.Fatal(err)
	}
	onlyStarted(t, exe, com, con, filepath.Dir(con))
	if m := othersMay(t, filepath.Dir(exe)); m&mayMove != 0 {
		t.Errorf("every account may move %s away: %s", filepath.Dir(exe), aclOf(t, filepath.Dir(exe)))
	}
	if a := aclOf(t, notes); a != was {
		t.Errorf("%s was changed: %s, was %s", notes, a, was)
	}
	for _, p := range []string{exe, notes} {
		if err := os.WriteFile(p, []byte("new"), 0o600); err != nil {
			t.Error(err)
		}
		if err := os.Remove(p); err != nil {
			t.Error(err)
		}
	}
}

// What is made for a program is its user's to change from the start, a
// folder there already too; in a folder that isn't shared it is as any
// other.
func TestProgramMadeOnAnotherDrive(t *testing.T) {
	d := drive(t)
	signedIn, err := windows.CreateWellKnownSid(windows.WinAuthenticatedUserSid)
	if err != nil {
		t.Fatal(err)
	}
	fresh, there := filepath.Join(d, "a", "magpie"), filepath.Join(d, "magpie")
	put(t, filepath.Join(there, "magpie.exe"))
	for _, dir := range []string{fresh, there} {
		if err := MkdirProgram(dir); err != nil {
			t.Fatal(err)
		}
		in := filepath.Join(dir, "x", "y.exe")
		put(t, in)
		f, err := CreateProgram(dir, "z-*.exe")
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
		onlyStarted(t, dir, in, f.Name())
		// made with these permissions, not given them after: what the drive
		// gives, to every account signed in, was never there
		made := []string{f.Name()}
		if dir == fresh {
			made = append(made, dir)
		}
		for _, p := range made {
			if named(t, p, signedIn, windows.FILE_READ_DATA) {
				t.Errorf("%s was the drive's before it was the user's: %s", p, aclOf(t, p))
			}
		}
	}
	onlyStarted(t, filepath.Join(there, "magpie.exe"))
	f, err := CreateProgram(d, "z-*.exe")
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	onlyStarted(t, f.Name())

	own := t.TempDir()
	if err := MkdirProgram(filepath.Join(own, "p")); err != nil {
		t.Fatal(err)
	}
	if m := othersMay(t, filepath.Join(own, "p")); m != 0 {
		t.Errorf("others were let into the user's own folder: %s", aclOf(t, filepath.Join(own, "p")))
	}
}

// sameFolder is whether a and b are one folder: the temporary folder may be
// spelled with a short name (RUNNER~1), which Resolve writes out.
func sameFolder(a, b string) bool {
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

// What another account of the computer put beside a portable magpie on a
// drive everyone may write to is not followed: not its settings, not its
// word that magpie is portable, nor where the pages' storage is. The
// user's own is, and so is all of it when the program is that account's.
func TestProgramBesideFromAnotherAccount(t *testing.T) {
	d := drive(t)
	t.Setenv("APPDATA", filepath.Join(d, "appdata"))
	at := func(name string) (exe, data, marker string) {
		dir := filepath.Join(d, name)
		return filepath.Join(dir, "magpie.exe"), filepath.Join(dir, DataName), filepath.Join(dir, MarkerName)
	}
	exe, data, marker := at("own")
	put(t, exe, filepath.Join(data, "magpie", "settings.json"), marker)
	if got := Resolve(exe); !sameFolder(got, data) {
		t.Fatalf("the user's own data folder isn't taken: %q", got)
	}

	exe, data, marker = at("planted")
	put(t, exe, filepath.Join(data, "magpie", "settings.json"))
	if Resolve(exe) == "" {
		t.Fatal("a data folder isn't taken")
	}
	guest(t, data)
	if got := Resolve(exe); got != "" {
		t.Errorf("another account's settings are taken: %q", got)
	}
	put(t, marker)
	if got := Resolve(exe); got != "" {
		t.Errorf("another account's settings are taken with the user's marker: %q", got)
	}

	exe, _, marker = at("marked")
	put(t, exe, marker)
	guest(t, marker)
	if got := Resolve(exe); got != "" {
		t.Errorf("another account's marker is taken: %q", got)
	}

	exe, data, _ = at("theirs")
	put(t, exe, filepath.Join(data, "magpie", "settings.json"))
	guest(t, exe, data)
	if got := Resolve(exe); !sameFolder(got, data) {
		t.Errorf("an account's magpie doesn't take its own data folder: %q", got)
	}

	// a link of another account's to a folder of the user's
	exe, data, _ = at("linked")
	put(t, exe, filepath.Join(d, "real", "magpie", "settings.json"))
	if err := Junction(filepath.Join(d, "real"), data); err != nil {
		t.Fatal(err)
	}
	if TrustBeside(exe, data) != true {
		t.Error("the user's own link isn't taken")
	}
	if out, err := exec.Command("icacls", data, "/L", "/setowner", "*S-1-5-32-546").CombinedOutput(); err != nil {
		t.Skipf("icacls: %v %s", err, out)
	}
	if sid, err := ownerOf(data); err != nil || !sid.IsWellKnown(windows.WinBuiltinGuestsSid) {
		t.Errorf("a link's owner is read from where it goes: %v %v", sid, err)
	}
}

// A folder of another account's is no place to install in, whoever may
// write there now; its own folder beside is.
func TestProgramNotInAnotherAccountsFolder(t *testing.T) {
	d := drive(t)
	theirs := filepath.Join(d, "theirs")
	put(t, filepath.Join(theirs, "x.txt"))
	dir := filepath.Join(theirs, "sub", "magpie")
	if err := OthersFolder(dir); err != nil {
		t.Fatal(err)
	}
	guest(t, theirs)
	if err := OthersFolder(dir); !errors.Is(err, ErrOthersFolder) {
		t.Errorf("%s: %v", dir, err)
	}
	if err := MkdirProgram(theirs); !errors.Is(err, ErrOthersFolder) {
		t.Errorf("made for a program: %v", err)
	}
	if err := OthersFolder(filepath.Join(d, "magpie")); err != nil {
		t.Error(err)
	}
	// the user's profile is where all they have is, whoever's it is in
	t.Setenv("USERPROFILE", filepath.Join(theirs, "me"))
	if err := OthersFolder(filepath.Join(theirs, "me", "AppData", "Local", "Programs", "magpie")); err != nil {
		t.Errorf("the default folder: %v", err)
	}
}
