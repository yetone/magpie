package gui

import (
	"time"

	"github.com/yetone/magpie/internal/sessions"
)

// sessionsSaved is sessions.Saved, and quitSave how long a quit waits for
// it at most: a slow disk must not hold a quit. Vars for the tests.
var (
	sessionsSaved = sessions.Saved
	quitSave      = 3 * time.Second
)

// saveSessionsOnQuit writes the sessions index a save still waits out its
// gap for (up to ten minutes of what agents wrote). The CLI's main does it
// once the app has ended, but a Mac's quit never comes back to main
// (NSApp terminate: exits), so the next start read all that again. With
// nothing waiting it writes nothing.
func saveSessionsOnQuit() {
	done := make(chan struct{})
	go func() { sessionsSaved(); close(done) }()
	select {
	case <-done:
	case <-time.After(quitSave):
	}
}
