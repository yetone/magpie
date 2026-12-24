package sessions

import (
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// wslOpenCode is wslDistro with OpenCode's database at its place there, made
// by mk (ocMakeV2, ocMakeDB), copied again as soon as it changes.
func wslOpenCode(t *testing.T, mk func(*testing.T, string) *sql.DB) (db *sql.DB, path string, running *bool) {
	t.Helper()
	home, running := wslDistro(t)
	path = filepath.Join(home, ".local", "share", "opencode", "opencode.db")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	db = mk(t, path)
	was := wslOCEvery
	wslOCEvery = func(int64) time.Duration { return 0 }
	t.Cleanup(func() { wslOCEvery = was })
	return db, path, running
}

// wslAgain lists the distros again and waits for it, as wslRelist passing
// has it, keeping what was read of their databases.
func wslAgain(t *testing.T) {
	t.Helper()
	wslSettle()
	wslSess.Lock()
	wslSess.at = time.Time{}
	wslSess.Unlock()
	wslLook()
	wslSettle()
}

func ocListed(ss []Session) []Session {
	return slices.DeleteFunc(slices.Clone(ss), func(s Session) bool { return s.Agent != "opencode" })
}

// OpenCode run in a WSL distro (uk.jent on Discord): its sessions are
// listed with the distro and resumed there, and its own replies count on
// Usage, those through magpie's gateway left to the gateway's log; from
// OpenCode 2's tables, the ones before, and the files before those.
func TestWSLOpenCode(t *testing.T) {
	inZone(t, 0)
	for name, mk := range map[string]func(*testing.T, string) *sql.DB{
		"v2": ocMakeV2, "v1": ocMakeDB,
		"files": func(t *testing.T, path string) *sql.DB {
			copyTree(t, "testdata/opencode/storage", filepath.Join(filepath.Dir(path), "storage"))
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, path, _ := wslOpenCode(t, mk)
			ss := ocListed(List(0))
			oc := find(t, ss, "opencode", ocMain)
			if oc.WSL != "Ubuntu" || oc.Title != "Flaky test hunt" || oc.Cwd != "/work/oc" || !strings.HasPrefix(oc.Path, filepath.Dir(path)) {
				t.Fatalf("OpenCode's session: %+v", oc)
			}
			if want := `wsl.exe -d 'Ubuntu' --cd '/work/oc' -e sh -lc 'exec ${SHELL:-sh} -lic ''opencode --session ` + ocMain + `'''`; oc.Resume != want {
				t.Fatalf("resume\n got %s\nwant %s", oc.Resume, want)
			}
			// the subagent's is in the session it ran under, not one of its own
			for _, s := range ss {
				if s.ID == ocChild {
					t.Fatalf("the subagent listed as a session: %+v", s)
				}
			}
			if o := model(oc, "claude-opus-5-5"); o.Tokens != (Tokens{40, 60, 700, 300, 0}) {
				t.Fatalf("the subagent's tokens: %+v", o)
			}
			checkOCCalls(t, ocCalls(t))

			tr, err := TranscriptOf(oc)
			if err != nil || len(tr.Parts) == 0 || tr.Parts[0].Role != "user" {
				t.Fatalf("transcript %+v, %v", tr, err)
			}
			if last := tr.Parts[len(tr.Parts)-1]; name == "v2" && last.Text != "It races the clock." {
				t.Fatalf("the transcript ends with %+v", last)
			}
			// this computer's opencode would delete one of this computer's
			if ok, _ := rowDeletable("opencode", oc, nil); ok {
				t.Fatal("a session in WSL offered for deleting")
			}
		})
	}
}

// A subagent's session is read by the agent it ran as, which the listing
// keeps: nothing opens the database for it.
func TestWSLOpenCodeSubagentKind(t *testing.T) {
	db, _, _ := wslOpenCode(t, ocMakeV2)
	if _, err := db.Exec("UPDATE session_v2 SET agent = 'explore', title = 'Port the physics' WHERE id = ?", ocChild); err != nil {
		t.Fatal(err)
	}
	oc := find(t, List(0), "opencode", ocMain)
	if len(oc.Subagents) != 1 || oc.Subagents[0].Kind != "explore" || oc.Subagents[0].Title != "Port the physics" {
		t.Fatalf("subagents %+v", oc.Subagents)
	}
	wslSettle()
	for _, f := range wslFiles("opencode") {
		w, ok := f.m().oc.(wslOCStore)
		if !ok {
			t.Fatalf("%s read as %T", f.path, f.m().oc)
		}
		if w.sid != ocChild {
			continue
		}
		if w.kind != "explore" || f.m().parent != ocMain || w.calls == 0 {
			t.Fatalf("the subagent's: %+v under %s", w, f.m().parent)
		}
		return
	}
	t.Fatal("the subagent's session isn't listed")
}

