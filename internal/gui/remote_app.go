//go:build !nogui

package gui

import (
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/yetone/magpie/internal/settings"
)

// OpenRemote shows another magpie's page (remote.go) in a window of its
// own, link carrying its key; the window open already is pointed at link
// and brought up. It is an ordinary titled window: the page is that
// magpie's web page, which draws no title bar of its own.
func (h *host) OpenRemote(link, title string) {
	application.InvokeSync(func() { h.openRemote(link, title, true) })
}

// openRemote is OpenRemote on the main thread, in front if asked is true;
// a window made again after WebView2's browser process ended isn't.
func (h *host) openRemote(link, title string, asked bool) {
	if h.browserDown != nil {
		h.remoteHeld.hold(link, title)
		h.remoteAsked = h.remoteAsked || asked
		h.askWindow()
		return
	}
	h.dockFront(settings.Load(), true, asked)
	h.remoteLink, h.remoteTitle = link, title
	if w := h.remote; w != nil {
		w.SetTitle(title)
		w.SetURL(link)
		showHere(w, asked)
		return
	}
	if !h.remoteMake.begin(link, title) {
		return
	}
	defer h.remoteMake.cancel()
	minW, minH := windowMin(h.zoom(), 0, 0)
	w := h.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:      "remote",
		Title:     title,
		URL:       link,
		Width:     max(minW, 1100),
		Height:    max(minH, 760),
		MinWidth:  minW,
		MinHeight: minH,
		Hidden:    !asked,
		Zoom:      h.zoom(),
	})
	nextLink, nextTitle := h.remoteMake.finish()
	h.remote = w
	h.mendWebView(w)
	// framed by its rounded corners, not its rectangle (Stage Manager)
	solidFrame(w)
	// closed, it is gone; the next Open makes it again
	w.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
		application.InvokeAsync(func() {
			if h.remote == w {
				h.remote = nil
			}
			h.dock(settings.Load(), h.mainShown())
		})
	})
	if nextLink != "" && (nextLink != link || nextTitle != title) {
		w.SetTitle(nextTitle)
		w.SetURL(nextLink)
	}
	w.Center()
	showHere(w, asked)
}
