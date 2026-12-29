package sessions

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/dirent"
)

// dshSessionAt writes a session file of dsh's, its header alone, and gives
// its path.
func dshSessionAt(t testing.TB, project, id, name, parent string, depth int, mod time.Time) string {
	t.Helper()
	p := filepath.Join(project, id, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	head := fmt.Sprintf(`{"type":"session","version":3,"id":%q,"cwd":"/work","createdAt":1790503200000,"parentSession":%q,"delegationDepth":%d}`+"\n", id, parent, depth)
	if err := os.WriteFile(p, []byte(head), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, mod, mod); err != nil {
		t.Fatal(err)
	}
	return p
}

func dshPaths() (out []string) {
	for _, f := range dshFiles() {
		out = append(out, f.path)
	}
	slices.Sort(out)
	return out
}

// DeepSeek Harness' folder is walked once for the reads of one poll, as
// Claude Code's is, and gives the files it always did: the latest format's
// of a session, a subagent's under its parent, one that is a link.
func TestDshFilesListedOnceUnderAHold(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DSH_HOME", home)
	project := func(n string) string { return filepath.Join(home, "sessions", n) }
	base := time.Date(2026, 9, 27, 10, 0, 0, 0, time.UTC)
	// the older format's file written last doesn't stand for the newer's
	dshSessionAt(t, project("a"), "one", "session.jsonl", "", 0, base.Add(time.Hour))
	one := dshSessionAt(t, project("a"), "one", "session.v3.jsonl", "", 0, base)
	sub := dshSessionAt(t, project("a"), "sub", "session.v3.jsonl", "one", 1, base)
	// of one format's two kinds, the one written last
	dshSessionAt(t, project("a"), "two", "session.v3.jsonl", "", 0, base)
	two := dshSessionAt(t, project("a"), "two", "session.v3.jsonl.zstd", "", 0, base.Add(time.Hour))
	target := dshSessionAt(t, t.TempDir(), "linked", "session.v3.jsonl", "", 0, base)
	link := filepath.Join(project("b"), "linked", "session.v3.jsonl")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS != "windows" {
			t.Fatal(err)
		}
		link = dshSessionAt(t, project("b"), "linked", "session.v3.jsonl", "", 0, base)
	}

	done := OneListing()
	by := map[string]file{}
	first := dshFiles()
	for _, f := range first {
		by[f.path] = f
	}
	for _, w := range []struct {
		path, key string
		main      bool
		mod       time.Time
	}{
		{one, "dsh:one", true, base},
		{sub, "dsh:one", false, base},
		{link, "dsh:linked", true, base},
	} {
		f, ok := by[w.path]
		if !ok || f.key != w.key || f.main != w.main || !f.mod.Time().Equal(w.mod) || f.size == 0 {
			t.Errorf("%s: listed %v as key %q main %v mod %v size %d", w.path, ok, f.key, f.main, f.mod, f.size)
		}
	}
	if _, ok := by[filepath.Join(filepath.Dir(two), "session.v3.jsonl")]; ok || len(by) > 4 {
		t.Errorf("a session's older file is listed too: %d files", len(by))
	}

	dshSessionAt(t, project("a"), "new", "session.v3.jsonl", "", 0, base)
	// the watch alone keeps the new file out of this read too: that the
	// listing is the first read's own says it wasn't made again
	if again := dshFiles(); len(again) != len(by) || &again[0] != &first[0] {
		t.Errorf("the second read under the hold listed the folder again: %d files, had %d", len(again), len(by))
	}
	done()
	if n := len(dshFiles()); n != len(by)+1 {
		t.Errorf("a session written since isn't listed once the hold ends: %d files, want %d", n, len(by)+1)
	}
}

