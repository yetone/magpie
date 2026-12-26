package provider

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// bytesPerCall is what f allocates a call, over n calls.
func bytesPerCall(n int, f func()) uint64 {
	var a, b runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&a)
	for range n {
		f()
	}
	runtime.ReadMemStats(&b)
	return (b.TotalAlloc - a.TotalAlloc) / uint64(n)
}

// The open Codex app's state is looked at every 30 seconds; a state file
// that hasn't changed isn't parsed again, and one that has, in place and
// at the same size too, is.
func TestCodexProjectsShortReadOncePerChange(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	a, b := codexTestAuth("user-a", "acct-a"), codexTestAuth("user-b", "acct-b")
	path := codexStateFixture(t, home, a, b)
	// as big as a real one: the projects of a few years
	var st map[string]any
	raw, _ := os.ReadFile(path)
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	st["thread-titles"] = strings.Repeat("a title of a thread ", 60000)
	raw, _ = json.Marshal(st)
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	app := codexAppLaunch(t, path)
	app.signIn(a)
	app.save(t, path)
	owner, short, ok := codexProjectsShort(home)
	if !ok || short || owner == "" {
		t.Fatalf("on a: %q %v %v", owner, short, ok)
	}
	size := int64(len(raw))
	if fi, _ := os.Stat(path); fi != nil {
		size = fi.Size()
	}
	if got := bytesPerCall(20, func() { codexProjectsShort(home) }); got > uint64(size)/20 {
		t.Fatalf("an unchanged look allocated %d bytes, the file is %d", got, size)
	}
	// b in place: the same size, the same inode
	before, _ := os.ReadFile(path)
	app.signIn(b)
	app.save(t, path)
	after, _ := os.ReadFile(path)
	owner2, short2, ok2 := codexProjectsShort(home)
	if !ok2 || owner2 == owner || !short2 {
		t.Fatalf("after the switch to b: %q %v %v (before %d bytes, after %d)", owner2, short2, ok2, len(before), len(after))
	}
	// the bytes changed back: the first answer again
	if err := os.WriteFile(path, before, 0o644); err != nil {
		t.Fatal(err)
	}
	if o, s, k := codexProjectsShort(home); o != owner || s != short || k != ok {
		t.Fatalf("back on a: %q %v %v", o, s, k)
	}
	// in place, the same size, right after: a's and b's keys traded
	oa, ob := []byte(codexRendererOwner(a)), []byte(codexRendererOwner(b))
	if len(oa) != len(ob) {
		t.Fatalf("owner keys %q and %q", oa, ob)
	}
	traded := bytes.ReplaceAll(bytes.ReplaceAll(bytes.ReplaceAll(before, oa, []byte("\x00")), ob, oa), []byte("\x00"), ob)
	if len(traded) != len(before) || bytes.Equal(traded, before) {
		t.Fatal("fixture: not traded")
	}
	if err := os.WriteFile(path, traded, 0o644); err != nil {
		t.Fatal(err)
	}
	if o, _, k := codexProjectsShort(home); !k || o != string(ob) {
		t.Fatalf("a same-size change in place not read: owner %q, want %q", o, ob)
	}
	if err := os.WriteFile(path, before, 0o644); err != nil {
		t.Fatal(err)
	}
	// a state that can't be read is no answer, and isn't kept as one
	os.Remove(path)
	if _, _, k := codexProjectsShort(home); k {
		t.Fatal("a missing file answered")
	}
	os.WriteFile(path, before, 0o644)
	if o, _, k := codexProjectsShort(home); !k || o != owner {
		t.Fatal("not read again once it was back")
	}
}

// fileHolds compares a file with what would be written a piece at a
// time: the same bytes hold, a byte off anywhere doesn't, and a check
// allocates far less than the file.
func TestFileHoldsPieceAtATime(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []int{0, 1, 32<<10 - 1, 32 << 10, 32<<10 + 1, 500 << 10} {
		b := bytes.Repeat([]byte("0123456789abcdef"), n/16+1)[:n]
		path := filepath.Join(dir, "f")
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
		if !fileHolds(path, b, 0o600) {
			t.Fatalf("%d bytes: the same bytes don't hold", n)
		}
		for _, at := range []int{0, n / 2, n - 1} {
			if n == 0 {
				break
			}
			c := bytes.Clone(b)
			c[at] ^= 1
			if fileHolds(path, c, 0o600) {
				t.Fatalf("%d bytes: a byte off at %d holds", n, at)
			}
		}
		if n > 0 && fileHolds(path, b[:n-1], 0o600) {
			t.Fatalf("%d bytes: a shorter file holds", n)
		}
		if n == 500<<10 && !raceOn {
			if got := bytesPerCall(20, func() { fileHolds(path, b, 0o600) }); got > 16<<10 {
				t.Fatalf("a check of %d bytes allocated %d", n, got)
			}
		}
	}
}
