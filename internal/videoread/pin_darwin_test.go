package videoread

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A disk whose files can't be opened by inode: what was opened is copied,
// and a file too large for that is turned away with what to do.
func TestDiskWithoutInodeNames(t *testing.T) {
	set(t, &byInode, func(*syscall.Stat_t) string { return "/.vol/none" })
	p := filepath.Join(t.TempDir(), "a.mp4")
	copyFile(t, clip(t, "even.mp4"), p)
	if c := mustRead(t, p, Ask{}, newAVFoundation); len(c.Frames) != 8 || c.WAV == nil {
		t.Errorf("%d frames, %d bytes of sound", len(c.Frames), len(c.WAV))
	}
	set(t, &copyLimit, 1000)
	if _, err := readWith(t.Context(), p, Ask{}, newAVFoundation); err == nil || !strings.Contains(err.Error(), "own disk") {
		t.Errorf("ended with %v", err)
	}
}

// Such a copy is up to copyLimit, so a read that waits for its turn makes
// none: any number may wait at once.
func TestNothingIsCopiedBeforeItsTurn(t *testing.T) {
	set(t, &byInode, func(*syscall.Stat_t) string { return "/.vol/none" })
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	for range cap(turns) {
		turns <- struct{}{}
		defer func() { <-turns }()
	}
	p := clip(t, "even.mp4")
	ctx, cancel := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() {
		_, err := readWith(ctx, p, Ask{}, systemDecoders...)
		ended <- err
	}()
	// long enough for the old order to have copied it, which it did at once
	time.Sleep(200 * time.Millisecond)
	made, err := os.ReadDir(tmp)
	cancel()
	if e := <-ended; e != context.Canceled {
		t.Errorf("ended with %v", e)
	}
	if err != nil || len(made) != 0 {
		t.Errorf("waiting for its turn, it had made %v (%v)", made, err)
	}
}
