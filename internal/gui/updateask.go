package gui

import "github.com/yetone/magpie/internal/settings"

// On Before updating (Settings' When to show what's new) an update the
// user chose to restart into shows what changed first, in the window,
// with Later and Restart to update (whatsnew.js). The window's Update
// and Settings' Restart to update ask there; the panel's Update and the
// tray's Restart to Update have no room for it and open the window on
// the question (Kelen_Yc on X: Before updating did nothing).

// updateAsker is a host that can open the window on the question (the
// app's); a browser's page (magpie web) has no window to open.
type updateAsker interface {
	// AskUpdate opens the window and asks there about the update
	AskUpdate()
}

// trayAsksFirst says whether the tray's Restart to Update opens the
// window on what changed instead of restarting: on Before updating, for
// an update downloaded and ready. A restart already waiting for the
// gateway is the user's second click, which restarts at once, and one
// that failed (u.Error) is tried again at once, as the window's are.
func trayAsksFirst(u updateJSON, waiting bool, when string) bool {
	return when == settings.WhatsNewBefore && u.State == "ready" && u.Error == "" && !waiting
}
