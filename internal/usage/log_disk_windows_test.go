package usage

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A file that is mapped is replaced by a save, and what is mapped of the
// one before stays as it was read (unscientific-9's Windows report).
func TestRenameOverMapped(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "log-v1.bin")
	letGo(t, path)
	old, next := bytes.Repeat([]byte("old "), 1<<18), bytes.Repeat([]byte("next"), 1<<17)
	if err := os.WriteFile(path, old, 0o600); err != nil {
		t.Fatal(err)
	}
	m, ok := mapFile(path)
	if !ok {
		t.Fatal("not mapped")
	}
	dropPages(m)
	tmp := filepath.Join(dir, "log-1.tmp")
	if err := os.WriteFile(tmp, next, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := renameOver(tmp, path); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || !bytes.Equal(b, next) {
		t.Fatalf("not the file written: %d bytes, %v", len(b), err)
	}
	if !bytes.Equal(m.data, old) {
		t.Fatal("what was mapped changed")
	}
	n, ok := mapFile(path)
	if !ok || !bytes.Equal(n.data, next) {
		t.Fatal("the file written isn't mapped")
	}
	runtime.KeepAlive(m)
}

// What is mapped stays what was read after a save, the pages no longer in
// memory too: Windows 11 read them as zeros once the file was replaced,
// and the calls of those blocks were gone from every page (#11709).
func TestMappedPagesOutliveTheirFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "log-v1.bin")
	letGo(t, path)
	old := bytes.Repeat([]byte("old "), 1<<20)
	writeCold(t, path, old)
	m, ok := mapFile(path)
	if !ok {
		t.Fatal("not mapped")
	}
	tmp := filepath.Join(dir, "log-1.tmp")
	if err := os.WriteFile(tmp, []byte("next"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := renameOver(tmp, path); err != nil {
		t.Fatal(err)
	}
	wrong := 0
	for at := 0; at < len(old); at += 4096 {
		if !bytes.Equal(m.data[at:at+4096], old[at:at+4096]) {
			wrong++
		}
	}
	if wrong != 0 {
		t.Fatalf("%d of %d pages aren't what was mapped", wrong, len(old)/4096)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "next" {
		t.Fatalf("%q, %v: not the file written", b, err)
	}
	runtime.KeepAlive(m)
}

// writeCold writes b, whole pages, past the system's cache: a mapping of
// the file reads each page from the disk, as after the system has taken
// the memory back.
func writeCold(t *testing.T, path string, b []byte) {
	t.Helper()
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := windows.CreateFile(p, windows.GENERIC_WRITE, 0, nil, windows.CREATE_ALWAYS,
		windows.FILE_FLAG_NO_BUFFERING|windows.FILE_FLAG_WRITE_THROUGH, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(f)
	// such a write wants its bytes on a page's boundary
	room := make([]byte, len(b)+4096)
	off := int((4096 - uintptr(unsafe.Pointer(&room[0]))%4096) % 4096)
	page := room[off : off+len(b)]
	copy(page, b)
	var n uint32
	if err := windows.WriteFile(f, page, &n, nil); err != nil || int(n) != len(b) {
		t.Fatalf("%d of %d bytes written: %v", n, len(b), err)
	}
}

// Where a mapped file can't be replaced it is set aside, and what is set
// aside goes with a later save.
func TestRenameAsideOfMapped(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "log-v1.bin")
	refused := errors.New("a user-mapped section open")
	t.Cleanup(func() { renameFile = os.Rename })
	renameFile = func(from, to string) error {
		if _, err := os.Stat(to); err == nil {
			return refused
		}
		return os.Rename(from, to)
	}
	write := func(name, s string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("log-v1.bin", "one")
	write("log-v1.bin.old-1", "of a run before")
	if err := renameAside(write("a.tmp", "two"), path, refused); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "two" {
		t.Fatalf("%q, want the file written", b)
	}
	if left, _ := filepath.Glob(path + ".old-*"); len(left) != 0 {
		t.Errorf("set aside and left: %v", left)
	}
	// a file that isn't there to be put in its place leaves the one there
	if err := renameAside(filepath.Join(dir, "gone.tmp"), path, refused); err == nil {
		t.Fatal("no error for a file that is gone")
	}
	if b, _ := os.ReadFile(path); string(b) != "two" {
		t.Fatalf("%q after a failed save, want the file before", b)
	}
	if err := renameAside(write("b.tmp", "x"), filepath.Join(dir, "none.bin"), refused); err != refused {
		t.Fatalf("%v, want why the rename was refused", err)
	}
}
