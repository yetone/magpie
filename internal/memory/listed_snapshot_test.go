package memory

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func seedMemories(t testing.TB, n int) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "memory.json")
	old, oldNow := Path, now
	Path = func() string { return p }
	at := time.Date(2026, 11, 9, 10, 0, 0, 0, time.UTC)
	now = func() time.Time { return at }
	t.Cleanup(func() { Path, now = old, oldNow })
	ms := make([]*Memory, n)
	for i := range n {
		ms[i] = &Memory{
			ID: fmt.Sprintf("mem_%04d", i), Text: fmt.Sprintf("prefer explicit error checks in module %d", i),
			Kind: "preference", Scope: "global", Status: Active, Origin: FromAgent,
			Created: at.Add(time.Duration(i) * time.Second), Updated: at.Add(time.Duration(i) * time.Second),
		}
	}
	if _, err := Import(ms, nil); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if _, err := readShared(); err != nil {
		t.Fatal(err)
	}
	return Dir()
}

// TestListedSnapshotAgreesWithLstat: the bulk listing's answer to "has
// the folder changed since the snapshot" is snapshotMatches' (a ReadDir
// and an lstat of each file) for every change a folder can see.
func TestListedSnapshotAgreesWithLstat(t *testing.T) {
	dir := seedMemories(t, 12)
	md := filepath.Join(dir, "mem_0003.md")
	later := time.Now().Add(time.Hour)
	steps := []struct {
		name   string
		change func() error
		want   bool // the snapshot still matches
		bulk   bool // macOS answers from the listing
	}{
		{"unchanged", func() error { return nil }, true, true},
		{"a memory's time", func() error { return os.Chtimes(md, later, later) }, false, true},
		{"a memory's size", func() error {
			b, err := os.ReadFile(md)
			if err != nil {
				return err
			}
			return os.WriteFile(md, append(b, '\n'), 0o644)
		}, false, true},
		{"a memory added", func() error {
			b, err := os.ReadFile(md)
			if err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(dir, "mem_0999.md"), []byte(strings.Replace(string(b), "mem_0003", "mem_0999", 1)), 0o644)
		}, false, true},
		{"a memory removed", func() error { return os.Remove(filepath.Join(dir, "mem_0999.md")) }, false, true},
		{"meta.json touched", func() error { return os.Chtimes(filepath.Join(dir, metaName), later, later) }, false, true},
		{"a folder named like a memory", func() error { return os.Mkdir(filepath.Join(dir, "mem_folder.md"), 0o755) }, true, true},
		{"another file", func() error { return os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0o644) }, true, true},
		{"a journal", func() error { return os.WriteFile(filepath.Join(dir, journalName), []byte("{}"), 0o644) }, false, true},
	}
	for _, s := range steps {
		mu.Lock()
		if _, err := readShared(); err != nil && s.name != "a memory removed" {
			mu.Unlock()
			t.Fatalf("%s: warm: %v", s.name, err)
		}
		if err := s.change(); err != nil {
			mu.Unlock()
			t.Fatal(err)
		}
		es, err := os.ReadDir(dir)
		if err != nil {
			mu.Unlock()
			t.Fatal(err)
		}
		was := snapshotMatches(dir, es)
		match, listed := listedMatches(dir)
		mu.Unlock()
		if was != s.want {
			t.Fatalf("%s: snapshotMatches = %v, want %v", s.name, was, s.want)
		}
		if runtime.GOOS == "darwin" && listed != s.bulk {
			t.Fatalf("%s: listed = %v, want %v", s.name, listed, s.bulk)
		}
		if listed && match != was {
			t.Fatalf("%s: the listing says %v, lstat says %v", s.name, match, was)
		}
	}
}

// A memory that is a link is judged by its lstat, which the listing
// doesn't have: the caller asks snapshotMatches.
func TestListedSnapshotLeavesLinksToLstat(t *testing.T) {
	dir := seedMemories(t, 3)
	if err := os.Symlink(filepath.Join(dir, "mem_0001.md"), filepath.Join(dir, "mem_link.md")); err != nil {
		t.Skip(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if _, err := readShared(); err != nil {
		t.Fatal(err)
	}
	if match, listed := listedMatches(dir); listed {
		t.Fatalf("a linked memory: listed %v, %v; want it left to lstat", match, listed)
	}
	es, _ := os.ReadDir(dir)
	if !snapshotMatches(dir, es) {
		t.Fatal("unchanged folder with a link: snapshotMatches = false")
	}
}

// BenchmarkSnapshotCheck is readShared's "has the folder changed" over a
// folder of 430 memories, as a real one: ReadDir and an lstat each
// (snapshotMatches) against one bulk listing (listedMatches).
func BenchmarkSnapshotCheck(b *testing.B) {
	dir := seedMemories(b, 430)
	mu.Lock()
	defer mu.Unlock()
	b.Run("lstat", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			es, err := os.ReadDir(dir)
			if err != nil || !snapshotMatches(dir, es) {
				b.Fatal("changed")
			}
		}
	})
	b.Run("listed", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if match, listed := listedMatches(dir); !match && (listed || runtime.GOOS == "darwin") {
				b.Fatal("changed")
			}
		}
	})
}
