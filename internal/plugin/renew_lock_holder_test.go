package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// holderLock writes the renewal lock of the account at key: held by the
// process pid that started at born, for age already.
func holderLock(t *testing.T, key string, pid int, host, born string, age time.Duration) string {
	t.Helper()
	b, err := json.Marshal(renewLockBody{Pid: pid, Host: host, Born: born, At: time.Now().Add(-age).UnixMilli(), N: fmt.Sprint(time.Now().UnixNano())})
	if err != nil {
		t.Fatal(err)
	}
	p := renewLockPath(key)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// lockTimes are a renewal's wait for its lock and its look at one held, for
// the hosts this test starts.
func lockTimes(t *testing.T, wait, tick time.Duration) {
	t.Helper()
	w, k := renewLockWait, renewLockTick
	renewLockWait, renewLockTick = wait, tick
	t.Cleanup(func() { renewLockWait, renewLockTick = w, k })
}

// tellsStart skips a test about telling processes apart where the system
// doesn't say when one started.
func tellsStart(t *testing.T) string {
	t.Helper()
	s := proc.StartStamp(os.Getpid())
	if s == "" {
		t.Skip("no process start told on " + runtime.GOOS)
	}
	return s
}

// A lock held longer than a minute was anyone's: a computer asleep in the
// middle of a renewal, or a vendor slow to answer, had a second magpie
// process send the refresh token the first had sent. While its holder runs
// it is the holder's. The renewal isn't made then, and the request goes on
// with the token there is; nothing says the sign-in is gone.
func TestLockOfARunningHolderIsNotTakenByAge(t *testing.T) {
	sandbox(t)
	born := tellsStart(t)
	lockTimes(t, time.Second, 5*time.Second)
	said := make(chan string, 16)
	OnSignIn(func(_, _, s string) { said <- s })
	t.Cleanup(func() { OnSignIn(nil) })
	v := newRaceVendor(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	key := raceAccount(t, ctx, "r1")
	lock := holderLock(t, key, os.Getpid(), renewHost(), born, 10*time.Minute)
	held := readFile(lock)

	for range 2 { // the second is inside the pause after the first
		if err := raceSend(ctx, key); err != nil {
			t.Fatal(err)
		}
	}
	Told()
	exchanges, auths := v.seen()
	if len(exchanges) != 0 {
		t.Fatalf("spent %v while the lock's holder runs", exchanges)
	}
	if len(auths) != 2 || auths[0] != "Bearer a-old" || auths[1] != "Bearer a-old" {
		t.Fatalf("requests went with %v, want the token there is", auths)
	}
	select {
	case s := <-said:
		t.Fatalf("said %q of a sign-in another process is renewing", s)
	default:
	}
	if readFile(lock) != held {
		t.Fatal("the running holder's lock was taken")
	}
}

// The same for a plugin that renews inside a request, under
// client.auth.lock: it is told that the lock can't be had, and spends
// nothing.
func TestInBandRenewalGivesUpOnAHeldLock(t *testing.T) {
	sandbox(t)
	born := tellsStart(t)
	lockTimes(t, time.Second, 5*time.Second)
	v := newFamilyVendor(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	key := inbandAccount(t, ctx)
	lock := holderLock(t, key, os.Getpid(), renewHost(), born, 10*time.Minute)
	err := inbandSend(ctx, key)
	if err == nil || !strings.Contains(err.Error(), "being renewed by another process") {
		t.Fatalf("the plugin was told %v", err)
	}
	if ex, _, _ := v.state(); len(ex) != 0 {
		t.Fatalf("spent %v while the lock's holder runs", ex)
	}
	os.Remove(lock)
	if err := inbandSend(ctx, key); err != nil {
		t.Fatal(err)
	}
	if ex, auths, _ := v.state(); len(ex) != 1 || auths[len(auths)-1] != "Bearer a-r2" {
		t.Fatalf("once let go: exchanges %v, requests %v", ex, auths)
	}
}

// takenOver sends on the account whose lock is held and wants the renewal
// made within d.
func takenOver(t *testing.T, ctx context.Context, v *raceVendor, key string, d time.Duration) {
	t.Helper()
	start := time.Now()
	if err := raceSend(ctx, key); err != nil {
		t.Fatal(err)
	}
	took := time.Since(start)
	if exchanges, auths := v.seen(); len(exchanges) != 1 || auths[len(auths)-1] != "Bearer a-r2" {
		t.Fatalf("exchanges %v, requests %v after %v: the lock wasn't taken", exchanges, auths, took)
	}
	if took > d {
		t.Fatalf("the lock was taken after %v, want within %v", took, d)
	}
	for _, p := range []string{renewLockPath(key), renewLockPath(key) + ".take"} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s is left: %v", filepath.Base(p), err)
		}
	}
}

// A pid is given out again: the process that has it now is not the one
// that took the lock, which is gone.
func TestLockOfAReusedPidIsTakenAtOnce(t *testing.T) {
	sandbox(t)
	tellsStart(t)
	v := newRaceVendor(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	key := raceAccount(t, ctx, "r1")
	holderLock(t, key, os.Getpid(), renewHost(), "another start", 0)
	takenOver(t, ctx, v, key, 12*time.Second)
}

// A lock taken on another computer, or in a container with the folder, is
// judged by its age as before: its pid can't be asked after here.
func TestLockFromElsewhereIsJudgedByAge(t *testing.T) {
	sandbox(t)
	lockTimes(t, time.Second, 5*time.Second)
	v := newRaceVendor(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	key := raceAccount(t, ctx, "r1")
	// the pid runs here, and is no more its holder's than a dead one
	holderLock(t, key, os.Getpid(), "elsewhere pid:[1]", "1", 30*time.Second)
	if err := raceSend(ctx, key); err != nil {
		t.Fatal(err)
	}
	if exchanges, _ := v.seen(); len(exchanges) != 0 {
		t.Fatalf("spent %v under another computer's lock half a minute old", exchanges)
	}
	key2, err := Import(ctx, "raceco", map[string]any{"type": "oauth", "refresh": "r1", "access": "a-old", "expires": time.Now().Add(time.Minute).UnixMilli(), "accountId": "second@race"})
	if err != nil {
		t.Fatal(err)
	}
	holderLock(t, key2, os.Getpid(), "elsewhere pid:[1]", "1", 61*time.Second)
	takenOver(t, ctx, v, key2, 12*time.Second)
}

// Nothing waits for ever: a lock unchanged through LOCK_HUNG looks (10
// minutes the computer was awake) is taken from a holder that hangs, and one
// that can't be judged and is dated ahead (a clock that was) through
// LOCK_UNSURE.
func TestLockOfAHungHolderIsTakenInTheEnd(t *testing.T) {
	sandbox(t)
	born := tellsStart(t)
	lockTimes(t, time.Minute, 20*time.Millisecond)
	v := newRaceVendor(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	key := raceAccount(t, ctx, "r1")
	holderLock(t, key, os.Getpid(), renewHost(), born, 0)
	start := time.Now()
	takenOver(t, ctx, v, key, 14*time.Second)
	if d := time.Since(start); d < 120*20*time.Millisecond {
		t.Fatalf("a running holder's lock was taken after %v", d)
	}
}

func TestLockDatedAheadIsTakenInTheEnd(t *testing.T) {
	sandbox(t)
	lockTimes(t, time.Minute, 20*time.Millisecond)
	v := newRaceVendor(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	key := raceAccount(t, ctx, "r1")
	holderLock(t, key, os.Getpid(), "elsewhere pid:[1]", "1", -25*time.Hour)
	takenOver(t, ctx, v, key, 14*time.Second)
}

// A move writes its lock again while it is at it: such a holder isn't hung,
// however long it takes.
func TestLockKeptFreshIsNotTaken(t *testing.T) {
	sandbox(t)
	born := tellsStart(t)
	lockTimes(t, 6*time.Second, 40*time.Millisecond) // hung after 4.8s
	v := newRaceVendor(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	key := raceAccount(t, ctx, "r1")
	holderLock(t, key, os.Getpid(), renewHost(), born, 0)
	sent := make(chan error, 1)
	go func() { sent <- raceSend(ctx, key) }()
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case err := <-sent:
			if err != nil {
				t.Fatal(err)
			}
			if exchanges, _ := v.seen(); len(exchanges) != 0 {
				t.Fatalf("spent %v under a lock kept fresh", exchanges)
			}
			return
		case <-tick.C:
			holderLock(t, key, os.Getpid(), renewHost(), born, 0)
		}
	}
}

// Two that find one lock left behind don't both remove it, the second the
// lock the first has just made its own: a take-over is one process's at a
// time (the .take file, the host's and a move's alike), and one left by a
// process that died at it is swept.
func TestOneTakeOverAtATime(t *testing.T) {
	sandbox(t)
	v := newRaceVendor(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	key := raceAccount(t, ctx, "r1")
	dead := exec.Command(os.Args[0], "-test.run=^$")
	dead.Run()
	lock := holderLock(t, key, dead.Process.Pid, renewHost(), "", 0)
	held := readFile(lock)
	guard := lock + ".take"
	if err := os.WriteFile(guard, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	l := &renewLock{path: lock}
	if l.takeOver([]byte(held)) || readFile(lock) != held {
		t.Fatal("a move took a lock another process is taking over")
	}
	sent := make(chan error, 1)
	go func() { sent <- raceSend(ctx, key) }()
	time.Sleep(1500 * time.Millisecond)
	if exchanges, _ := v.seen(); len(exchanges) != 0 || readFile(lock) != held {
		t.Fatalf("the host took a lock another process is taking over: %v", exchanges)
	}
	old := time.Now().Add(-11 * time.Second)
	if err := os.Chtimes(guard, old, old); err != nil {
		t.Fatal(err)
	}
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
	if exchanges, _ := v.seen(); len(exchanges) != 1 {
		t.Fatalf("exchanges %v once the take-over left behind was old", exchanges)
	}
}

// The lock a host makes names the host's own process and when it started,
// as every other magpie process here reads it.
func TestRenewLockNamesItsProcess(t *testing.T) {
	sandbox(t)
	tellsStart(t)
	v := newRaceVendor(t)
	v.hold = make(chan struct{})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	key := raceAccount(t, ctx, "r1")
	h, err := get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sent := make(chan error, 1)
	go func() { sent <- raceSend(ctx, key) }()
	<-v.arrived
	var b renewLockBody
	err = json.Unmarshal([]byte(readFile(renewLockPath(key))), &b)
	close(v.hold)
	if err != nil {
		t.Fatal(err)
	}
	pid := h.cmd.Process.Pid
	if b.Pid != pid || b.Host != renewHost() || b.Born == "" || b.Born != proc.StartStamp(pid) {
		t.Fatalf("the lock names %+v, want pid %d started %q on %q", b, pid, proc.StartStamp(pid), renewHost())
	}
	if err := <-sent; err != nil {
		t.Fatal(err)
	}
}

// A move judges a lock as the host does: a running holder's is waited for
// however old it is, a reused pid's is taken at once.
func TestMoveJudgesALockByItsProcess(t *testing.T) {
	sandbox(t)
	born := tellsStart(t)
	v := newMovedVendor(t)
	_ = v
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	k := movedAccount(t, ctx)

	lock := holderLock(t, k, os.Getpid(), renewHost(), born, 10*time.Minute)
	started := make(chan *Move, 1)
	go func() {
		m, err := StartMove([]string{k})
		if err != nil {
			t.Error(err)
		}
		started <- m
	}()
	select {
	case <-started:
		t.Fatal("a move took a running holder's lock")
	case <-time.After(time.Second):
	}
	os.Remove(lock)
	(<-started).Finish(false)

	holderLock(t, k, os.Getpid(), renewHost(), "another start", 0)
	took := time.Now()
	m, err := StartMove([]string{k})
	if err != nil {
		t.Fatal(err)
	}
	m.Finish(false)
	if d := time.Since(took); d > 10*time.Second {
		t.Fatalf("a reused pid's lock held the move %v", d)
	}
}
