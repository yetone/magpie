package gateway

import (
	"crypto/rand"
	"sync"
	"time"
)

// A question of the shell's (a permission, a tier, an install) is answered in
// a window whose look and place are the page's to set: see-through, on top of
// what the question says, or moved so that Allow is under a click meant for
// something else. While a question is up, in any artifact's shell, every
// artifact's own window is held plain (DesktopWindowController.Hold) and
// nothing moves it; a dialog that was open is gone. Only the shell starts and
// ends one: `ask` is a field of its own, as `tier` is, which no call of the
// page's carries.

type desktopAsk struct {
	artID string
	since time.Time
	over  *time.Timer
}

const (
	// desktopAskArm is how long a question has to have been up for its answer
	// to give more access; shell.js's ARM, less what a browser's clock is off
	desktopAskArm = 350 * time.Millisecond
	desktopAsking = "the viewer is being asked something: the window stays as it is until they answer"
)

// desktopAskLasts is how long a question's hold lasts past the last word of
// the shell that put it up, which may be a tab that is gone.
var desktopAskLasts = 2 * time.Minute

var (
	desktopAsksMu sync.Mutex
	desktopAsks   = map[string]*desktopAsk{}
	// desktopHoldMu has one change of the windows be done before the next
	desktopHoldMu sync.Mutex
)

func desktopAsked() bool {
	desktopAsksMu.Lock()
	defer desktopAsksMu.Unlock()
	return len(desktopAsks) > 0
}

// desktopAskOp starts, keeps up or ends a question of artID's shell. The
// windows are held, and no dialog is open, by the time "on" is answered.
func desktopAskOp(op, artID, askID string) map[string]any {
	switch op {
	case "on":
		id := rand.Text()
		desktopAsksMu.Lock()
		desktopAsks[id] = &desktopAsk{artID: artID, over: time.AfterFunc(desktopAskLasts, func() { endDesktopAsk(id) })}
		desktopAsksMu.Unlock()
		closeDesktopDialog()
		holdDesktopWindows()
		desktopAsksMu.Lock()
		if a := desktopAsks[id]; a != nil {
			a.since = time.Now()
		}
		desktopAsksMu.Unlock()
		return desktopOK(id)
	case "keep", "off":
		desktopAsksMu.Lock()
		a := desktopAsks[askID]
		up := a != nil && a.artID == artID && a.over.Reset(desktopAskLasts)
		desktopAsksMu.Unlock()
		if up && op == "off" {
			endDesktopAsk(askID)
		}
		return desktopOK(up)
	default:
		return desktopErr("EINVAL", "ask is on, keep or off")
	}
}

func endDesktopAsk(id string) {
	desktopAsksMu.Lock()
	if a := desktopAsks[id]; a != nil {
		a.over.Stop()
		delete(desktopAsks, id)
	}
	desktopAsksMu.Unlock()
	holdDesktopWindows()
}

// desktopAnswered is whether the viewer had artID's question askID before
// them, long enough to read it.
func desktopAnswered(artID, askID string) bool {
	desktopAsksMu.Lock()
	defer desktopAsksMu.Unlock()
	a := desktopAsks[askID]
	return a != nil && a.artID == artID && !a.since.IsZero() && time.Since(a.since) >= desktopAskArm
}

// holdDesktopWindows has every artifact's window be held while a question is
// up, and the page's own once none is.
func holdDesktopWindows() {
	desktopHoldMu.Lock()
	defer desktopHoldMu.Unlock()
	on := desktopAsked()
	desktopStatesMu.Lock()
	all := make([]*desktopState, 0, len(desktopStates))
	for _, st := range desktopStates {
		all = append(all, st)
	}
	desktopStatesMu.Unlock()
	var wg sync.WaitGroup
	for _, st := range all {
		st.mu.Lock()
		ctrl := st.ctrl
		if ctrl == nil || st.plain == on {
			ctrl = nil
		}
		st.plain = on
		st.mu.Unlock()
		if ctrl != nil {
			wg.Go(func() { ctrl.Hold(on) })
		}
	}
	wg.Wait()
}
