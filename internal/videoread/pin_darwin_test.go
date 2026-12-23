package videoread

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// A disk whose files can't be opened by inode: what was opened is copied,
// and a file too large for that is turned away with what to do.
func TestDiskWithoutInodeNames(t *testing.T) {
	set(t, &byInode, func(*syscall.Stat_t) string { return "/.vol/none" })
	p := filepath.Join(t.TempDir(), "a.mp4")
	copyFile(t, clip(t, "even.mp4"), p)
	if c := mustRead(t, p, Ask{}, systemDecoder); len(c.Frames) != 8 || c.WAV == nil {
		t.Errorf("%d frames, %d bytes of sound", len(c.Frames), len(c.WAV))
	}
	set(t, &copyLimit, 1000)
	if _, err := readWith(t.Context(), p, Ask{}, systemDecoder); err == nil || !strings.Contains(err.Error(), "own disk") {
		t.Errorf("ended with %v", err)
	}
}
