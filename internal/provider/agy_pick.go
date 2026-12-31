package provider

// A switch of agy's account the user picked (Only switch agy's sign-in
// on) that something running holds back: agy or the Antigravity app in
// the middle of a turn, or running on agy's sign-in, which it would
// write back over the switch (agyQuitFirst). Refused, the user had to
// quit what runs and pick again, every time (jimlee0824v2 on X: "every
// time I switch it pops up; can it close by itself and switch?"). Two
// things are done for them instead, and neither cuts a turn short:
//
//   - the Antigravity app running alone, idle for agyQuietBeforeQuit (no
//     conversation written to), is quit as ⌘Q does, agy is switched,
//     and the app is opened again on the new account (AgyAppQuit, set by
//     the agent package, as the Agents row's Restart does). An app still
//     open after the quit (it may be asking something in its window) is
//     left open;
//   - anything else (a turn under way, agy itself, the agy-cli plugin's
//     agy, an app that didn't quit) keeps the pick, and
//     KeepAgyOnAnAccountWithRoom makes it once that has finished,
//     looking every agyWaitEvery; the Antigravity app is then quit and
//     opened again as above. A magpie that doesn't serve the gateway
//     (another one does, or it is paused) has no such loop, and looks
//     for the pick itself (keepAgyPickMade). A newer pick replaces it, and one that
//     can't be made any more (signed out, Only switch off) is dropped.
//
// agy's ACP servers that an editor keeps running (Orca's), idle, are
// ended for the pick and started again by the editor (agy_acp.go).
// magpie's own switches (agy_auto.go) end those too, and otherwise only
// wait: magpie quits the app only for a switch the user asked for. The
// command line refuses as before (SwitchLogin): nothing of its process
// stays to make it later.

