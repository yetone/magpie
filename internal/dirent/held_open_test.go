package dirent

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A file held open by whoever writes it, a session an agent is running, is
// listed with the size and time it has now. Windows keeps those a file had
// when it was last closed in its folder's entry, so one written a moment ago
// was listed as it was hours before (#12048).
func TestHeldOpenFileListedAsItIs(t *testing.T) {
	for _, r := range []struct {
		how  string
		read func(dir string) (Stat, bool)
	}{
		{"Each", func(dir string) (got Stat, ok bool) {
			ok = Each(dir, func(_ string, s Stat) bool { got = s; return true })
			return got, ok
		}},
		{"Stats", func(dir string) (Stat, bool) {
			l, ok := Stats(dir)
			if !ok {
				return Stat{}, false
			}
			defer l.Done(dir)
			s, _ := l.Get("rollout.jsonl")
			return s, true
		}},
	} {
		dir := t.TempDir()
		p := filepath.Join(dir, "rollout.jsonl")
		if err := os.WriteFile(p, []byte("old\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		was := time.Now().Add(-3 * time.Hour)
		if err := os.Chtimes(p, was, was); err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if _, err := f.WriteString("written while held open\n"); err != nil {
			t.Fatal(err)
		}
		// Read before the lstat: on Windows that brings the folder's entry up
		// to date, and there would be nothing to see.
		s, ok := r.read(dir)
		if !ok {
			t.Logf("%s: no such listing here", r.how)
			continue
		}
		fi, err := os.Lstat(p)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Size() != 28 || time.Since(fi.ModTime()) > time.Hour {
			t.Fatalf("the file itself: %d bytes at %v; the test's own setup is wrong", fi.Size(), fi.ModTime())
		}
		if s.Size != fi.Size() || s.Mod != fi.ModTime().UnixNano() || s.ChangedDelta() > 1 {
			t.Errorf("%s: %d bytes, %v old, changed %ds past that; lstat has %d bytes, %v old", r.how,
				s.Size, time.Since(s.ModTime()).Round(time.Second), s.ChangedDelta(), fi.Size(), time.Since(fi.ModTime()).Round(time.Second))
		}
	}
}

// BenchmarkEachOfManyFiles lists a folder of 4000 files: what each poll of
// the sessions costs a file.
func BenchmarkEachOfManyFiles(b *testing.B) {
	dir := b.TempDir()
	for i := range 4000 {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("rollout-%04d.jsonl", i)), []byte("x"), 0o600); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
	n := 0
	for b.Loop() {
		n = 0
		if !Each(dir, func(string, Stat) bool { n++; return true }) {
			b.Skip("no such listing here")
		}
	}
	if n != 4000 {
		b.Fatalf("listed %d", n)
	}
}
