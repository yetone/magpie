package sessions

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// Hermes' store is read whole when Hermes has written to it, seconds on one
// of hundreds of MB. Whoever lists sessions reads it before taking mu or
// storeMu, or every other session read waits for it (#11900).
func TestHermesReadBeforeTheLocks(t *testing.T) {
	setup(t)
	root := filepath.Join(t.TempDir(), "hermes")
	t.Setenv("HERMES_HOME", root)
	path := hermesFixture(t, root, "", "busy", true)
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	key := "hermes:" + hermesID(path, "busy")
	List(0)

	var reads int
	var held []string
	hermesReadHook = func() {
		reads++
		if mu.TryLock() {
			mu.Unlock()
		} else {
			held = append(held, "mu")
		}
		if storeMu.TryLock() {
			storeMu.Unlock()
		} else {
			held = append(held, "storeMu")
		}
	}
	t.Cleanup(func() { hermesReadHook = nil })
	none := func(string) string { return "" }
	for i, c := range []struct {
		name string
		call func()
	}{
		{"List", func() { List(0) }},
		{"Titles", func() { Titles([]string{key}) }},
		{"get", func() { get(key) }},
		{"Agents", func() { Agents() }},
		{"ListAgent", func() { ListAgent("hermes") }},
		{"NativeIDs", func() { NativeIDs(map[string]bool{"hermes": true}) }},
		{"Manage", func() { Manage(ManageAsk{Pick: func([]AgentCount) string { return "hermes" }}) }},
		{"DeleteSeen", func() { DeleteSeen("claude", "nobody", nil) }},
		{"EachFolder", func() { EachFolder(time.Time{}, map[string]bool{"hermes": true}, func(_, _, _ string) {}) }},
		{"saidSessions", func() { saidSessions() }},
		{"statsKept", func() { statsKept([]int{7}, time.Now(), false, none, "") }},
		{"statsPicked", func() { statsPicked(7, time.Now(), func(_, _ string) bool { return true }, none) }},
		{"toolsOf", func() { toolsOf("hermes", hermesID(path, "busy")) }},
		{"MoveCodexProvider", func() { MoveCodexProvider("nobody", "magpie") }},
	} {
		if _, err := db.Exec(`INSERT INTO messages (session_id, role, content, tool_calls, timestamp) VALUES ('busy', 'user', ?, '[]', ?)`,
			fmt.Sprint("words ", i), float64(1790000000+i)); err != nil {
			t.Fatal(err)
		}
		reads, held = 0, nil
		c.call()
		if reads != 1 || held != nil {
			t.Errorf("%s: the store was read %d times, with %v held", c.name, reads, held)
		}
	}
}

// While a changed store is being read, a session of another agent is
// listed and read.
func TestHermesReadKeepsNobodyWaiting(t *testing.T) {
	setup(t)
	root := filepath.Join(t.TempDir(), "hermes")
	t.Setenv("HERMES_HOME", root)
	hermesFixture(t, root, "", "busy", true)

	reading, goOn, listed := make(chan struct{}), make(chan struct{}), make(chan int, 1)
	hermesReadHook = func() { close(reading); <-goOn }
	t.Cleanup(func() { hermesReadHook = nil })
	go func() { listed <- len(List(0)) }()
	<-reading
	took := make(chan struct{})
	go func() {
		storeMu.RLock()
		mu.Lock()
		mu.Unlock()
		storeMu.RUnlock()
		close(took)
	}()
	select {
	case <-took:
	case <-time.After(20 * time.Second):
		t.Error("the locks were held for the whole read of Hermes' store")
	}
	close(goOn)
	if n := <-listed; n == 0 {
		t.Error("the listing left Hermes' session out")
	}
}

// An unchanged store isn't read again, a changed one is, and callers that
// came before a read share it though Hermes wrote during it.
func TestHermesReadIsShared(t *testing.T) {
	setup(t)
	root := filepath.Join(t.TempDir(), "hermes")
	t.Setenv("HERMES_HOME", root)
	path := hermesFixture(t, root, "", "busy", true)
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	path = filepath.Join(HermesDirs()[0], "state.db") // links in it resolved
	write := func(sid string) {
		if _, err := db.Exec(`INSERT INTO sessions (id, title, started_at) VALUES (?, NULL, 1790000000)`, sid); err != nil {
			t.Fatal(err)
		}
	}
	listed := func() int { l, _ := hermesHeldOf(path, ""); return len(l.rows) }
	write("one")
	reads := 0
	hermesReadHook = func() { reads++ }
	t.Cleanup(func() { hermesReadHook = nil })
	readHermesAhead()
	readHermesAhead()
	if reads != 1 || listed() != 2 {
		t.Fatalf("an unchanged store was read %d times, %d sessions", reads, listed())
	}
	write("two")
	readHermesAhead()
	if reads != 2 || listed() != 3 {
		t.Fatalf("a changed store was read %d times, %d sessions", reads, listed())
	}
	// written again after the lister looked: with the locks held it takes the
	// store as it was then, however long ago it was read, and the next one
	// reads it
	hermesHeld.Lock()
	l := hermesHeld.stores[path]
	l.stood = l.stood.Add(-time.Hour)
	hermesHeld.stores[path] = l
	hermesHeld.Unlock()
	readHermesAhead()
	write("three")
	if n := len(hermesFiles()); reads != 2 || n != 3 {
		t.Fatalf("with the locks held the store was read %d times, %d sessions", reads, n)
	}
	if n := len(ListAgent("hermes")); reads != 3 || n != 4 {
		t.Fatalf("the next listing read the store %d times, %d sessions", reads, n)
	}
	// two callers came before a read that Hermes wrote during
	came := time.Now()
	hermesReadHook = func() { reads++; write(fmt.Sprint("during ", reads)) }
	write("four")
	readHermesSince(came)
	readHermesSince(came)
	if reads != 4 {
		t.Fatalf("two callers in line read the store %d times", reads-3)
	}
	readHermesAhead()
	if reads != 5 {
		t.Fatal("a caller that came after Hermes wrote took the older read")
	}
}
