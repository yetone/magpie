//go:build !nogui

package gui

import "github.com/wailsapp/wails/v3/pkg/application"

// askUpdateJS has the window's page ask about the update; askUpdateURL
// opens a window made again on the question.
const (
	askUpdateJS  = "window.askUpdate?.()"
	askUpdateURL = "/?ask=update"
)

// AskUpdate brings the window up on what changed in the update, with
// Later and Restart to update (updateask.go).
func (h *host) AskUpdate() {
	application.InvokeSync(func() {
		if h.main == nil || h.loading[h.main] {
			h.openMain(askUpdateURL + h.query)
			return
		}
		h.openMain("")
		h.main.ExecJS(askUpdateJS)
	})
}
