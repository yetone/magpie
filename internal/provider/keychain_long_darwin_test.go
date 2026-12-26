package provider

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// A sign-in too long for `security -i`'s line, written by macOS' own
// osascript to a keychain of the test's (the user's is never named):
// `security` reads it back whole, and the item's access list is the one
// `security` gave it, both for an item that was there and for a new one
// (#9894).
func TestLongSignInInARealKeychain(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("MAGPIE_NO_KEYCHAIN", "")
	file := filepath.Join(t.TempDir(), "测试.keychain-db")
	security := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("/usr/bin/security", args...).Output()
		if err != nil {
			t.Fatalf("security %s: %v", args[0], err)
		}
		return string(out)
	}
	security("create-keychain", "-p", "test", file)
	t.Cleanup(func() { exec.Command("/usr/bin/security", "delete-keychain", file).Run() })
	security("unlock-keychain", "-p", "test", file)
	old := keychainFile
	keychainFile = file
	t.Cleanup(func() { keychainFile = old })
	// the real security, not testenv's stand-in, now that all it is asked
	// names the test's keychain; its command lines are kept
	bin, argv := t.TempDir(), filepath.Join(t.TempDir(), "argv")
	testenv.Program(t, filepath.Join(bin, "security"), "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '"+argv+"'\nexec /usr/bin/security \"$@\"\n")
	t.Setenv("PATH", bin+":/usr/bin:/bin")

	k := securityKeychain{}
	read := func(account string) string {
		t.Helper()
		return strings.TrimSuffix(security("find-generic-password", "-s", "magpie test", "-a", account, "-w", file), "\n")
	}
	// how many entries name one program, name `security`, and let any or no
	// program through; their order isn't kept by the keychain
	access := func() (n [4]int) {
		out := security("dump-keychain", "-a", file)
		for i, entry := range []string{"applications (1):", "/usr/bin/security (OK)", "applications: <null>", "applications (0):"} {
			n[i] = strings.Count(out, entry)
		}
		return n
	}

	if err := k.Put("magpie test", "jörg", []byte("short")); err != nil {
		t.Fatal(err)
	}
	if got := read("jörg"); got != "short" {
		t.Fatalf("a short one: %q", got)
	}
	was := access()
	if was[1] != 1 {
		t.Fatalf("the item doesn't trust security: %v", was)
	}
	long := []byte(`{"tokens":"` + strings.Repeat(`a"\ $(id)`, 1200) + `"}`)
	if err := k.Put("magpie test", "jörg", long); err != nil {
		t.Fatal(err)
	}
	if got := read("jörg"); got != string(long) {
		t.Fatalf("a long one came back as %d bytes, want %d", len(got), len(long))
	}
	if now := access(); now != was {
		t.Fatalf("the access list changed: %v, was %v", now, was)
	}

	long = append(long, bytes.Repeat([]byte("z"), 3000)...)
	if err := k.Put("magpie test", "new", long); err != nil {
		t.Fatal(err)
	}
	if got := read("new"); got != string(long) {
		t.Fatalf("a new long one came back as %d bytes, want %d", len(got), len(long))
	}
	if got := read("jörg"); len(got) == len(long) {
		t.Fatal("the other account's item was written")
	}
	// osascript wrote them, not security from its command line
	if got, _ := os.ReadFile(argv); string(got) != "-i\n-i\n" {
		t.Fatalf("security's command lines: %.200q, want -i for the short one and the new item", got)
	}
}