import (
	"context"
	"errors"
	"log"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// AgyAppQuit, set by the agent package, quits the Antigravity app as ⌘Q
// does (on Windows its windows are asked to close; one gone to the tray
// is ended) and answers how to open it again; an error when it isn't
// running here or stays open.
var AgyAppQuit func(ctx context.Context) (reopen func(context.Context) error, err error)

// agyQuietBeforeQuit is how long no conversation may have been written to
// before magpie quits the Antigravity app for a switch: longer than
// agyBusyWindow, as a model thinking between two steps writes nothing.
var agyQuietBeforeQuit = 2 * time.Minute

// agyWake has KeepAgyOnAnAccountWithRoom look at once, for a pick just
// held back.
var agyWake = make(chan struct{}, 1)

// agyLoopOn counts the KeepAgyOnAnAccountWithRoom loops running here:
// the magpie serving the gateway runs one.
var agyLoopOn atomic.Int32

// agyPickLoop is the look for a held pick in a magpie with no
// KeepAgyOnAnAccountWithRoom (keepAgyPickMade): stop ends it, done is
// closed once it has.
var agyPickLoop struct {
	sync.Mutex
	stop, done chan struct{}
}

// agyRetry has one look at a held pick at a time.
var agyRetry sync.Mutex

// AgyPick is what became of the user's pick of agy's account when
// something running held it back: made around the Antigravity app
// (Restarted; Reopened false when it didn't open again), or Waiting to be
// made once what runs (App, PIDs, Plugin, Turn, StillOpen) has finished;
// Quits says magpie quits and reopens the app for it then.
type AgyPick struct {
	To        string `json:"to"`
	Restarted bool   `json:"restarted,omitempty"`
	Reopened  bool   `json:"reopened,omitempty"`
	Waiting   bool   `json:"waiting,omitempty"`
	App       bool   `json:"app,omitempty"`
	PIDs      []int  `json:"pids,omitempty"`
	Plugin    []int  `json:"plugin,omitempty"`
	Turn      bool   `json:"turn,omitempty"`
	StillOpen bool   `json:"stillOpen,omitempty"`
	Quits     bool   `json:"quits,omitempty"`
}

// SwitchLoginHow is SwitchLogin for the GUI: a pick of agy's account
// held back by what runs is made around the Antigravity app or kept for
// later (agy_pick.go), and pick says which; nil for a switch made as
// asked.
func SwitchLoginHow(agent, user string) (pick *AgyPick, err error) {
	held := SwitchLogin(agent, user)
	pick, err = agyPickHeld(agent, user, held)
	// made around the app, or once agy's idle ACP servers had ended
	if err == nil && (pick != nil && pick.Restarted || pick == nil && held != nil) {
		servedMoved()
	}
	return pick, err
}

// agyBusy says err is a switch of agy's sign-in held back by what runs
// (*AgyRunning) or a turn under way (*AgyTurnError).
func agyBusy(err error) (run *AgyRunning, turn bool, ok bool) {
	var t *AgyTurnError
	switch {
	case errors.As(err, &run):
		return run, false, true
	case errors.As(err, &t):
		return nil, true, true
	}
	return nil, false, false
}

// agyPickHeld is what is done with the user's pick of agy's account
// that err held back, err itself for any other; nil and nil once made
// after agy's idle ACP servers were ended (agyEndIdleAcp).
func agyPickHeld(agent, user string, err error) (*AgyPick, error) {
	run, turn, busy := agyBusy(err)
	if !busy {
		return nil, err
	}
	if run != nil {
		c, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		ended := agyEndIdleAcp(c, *run, user)
		cancel()
		if ended {
			err = switchLoginBy(agent, user, false)
			if run, turn, busy = agyBusy(err); !busy {
				return nil, err
			}
		}
	}
	if run != nil && run.App && len(run.PIDs) == 0 && len(run.Plugin) == 0 && AgyAppQuit != nil {
		pick, err, done := switchAroundAgyApp(agent, user)
		if done {
			return pick, err
		}
		if pick != nil { // asked to quit, and still open
			return agyHold(agent, user, *run, false, true), nil
		}
		// written to within agyQuietBeforeQuit: a turn, for the app
		turn = agyTurnWithin(agyQuietBeforeQuit) != ""
	}
	var r AgyRunning
	if run != nil {
		r = *run
	} else {
		c, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		r, _ = agyRunningNow(c) // what else to wait for, for the line only
		cancel()
	}
	return agyHold(agent, user, r, turn, false), nil
}

// switchAroundAgyApp quits the idle Antigravity app, switches agy to
// user and opens the app again. done is false when it wasn't done: the
// app wasn't idle long enough, or there is no way to quit it here (pick
// nil), or it stayed open (pick not nil), or something else came to run
// on agy's sign-in meanwhile; the pick is then held.
func switchAroundAgyApp(agent, user string) (pick *AgyPick, err error, done bool) {
	if agyTurnWithin(agyQuietBeforeQuit) != "" {
		return nil, nil, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	reopen, err := AgyAppQuit(ctx)
	if err != nil {
		log.Printf("agy: the Antigravity app didn't quit for the switch to %s: %v", user, err)
		return &AgyPick{StillOpen: true}, nil, false
	}
	err = switchLoginBy(agent, user, false)
	rerr := reopen(ctx)
	if rerr != nil {
		log.Printf("agy: opening the Antigravity app again: %v", rerr)
	}
	if _, _, busy := agyBusy(err); busy {
		return nil, nil, false
	}
	if err != nil {
		return nil, err, true
	}
	log.Printf("agy: quit the idle Antigravity app, signed agy in to %s and opened the app again", user)
	return &AgyPick{To: user, Restarted: true, Reopened: rerr == nil}, nil, true
}

// agyHold keeps the user's pick of user for later, held back by r or a
// turn under way.
func agyHold(agent, user string, r AgyRunning, turn, stillOpen bool) *AgyPick {
	from := ""
	for _, l := range Logins(agent) {
		if l.Active {
			from = l.User
		}
	}
	what := slices.Clone(r.names())
	if turn {
		what = append([]string{"the turn under way"}, what...)
	}
	agyPending.Lock()
	if !agyPending.picked || !strings.EqualFold(agyPending.to, user) {
		log.Printf("agy: the switch to %s waits for %s; magpie makes it then", user, strings.Join(what, ", "))
	}
	agyPending.agent, agyPending.from, agyPending.to = agent, from, user
	agyPending.picked, agyPending.said, agyPending.running, agyPending.turn = true, true, r, turn
	agyPending.Unlock()
	select {
	case agyWake <- struct{}{}:
	default:
	}
	keepAgyPickMade()
	return &AgyPick{To: user, Waiting: true, App: r.App, PIDs: slices.Clone(r.PIDs), Plugin: slices.Clone(r.Plugin), Turn: turn, StillOpen: stillOpen, Quits: AgyAppQuit != nil}
}

// agyPickWaiting says a pick of the user's is held.
func agyPickWaiting() bool {
	agyPending.Lock()
	defer agyPending.Unlock()
	return agyPending.picked
}

// agyPickDone forgets a held pick: made, replaced by a switch made, or
// one that can't be made any more.
func agyPickDone() {
	agyPending.Lock()
	if agyPending.picked {
		agyPending.agent, agyPending.from, agyPending.to, agyPending.picked = "", "", "", false
		agyPending.said, agyPending.running, agyPending.turn = false, AgyRunning{}, false
	}
	agyPending.Unlock()
}

// keepAgyPickMade looks for the held pick every agyWaitEvery, and at
// once, in a magpie that runs no KeepAgyOnAnAccountWithRoom, until it is
// made or dropped, or such a loop starts and takes it over.
func keepAgyPickMade() {
	if agyLoopOn.Load() > 0 {
		return
	}
	agyPickLoop.Lock()
	defer agyPickLoop.Unlock()
	if agyPickLoop.stop != nil {
		return
	}
	stop, done := make(chan struct{}), make(chan struct{})
	agyPickLoop.stop, agyPickLoop.done = stop, done
	go func() {
		defer close(done)
		defer func() {
			agyPickLoop.Lock()
			if agyPickLoop.stop == stop {
				agyPickLoop.stop, agyPickLoop.done = nil, nil
			}
			agyPickLoop.Unlock()
		}()
		t := time.NewTimer(agyWaitEvery)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
			case <-agyWake:
			}
			if agyLoopOn.Load() > 0 { // the loop takes it over
				select {
				case agyWake <- struct{}{}:
				default:
				}
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			go func() {
				select {
				case <-stop:
					cancel()
				case <-ctx.Done():
				}
			}()
			retryAgyPick(ctx)
			cancel()
			if !agyPickWaiting() {
				return
			}
			t.Reset(agyWaitEvery)
		}
	}()
}

// stopAgyPickLoop ends keepAgyPickMade's look and waits for it.
func stopAgyPickLoop() {
	agyPickLoop.Lock()
	stop, done := agyPickLoop.stop, agyPickLoop.done
	agyPickLoop.stop, agyPickLoop.done = nil, nil
	agyPickLoop.Unlock()
	if stop != nil {
		close(stop)
		<-done
	}
}

// retryAgyPick makes the held pick once nothing holds it back. The
// processes and conversations are looked at first, so the keyring isn't
// read every agyWaitEvery while agy runs.
func retryAgyPick(ctx context.Context) {
	agyRetry.Lock()
	defer agyRetry.Unlock()
	agyPending.Lock()
	agent, to, picked := agyPending.agent, agyPending.to, agyPending.picked
	agyPending.Unlock()
	if !picked {
		return
	}
	// an unread config drops nothing
	id := agyCLIID
	if pp, ok := PluginOf(agent); ok {
		id = pp.ID
	}
	if p, err := Find(id); err == nil && !p.SwitchOnly {
		log.Printf("agy: the switch to %s is dropped: Only switch agy's sign-in is off", to)
		agyPickDone()
		return
	}
	r, err := agyRunningNow(ctx)
	if err != nil {
		return // unknown: the next look
	}
	quiet := agyBusyWindow
	if r.App {
		quiet = agyQuietBeforeQuit
	}
	turn := agyTurnWithin(quiet) != "" && (r.App || !agyTurnRefused())
	// agy's idle ACP servers are ended for it (agyPickHeld)
	acp := !turn && agyAcpIdle(r)
	if len(r.PIDs) > 0 && !acp || len(r.Plugin) > 0 || turn || r.App && AgyAppQuit == nil {
		agyPending.Lock()
		if agyPending.picked && strings.EqualFold(agyPending.to, to) {
			agyPending.running, agyPending.turn = r, turn
		}
		agyPending.Unlock()
		return
	}
	err = switchLoginBy(agent, to, false)
	if err == nil {
		agyPickDone()
		log.Printf("agy: signed in to %s, as picked, now that nothing runs on its sign-in", to)
		servedMoved()
		return
	}
	pick, err := agyPickHeld(agent, to, err)
	switch {
	case err != nil:
		log.Printf("agy: the switch to %s is dropped: %v", to, err)
		agyPickDone()
	case pick == nil: // made once agy's idle ACP servers had ended
		agyPickDone()
		log.Printf("agy: signed in to %s, as picked", to)
		servedMoved()
	case pick.Restarted:
		agyPickDone()
	}
}
