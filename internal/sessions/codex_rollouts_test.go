package sessions

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/testenv"
)

// rolloutAt writes an empty rollout of thread id in dir.
func rolloutAt(t *testing.T, dir, stamp, id string) string {
	t.Helper()
	p := filepath.Join(dir, "rollout-"+stamp+"-"+id+".jsonl")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// hourOld sets the folder's time back, as one nothing was filed in for an
// hour: a listing of one changed this second is always read again.
func hourOld(t *testing.T, dirs ...string) {
	t.Helper()
	at := time.Now().Add(-time.Hour)
	for _, d := range dirs {
		if err := os.Chtimes(d, at, at); err != nil {
			t.Fatal(err)
		}
	}
}

// Each fork's parent was looked for by listing its Codex folder's every
// day folder and the whole of archived_sessions, for a parent that is gone
// all of them each time: ~5k rollouts and ~5k archived ones held 4 cores
// for 30 s (huipeng on Discord). What a look costs doesn't grow with the
// files there are.
func TestCodexParentLookListsNoFolderAgain(t *testing.T) {
	home := t.TempDir()
	archived := filepath.Join(home, "archived_sessions")
	day := filepath.Join(home, "sessions", "2025", "11", "02")
	for i := range 600 {
		rolloutAt(t, archived, "2025-10-01T10-00-00", fmt.Sprintf("019a0000-0000-7000-8000-%012d", i))
		rolloutAt(t, day, "2025-11-02T10-00-00", fmt.Sprintf("019a4000-0000-7000-8000-%012d", i))
	}
	child := rolloutAt(t, filepath.Join(home, "sessions", "2025", "11", "03"), "2025-11-03T10-00-00", "019a4500-0000-7000-8000-000000000001")
	hourOld(t, archived, day, filepath.Dir(child), filepath.Dir(day), filepath.Dir(filepath.Dir(day)), filepath.Join(home, "sessions"))
	kept := filepath.Join(archived, "rollout-2025-10-01T10-00-00-019a0000-0000-7000-8000-000000000321.jsonl")
	for _, c := range []struct{ what, id, want string }{
		{"a parent that is gone", "019a0000-0000-7000-8000-00000000dead", ""},
		{"an archived parent", "019a0000-0000-7000-8000-000000000321", kept},
	} {
		if got := codexRolloutOf(child, c.id); got != c.want {
			t.Fatalf("%s is found at %q, want %q", c.what, got, c.want)
		}
		if n := testenv.AllocsPerRun(20, func() { codexRolloutOf(child, c.id) }); n > 200 {
			t.Errorf("looking again for %s made %.0f allocations beside 1201 rollouts: its folders were listed again", c.what, n)
		}
	}
}

// A parent not there a moment ago is found once Codex files it, where it
// is moved to when it is archived, and nowhere once it is deleted: a fork
// read without its parent books the parent's calls as its own, and its
// head isn't read again.
func TestCodexParentFoundAsItMoves(t *testing.T) {
	home := t.TempDir()
	const id = "019a4100-0000-7000-8000-000000000001"
	at, ok := uuidV7Time(id)
	if !ok {
		t.Fatal("not a UUIDv7")
	}
	at = at.Local()
	stamp := at.Format("2006-01-02T15-04-05")
	day := filepath.Join(home, "sessions", at.Format("2006"), at.Format("01"), at.Format("02"))
	archived := filepath.Join(home, "archived_sessions")
	child := rolloutAt(t, day, stamp, "019a4100-0000-7000-8000-000000000002")
	rolloutAt(t, archived, stamp, "019a4100-0000-7000-8000-000000000003")
	hourOld(t, day, archived)
	look := func(what, want string) {
		t.Helper()
		if got := codexRolloutOf(child, id); got != want {
			t.Fatalf("%s: found at %q, want %q", what, got, want)
		}
	}
	look("before its rollout is filed", "")
	p := rolloutAt(t, day, stamp, id)
	look("filed", p)
	hourOld(t, day)
	look("filed an hour ago", p)
	moved := filepath.Join(archived, filepath.Base(p))
	if err := os.Rename(p, moved); err != nil {
		t.Fatal(err)
	}
	look("archived", moved)
	if err := os.Remove(moved); err != nil {
		t.Fatal(err)
	}
	look("deleted", "")
	// its own rollout isn't its parent's, whatever its first line says
	if got := codexRolloutOf(child, "019a4100-0000-7000-8000-000000000002"); got != "" {
		t.Fatalf("a rollout is its own parent: %q", got)
	}
}

// A thread id that carries no time, or a rollout filed under another day,
// is found in any day folder, one looked through a moment ago included
// once that look is old, and a rollout gone from it is not given.
func TestCodexParentUnderAnotherDay(t *testing.T) {
	home := t.TempDir()
	const id = "5973b6c0-94b8-487b-a530-2aeb6098ae0e"
	day := filepath.Join(home, "sessions", "2025", "05", "07")
	child := rolloutAt(t, day, "2025-05-07T17-24-21", "5973b6c0-94b8-487b-a530-2aeb6098ae0f")
	if got := codexRolloutOf(child, id); got != "" {
		t.Fatalf("a rollout not there is found at %q", got)
	}
	p := rolloutAt(t, filepath.Join(home, "sessions", "2025", "05", "09"), "2025-05-09T17-24-21", id)
	was := codexDaysFresh
	t.Cleanup(func() { codexDaysFresh = was })
	codexDaysFresh = 0
	if got := codexRolloutOf(child, id); got != p {
		t.Fatalf("found at %q, want %q", got, p)
	}
	codexDaysFresh = time.Hour
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if got := codexRolloutOf(child, id); got != "" {
		t.Fatalf("a deleted rollout is given: %q", got)
	}
}