// A distro that stopped keeps its sessions and calls as they were, and its
// database isn't opened: a look at it would start the distro.
func TestWSLOpenCodeStopped(t *testing.T) {
	db, path, running := wslOpenCode(t, ocMakeV2)
	find(t, List(0), "opencode", ocMain)
	checkOCCalls(t, ocCalls(t))
	wslSettle()
	db.Close()
	*running = false
	if err := os.RemoveAll(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	wslAgain(t)
	if oc := find(t, List(0), "opencode", ocMain); oc.Title != "Flaky test hunt" {
		t.Fatalf("after it stopped: %+v", oc)
	}
	checkOCCalls(t, ocCalls(t))
}

// One copy serves a whole reading, and a database that changed again is
// copied no sooner than wslOCEvery has it; then what changed is read.
func TestWSLOpenCodeCopies(t *testing.T) {
	db, path, _ := wslOpenCode(t, ocMakeV2)
	wait := time.Hour
	wslOCEvery = func(int64) time.Duration { return wait }
	add := func(id string, out int) {
		t.Helper()
		data := `{"agent":"build","model":{"id":"gpt-6-astra","providerID":"openai"},"content":[{"type":"text","text":"ok"}],"cost":0,"tokens":{"input":1,"output":2,"reasoning":0,"cache":{"read":0,"write":0}},"time":{"created":1790417100000,"completed":1790417110000}}`
		if _, err := db.Exec("INSERT INTO session_message VALUES (?, ?, 'assistant', 90, 1790417100000, 1790417110000, ?)", id, ocMain, data); err != nil {
			t.Fatal(err)
		}
	}
	handle := func() *wslOCHandle {
		d := wslOCOf(path)
		d.Lock()
		defer d.Unlock()
		return d.h
	}
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		t.Fatal(err)
	}
	add("msg_0100", 2)
	if fi, err := os.Stat(path + "-wal"); err != nil || fi.Size() == 0 {
		t.Fatalf("nothing waits in the -wal: %v", err)
	}
	if n := len(ocCalls(t)); n != 3 {
		t.Fatalf("%d calls, want 3", n)
	}
	first := handle()
	if first == nil || first.inPlace {
		t.Fatalf("a database with a -wal read in place: %+v", first)
	}
	List(0)
	add("msg_0101", 2)
	wslAgain(t)
	if n := len(ocCalls(t)); n != 3 || handle() != first {
		t.Fatalf("copied again within the wait: %d calls", n)
	}
	d := wslOCOf(path)
	d.Lock()
	d.next = time.Time{}
	d.Unlock()
	wslAgain(t)
	if n := len(ocCalls(t)); n != 4 || handle() == first {
		t.Fatalf("%d calls after the wait, want 4", n)
	}
}

// A copy is closed once nothing has read it for a while, and its files go.
func TestWSLOpenCodeCopyCloses(t *testing.T) {
	db, path, _ := wslOpenCode(t, ocMakeV2)
	if _, err := db.Exec("PRAGMA journal_mode=WAL; UPDATE session_v2 SET title = 'Kept' WHERE id = '" + ocMain + "'"); err != nil {
		t.Fatal(err)
	}
	was := wslOCIdle
	wslOCIdle = time.Millisecond
	t.Cleanup(func() { wslOCIdle = was })
	if oc := find(t, List(0), "opencode", ocMain); oc.Title != "Kept" {
		t.Fatalf("what waits in the -wal isn't read: %q", oc.Title)
	}
	wslSettle()
	d := wslOCOf(path)
	for end := time.Now().Add(time.Minute); ; time.Sleep(time.Millisecond) {
		d.Lock()
		open := d.h != nil
		d.Unlock()
		if !open {
			return
		}
		if time.Now().After(end) {
			t.Fatal("the copy stays open")
		}
	}
}

// A database that can't be read now keeps the sessions it had, and is read
// once it can be.
func TestWSLOpenCodeUnreadable(t *testing.T) {
	db, path, _ := wslOpenCode(t, ocMakeV2)
	find(t, List(0), "opencode", ocMain)
	wslSettle()
	db.Close()
	good, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, reset := range []bool{false, true} { // true: magpie started again
		if err := os.WriteFile(path, []byte("not a database, for a moment"), 0o644); err != nil {
			t.Fatal(err)
		}
		if reset {
			wslReset()
		}
		wslAgain(t)
		find(t, List(0), "opencode", ocMain)
		if err := os.WriteFile(path, good, 0o644); err != nil {
			t.Fatal(err)
		}
		wslAgain(t)
		find(t, List(0), "opencode", ocMain)
		checkOCCalls(t, ocCalls(t))
	}
}

// OpenCode found in a WSL distro alone has its switch among the agents
// whose sessions magpie may read, and before it is on nothing of it is.
func TestWSLOpenCodeFound(t *testing.T) {
	_, path, _ := wslOpenCode(t, ocMakeV2)
	if err := SetReads(nil, map[string]bool{"opencode": false}); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(Found(), "opencode") {
		t.Fatalf("OpenCode in WSL not found: %v", Found())
	}
	wslSettle()
	if ss := ocListed(List(0)); len(ss) > 0 {
		t.Fatalf("read without a yes: %+v", ss)
	}
	wslOCs.Lock()
	seen := wslOCs.m[path] != nil
	wslOCs.Unlock()
	if seen {
		t.Fatal("its database was opened without a yes")
	}
	if err := SetReads(nil, map[string]bool{"opencode": true}); err != nil {
		t.Fatal(err)
	}
	wslAgain(t) // the switch lists the distros again, behind
	find(t, List(0), "opencode", ocMain)
}
