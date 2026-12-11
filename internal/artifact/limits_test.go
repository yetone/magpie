package artifact

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// sized is a file of n bytes in dir, sparse where the file system makes
// it so: a test over the limits needs a big file, not the disk for one.
func sized(t *testing.T, dir, name string, n int64) string {
	t.Helper()
	p := filepath.Join(dir, name)
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(n); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

// A version past the old 64 MiB, and a file past the old 16 MiB,
// publish (eric0x42 on X); a file given by its path is copied, and kept
// by the next version as a link, not a second copy.
func TestPublishPastTheOldLimits(t *testing.T) {
	sandbox(t)
	src := t.TempDir()
	page := []byte("<!doctype html><title>Big</title><video src=v.mp4></video>")
	const old = 64<<20 + 1
	a, err := PublishPage(Publish{Page: page, From: map[string]string{"v.mp4": sized(t, src, "v.mp4", old)}})
	if err != nil {
		t.Fatalf("a version over 64 MiB: %v", err)
	}
	v := a.Latest()
	if v.Size != old+int64(len(page)) {
		t.Fatalf("version size %d, want %d", v.Size, old+int64(len(page)))
	}
	where, _, err := File(a.ID, 1, "v.mp4")
	if err != nil {
		t.Fatal(err)
	}
	first, err := os.Stat(where)
	if err != nil || first.Size() != old {
		t.Fatalf("the copied file: %v, %v", first, err)
	}

	// inline, past the old 16 MiB a file
	inline := bytes.Repeat([]byte("d"), 16<<20+1)
	b, err := PublishPage(Publish{ID: a.ID, Files: map[string][]byte{"data.bin": inline}})
	if err != nil {
		t.Fatalf("an inline file over 16 MiB: %v", err)
	}
	if got := b.Latest().Size; got != old+int64(len(page))+int64(len(inline)) {
		t.Fatalf("version 2 is %d bytes", got)
	}
	where2, _, err := File(a.ID, 2, "v.mp4")
	if err != nil {
		t.Fatal(err)
	}
	kept, err := os.Stat(where2)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(first, kept) {
		t.Error("version 2 copied the video it kept instead of linking it")
	}
}

func TestPublishOverTheNewLimitsRefused(t *testing.T) {
	sandbox(t)
	src := t.TempDir()
	page := []byte("<!doctype html><title>Big</title>")
	a, err := PublishPage(Publish{Page: page})
	if err != nil {
		t.Fatal(err)
	}
	// two files each within MaxFile, one byte over MaxVersion with the page
	one := sized(t, src, "a.bin", MaxFile)
	two := sized(t, src, "b.bin", MaxVersion-MaxFile-int64(len(page))+1)
	_, err = PublishPage(Publish{ID: a.ID, From: map[string]string{"a.bin": one, "b.bin": two}})
	if !errors.Is(err, ErrTooLarge) || !strings.Contains(err.Error(), "at most 1 GiB") {
		t.Fatalf("a version one byte over 1 GiB: %v", err)
	}
	// refused before a byte was copied: nothing left in the artifact's folder
	ents, _ := os.ReadDir(folder(a.ID))
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), ".v") || e.Name() == "v2" {
			t.Errorf("%s left behind", e.Name())
		}
	}
	if _, err := PublishPage(Publish{ID: a.ID, From: map[string]string{"big.bin": sized(t, src, "big.bin", MaxFile+1)}}); !errors.Is(err, ErrTooLarge) || !strings.Contains(err.Error(), "at most 512 MiB") {
		t.Fatalf("a file one byte over 512 MiB: %v", err)
	}
	if _, err := PublishPage(Publish{ID: a.ID, Files: map[string][]byte{"more.html": bytes.Repeat([]byte("x"), MaxPage+1)}}); !errors.Is(err, ErrTooLarge) || !strings.Contains(err.Error(), "an HTML file is at most 16 MiB") {
		t.Fatalf("an HTML file over 16 MiB: %v", err)
	}
	if _, err := PublishPage(Publish{ID: a.ID, Files: map[string][]byte{"v.bin": []byte("1")}, From: map[string]string{"v.bin": one}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a file given twice: %v", err)
	}
	if _, err := PublishPage(Publish{ID: a.ID, From: map[string]string{"d": src}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a folder given as a file: %v", err)
	}
	if got, _ := Get(a.ID); got.Latest().N != 1 {
		t.Fatalf("a refused publish made version %d", got.Latest().N)
	}
}
