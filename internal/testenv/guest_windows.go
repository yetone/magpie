package testenv

import (
	"os/exec"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// GiveToGuest makes the files and folders at ps the built-in guest
// account's, one every Windows has, as if another account of the computer
// had put them there. It takes an administrator, as CI's is; the test is
// skipped without.
func GiveToGuest(t *testing.T, ps ...string) {
	t.Helper()
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	me := u.User.Sid.String()
	guest, err := windows.StringToSid(me[:strings.LastIndex(me, "-")] + "-501")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := guest.LookupAccount(""); err != nil {
		t.Skipf("no guest account here: %v", err)
	}
	for _, p := range ps {
		if out, err := exec.Command("icacls", p, "/setowner", "*"+guest.String()).CombinedOutput(); err != nil {
			t.Skipf("not an administrator: %v %s", err, out)
		}
	}
}

// AsOnADrive gives the folder dir the permissions Windows gives the top of
// a drive other than the profile's: every account of the computer may
// change what is made in it.
func AsOnADrive(t *testing.T, dir string) {
	t.Helper()
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;0x1301bf;;;AU)(A;OICIIO;0x1301bf;;;AU)(A;OICI;0x1200a9;;;BU)(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		t.Fatal(err)
	}
}

// OthersMayChange is whether an account of the computer that no one named
// may write to the file or folder at p.
func OthersMayChange(t *testing.T, p string) bool {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatalf("%s: %v", p, err)
	}
	// the ones a drive names, as text: (A;ID;0x1301bf;;;AU)
	for _, ace := range strings.Split(sd.String(), "(") {
		f := strings.Split(strings.TrimSuffix(ace, ")"), ";")
		if len(f) == 6 && f[0] == "A" && !strings.Contains(f[1], "IO") && (f[5] == "AU" || f[5] == "BU" || f[5] == "WD") &&
			f[2] != "0x1200a9" && f[2] != "FR" && f[2] != "FX" {
			return true
		}
	}
	return false
}