// A project's folder that is a link is written in elsewhere, where the
// watch of dsh's own folder hears nothing: a session begun there, or one
// written on, is still seen by the next read.
func TestDshLinkedProjectReadEachTime(t *testing.T) {
	home, away := t.TempDir(), t.TempDir()
	t.Setenv("DSH_HOME", home)
	old := time.Now().Add(-24 * time.Hour).Truncate(time.Second)
	dshSessionAt(t, filepath.Join(home, "sessions", "here"), "here", "session.v3.jsonl", "", 0, old)
	dshSessionAt(t, away, "first", "session.v3.jsonl", "", 0, old)
	link := filepath.Join(home, "sessions", "away")
	if err := os.Symlink(away, link); err != nil {
		t.Skip("no links here:", err)
	}
	// said by itself too: on a busy Mac the watch's word comes late, every
	// folder is read again, and what follows passes without this
	linked := map[string]bool{}
	for _, p := range foldersIn(folderAt(filepath.Join(home, "sessions"))) {
		linked[filepath.Base(p.path)] = p.linked
		for _, d := range foldersIn(p) {
			if d.linked != p.linked {
				t.Errorf("%s: linked %v, its project %v", d.path, d.linked, p.linked)
			}
		}
		if p.linked {
			entriesOf(p, func(name string, s *dirent.Stat) {
				if s != nil {
					t.Errorf("%s in a linked folder is as the watch has it", name)
				}
			})
		}
	}
	if !linked["away"] || linked["here"] || len(linked) != 2 {
		t.Errorf("linked folders: %v, want away alone", linked)
	}
	// the folders just made are older than a listing by more than the
	// second a change time may be out by, as a user's are
	time.Sleep(1100 * time.Millisecond)
	for range 4 {
		if got := dshPaths(); len(got) != 2 {
			t.Fatalf("listed %v, want the project's own session and the linked one's", got)
		}
	}
	dshSessionAt(t, away, "second", "session.v3.jsonl", "", 0, old)
	if got := dshPaths(); !slices.Contains(got, filepath.Join(link, "second", "session.v3.jsonl")) {
		t.Errorf("a session begun in the linked folder isn't listed: %v", got)
	}
	f, err := os.OpenFile(filepath.Join(away, "first", "session.v3.jsonl"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("{}\n")
	f.Close()
	for _, f := range dshFiles() {
		if f.path != filepath.Join(link, "first", "session.v3.jsonl") {
			continue
		}
		if fi, _ := os.Stat(f.path); f.size != fi.Size() {
			t.Errorf("a line written there isn't seen: size %d, is %d", f.size, fi.Size())
		}
		return
	}
	t.Error("the linked folder's first session is gone")
}

// Grok's folder is walked once for the reads of one poll too.
func TestGrokFilesListedOnceUnderAHold(t *testing.T) {
	home := t.TempDir()
	t.Setenv("GROK_HOME", home)
	add := func(id string) {
		dir := filepath.Join(home, "sessions", "project", id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "updates.jsonl"), []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	add("one")
	done := OneListing()
	if n := len(grokFiles()); n != 1 {
		t.Fatalf("%d files, want 1", n)
	}
	add("two")
	if n := len(grokFiles()); n != 1 {
		t.Errorf("the second read under the hold walked the folder again: %d files", n)
	}
	done()
	if n := len(grokFiles()); n != 2 {
		t.Errorf("a session written since isn't listed once the hold ends: %d files, want 2", n)
	}
}

// BenchmarkListCallSourcesDsh is what each read of Usage starts with, on a
// folder of 1,470 sessions of DeepSeek Harness (#8455) that hasn't changed.
func BenchmarkListCallSourcesDsh(b *testing.B) {
	home := b.TempDir()
	b.Setenv("DSH_HOME", home)
	old := time.Now().Add(-2 * time.Hour)
	for i := range 1470 {
		dshSessionAt(b, filepath.Join(home, "sessions", fmt.Sprintf("p%02d", i%40)), fmt.Sprintf("s%04d", i), "session.v3.jsonl", "", 0, old)
	}
	time.Sleep(1100 * time.Millisecond) // a folder just written to is read again
	if n := len(ListCallSources().Sources); n < 1470 {
		b.Fatalf("%d sources, want 1470 or more", n)
	}
	b.ReportAllocs()
	for b.Loop() {
		ListCallSources()
	}
}
