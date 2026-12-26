package gateway

import (
	"bytes"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
)

// spoolCase adds parts to a spool of limit, and is what a spool that wrote
// each part to its file as it came kept: the first limit bytes.
func spoolCase(limit int64, parts [][]byte) (*spool, []byte, int64) {
	s := &spool{limit: limit, pattern: "magpie-spooltest-*"}
	var all []byte
	for _, p := range parts {
		s.add(p)
		all = append(all, p...)
	}
	size := int64(len(all))
	if limit >= 0 && int64(len(all)) > limit {
		all = all[:limit]
	}
	return s, all, size
}

// spoolParts are pieces of n sizes around the buffer's, each its own byte.
func spoolParts(r *rand.Rand, n int) [][]byte {
	sizes := []int{0, 1, 2, 100, 4095, spoolBuf - 1, spoolBuf, spoolBuf + 1, 3 * spoolBuf, 70000}
	var parts [][]byte
	for i := range n {
		size := sizes[r.IntN(len(sizes))]
		if r.IntN(3) == 0 {
			size = r.IntN(2 * spoolBuf)
		}
		parts = append(parts, bytes.Repeat([]byte{byte('a' + i%26)}, size))
	}
	return parts
}

// TestSpoolKeepsAsWrittenThrough: a spool that holds what comes in a
// buffer gives back, read whole or opened, every byte a spool writing each
// piece to its file kept, and says the same of its size and cut, for
// pieces of every size around the buffer's and limits crossed mid-piece.
func TestSpoolKeepsAsWrittenThrough(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	limits := []int64{-1, 0, 1, spoolBuf - 1, spoolBuf, spoolBuf + 1, 20000, 100000, 1 << 20}
	for round := range 400 {
		limit := limits[round%len(limits)]
		parts := spoolParts(r, 1+r.IntN(30))
		for _, opened := range []bool{false, true} {
			s, want, size := spoolCase(limit, parts)
			if s.size != size || s.kept != int64(len(want)) || s.cut() != (int64(len(want)) < size) {
				t.Fatalf("round %d: size %d kept %d cut %v; want %d %d", round, s.size, s.kept, s.cut(), size, len(want))
			}
			var got []byte
			var err error
			if opened {
				var rd io.Reader
				var n int64
				rd, n, err = s.open()
				if err == nil && rd != nil {
					got, err = io.ReadAll(rd)
				}
				if n != int64(len(want)) {
					t.Fatalf("round %d: opened at %d, want %d", round, n, len(want))
				}
				s.discard()
			} else {
				got, err = s.read()
			}
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("round %d (opened %v, limit %d): %d bytes %v, want %d", round, opened, limit, len(got), err, len(want))
			}
			if s.f != nil || s.buf != nil {
				t.Fatalf("round %d: held after discard", round)
			}
		}
	}
}

// TestSpoolWritesABufferAtATime: a long stream's thousands of events go to
// the file a buffer at a time, not one write each, and a short reply makes
// no file at all.
func TestSpoolWritesABufferAtATime(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("TMP", dir) // Windows
	files := func() int {
		m, _ := filepath.Glob(filepath.Join(dir, "magpie-spooltest-*"))
		return len(m)
	}
	ev := bytes.Repeat([]byte("x"), 190) // an output_text.delta event's size
	s := &spool{limit: prevReplyMax, pattern: "magpie-spooltest-*"}
	for range 60 {
		s.add(ev)
	}
	if s.f != nil || files() != 0 {
		t.Fatalf("a %d-byte reply made a file", s.kept)
	}
	s.discard()

	s = &spool{limit: prevReplyMax, pattern: "magpie-spooltest-*"}
	writes, last := 0, s.written
	for range 5000 {
		s.add(ev)
		if s.written != last {
			writes++
			last = s.written
		}
	}
	if most := 5000*len(ev)/spoolBuf + 1; writes > most {
		t.Fatalf("%d writes for 5,000 events, want at most %d", writes, most)
	}
	if files() != 1 {
		t.Fatalf("%d files", files())
	}
	got, err := s.read()
	if err != nil || len(got) != 5000*len(ev) {
		t.Fatalf("%d bytes %v", len(got), err)
	}
	if files() != 0 {
		t.Fatal("the file is left after read")
	}
}

// TestSpoolKeepsWhatCameBeforeAFailure: a spool whose file can't be made
// keeps what it held before, cut, and takes nothing more.
func TestSpoolKeepsWhatCameBeforeAFailure(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "gone")
	t.Setenv("TMPDIR", gone)
	t.Setenv("TMP", gone) // Windows
	s := &spool{limit: -1, pattern: "magpie-spooltest-*"}
	var all []byte
	for i := range 40 {
		p := bytes.Repeat([]byte{byte('a' + i%26)}, 1000)
		s.add(p)
		all = append(all, p...)
	}
	if !s.failed || !s.cut() || s.size != int64(len(all)) {
		t.Fatalf("failed %v cut %v size %d", s.failed, s.cut(), s.size)
	}
	got, err := s.read()
	if err != nil || len(got) == 0 || len(got) > spoolBuf || !bytes.Equal(got, all[:len(got)]) {
		t.Fatalf("%d bytes %v: not what came first", len(got), err)
	}
	if _, err := os.Stat(os.TempDir()); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
