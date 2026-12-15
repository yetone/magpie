//go:build windows

package dirent

import (
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestWindowsStatsCapturesChangeTimeWhenModTimeFrozen(t *testing.T) {
	dir := t.TempDir()
	frozen := filepath.Join(dir, "frozen.jsonl")
	backdated := filepath.Join(dir, "backdated.jsonl")
	if err := os.WriteFile(frozen, []byte("first\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(backdated, []byte("copied\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-24 * time.Hour).Truncate(time.Second)

	// backdated: os.Chtimes immediately after creation (like copy/extract/tests).
	// CreationTime stays now while LastWriteTime moves to old -> ChangedDelta must be 0.
	if err := os.Chtimes(backdated, old, old); err != nil {
		t.Fatal(err)
	}

	// frozen: CreationTime and LastWriteTime are old, then append while holding LastWriteTime = -1.
	p, err := windows.UTF16PtrFromString(frozen)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(p, windows.FILE_APPEND_DATA|windows.FILE_WRITE_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	ft := windows.NsecToFiletime(old.UnixNano())
	oldTicks := int64(ft.HighDateTime)<<32 | int64(ft.LowDateTime)
	setOld := fileBasicInfo{CreationTime: oldTicks, LastAccessTime: oldTicks, LastWriteTime: oldTicks}
	if err := windows.SetFileInformationByHandle(h, windows.FileBasicInfo,
		(*byte)(unsafe.Pointer(&setOld)), uint32(unsafe.Sizeof(setOld))); err != nil {
		windows.CloseHandle(h)
		t.Fatal(err)
	}
	freeze := fileBasicInfo{LastWriteTime: -1}
	if err := windows.SetFileInformationByHandle(h, windows.FileBasicInfo,
		(*byte)(unsafe.Pointer(&freeze)), uint32(unsafe.Sizeof(freeze))); err != nil {
		windows.CloseHandle(h)
		t.Fatal(err)
	}
	var written uint32
	if err := windows.WriteFile(h, []byte("appended-today\n"), &written, nil); err != nil {
		windows.CloseHandle(h)
		t.Fatal(err)
	}
	windows.CloseHandle(h)

	before := time.Now().Add(-2 * time.Second)
	listing, ok := Stats(dir)
	if !ok {
		t.Fatal("Stats failed on Windows")
	}
	defer listing.Done(dir)

	fs, ok := listing.Get("frozen.jsonl")
	if !ok {
		t.Fatal("frozen.jsonl missing from Stats")
	}
	if !fs.ModTime().Equal(old) {
		t.Fatalf("frozen.jsonl ModTime=%v, want %v", fs.ModTime(), old)
	}
	if fs.ChangedDelta() == 0 || fs.ChangedTime().Before(before) {
		t.Fatalf("frozen.jsonl ChangedDelta=%d ChangedTime=%v, want >= %v", fs.ChangedDelta(), fs.ChangedTime(), before)
	}
	if d := ChangedDelta(frozen, fs.ModTime()); d == 0 {
		t.Fatalf("ChangedDelta(frozen) = 0, want > 0")
	}

	bs, ok := listing.Get("backdated.jsonl")
	if !ok {
		t.Fatal("backdated.jsonl missing from Stats")
	}
	if bs.ChangedDelta() != 0 {
		t.Fatalf("backdated.jsonl ChangedDelta=%d, want 0 (os.Chtimes backdate should not look modified today)", bs.ChangedDelta())
	}
	if d := ChangedDelta(backdated, bs.ModTime()); d != 0 {
		t.Fatalf("ChangedDelta(backdated) = %d, want 0", d)
	}
}
