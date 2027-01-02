package edit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

const winKey = `{"key":"sk-magpie-key-0123456789abcdef0123456789abcdef0123456789abcdef"}`

// setPerms gives p the permissions aces says and no others.
func setPerms(t *testing.T, p, aces string) {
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

func permsOf(t *testing.T, p string) string {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatalf("%s: %v", p, err)
	}
	return sd.String()
}

// allMayOpen is whether every account on the computer may open p.
func allMayOpen(t *testing.T, p string) bool {
	a := permsOf(t, p)
	return strings.Contains(a, ";;;AU)") || strings.Contains(a, ";;;BU)")
}

// otherDrive is a folder with what Windows gives everyone on a drive other
// than the profile's.
func otherDrive(t *testing.T) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), "drive")
	if err := os.Mkdir(d, 0o755); err != nil {
		t.Fatal(err)
	}
	setPerms(t, d, "(A;;0x1301bf;;;AU)(A;OICIIO;0x1301bf;;;AU)(A;OICI;0x1200a9;;;BU)(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
	return d
}

func putFile(t *testing.T, p, text string) string {
	t.Helper()
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// An agent's config on another drive with magpie's key in it is its user's
// alone to open, however it is written.
func TestKeyedFileOnAnotherDrive(t *testing.T) {
	d := otherDrive(t)
	file := func(name string) string { return filepath.Join(d, name) }
	for name, write := range map[string]func(p string) error{
		"new": func(p string) error { return WriteAtomic(p, []byte(winKey)) },
		"put in": func(p string) error {
			putFile(t, p, "{}")
			return WriteAtomic(p, []byte(winKey))
		},
		"there already": func(p string) error {
			putFile(t, p, winKey)
			return WriteAtomic(p, []byte(winKey))
		},
		"hard link": func(p string) error {
			putFile(t, p, "{}")
			if err := os.Link(p, p+".other"); err != nil {
				return err
			}
			return WriteAtomic(p, []byte(winKey))
		},
		"private": func(p string) error { return WritePrivate(p, []byte("secret")) },
		"private, there already": func(p string) error {
			putFile(t, p, "secret")
			return WritePrivate(p, []byte("secret"))
		},
		"kept": func(p string) error {
			putFile(t, p, winKey)
			KeepKeyed(p)
			return nil
		},
		"a secret, new": func(p string) error { HoldsSecret(p); return WriteAtomic(p, []byte("secret")) },
		"a secret, there already": func(p string) error {
			putFile(t, p, "secret")
			HoldsSecret(p)
			return nil
		},
	} {
		p := file(strings.ReplaceAll(name, ",", "") + ".json")
		if err := write(p); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if allMayOpen(t, p) {
			t.Errorf("%s: open to every account: %s", name, permsOf(t, p))
		}
		if got := readFile(t, p); got != winKey && got != "secret" {
			t.Errorf("%s: holds %q", name, got)
		}
		// and its user can still change it
		if err := WriteAtomic(p, []byte("{}")); err != nil {
			t.Errorf("%s: written again: %v", name, err)
		}
	}
	left, _ := filepath.Glob(file(".*.tmp"))
	if len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

// The temp file the key is written to is never open to the others, not
// even before it is renamed.
func TestKeyedTempOnAnotherDrive(t *testing.T) {
	d := otherDrive(t)
	f, err := createTemp(filepath.Join(d, "a.json"), true)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if allMayOpen(t, f.Name()) {
		t.Errorf("open to every account: %s", permsOf(t, f.Name()))
	}
	if g, err := os.Open(f.Name()); err == nil {
		g.Close()
		t.Error("opened by another while it is written")
	}
}

// A file with no key in it has its folder's permissions, as before, and so
// has one KeepKeyed looked at.
func TestPlainFileOnAnotherDrive(t *testing.T) {
	d := otherDrive(t)
	p := filepath.Join(d, "a.json")
	for _, text := range []string{"{}", `{"a":1}`} {
		if err := WriteAtomic(p, []byte(text)); err != nil {
			t.Fatal(err)
		}
		KeepKeyed(p)
		if !allMayOpen(t, p) {
			t.Fatalf("closed: %s", permsOf(t, p))
		}
	}
}

// A file the user closed, or gave to an account by name, stays as they had
// it when magpie writes it, a key in it or not.
func TestWriteKeepsPermissionsGiven(t *testing.T) {
	d := otherDrive(t)
	for _, text := range []string{`{"a":1}`, winKey} {
		p := putFile(t, filepath.Join(d, "closed.json"), "{}")
		setPerms(t, p, "(A;;FA;;;SY)(A;;FA;;;BA)(A;;0x1200a9;;;S-1-5-21-1-2-3-1234)")
		was := permsOf(t, p)
		if err := WriteAtomic(p, []byte(text)); err != nil {
			t.Fatal(err)
		}
		if got := permsOf(t, p); got != was {
			t.Errorf("%s: were %s, are %s", text, was, got)
		}
		if got := readFile(t, p); got != text {
			t.Errorf("holds %q", got)
		}
		os.Remove(p)
	}
	// given to one account beside what the folder gives
	p := putFile(t, filepath.Join(d, "given.json"), "{}")
	sd, err := windows.SecurityDescriptorFromString("D:(A;;0x1200a9;;;S-1-5-21-1-2-3-1234)")
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(p, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.UNPROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		t.Fatal(err)
	}
	was := permsOf(t, p)
	if !strings.Contains(was, ";;;S-1-5-21-1-2-3-1234)") || !allMayOpen(t, p) {
		t.Fatalf("not set up: %s", was)
	}
	if err := WriteAtomic(p, []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	if got := permsOf(t, p); got != was {
		t.Errorf("were %s, are %s", was, got)
	}
	if err := WriteAtomic(p, []byte(winKey)); err != nil {
		t.Fatal(err)
	}
	if got := permsOf(t, p); allMayOpen(t, p) || !strings.Contains(got, ";;;S-1-5-21-1-2-3-1234)") {
		t.Errorf("with a key in it: %s", got)
	}
}

// A file with no key in it is read once, not on every look.
func TestKeepKeyedLooksOnce(t *testing.T) {
	d := otherDrive(t)
	p := putFile(t, filepath.Join(d, "a.json"), "{}")
	at := time.Now().Add(-time.Hour)
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
	KeepKeyed(p)
	if _, ok := looked.Load(p); !ok {
		t.Error("not remembered")
	}
	putFile(t, p, winKey)
	KeepKeyed(p)
	if allMayOpen(t, p) {
		t.Errorf("open to every account: %s", permsOf(t, p))
	}
}

// A folder made for a private file is its user's alone.
func TestPrivateFolderOnAnotherDrive(t *testing.T) {
	d := otherDrive(t)
	p := filepath.Join(d, "a", "b", "secret.json")
	if err := WritePrivate(p, []byte("secret")); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{p, filepath.Dir(p)} {
		if allMayOpen(t, p) {
			t.Errorf("%s: open to every account: %s", p, permsOf(t, p))
		}
	}
}

// WriteNewPrivate closes a file it makes, and leaves one that is there as
// open as it is.
func TestNewPrivateFileOnAnotherDrive(t *testing.T) {
	d := otherDrive(t)
	made := filepath.Join(d, "app", "mcp.json")
	if err := WriteNewPrivate(made, []byte("secret")); err != nil {
		t.Fatal(err)
	}
	if allMayOpen(t, made) {
		t.Errorf("a new file is open to every account: %s", permsOf(t, made))
	}
	there := putFile(t, filepath.Join(d, "there.json"), "{}")
	if err := WriteNewPrivate(there, []byte("secret")); err != nil {
		t.Fatal(err)
	}
	if !allMayOpen(t, there) {
		t.Errorf("a file that was there was closed: %s", permsOf(t, there))
	}
}
