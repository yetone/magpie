package gui

import (
	"context"
	"sync"
)

// The loops that reach other computers by themselves, Remote magpies on
// the local network among them: the remotes' updates, the Library's
// linked sets (which follow a Remote magpie's picks and borrow its
// skills), and the reads of every allowance and sign-in for the alerts.
// They stop while a restart hands the gateway to the new version
// (beginHandover): on a Mac this one runs from the copy the update moved
// aside (update.retiredPath) by then, and macOS asked again to let magpie
// find devices on the local network after every update (leon38998 on
// Discord, #8280). Before, they ran until the new one had taken the
// gateway, and on for the up to 15 minutes a handover given up waits for
// its requests (fallbackWait). A handover where nothing could be started
// (stay) runs them again: this one goes on as the app. The gateway's own
// requests are not theirs, and finish as before.
var reaching struct {
	sync.Mutex
	runs   []func(context.Context)
	ctx    context.Context
	cancel context.CancelFunc
	paused bool
	pauses int // a pause after resumeReaching's wait began keeps them off
	done   sync.WaitGroup
}

// keepReaching runs run, now and again after a handover that stayed,
// with a context that ends with the backend or as a handover begins.
func keepReaching(run func(context.Context)) {
	reaching.Lock()
	defer reaching.Unlock()
	reaching.runs = append(reaching.runs, run)
	if !reaching.paused {
		startReachingLocked(run)
	}
}

func startReachingLocked(run func(context.Context)) {
	if reaching.ctx == nil || reaching.ctx.Err() != nil {
		reaching.ctx, reaching.cancel = context.WithCancel(backendCtx)
	}
	ctx := reaching.ctx
	reaching.done.Add(1)
	go func() {
		defer reaching.done.Done()
		run(ctx)
	}()
}

// pauseReaching ends the loops keepReaching runs, for a handover.
func pauseReaching() {
	reaching.Lock()
	defer reaching.Unlock()
	reaching.paused = true
	reaching.pauses++
	if reaching.cancel != nil {
		reaching.cancel()
	}
	reaching.ctx, reaching.cancel = nil, nil
}

// resumeReaching runs them again once the last ones have returned: the
// handover was given up and this one runs on.
func resumeReaching() {
	reaching.Lock()
	paused, pauses := reaching.paused, reaching.pauses
	reaching.Unlock()
	if !paused {
		return
	}
	reaching.done.Wait() // outside the lock: a run may be mid-read
	reaching.Lock()
	defer reaching.Unlock()
	if !reaching.paused || reaching.pauses != pauses {
		return // resumed, or paused again, meanwhile
	}
	reaching.paused = false
	for _, run := range reaching.runs {
		startReachingLocked(run)
	}
}

// quotaEveryWake has the background refresh (provider.KeepQuotasRead)
// take its interval again, once Settings changed it.
var quotaEveryWake = make(chan struct{}, 1)

func wakeQuotaEvery() {
	select {
	case quotaEveryWake <- struct{}{}:
	default:
	}
}
