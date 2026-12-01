package provider

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/proc"
)

// agyConversation is the path of a conversation of the Antigravity app's
// in home, its folder made.
func agyConversation(t *testing.T, home, name string) string {
	t.Helper()
	dir := filepath.Join(home, ".gemini", "antigravity", "conversations")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, name)
}

// A conversation agy or the Antigravity app has closed is no turn under
// way, though its .db was just written by the close's checkpoint, nor is
// one magpie has read since (Sessions, Usage), which leaves an empty -wal
// behind: both refused every switch as "in the middle of a turn" with
// agy and the app idle (jimlee0824v2 on X). One open with a step in its
// -wal is a turn.
func TestAgyTurnNotFromClosedOrRead(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	db := agyConversation(t, home, "c1.db")
	u := url.URL{Scheme: "file", Path: sqlitePath(db), RawQuery: "_pragma=journal_mode(WAL)"}
	w, err := sql.Open("sqlite", u.String())
	if err != nil {
		t.Fatal(err)
	}
	w.SetMaxOpenConns(1)
	for _, q := range []string{"CREATE TABLE steps (n INTEGER)", "INSERT INTO steps VALUES (1)", "INSERT INTO steps VALUES (2)"} {
		if _, err := w.Exec(q); err != nil {
			w.Close()
			t.Fatal(err)
		}
	}
	if fi, err := os.Stat(db + "-wal"); err != nil || fi.Size() == 0 {
		w.Close()
		t.Fatalf("the open conversation's -wal = %v, %v: not in WAL mode", fi, err)
	}
	if f := agyTurnUnderWay(); f == "" {
		w.Close()
		t.Fatalf("agyTurnUnderWay with a step in the -wal = %q", f)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(db); err != nil || time.Since(fi.ModTime()) > agyBusyWindow {
		t.Fatalf("the closed .db = %v, %v: the fixture isn't the case", fi, err)
	}
	if f := agyTurnUnderWay(); f != "" {
		t.Fatalf("agyTurnUnderWay right after the conversation closed = %q", f)
	}
	r, err := OpenReadOnly(db)
	if err != nil {
		t.Fatal(err)
	}
	var n int
	err = r.QueryRow("SELECT count(*) FROM steps").Scan(&n)
	r.Close()
	if err != nil || n != 2 {
		t.Fatalf("read %d steps, %v", n, err)
	}
	if fi, err := os.Stat(db + "-wal"); err != nil {
		// this SQLite left none: write the empty one others leave
		t.Logf("a read-only open left no -wal (%v); writing an empty one", err)
		if err := os.WriteFile(db+"-wal", nil, 0o600); err != nil {
			t.Fatal(err)
		}
	} else if fi.Size() != 0 {
		t.Fatalf("a read-only open left a -wal of %d bytes", fi.Size())
	}
	if f := agyTurnUnderWay(); f != "" {
		t.Fatalf("agyTurnUnderWay after magpie read the conversation = %q", f)
	}
	// a step written two minutes ago is a turn for the app's quiet only
	if err := os.WriteFile(db+"-wal", []byte("step"), 0o600); err != nil {
		t.Fatal(err)
	}
	then := time.Now().Add(-90 * time.Second)
	if err := os.Chtimes(db+"-wal", then, then); err != nil {
		t.Fatal(err)
	}
	if f := agyTurnUnderWay(); f != "" {
		t.Fatalf("agyTurnUnderWay with a step 90s ago = %q", f)
	}
	if f := agyTurnWithin(agyQuietBeforeQuit); f == "" {
		t.Fatal("a step 90s ago isn't within agyQuietBeforeQuit")
	}
}

// A pick of agy's account held back by agy running is kept, not refused,
// and made once agy has quit; a later look with agy still running leaves
// it waiting. The command line's SwitchLogin still refuses.
func TestAgyPickWaitsForAgy(t *testing.T) {
	w := agyWorld(t, true)
	agyRunning(t, proc.Kin{PID: 20, PPID: 1, Args: "/u/bin/agy chat"})
	pick, err := SwitchLoginHow(agyCLIID, "b@x.com")
	if err != nil || pick == nil || !pick.Waiting || pick.To != "b@x.com" || !slices.Equal(pick.PIDs, []int{20}) || pick.App || pick.Turn {
		t.Fatalf("SwitchLoginHow with agy running = %+v, %v", pick, err)
	}
	if len(w.kr.writes) != 0 || agyFirst(t) != "a@x.com" {
		t.Fatalf("written %d times, first %q", len(w.kr.writes), agyFirst(t))
	}
	if got := AgyWaiting(); got == nil || !got.Picked || got.From != "a@x.com" || got.To != "b@x.com" || !slices.Equal(got.PIDs, []int{20}) {
		t.Fatalf("AgyWaiting for the pick = %+v", got)
	}
	select {
	case <-agyWake:
	default:
		t.Fatal("the loop wasn't woken for the pick")
	}
	retryAgyPick(context.Background())
	if len(w.kr.writes) != 0 || AgyWaiting() == nil {
		t.Fatalf("with agy still running: %d writes, waiting %+v", len(w.kr.writes), AgyWaiting())
	}
	// spent, Switch automatically doesn't take the user's pick over
	if _, waiting, err := SwitchAgyWhenSpent(context.Background()); err != nil || !waiting {
		t.Fatalf("SwitchAgyWhenSpent beside the pick = %v, %v", waiting, err)
	}
	agyRunning(t)
	retryAgyPick(context.Background())
	if agyFirst(t) != "b@x.com" || AgyWaiting() != nil {
		t.Fatalf("once agy quit: first %q, waiting %+v", agyFirst(t), AgyWaiting())
	}
	agyRunning(t, proc.Kin{PID: 20, PPID: 1, Args: "/u/bin/agy chat"})
	if err := SwitchLogin(agyCLIID, "a@x.com"); err == nil || AgyWaiting() != nil {
		t.Fatalf("SwitchLogin (the command line) with agy running = %v, waiting %+v", err, AgyWaiting())
	}
}

// A turn under way keeps the pick, which is made once it has finished.
func TestAgyPickWaitsForTheTurn(t *testing.T) {
	w := agyWorld(t, true)
	home, _ := os.UserHomeDir()
	wal := agyConversation(t, home, "c1.db-wal")
	if err := os.WriteFile(wal, []byte("step"), 0o600); err != nil {
		t.Fatal(err)
	}
	pick, err := SwitchLoginHow(agyCLIID, "b@x.com")
	if err != nil || pick == nil || !pick.Waiting || !pick.Turn {
		t.Fatalf("SwitchLoginHow in a turn = %+v, %v", pick, err)
	}
	retryAgyPick(context.Background())
	if len(w.kr.writes) != 0 {
		t.Fatal("switched in the middle of the turn")
	}
	if got := AgyWaiting(); got == nil || !got.Turn {
		t.Fatalf("AgyWaiting in the turn = %+v", got)
	}
	then := time.Now().Add(-5 * time.Minute)
	if err := os.Chtimes(wal, then, then); err != nil {
		t.Fatal(err)
	}
	retryAgyPick(context.Background())
	if agyFirst(t) != "b@x.com" || AgyWaiting() != nil {
		t.Fatalf("once the turn finished: first %q, waiting %+v", agyFirst(t), AgyWaiting())
	}
}

// agyAppQuitStub stands in for the agent package's quit of the
// Antigravity app: quitting it leaves nothing running on agy's sign-in.
func agyAppQuitStub(t *testing.T, quitErr error) (quits, reopens *int) {
	t.Helper()
	quits, reopens = new(int), new(int)
	old := AgyAppQuit
	AgyAppQuit = func(context.Context) (func(context.Context) error, error) {
		*quits++
		if quitErr != nil {
			return nil, quitErr
		}
		agyFamily = func(context.Context) ([]proc.Kin, error) { return nil, nil }
		return func(context.Context) error { *reopens++; return nil }, nil
	}
	t.Cleanup(func() { AgyAppQuit = old })
	return quits, reopens
}

// The Antigravity app running alone, idle, is quit, agy switched and the
// app opened again for the user's pick; one written to within
// agyQuietBeforeQuit is never quit, nor one that stays open, and the pick
// waits; with no way to quit it here (Linux), it waits too.
func TestAgyPickAroundTheApp(t *testing.T) {
	app := proc.Kin{PID: 10, PPID: 1, Args: "/Applications/Antigravity.app/Contents/MacOS/Electron"}
	t.Run("idle", func(t *testing.T) {
		agyWorld(t, true)
		agyRunning(t, app)
		quits, reopens := agyAppQuitStub(t, nil)
		pick, err := SwitchLoginHow(agyCLIID, "b@x.com")
		if err != nil || pick == nil || !pick.Restarted || !pick.Reopened || pick.Waiting || *quits != 1 || *reopens != 1 {
			t.Fatalf("SwitchLoginHow = %+v, %v; quit %d, reopened %d", pick, err, *quits, *reopens)
		}
		if agyFirst(t) != "b@x.com" || AgyWaiting() != nil {
			t.Fatalf("first %q, waiting %+v", agyFirst(t), AgyWaiting())
		}
	})
	t.Run("a step 90s ago", func(t *testing.T) {
		w := agyWorld(t, true)
		agyRunning(t, app)
		quits, _ := agyAppQuitStub(t, nil)
		home, _ := os.UserHomeDir()
		wal := agyConversation(t, home, "c1.db-wal")
		if err := os.WriteFile(wal, []byte("step"), 0o600); err != nil {
			t.Fatal(err)
		}
		then := time.Now().Add(-90 * time.Second)
		if err := os.Chtimes(wal, then, then); err != nil {
			t.Fatal(err)
		}
		pick, err := SwitchLoginHow(agyCLIID, "b@x.com")
		if err != nil || pick == nil || !pick.Waiting || !pick.App || !pick.Turn || !pick.Quits || *quits != 0 || len(w.kr.writes) != 0 {
			t.Fatalf("SwitchLoginHow = %+v, %v; quit %d, %d writes", pick, err, *quits, len(w.kr.writes))
		}
		retryAgyPick(context.Background())
		if *quits != 0 || len(w.kr.writes) != 0 {
			t.Fatalf("quit %d, %d writes within the quiet", *quits, len(w.kr.writes))
		}
		then = time.Now().Add(-5 * time.Minute)
		if err := os.Chtimes(wal, then, then); err != nil {
			t.Fatal(err)
		}
		retryAgyPick(context.Background())
		if *quits != 1 || agyFirst(t) != "b@x.com" || AgyWaiting() != nil {
			t.Fatalf("once quiet: quit %d, first %q, waiting %+v", *quits, agyFirst(t), AgyWaiting())
		}
	})
	t.Run("stays open", func(t *testing.T) {
		w := agyWorld(t, true)
		agyRunning(t, app)
		quits, _ := agyAppQuitStub(t, errors.New("the Antigravity app is still open"))
		pick, err := SwitchLoginHow(agyCLIID, "b@x.com")
		if err != nil || pick == nil || !pick.Waiting || !pick.StillOpen || *quits != 1 || len(w.kr.writes) != 0 {
			t.Fatalf("SwitchLoginHow = %+v, %v; quit %d, %d writes", pick, err, *quits, len(w.kr.writes))
		}
	})
	t.Run("no way to quit it", func(t *testing.T) {
		w := agyWorld(t, true)
		agyRunning(t, app)
		old := AgyAppQuit
		AgyAppQuit = nil
		t.Cleanup(func() { AgyAppQuit = old })
		pick, err := SwitchLoginHow(agyCLIID, "b@x.com")
		if err != nil || pick == nil || !pick.Waiting || !pick.App || pick.Quits || len(w.kr.writes) != 0 {
			t.Fatalf("SwitchLoginHow = %+v, %v; %d writes", pick, err, len(w.kr.writes))
		}
		retryAgyPick(context.Background())
		if len(w.kr.writes) != 0 {
			t.Fatal("switched under the running app")
		}
		agyRunning(t)
		retryAgyPick(context.Background())
		if agyFirst(t) != "b@x.com" {
			t.Fatalf("once the app quit: first %q", agyFirst(t))
		}
	})
}

// A magpie that doesn't serve the gateway (another one does, or it is
// paused) runs no KeepAgyOnAnAccountWithRoom: a pick held there is made
// by its own look once agy has quit, and the look then ends.
func TestAgyPickMadeWithNoGatewayLoop(t *testing.T) {
	w := agyWorld(t, true)
	oldEvery, oldF := agyWaitEvery, agyFamily
	agyWaitEvery = 10 * time.Millisecond
	var agy atomic.Bool
	var looks atomic.Int32
	agy.Store(true)
	agyFamily = func(context.Context) ([]proc.Kin, error) {
		looks.Add(1)
		if agy.Load() {
			return []proc.Kin{{PID: 20, PPID: 1, Args: "/u/bin/agy chat"}}, nil
		}
		return nil, nil
	}
	t.Cleanup(func() { agyWaitEvery, agyFamily = oldEvery, oldF })
	agyLoopOn.Add(-1) // no gateway loop here
	t.Cleanup(func() { stopAgyPickLoop(); agyLoopOn.Add(1) })
	pick, err := SwitchLoginHow(agyCLIID, "b@x.com")
	if err != nil || pick == nil || !pick.Waiting {
		t.Fatalf("SwitchLoginHow with agy running = %+v, %v", pick, err)
	}
	until := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("no %s in 20s", what)
			}
		}
	}
	n := looks.Load()
	until("look at the pick", func() bool { return looks.Load() >= n+3 })
	if !agyPickWaiting() {
		t.Fatal("made with agy running")
	}
	agy.Store(false)
	until("switch once agy quit", func() bool { return !agyPickWaiting() })
	until("end of the look", func() bool {
		agyPickLoop.Lock()
		defer agyPickLoop.Unlock()
		return agyPickLoop.stop == nil
	})
	if agyFirst(t) != "b@x.com" || len(w.kr.writes) == 0 {
		t.Fatalf("first %q, %d writes", agyFirst(t), len(w.kr.writes))
	}
}
