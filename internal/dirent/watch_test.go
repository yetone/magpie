//go:build darwin && cgo

package dirent

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// statsOf is dir's listing, given back at once, and whether Stats read the
// folder for it.
func statsOf(t *testing.T, dir string) (Listing, bool) {
	t.Helper()
	before := reads.Load()
	l, ok := Stats(dir)
	if !ok {
		t.Fatalf("Stats(%s) failed", dir)
	}
	got := append(Listing(nil), l...)
	l.Done(dir)
	return got, reads.Load() != before
}

// aged has path last written a day ago, as a session long finished is.
func aged(t *testing.T, path string) {
	t.Helper()
	old := time.Now().Add(-24 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
}

// sizeOf is name's size in dir's listing as the next read after a Watch
// of root has it, and whether it is there.
func sizeOf(t *testing.T, root, dir, name string) (int64, bool) {
	t.Helper()
	Watch(root)
	l, _ := statsOf(t, dir)
	s, ok := l.Get(name)
	return s.Size, ok
}

// settled waits until the folders just made are older than a listing by
// more than the second a change time may be out by, as a user's are.
func settled() { time.Sleep(1100 * time.Millisecond) }

// quiet is whether dir is no longer read, after a few reads to settle.
func quiet(t *testing.T, root, dir string) bool {
	t.Helper()
	for range 3 {
		Watch(root)
		statsOf(t, dir)
	}
	Watch(root)
	_, read := statsOf(t, dir)
	return !read
}

func dayFolder(t *testing.T) (root, day, rollout string) {
	t.Helper()
	root = t.TempDir()
	day = filepath.Join(root, "sessions", "2026", "11", "12")
	if err := os.MkdirAll(day, 0o755); err != nil {
		t.Fatal(err)
	}
	rollout = filepath.Join(day, "rollout-a.jsonl")
	if err := os.WriteFile(rollout, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	aged(t, rollout)
	settled()
	Watch(root)
	t.Cleanup(Forget)
	return root, day, rollout
}

// A watched folder nothing changed in is not read again (every Sessions
// poll read ~18k session files' folders, ~115 ms a poll), and the next
// read after a write to a file in it, a new file or a removed one sees
// it, with no wait.
func TestWatchedFolderReadOnlyWhenChanged(t *testing.T) {
	root, day, rollout := dayFolder(t)
	if !quiet(t, root, day) {
		t.Fatal("an unchanged watched folder was read again")
	}
	for i := range 50 {
		f, err := os.OpenFile(rollout, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		f.WriteString(`{"type":"event"}` + "\n")
		f.Close()
		aged(t, rollout) // not hot: only the change heard has it read
		fi, _ := os.Stat(rollout)
		if n, _ := sizeOf(t, root, day, "rollout-a.jsonl"); n != fi.Size() {
			t.Fatalf("append %d: read %d bytes, the file has %d", i, n, fi.Size())
		}
	}
	b := filepath.Join(day, "rollout-b.jsonl")
	if err := os.WriteFile(b, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	aged(t, b)
	if _, ok := sizeOf(t, root, day, "rollout-b.jsonl"); !ok {
		t.Fatal("a new file wasn't seen")
	}
	if err := os.Remove(rollout); err != nil {
		t.Fatal(err)
	}
	if _, ok := sizeOf(t, root, day, "rollout-a.jsonl"); ok {
		t.Fatal("a removed file was still listed")
	}
	if !quiet(t, root, day) {
		t.Fatal("a watched folder was read again after it settled")
	}
}

// A folder no longer read lets the room for its next listing go: each of a
// history's folders held one, as large as its listing, for as long as a
// page was open.
func TestSpareGoesOnceUnread(t *testing.T) {
	root, day, rollout := dayFolder(t)
	was := spareFor
	t.Cleanup(func() { spareFor = was })
	statsOf(t, day) // before the watch has word of it
	forgetListed()
	statsOf(t, day)
	if spareOf(day) == 0 {
		t.Fatal("a folder read twice has no room spare")
	}
	if !quiet(t, root, day) {
		t.Fatal("an unchanged watched folder was read again")
	}
	if spareOf(day) == 0 {
		t.Fatalf("the room went within %v", spareFor)
	}
	spareFor = 0
	if !quiet(t, root, day) {
		t.Fatal("an unchanged watched folder was read again")
	}
	if n := spareOf(day); n != 0 {
		t.Fatalf("a folder no longer read holds room for %d more entries", n)
	}
	listings.Lock()
	kept := 0
	for _, l := range listings.last {
		kept += cap(l)
	}
	for _, l := range listings.room {
		kept += cap(l)
	}
	for _, s := range listings.spare {
		kept += cap(s.room)
	}
	if kept != listings.entries {
		t.Errorf("%d entries kept, counted as %d", kept, listings.entries)
	}
	listings.Unlock()
	if err := os.WriteFile(rollout, []byte("{}\n{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	aged(t, rollout)
	if n, _ := sizeOf(t, root, day, "rollout-a.jsonl"); n != 6 {
		t.Fatalf("after a write the file has %d bytes, want 6", n)
	}
}

// A write to a file held open is heard only when it closes, and Codex
// holds its rollout open for the whole session: a folder with a file
// written lately is read every time, and a change in the root's own
// folder (Codex's history.jsonl, at each prompt) has every folder under
// it read.
func TestFileHeldOpenStillSeen(t *testing.T) {
	root, day, rollout := dayFolder(t)
	f, err := os.OpenFile(rollout, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if !quiet(t, root, day) {
		t.Fatal("an unchanged watched folder was read again")
	}

	// a session long quiet, taken up again: the root hears the prompt
	f.WriteString(`{"type":"resumed"}` + "\n")
	if err := os.WriteFile(filepath.Join(root, "history.jsonl"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fi, _ := os.Stat(rollout)
	if n, _ := sizeOf(t, root, day, "rollout-a.jsonl"); n != fi.Size() {
		t.Fatalf("after a prompt: read %d bytes, the file has %d", n, fi.Size())
	}
	// and from then on the folder is hot: each write is seen, unheard
	for i := range 20 {
		f.WriteString(`{"type":"event"}` + "\n")
		fi, _ := os.Stat(rollout)
		if n, _ := sizeOf(t, root, day, "rollout-a.jsonl"); n != fi.Size() {
			t.Fatalf("write %d to the open file: read %d bytes, the file has %d", i, n, fi.Size())
		}
	}
}

// A folder outside every watched root is read on every Stats.
func TestUnwatchedFolderReadEachTime(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	aged(t, filepath.Join(dir, "a"))
	t.Cleanup(Forget)
	for range 3 {
		if _, read := statsOf(t, dir); !read {
			t.Fatal("an unwatched folder's listing was reused")
		}
	}
}

// Each wait's folder is gone after it: two Watch calls a Sessions poll,
// and nothing of them is left in the probe's folder.
func TestProbeLeavesNothing(t *testing.T) {
	root, _, _ := dayFolder(t)
	for range 5 {
		Watch(root)
	}
	watched.Lock()
	dir := watched.probe.dir
	watched.Unlock()
	if dir == "" {
		t.Skip("no watch here")
	}
	left, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Fatalf("the probe's folder holds %d entries after its waits", len(left))
	}
}

// A root replaced whole, a tree renamed in under its name, is heard of
// nowhere under the root: the next Watch sees it is another folder, and
// the next read lists the new tree, not the old one's listing.
func TestRootReplacedWholeIsReadAgain(t *testing.T) {
	root, day, _ := dayFolder(t)
	if !quiet(t, root, day) {
		t.Fatal("an unchanged watched folder was read again")
	}
	other := filepath.Join(t.TempDir(), "other")
	rel, err := filepath.Rel(root, day)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(other, rel), 0o755); err != nil {
		t.Fatal(err)
	}
	b := filepath.Join(other, rel, "rollout-b.jsonl")
	if err := os.WriteFile(b, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	aged(t, b)
	if err := os.Rename(root, root+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(other, root); err != nil {
		t.Fatal(err)
	}
	if _, ok := sizeOf(t, root, day, "rollout-b.jsonl"); !ok {
		t.Fatal("the new tree's file wasn't seen")
	}
	if _, ok := sizeOf(t, root, day, "rollout-a.jsonl"); ok {
		t.Fatal("the old tree's file was still listed")
	}
	if !quiet(t, root, day) {
		t.Fatal("the new root's folder was read on every Stats after it settled")
	}
}

// A folder under the root replaced whole, renamed in under its name, is
// heard only in the folder that holds it: the next read lists the new
// folder, not the old one's listing.
func TestFolderReplacedWholeIsReadAgain(t *testing.T) {
	root, day, _ := dayFolder(t)
	if !quiet(t, root, day) {
		t.Fatal("an unchanged watched folder was read again")
	}
	other := filepath.Join(t.TempDir(), "12")
	if err := os.Mkdir(other, 0o755); err != nil {
		t.Fatal(err)
	}
	b := filepath.Join(other, "rollout-b.jsonl")
	if err := os.WriteFile(b, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	aged(t, b)
	if err := os.Rename(day, day+".old"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(other, day); err != nil {
		t.Fatal(err)
	}
	if _, ok := sizeOf(t, root, day, "rollout-b.jsonl"); !ok {
		t.Fatal("the new folder's file wasn't seen")
	}
	if _, ok := sizeOf(t, root, day, "rollout-a.jsonl"); ok {
		t.Fatal("the old folder's file was still listed")
	}
	if !quiet(t, root, day) {
		t.Fatal("the new folder was read on every Stats after it settled")
	}
}

// A write in the folder above, as a session of a Claude Code project
// appended to beside its sessions' own folders, has none of the folders
// under it read again: every Sessions poll listed every subagents folder
// of the project being worked in, 6,366 files of one session (#2278).
func TestWriteAboveKeepsFoldersUnder(t *testing.T) {
	root, subagents, session := projectFolder(t)
	if !quiet(t, root, subagents) {
		t.Fatal("an unchanged watched folder was read again")
	}
	for i := range 5 {
		appendTo(t, session, "{}\n")
		Watch(root)
		if _, read := statsOf(t, subagents); read {
			t.Fatalf("append %d to a session: its project's subagents folder was read again", i)
		}
		fi, _ := os.Stat(session)
		if n, _ := sizeOf(t, root, filepath.Dir(session), "s.jsonl"); n != fi.Size() {
			t.Fatalf("append %d: read %d bytes, the session has %d", i, n, fi.Size())
		}
	}
	appendTo(t, filepath.Join(subagents, "agent-a.jsonl"), "{}\n")
	if n, _ := sizeOf(t, root, subagents, "agent-a.jsonl"); n != 6 {
		t.Fatalf("a subagent's write: read %d bytes, the file has 6", n)
	}
}

// A folder between the root and the one read, renamed in whole or moved
// away, written in there and put back, has the folders under it read
// again: what happened to it elsewhere was heard nowhere.
func TestFolderAboveMovedIsReadAgain(t *testing.T) {
	for _, tc := range []struct {
		name string
		move func(t *testing.T, sid, away string)
	}{
		{"put back", func(t *testing.T, sid, away string) {
			if err := os.Rename(sid, away); err != nil {
				t.Fatal(err)
			}
			appendTo(t, filepath.Join(away, "subagents", "agent-a.jsonl"), "{}\n")
			aged(t, filepath.Join(away, "subagents", "agent-a.jsonl"))
			if err := os.Rename(away, sid); err != nil {
				t.Fatal(err)
			}
		}},
		{"another", func(t *testing.T, sid, away string) {
			if err := os.MkdirAll(filepath.Join(away, "subagents"), 0o755); err != nil {
				t.Fatal(err)
			}
			a := filepath.Join(away, "subagents", "agent-a.jsonl")
			if err := os.WriteFile(a, []byte("{}\n{}\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			aged(t, a)
			if err := os.Rename(sid, sid+".old"); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(away, sid); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, subagents, _ := projectFolder(t)
			if !quiet(t, root, subagents) {
				t.Fatal("an unchanged watched folder was read again")
			}
			tc.move(t, filepath.Dir(subagents), filepath.Join(t.TempDir(), "sid"))
			if n, _ := sizeOf(t, root, subagents, "agent-a.jsonl"); n != 6 {
				t.Fatalf("read %d bytes, the file has 6", n)
			}
		})
	}
}

// Of a folder with a file written lately only that file is asked after,
// and what an unheard write to it made of it is seen; one with many such
// files is listed.
func TestHotFolderAsksAfterItsHotFile(t *testing.T) {
	root, day, rollout := dayFolder(t)
	names := make([]string, 60)
	for i := range names {
		names[i] = filepath.Join(day, "rollout-b"+strconv.Itoa(i)+".jsonl")
		if err := os.WriteFile(names[i], nil, 0o644); err != nil {
			t.Fatal(err)
		}
		aged(t, names[i])
	}
	f, err := os.OpenFile(rollout, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	f.WriteString("{}\n")
	statsAfter(t, root, day)
	for i := range 20 {
		f.WriteString("{}\n")
		fi, _ := os.Stat(rollout)
		l, read := statsAfter(t, root, day)
		if read {
			t.Fatalf("write %d: the folder was listed for its one hot file", i)
		}
		s, _ := l.Get("rollout-a.jsonl")
		if s.Size != fi.Size() || !s.ModTime().Equal(fi.ModTime()) {
			t.Fatalf("write %d to the open file: read %d bytes of %v, the file has %d of %v", i, s.Size, s.ModTime(), fi.Size(), fi.ModTime())
		}
	}
	for _, n := range names[:len(names)/2] {
		if err := os.Chtimes(n, time.Now(), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	statsAfter(t, root, day)
	if _, read := statsAfter(t, root, day); !read {
		t.Fatal("half the folder's files were asked after one by one")
	}
}

// A file written all along is asked after for as long as it is, though it
// was written lately only once when its folder was listed; and one made
// since, and still open, is in the next listing.
func TestHotFileStaysHot(t *testing.T) {
	root, day, rollout := dayFolder(t)
	f, err := os.OpenFile(rollout, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	// at the listing it is about to be a file written long ago
	if err := os.Chtimes(rollout, time.Now(), time.Now().Add(-hotFor+2*time.Second)); err != nil {
		t.Fatal(err)
	}
	statsAfter(t, root, day)
	statsAfter(t, root, day)
	until := time.Now().Add(2500 * time.Millisecond)
	for i := 0; time.Now().Before(until); i++ {
		f.WriteString("{}\n")
		fi, _ := os.Stat(rollout)
		l, _ := statsAfter(t, root, day)
		if s, _ := l.Get("rollout-a.jsonl"); s.Size != fi.Size() {
			t.Fatalf("write %d to the open file: read %d bytes, the file has %d", i, s.Size, fi.Size())
		}
		time.Sleep(100 * time.Millisecond)
	}
	g, err := os.Create(filepath.Join(day, "rollout-new.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	g.WriteString("{}\n")
	if l, _ := statsAfter(t, root, day); len(l) != 2 {
		t.Fatalf("a file made and still open isn't in the listing: %d entries", len(l))
	}
}

// statsAfter is statsOf dir after a Watch of root.
func statsAfter(t *testing.T, root, dir string) (Listing, bool) {
	t.Helper()
	Watch(root)
	return statsOf(t, dir)
}

func appendTo(t *testing.T, path, s string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(s)
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

// projectFolder is a watched root with a Claude Code project in it: a
// session's file, and another session's folder of subagents.
func projectFolder(t *testing.T) (root, subagents, session string) {
	t.Helper()
	root = t.TempDir()
	project := filepath.Join(root, "-work")
	subagents = filepath.Join(project, "sid", "subagents")
	if err := os.MkdirAll(subagents, 0o755); err != nil {
		t.Fatal(err)
	}
	session = filepath.Join(project, "s.jsonl")
	for _, p := range []string{session, filepath.Join(subagents, "agent-a.jsonl")} {
		if err := os.WriteFile(p, []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		aged(t, p)
	}
	settled()
	Watch(root)
	t.Cleanup(Forget)
	return root, subagents, session
}

// A write Watch doesn't wait for, its file removed at once, is still told
// by the system, and vouches for the folders then: without it a Mac busy
// once would list every folder on every read from then on.
func TestWriteNotWaitedForIsHeard(t *testing.T) {
	root, day, _ := dayFolder(t)
	if !quiet(t, root, day) {
		t.Fatal("an unchanged watched folder was read again")
	}
	waits(t, time.Nanosecond)
	for i := range 20 {
		Watch(root)
		n := probes()
		heardOf := func() bool { watched.Lock(); defer watched.Unlock(); return watched.vouched >= n }
		for end := time.Now().Add(30 * time.Second); !heardOf(); time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("round %d: no word of the write in 30 s", i)
			}
		}
	}
}
