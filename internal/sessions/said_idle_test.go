package sessions

import (
	"context"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// saidIdleIndex is a test's index of one session, with how many times its
// sessions were listed.
func saidIdleIndex(t *testing.T) (*saidIndex, *atomic.Int64) {
	t.Helper()
	ss := saidFile(t, t.TempDir(), "claude", "c1", time.Now(), claudeAsked, claudeSaid)
	var lists atomic.Int64
	return saidTestIndex(t, func() []saidSession { lists.Add(1); return []saidSession{ss} }), &lists
}

func (x *saidIndex) held() (db, conn bool, sessions int) {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.db != nil, x.conn != nil, len(x.sessions)
}

func findsSalt(t *testing.T, x *saidIndex) {
	t.Helper()
	f, err := x.search(context.Background(), NeedleOf("salt"), "", 10)
	if err != nil || f.Listing || f.Indexed != 1 || f.Total != 1 || len(f.Hits) != 1 {
		t.Fatalf("salt: %+v %v", f, err)
	}
}

// unread is what idleCheck sees once nothing has searched for x.idle.
func (x *saidIndex) unread() {
	x.mu.Lock()
	x.idle, x.used, x.watched = time.Hour, time.Now().Add(-2*time.Hour), true
	x.mu.Unlock()
	x.idleCheck()
}

// The index's connections and its list of the sessions go once nothing
// searches, and the memory they took; the next search opens and lists again,
// and finds the same.
func TestSaidIndexClosesIdle(t *testing.T) {
	x, lists := saidIdleIndex(t)
	x.idle = time.Millisecond
	given := make(chan bool, 1)
	was := saidGiveBack
	t.Cleanup(func() { saidGiveBack = was })
	saidGiveBack = func() {
		// SQLite takes the WAL away as its last connection closes
		_, err := os.Stat(x.where() + "-wal")
		given <- err != nil
	}
	for i := range int64(2) {
		db, done, err := x.use() // closed by the looks after one that found it read
		if err != nil {
			t.Fatal(err)
		}
		findsSalt(t, x)
		time.Sleep(20 * time.Millisecond)
		if err := db.Ping(); err != nil {
			t.Fatalf("closed while it is read: %v", err)
		}
		done()
		if !<-given { // the test's timeout ends it
			t.Fatal("the memory was given back before the database closed")
		}
		if db, conn, n := x.held(); db || conn || n > 0 {
			t.Fatalf("closed, but db %v, conn %v and %d sessions held", db, conn, n)
		}
		if n := lists.Load(); n != i+1 {
			t.Fatalf("listed %d times after %d searches", n, i+1)
		}
	}
}

// What is read, or was a moment ago, stays open, and is looked at again.
func TestSaidIndexStaysOpenWhileRead(t *testing.T) {
	x, _ := saidIdleIndex(t)
	findsSalt(t, x)
	open := func(when string) {
		t.Helper()
		x.mu.Lock()
		watched := x.watched
		x.mu.Unlock()
		if db, conn, n := x.held(); !db || !conn || n != 1 || !watched {
			t.Fatalf("%s: db %v, conn %v, %d sessions, watched %v", when, db, conn, n, watched)
		}
	}
	db, done, err := x.use()
	if err != nil {
		t.Fatal(err)
	}
	x.unread()
	open("while a search reads it")
	if err := db.Ping(); err != nil {
		t.Fatal(err)
	}
	done()
	x.idleCheck()
	open("just after a search")

	run := make(chan struct{})
	x.mu.Lock()
	x.running = run
	x.mu.Unlock()
	x.unread()
	open("while a refresh writes it")
	x.mu.Lock()
	x.running = nil
	x.mu.Unlock()
	close(run)
	x.unread()
	if db, _, _ := x.held(); db {
		t.Fatal("still open with nothing reading it")
	}
}

// Opened again, a search waits for the sessions as long as listing them
// takes: it would find nothing without them, where it found them before.
func TestSearchSaidWaitsForTheListAfterIdle(t *testing.T) {
	ss := saidFile(t, t.TempDir(), "claude", "c1", time.Now(), claudeAsked, claudeSaid)
	var held atomic.Pointer[chan struct{}]
	asked := make(chan struct{}, 9)
	x := saidTestIndex(t, func() []saidSession {
		if hold := held.Load(); hold != nil {
			asked <- struct{}{}
			<-*hold
		}
		return []saidSession{ss}
	})
	findsSalt(t, x)
	x.unread()
	hold := make(chan struct{})
	held.Store(&hold)
	var once sync.Once
	letGo := func() { once.Do(func() { close(hold) }) }
	t.Cleanup(letGo) // before the index's own, which waits for the listing

	ctx, stop := context.WithCancel(context.Background())
	gone := make(chan error, 1)
	go func() {
		_, err := x.search(ctx, NeedleOf("salt"), "", 10)
		gone <- err
	}()
	<-asked
	stop()
	if err := <-gone; err == nil {
		t.Fatal("a search given up while the sessions are listed answered")
	}
	time.AfterFunc(saidWait+200*time.Millisecond, letGo)
	findsSalt(t, x)
}

// ForgetSaid forgets that there was a list to wait for: the next one is the
// first, and is told of as such.
func TestForgetSaidAfterIdle(t *testing.T) {
	x, _ := saidIdleIndex(t)
	was := saidIdx
	t.Cleanup(func() { saidIdx = was })
	saidIdx = x
	findsSalt(t, x)
	x.unread()
	x.mu.Lock()
	again := x.relist
	x.mu.Unlock()
	if again == nil {
		t.Fatal("nothing to wait for after idle")
	}
	ForgetSaid()
	<-again // whoever waits goes on
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.relist != nil || x.listed {
		t.Fatalf("after ForgetSaid: waits %v, listed %v", x.relist != nil, x.listed)
	}
}
