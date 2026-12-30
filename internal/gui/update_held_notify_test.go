//go:build !nogui

package gui

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

// A click on the word that newer versions need a newer macOS opens the
// Version row, which says the same.
func TestHeldNoticeOpensTheVersionRow(t *testing.T) {
	r := notifications.NotificationResponse{ID: heldNotice + "1", ActionIdentifier: notifications.DefaultActionIdentifier}
	if got := clickView("darwin", r); got != "settings&tab=about" {
		t.Fatalf("opens %q", got)
	}
}
