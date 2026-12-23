package gateway

import (
	"errors"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/artifact"
)

// What a page has going on the computer outside its window: commands,
// global shortcuts, a tray icon, the badge and the icon it gave the Dock.
// None of it outlives the page. It ends when the artifact is deleted or a
// minute after the page's last tab closes, and what a tier gave ends with
// the tier, whichever process took it back.

// desktopDock is whose the Dock's badge and icon are: there is one of each
// for every page.
var desktopDock struct {
	mu          sync.Mutex
	badge, icon *desktopState
}

// look has the page looked at while it has something going. The caller has
// st.mu.
func (st *desktopState) look() {
	if !st.watched {
		st.watched = true
		go st.watch(desktopWatchEvery, desktopAlone)
	}
}

// watch ends what the page has going once it is gone, or no longer has the
// tier for it. It returns when nothing is left.
func (st *desktopState) watch(every, alone time.Duration) {
	var since time.Time
	for {
		time.Sleep(every)
		st.mu.Lock()
		keys := len(st.shortcuts) > 0
		if len(st.procs) == 0 && !keys && !st.tray && !st.onDock() {
			st.watched = false
			st.mu.Unlock()
			return
		}
		if len(st.subs) > 0 {
			since = time.Time{}
		} else if since.IsZero() {
			since = time.Now()
		}
		st.mu.Unlock()
		_, err := artifact.Get(st.artID)
		if errors.Is(err, artifact.ErrNotFound) || !since.IsZero() && time.Since(since) >= alone {
			st.end()
			continue
		}
		// a tier that can't be read is not one that was taken back
		tier, err := artifact.GetDesktopTier(st.artID)
		if err != nil {
			continue
		}
		if !artifact.DesktopTierAllows(tier, artifact.DesktopTierFull) {
			st.kill("")
		}
		if keys && !artifact.DesktopTierAllows(tier, artifact.DesktopTierApp) {
			st.dropShortcuts()
		}
	}
}

// end ends all the page has going.
func (st *desktopState) end() {
	st.kill("")
	st.dropShortcuts()
	st.dropTray()
	st.setDock(&desktopDock.badge, "")
	st.setDock(&desktopDock.icon, "")
}

// dropShortcuts gives back every key of the page's.
func (st *desktopState) dropShortcuts() {
	st.mu.Lock()
	clear(st.shortcuts)
	st.mu.Unlock()
	if bridge := currentDesktopBridge(); bridge != nil {
		bridge.UnregisterAllShortcuts(st.artID)
	}
}

// dropTray takes the page's tray icon away.
func (st *desktopState) dropTray() {
	st.mu.Lock()
	st.tray = false
	ctrl := st.ctrl
	st.mu.Unlock()
	if bridge := currentDesktopBridge(); bridge != nil {
		bridge.RemoveTray(st.artID)
	}
	if ctrl != nil {
		ctrl.RemoveTray()
	}
}

// setDock puts v on the Dock, as its badge or its icon by of, or takes away
// what the page put there with "": never what another page did. The bridge
// only queues for the app's main thread, so the lock keeps the order.
func (st *desktopState) setDock(of **desktopState, v string) {
	if v != "" {
		// after the Dock is st's, or watch could have looked and left
		defer func() {
			st.mu.Lock()
			st.look()
			st.mu.Unlock()
		}()
	}
	st.mu.Lock()
	ctrl := st.ctrl
	st.mu.Unlock()
	desktopDock.mu.Lock()
	defer desktopDock.mu.Unlock()
	if v == "" {
		if *of != st {
			return
		}
		*of = nil
	} else {
		*of = st
	}
	badge, bridge := of == &desktopDock.badge, currentDesktopBridge()
	switch {
	case bridge != nil && badge:
		_ = bridge.SetDockBadge(v)
	case bridge != nil:
		_ = bridge.SetDockIcon(v)
	case badge && ctrl != nil:
		ctrl.SetDockBadge(v)
	}
}

// onDock is whether the badge or the icon is the page's. st.mu may be held.
func (st *desktopState) onDock() bool {
	desktopDock.mu.Lock()
	defer desktopDock.mu.Unlock()
	return desktopDock.badge == st || desktopDock.icon == st
}
