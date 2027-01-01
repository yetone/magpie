package sessions

import (
	"math/rand/v2"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// Cindy's folders are asked for once for each Codex session listed: kept
// ones cost no more than asking for the config folder, and another config
// folder is looked at afresh.
func TestCindyRootsKept(t *testing.T) {
	at := func(home string) {
		t.Setenv("HOME", home)
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
		t.Setenv("AppData", filepath.Join(home, "AppData"))
	}
	fresh := func() []string {
		var out []string
		for _, d := range CindyDirs() {
			d += string(filepath.Separator)
			if runtime.GOOS == "windows" {
				d = strings.ToLower(d)
			}
			out = append(out, d)
		}
		return out
	}
	one, two := t.TempDir(), t.TempDir()
	at(one)
	first := cindyRoots()
	if len(first) != 2 || !slices.Equal(first, fresh()) {
		t.Fatalf("roots %q, want %q", first, fresh())
	}
	if !raceOn {
		// os.UserConfigDir makes its own string, and reads the
		// environment into more on Windows
		if n := testenv.AllocsPerRun(200, func() { cindyRoots() }); n > 4 {
			t.Errorf("kept roots allocate %v times per ask, want at most 4", n)
		}
	}
	at(two)
	if got := cindyRoots(); !slices.Equal(got, fresh()) || slices.Equal(got, first) {
		t.Errorf("after another config folder: %q, want %q", got, fresh())
	}
	at(one)
	if got := cindyRoots(); !slices.Equal(got, first) {
		t.Errorf("back in the first config folder: %q, want %q", got, first)
	}
}

// A session's files are sorted twice as it is listed, and most sessions
// have one: sorting makes nothing, and the order is what it was.
func TestSortSessionFiles(t *testing.T) {
	names := []string{"a.jsonl", "b.jsonl", "c.jsonl", "agent-1.jsonl", "agent-2.jsonl"}
	r := rand.New(rand.NewPCG(1, 2))
	for range 500 {
		fs := make([]file, r.IntN(30))
		for i := range fs {
			// size tells files the order doesn't apart: the sort is stable
			fs[i] = file{path: filepath.Join(names[r.IntN(3)], names[r.IntN(5)]), main: r.IntN(3) == 0, size: int64(i)}
		}
		want := slices.Clone(fs)
		sort.SliceStable(want, func(i, j int) bool {
			if want[i].main != want[j].main {
				return want[i].main
			}
			return filepath.Base(want[i].path) < filepath.Base(want[j].path)
		})
		if sortSessionFiles(fs); !slices.Equal(fs, want) {
			t.Fatalf("sorted %v, want %v", fs, want)
		}
	}
	if raceOn {
		return
	}
	for _, n := range []int{1, 2, 40} {
		fs := make([]file, n)
		for i := range fs {
			fs[i] = file{path: names[i%5]}
		}
		if got := testenv.AllocsPerRun(200, func() { sortSessionFiles(fs) }); got != 0 {
			t.Errorf("sorting %d files allocates %v times, want 0", n, got)
		}
	}
}
