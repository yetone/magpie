package pii

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// The sent file was written whole, and synced, after every request with a
// new text: 133 KB a request on a live magpie, most often the bytes it
// held already.

// sentUnits is n texts' units, from the at-th.
func sentUnits(at, n int) []unit {
	us := make([]unit, n)
	for i := range us {
		binary.LittleEndian.PutUint64(us[i].k[:], uint64(at+i+1))
	}
	return us
}

// savedSent marks us as sent and saves the sent file; it is the file's
// bytes, and which file it is.
func savedSent(t *testing.T, r *fakeReader, us []unit) ([]byte, os.FileInfo) {
	t.Helper()
	r.backend.sent.mark(us)
	if err := r.saveSent(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(r.sentPath())
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(r.sentPath())
	if err != nil {
		t.Fatal(err)
	}
	if n := int(binary.LittleEndian.Uint32(b[len(sentMagic)+8:])); len(b) != sentHead+n*32 {
		t.Fatalf("a file of %d bytes counts %d hashes", len(b), n)
	}
	return b, info
}

// knownAfterRestart fails unless a restart takes us, and no other text,
// for sent before.
func knownAfterRestart(t *testing.T, r *fakeReader, us []unit) {
	t.Helper()
	r2 := restarted(t, r)
	r2.loadSent()
	if n := len(r2.backend.sent.cur); n != len(us) {
		t.Fatalf("a restart reads %d hashes, not %d", n, len(us))
	}
	if n := len(r2.backend.sent.mark(us)); n != len(us) {
		t.Fatalf("a restart knows %d of %d texts sent before it", n, len(us))
	}
}

// What a request adds goes to the end of the file, 32 bytes a text, after
// a restart too.
func TestSentFileIsAddedTo(t *testing.T) {
	r := newReader(t, guardChunk)
	b1, f1 := savedSent(t, r, sentUnits(0, 100))
	b2, f2 := savedSent(t, r, sentUnits(90, 13)) // 10 of them sent before
	if !os.SameFile(f1, f2) {
		t.Fatal("the file was written whole for 3 texts more")
	}
	if len(b2) != len(b1)+3*32 || !bytes.Equal(b2[sentHead:len(b1)], b1[sentHead:]) {
		t.Fatalf("the file went from %d bytes to %d for 3 texts more", len(b1), len(b2))
	}
	knownAfterRestart(t, r, sentUnits(0, 103))

	r2 := restarted(t, r)
	r2.loadSent()
	b3, f3 := savedSent(t, r2, sentUnits(103, 2))
	if !os.SameFile(f2, f3) || len(b3) != len(b2)+2*32 {
		t.Fatalf("after a restart the file was written whole: %d bytes, then %d", len(b2), len(b3))
	}
	knownAfterRestart(t, r2, sentUnits(0, 105))
}

// One text many times in a request is one hash in the file, and what was
// added isn't added again by the next save.
func TestSentFileHoldsATextOnce(t *testing.T) {
	r := newReader(t, guardChunk)
	b1, _ := savedSent(t, r, sentUnits(0, 1))
	us := sentUnits(1, 2)
	b2, _ := savedSent(t, r, append(us, us...))
	if len(b2) != len(b1)+2*32 {
		t.Fatalf("two texts sent twice each took %d bytes", len(b2)-len(b1))
	}
	if b3, _ := savedSent(t, r, sentUnits(3, 1)); len(b3) != len(b2)+32 {
		t.Fatalf("one text more took %d bytes", len(b3)-len(b2))
	}
}

// A request whose texts the model read meanwhile writes nothing.
func TestSentFileIsLeftForWhatWasRead(t *testing.T) {
	r := newReader(t, guardChunk)
	_, f1 := savedSent(t, r, sentUnits(0, 5))
	us := sentUnits(5, 4)
	for _, u := range us {
		r.cache.put(u.k, nil)
	}
	b, f2 := savedSent(t, r, us)
	if !os.SameFile(f1, f2) || !f1.ModTime().Equal(f2.ModTime()) || len(b) != sentHead+5*32 {
		t.Fatalf("the file was written for texts the model read: %d bytes", len(b))
	}
}

// A new speed is written over the old one, and the hashes stay.
func TestSentFileTakesANewSpeed(t *testing.T) {
	r := newReader(t, guardChunk)
	r.speed.Store(math.Float64bits(1000))
	b1, f1 := savedSent(t, r, sentUnits(0, 5))
	r.speed.Store(math.Float64bits(1050))
	if b, _ := savedSent(t, r, nil); !bytes.Equal(b, b1) {
		t.Fatal("the file was written for a speed that moved by a twentieth")
	}
	r.speed.Store(math.Float64bits(2000))
	b2, f2 := savedSent(t, r, nil)
	if !os.SameFile(f1, f2) || !bytes.Equal(b2[sentHead:], b1[sentHead:]) {
		t.Fatal("the hashes were written again for a new speed")
	}
	r2 := restarted(t, r)
	r2.loadSent()
	if v := math.Float64frombits(r2.speed.Load()); v != 2000 {
		t.Fatalf("a restart reads speed %v", v)
	}
}

// A file that isn't as this process left it is written whole: another
// magpie's, one cut short, one that is gone.
func TestSentFileNotOursIsWrittenWhole(t *testing.T) {
	for name, change := range map[string]func(p string) error{
		"another's": func(p string) error {
			ks := make([][32]byte, 8) // as many as ours
			return writeWhole(p, appendHashes(appendSentHead(nil, 0, len(ks)), ks))
		},
		"cut short": func(p string) error { return os.Truncate(p, int64(sentHead+32)) },
		"gone":      os.Remove,
	} {
		t.Run(name, func(t *testing.T) {
			r := newReader(t, guardChunk)
			savedSent(t, r, sentUnits(0, 8))
			if err := change(r.sentPath()); err != nil {
				t.Fatal(err)
			}
			savedSent(t, r, sentUnits(8, 2))
			knownAfterRestart(t, r, sentUnits(0, 10))
			_, f1 := savedSent(t, r, nil)
			if _, f2 := savedSent(t, r, sentUnits(10, 1)); !os.SameFile(f1, f2) {
				t.Fatal("the file written whole isn't added to")
			}
		})
	}
}

// A write that failed is made up for by the next.
func TestSentFileFailedWriteIsMadeUpFor(t *testing.T) {
	r := newReader(t, guardChunk)
	p := filepath.Join(t.TempDir(), "gone", "found.bin")
	r.path = func() string { return p }
	r.backend.sent.mark(sentUnits(0, 6))
	if r.saveSent() == nil {
		t.Fatal("a file was written in a folder that isn't there")
	}
	if err := os.Mkdir(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	savedSent(t, r, nil)
	knownAfterRestart(t, r, sentUnits(0, 6))
}

// The file is written whole again before it holds more than half as many
// again as a whole write does, a burst of more than that included.
func TestSentFileStaysBounded(t *testing.T) {
	r := newReader(t, guardChunk)
	at, wholes := 0, 0
	var last os.FileInfo
	for _, n := range []int{sentKept, sentKept / 4, sentKept / 4, 1, sentKept / 4, sentKept + 1} {
		b, f := savedSent(t, r, sentUnits(at, n))
		at += n
		if last == nil || !os.SameFile(last, f) {
			wholes++
		}
		last = f
		if kept := (len(b) - sentHead) / 32; kept > sentKept+sentKept/2 {
			t.Fatalf("the file holds %d hashes", kept)
		}
	}
	if wholes != 3 {
		t.Fatalf("the file was written whole %d times, not 3", wholes)
	}
	r.backend.sent.mark(sentUnits(at, 2*sentKept))
	if n := len(r.backend.sent.fresh); n > sentKept {
		t.Fatalf("%d hashes are held for the next write", n)
	}
}
