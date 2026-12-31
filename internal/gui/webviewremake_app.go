//go:build !nogui

package gui

import (
	"log"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// All of magpie's windows share WebView2's one browser process. When it
// ends, every window's webview is closed for good at the same moment, and
// the next call to any of them ends magpie: Wails takes the error as fatal
// (#10776). So the windows are let go together, on the first word of it,
// and those that were open made again once the old process is gone.
// Elsewhere there is no such process, and none of this is reached.

// browserWait is one such remake under way; until it is over no window is
// made (host.browserDown).
type browserWait struct {
	asked chan struct{} // a window was asked for meanwhile: don't wait out the gap
	over  chan struct{} // closed once windows may be made
}

// holds says whether w is one of magpie's windows still; on the main thread.
func (h *host) holds(w *application.WebviewWindow) bool {
	return w != nil && (w == h.main || w == h.panel || w == h.remote || h.artifactWins.has(w))
}

// browserEnded has the windows let go and made again. Each window tells of
// the one process that ended, so only the first counts; the others hold a
// webview of it too, and are let go with it. On the main thread.
func (h *host) browserEnded(w *application.WebviewWindow) {
	if h.browserDown != nil || !h.holds(w) {
		return
	}
	now := time.Now()
	var wait time.Duration
	if !mendAllowed(mendRemake, h.browserEndedAt, now) {
		wait = mendGap - now.Sub(h.browserEndedAt)
		log.Printf("webview: the browser process ended again within %s; the windows come back in %s, or when one is opened", mendGap, wait.Round(time.Second))
	}
	h.browserEndedAt = now.Add(wait)
	h.browserDown = &browserWait{asked: make(chan struct{}, 1), over: make(chan struct{})}
	go h.remakeWindows(h.browserDown, wait)
}

// askWindow says a window was asked for while browserDown is set; on the
// main thread.
func (h *host) askWindow() {
	select {
	case h.browserDown.asked <- struct{}{}:
	default:
	}
}

// drop lets go of w, the main window or the panel, as lightweight mode
// does; on the main thread, with winMu held. The caller closes it, off the
// main thread and without winMu.
func (h *host) drop(w *application.WebviewWindow) bool {
	switch {
	case w == nil:
		return false
	case w == h.main:
		h.main = nil
		h.gone.Store(w) // its closing hook lets it close
	case w == h.panel:
		h.panel = nil
		if h.tray != nil {
			h.tray.AttachWindow(nil) // the untyped nil: no window
		}
	default:
		return false
	}
	delete(h.loading, w)
	return true
}

// letGo lets go of w, the main window or the panel, if it is still closed;
// it is made again when it is next opened. Not on the main thread (winMu).
func (h *host) letGo(w *application.WebviewWindow) {
	h.winMu.Lock()
	gone := application.InvokeSyncWithResult(func() bool {
		return !windowUp(w) && !h.loading[w] && h.drop(w)
	})
	h.winMu.Unlock()
	if gone {
		w.Close()
	}
}

// remakeWindows lets every window go and, once the browser process that
// ended is gone and wait is over, or a window is asked for, makes those
// that were open again: the main window behind the app in front unless
// it was the one in front, minimised if it was. The panel stays closed.
// Not on the main thread (winMu).
func (h *host) remakeWindows(b *browserWait, wait time.Duration) {
	var gone []*application.WebviewWindow
	var artifacts []func()
	h.winMu.Lock()
	application.InvokeSync(func() {
		if w := h.main; w != nil {
			if up := windowUp(w); up || h.loading[w] {
				h.mainHeld.hold("", !w.IsFocused() && (up || wait > 0), up && !windowOpen(w))
			}
			h.drop(w)
			gone = append(gone, w)
		}
		if w := h.panel; w != nil {
			h.drop(w)
			gone = append(gone, w)
		}
		if w := h.remote; w != nil {
			h.remoteHeld.hold(h.remoteLink, h.remoteTitle)
			h.remote = nil
			gone = append(gone, w)
		}
		closed, again := h.artifactWins.letGo()
		gone, artifacts = append(gone, closed...), again
	})
	h.winMu.Unlock()
	for _, w := range gone {
		w.Close()
	}
	// a webview made while the old process is still going down fails, and
	// Wails ends magpie for that too
	awaitBrowserGone()
	if wait > 0 {
		select {
		case <-time.After(wait):
		case <-b.asked:
		}
	}
	application.InvokeSync(func() {
		h.browserDown = nil
		close(b.over)
		panel, asked := h.panelHeld, h.remoteAsked
		h.panelHeld, h.remoteAsked = false, false
		if h.mainHeld.making {
			url, quiet, minimised := h.mainHeld.finish()
			quietShow.Store(quiet || panel)
			quietMinimised.Store(minimised)
			h.openMain(url)
		}
		if h.remoteHeld.making {
			link, title := h.remoteHeld.finish()
			h.openRemote(link, title, asked)
		}
		for _, open := range artifacts {
			open()
		}
		if panel {
			h.togglePanelNow()
		}
	})
	log.Printf("webview: %d windows of the browser process that ended were let go; those that were open are made again", len(gone))
}
