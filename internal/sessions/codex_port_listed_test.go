package sessions

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

// walkedRollouts is what a pass found before rolloutsChangedSince: WalkDir and an
// lstat of each file.
func walkedRollouts(root string, since time.Time) []string {
	var got []string
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || codexThreadOf(d.Name()) == "" {
			return nil
		}
		if fi, err := d.Info(); err == nil && fi.Mode().IsRegular() && !fi.ModTime().Before(since) {
			got = append(got, p)
		}
		return nil
	})
	slices.Sort(got)
	return got
}

func bulkRollouts(t testing.TB, root string, since time.Time) ([]string, bool) {
	t.Helper()
	var got []string
	ok := rolloutsChangedSince(root, since, func(p string) { got = append(got, p) })
	slices.Sort(got)
	return got, ok
}

const testThread = "0199a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"

func testRolloutName(i int) string {
	return fmt.Sprintf("rollout-2026-11-%02dT10-00-%02d-%s%04d.jsonl", 1+i%28, i%60, testThread[:len(testThread)-4], i%10000)
}

// TestRolloutsListedFindsWhatTheWalkDid: the bulk listing finds the same
// rollouts a WalkDir and an lstat of each file did: changed at since or
// later, regular files with a rollout's name, in folders at any depth, not
// through a link.
func TestRolloutsListedFindsWhatTheWalkDid(t *testing.T) {
	root := filepath.Join(t.TempDir(), "sessions")
	since := time.Now().Add(-time.Hour).Truncate(time.Second)
	old, fresh := since.Add(-24*time.Hour), since.Add(time.Minute)
	write := func(rel string, at time.Time) string {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("2026/11/01/"+testRolloutName(1), old)
	write("2026/11/01/"+testRolloutName(2), fresh)
	write("2026/11/02/"+testRolloutName(3), since) // at since exactly
	write("2026/11/02/"+testRolloutName(4)+".zst", fresh)
	write("2026/11/02/notes.jsonl", fresh)
	write("2026/11/03/deep/"+testRolloutName(5), fresh)
	if err := os.Symlink(filepath.Join(root, "2026/11/01", testRolloutName(2)), filepath.Join(root, "2026/11/03", testRolloutName(6))); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "2026/11/03"), filepath.Join(root, "2026/linked")); err != nil {
		t.Fatal(err)
	}

	want := walkedRollouts(root, since)
	if len(want) != 4 {
		t.Fatalf("the walk found %d rollouts, want 4: %v", len(want), want)
	}
	got, ok := bulkRollouts(t, root, since)
	if runtime.GOOS == "darwin" && !ok {
		t.Fatal("macOS lists a folder in bulk, but the listing gave up")
	}
	if ok && !slices.Equal(got, want) {
		t.Fatalf("listed %v\nwant    %v", got, want)
	}

	if got, ok := bulkRollouts(t, filepath.Join(root, "none"), since); !ok || len(got) != 0 {
		t.Fatalf("a missing folder: %v, %v; want nothing, done", got, ok)
	}
}

// BenchmarkRolloutPassFind is a pass's look for changed rollouts over a
// history like a real one: ~16.5k files in ~140 day folders, none changed.
func BenchmarkRolloutPassFind(b *testing.B) {
	root := filepath.Join(b.TempDir(), "sessions")
	old := time.Now().Add(-48 * time.Hour)
	for i := range 16500 {
		dir := filepath.Join(root, "2026", fmt.Sprintf("%02d", 1+i/(16500/5)%12), fmt.Sprintf("%02d", 1+i%28))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			b.Fatal(err)
		}
		p := filepath.Join(dir, testRolloutName(i))
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			b.Fatal(err)
		}
		if err := os.Chtimes(p, old, old); err != nil {
			b.Fatal(err)
		}
	}
	since := time.Now().Add(-time.Hour)
	b.Run("walk", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			walkedRollouts(root, since)
		}
	})
	b.Run("listed", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, ok := bulkRollouts(b, root, since); !ok && runtime.GOOS == "darwin" {
				b.Fatal("not listed")
			}
		}
	})
}
