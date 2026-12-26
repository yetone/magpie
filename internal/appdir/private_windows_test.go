package appdir

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// what Windows gives everyone on a drive other than the profile's: each
// account may change what is made there, and read it
const driveACL = "(A;;0x1301bf;;;AU)(A;OICIIO;0x1301bf;;;AU)(A;OICI;0x1200a9;;;BU)(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"

func setACL(t *testing.T, p, aces string) {
	t.Helper()
	sd, err := windows.SecurityDescriptorFromString("D:P" + aces)
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(p, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		t.Fatal(err)
	}
}

func aclOf(t *testing.T, p string) string {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatalf("%s: %v", p, err)
	}
	return sd.String()
}

func openToAll(t *testing.T, p string) bool {
	a := aclOf(t, p)
	return strings.Contains(a, ";;;AU)") || strings.Contains(a, ";;;BU)")
}

// drive is a folder that stands for another disk's top.
func drive(t *testing.T) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), "drive")
	if err := os.Mkdir(d, 0o755); err != nil {
		t.Fatal(err)
	}
	setACL(t, d, driveACL)
	return d
}

func put(t *testing.T, ps ...string) {
	t.Helper()
	for _, p := range ps {
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// magpie's folders on another drive (a portable magpie's, or where
// XDG_CONFIG_HOME says) aren't open to the computer's other accounts, and
// neither is anything in them; what is beside them stays as it was, and
// so does whom the user let in by hand.
func TestKeepPrivateOnAnotherDrive(t *testing.T) {
	d := drive(t)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(d, "cfg"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(d, "cch"))
	KeepPrivate()
	if _, err := os.Stat(Config()); !os.IsNotExist(err) {
		t.Fatalf("a folder that isn't there was made: %v", err)
	}
	keys := filepath.Join(Config(), "providers.json")
	deep := filepath.Join(Config(), "plugins", "a", "index.js")
	cached := filepath.Join(Cache(), "bun", "bun.exe")
	beside := filepath.Join(d, "cfg", "other", "x.json")
	put(t, keys, deep, cached, beside)
	// a skill linked from elsewhere: that folder is not magpie's
	away := filepath.Join(d, "project")
	put(t, filepath.Join(away, "SKILL.md"))
	if err := Junction(away, filepath.Join(Config(), "skill")); err != nil {
		t.Fatal(err)
	}
	mine := []string{Config(), Cache(), keys, deep, cached, filepath.Dir(deep)}
	others := []string{d, filepath.Dir(Config()), beside, away, filepath.Join(away, "SKILL.md")}
	was := map[string]string{}
	for _, p := range append(mine, others...) {
		if !openToAll(t, p) {
			t.Fatalf("%s isn't open to begin with: %s", p, aclOf(t, p))
		}
		was[p] = aclOf(t, p)
	}

	KeepPrivate()
	for _, p := range mine {
		if openToAll(t, p) {
			t.Errorf("every account may open %s: %s", p, aclOf(t, p))
		}
	}
	for _, p := range others {
		if a := aclOf(t, p); a != was[p] {
			t.Errorf("%s, not magpie's, was changed: %s, was %s", p, a, was[p])
		}
	}
	// all that magpie does there still works
	if _, err := os.ReadFile(keys); err != nil {
		t.Error(err)
	}
	fresh := filepath.Join(Config(), "settings.json")
	put(t, fresh)
	if openToAll(t, fresh) {
		t.Errorf("a file made after: %s", aclOf(t, fresh))
	}
	if err := os.Remove(keys); err != nil {
		t.Error(err)
	}

	// everyone let in by hand stays let in
	given := aclOf(t, Cache())
	setACL(t, Cache(), strings.TrimLeft(given, "D:PARI")+"(A;OICI;0x1200a9;;;BU)")
	given = aclOf(t, Cache())
	KeepPrivate()
	if a := aclOf(t, Cache()); a != given {
		t.Errorf("what the user gave was taken: %s, was %s", a, given)
	}
}

// An account named on the folder above keeps what it has there: only what a
// drive gives everyone is taken away.
func TestKeepPrivateKeepsWhoIsNamed(t *testing.T) {
	d := drive(t)
	setACL(t, d, driveACL+"(A;OICI;0x1200a9;;;BO)")
	t.Setenv("XDG_CONFIG_HOME", d)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(d, "cch"))
	keys := filepath.Join(Config(), "providers.json")
	put(t, keys)
	KeepPrivate()
	for _, p := range []string{Config(), keys} {
		if a := aclOf(t, p); openToAll(t, p) || !strings.Contains(a, ";;;BO)") {
			t.Errorf("%s: %s", p, a)
		}
	}
}

// Moved to another drive, the folders are the user's alone from the moment
// they are there; the ones a magpie before this moved are from its next
// start, with the folder they are in, whose name another account could
// else have given to a folder of its own.
func TestMovedFoldersArePrivate(t *testing.T) {
	for _, how := range []string{"moved now", "moved before", "moved within the drive"} {
		t.Run(how, func(t *testing.T) {
			before := how == "moved before"
			cfg, cache, disk := moveHome(t)
			if how == "moved within the drive" {
				setACL(t, filepath.Dir(disk), driveACL)
			} else {
				old := rename
				rename = func(string, string) error { return windows.ERROR_NOT_SAME_DEVICE }
				t.Cleanup(func() { rename = old })
				setACL(t, disk, driveACL)
			}
			root, err := Target(disk)
			if err != nil {
				t.Fatal(err)
			}
			if before {
				for at, to := range map[string]string{cfg: filepath.Join(root, "config"), cache: filepath.Join(root, "cache")} {
					if err := copyTree(at, to); err != nil {
						t.Fatal(err)
					}
					if err := os.RemoveAll(at); err != nil {
						t.Fatal(err)
					}
					if err := dirLink(to, at); err != nil {
						t.Fatal(err)
					}
				}
				if !openToAll(t, filepath.Join(root, "config", "providers.json")) {
					t.Fatal("not open to begin with")
				}
				KeepPrivate()
			} else if err := Move(root); err != nil {
				t.Fatal(err)
			}
			checkFiles(t, cfg, cache)
			n := 0
			filepath.WalkDir(root, func(p string, _ os.DirEntry, err error) error {
				if err != nil {
					t.Fatal(err)
				}
				n++
				if openToAll(t, p) {
					t.Errorf("every account may open %s: %s", p, aclOf(t, p))
				}
				return nil
			})
			if n < 8 {
				t.Errorf("%d folders and files looked at", n)
			}
			if !openToAll(t, disk) {
				t.Errorf("the folder the user picked was changed: %s", aclOf(t, disk))
			}
		})
	}
}

// An empty "magpie" another account made in the folder the user picks is
// not used as it is: its owner could open what is put in it.
func TestMoveNotIntoAnothersFolder(t *testing.T) {
	_, _, disk := moveHome(t)
	setACL(t, disk, driveACL)
	root := filepath.Join(disk, MoveName)
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	giveAway(t, root, windows.WinBuiltinGuestsSid)
	if mine, err := isMine(root); err != nil || mine {
		t.Fatalf("isMine = %v, %v", mine, err)
	}
	if err := Move(root); err != nil {
		t.Fatal(err)
	}
	if mine, err := isMine(root); err != nil || !mine {
		t.Errorf("magpie's files are in another account's folder: isMine = %v, %v", mine, err)
	}
	if openToAll(t, root) {
		t.Errorf("every account may open it: %s", aclOf(t, root))
	}

	// one another account has in use, or lets nobody take away, stays that
	// account's and nothing is put in it
	d := drive(t)
	t.Setenv("XDG_CONFIG_HOME", d)
	put(t, filepath.Join(Config(), "providers.json"))
	giveAway(t, Config(), windows.WinBuiltinGuestsSid)
	was := aclOf(t, Config())
	KeepPrivate()
	if a := aclOf(t, Config()); a != was {
		t.Errorf("another account's folder was changed: %s, was %s", a, was)
	}
}

// A disk that keeps no permissions (exFAT, FAT32) says its folders are
// everyone's: magpie moves there and back all the same.
func TestMoveToADiskWithoutPermissions(t *testing.T) {
	cfg, cache, disk := moveHome(t)
	root, err := Target(disk)
	if err != nil {
		t.Fatal(err)
	}
	old := rename
	t.Cleanup(func() { rename = old })
	rename = func(_, to string) error {
		if to != cfg && to != cache {
			giveAway(t, root, windows.WinWorldSid)
		}
		return windows.ERROR_NOT_SAME_DEVICE
	}
	if err := Move(root); err != nil {
		t.Fatal(err)
	}
	checkFiles(t, cfg, cache)
	if mine, err := isMine(root); mine || err != errNoOwner {
		t.Fatalf("isMine = %v, %v", mine, err)
	}
	if err := Move(""); err != nil {
		t.Fatal(err)
	}
	checkFiles(t, cfg, cache)
}

// giveAway makes dir another's, which takes an administrator.
func giveAway(t *testing.T, dir string, to windows.WELL_KNOWN_SID_TYPE) {
	t.Helper()
	var tok windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ADJUST_PRIVILEGES|windows.TOKEN_QUERY, &tok); err != nil {
		t.Fatal(err)
	}
	defer tok.Close()
	name, _ := windows.UTF16PtrFromString("SeRestorePrivilege")
	p := windows.Tokenprivileges{PrivilegeCount: 1}
	if err := windows.LookupPrivilegeValue(nil, name, &p.Privileges[0].Luid); err != nil {
		t.Fatal(err)
	}
	p.Privileges[0].Attributes = windows.SE_PRIVILEGE_ENABLED
	if err := windows.AdjustTokenPrivileges(tok, false, &p, 0, nil, nil); err != nil {
		t.Fatal(err)
	}
	owner, err := windows.CreateWellKnownSid(to)
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION, owner, nil, nil, nil); err != nil {
		t.Skipf("not run as an administrator: %v", err)
	}
}
