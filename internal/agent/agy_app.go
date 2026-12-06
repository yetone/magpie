package agent

import (
	"context"
	"errors"
	"regexp"
	"sync"
	"time"
)

// agyAppQuit is provider.AgyAppQuit: it quits the Antigravity app for a
// switch of agy's account the user picked while the app alone ran, idle
// (provider's agy_pick.go), and answers how to open it again once agy is
// switched. macOS: asked to quit as ⌘Q does, and waited for; Windows:
// its windows are asked to close, and one that has gone to the tray is
// ended, as the Agents row's Restart does (RestartApp). One still showing
// a window then (it may be asking something) is never forced: an error,
// and the switch waits for it to quit. Linux has no app magpie restarts.
func agyAppQuit(ctx context.Context) (func(context.Context) error, error) {
	r := restartApps["antigravity"]
	// one restart of the app at a time, the Agents row's Restart's too
	mu, _ := restarting.LoadOrStore("antigravity", &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	defer mu.(*sync.Mutex).Unlock()
	c, ok := findRestartable(r)
	if !ok { // quit meanwhile: nothing to quit, nor to open again
		return func(context.Context) error { return nil }, nil
	}
	if c.bundle != "" {
		if err := appQuit(ctx, c.bundle); err != nil {
			return nil, err
		}
		pat := regexp.QuoteMeta(c.bundle + "/Contents/")
		end := time.Now().Add(appQuitWait)
		for len(appProcs(running(pat), c.exe)) > 0 {
			if time.Now().After(end) {
				return nil, errors.New("the Antigravity app is still open; it may be asking something in its window")
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(appPoll):
			}
		}
		return func(ctx context.Context) error { return appOpen(ctx, c.bundle) }, nil
	}
	pids := make([]int, len(c.procs))
	for i, p := range c.procs {
		pids[i] = p.pid
	}
	_ = winClose(pids)
	if !waitClosed(ctx, r, appCloseWait) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		now, ok := findRestartable(r)
		if ok {
			left := make([]int, len(now.procs))
			for i, p := range now.procs {
				left[i] = p.pid
			}
			if winShown(left) {
				return nil, errors.New("the Antigravity app is still open; it may be asking something in its window")
			}
			// in the tray: its windows closed, the app kept running
			if err := winEnd(now.main.pid); err != nil || !waitGone(ctx, r, appCloseWait) {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				return nil, errors.New("the Antigravity app is still running")
			}
		}
	}
	return func(ctx context.Context) error {
		if err := winLaunch(c.main); err != nil {
			return err
		}
		end := time.Now().Add(appBackWait)
		for {
			if _, ok := findRestartable(r); ok {
				return nil
			}
			if !time.Now().Before(end) {
				return errors.New("the Antigravity app didn't open again")
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(appPoll):
			}
		}
	}, nil
}
