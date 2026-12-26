package appdir

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/steady"
)

// A sign-in magpie writes to an agent's folder on another drive is its
// user's alone, and stays as the user had it when they closed it.
func TestPrivateFileOnAnotherDrive(t *testing.T) {
	d := drive(t)
	p := filepath.Join(d, "auth.json")
	put(t, p)
	if !openToAll(t, p) {
		t.Fatal("not set up")
	}
	if err := steady.WriteFile(p, []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if openToAll(t, p) {
		t.Errorf("open to every account: %s", aclOf(t, p))
	}
	plain := filepath.Join(d, "plain.json")
	if err := steady.WriteFile(plain, []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !openToAll(t, plain) {
		t.Errorf("closed: %s", aclOf(t, plain))
	}
	setACL(t, plain, "(A;;FA;;;SY)(A;;FA;;;BA)(A;;0x1200a9;;;S-1-5-21-1-2-3-1234)")
	was := aclOf(t, plain)
	if err := steady.WriteFile(plain, []byte("b"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := aclOf(t, plain); got != was {
		t.Errorf("were %s, are %s", was, got)
	}
	if left, _ := filepath.Glob(filepath.Join(d, ".*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

// KeepFile takes a file from everyone, whoever gave it them, and keeps the
// accounts named; one nobody else may open isn't touched.
func TestKeepFile(t *testing.T) {
	d := drive(t)
	p := filepath.Join(d, "a.json")
	put(t, p)
	setACL(t, p, "(A;;FA;;;SY)(A;;FA;;;BA)(A;;0x1200a9;;;AU)(A;;0x1200a9;;;S-1-5-21-1-2-3-1234)")
	if !OpenToOthers(p) {
		t.Fatal("not told to be open")
	}
	KeepFile(p)
	got := aclOf(t, p)
	if openToAll(t, p) || OpenToOthers(p) || !strings.Contains(got, ";;;S-1-5-21-1-2-3-1234)") {
		t.Errorf("are %s", got)
	}
	if err := os.WriteFile(p, []byte("b"), 0o600); err != nil {
		t.Errorf("its user can't write it: %v", err)
	}
	KeepFile(p)
	if now := aclOf(t, p); now != got {
		t.Errorf("changed again: were %s, are %s", got, now)
	}
}
