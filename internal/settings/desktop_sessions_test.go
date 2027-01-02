package settings

import "testing"

// Claude Desktop's lists are this computer's, and magpie writes them only
// where the user turned that on: neither a sync nor a restored backup brings
// the switch from another computer, on or off.
func TestDesktopSessionsStaysHere(t *testing.T) {
	from := Settings{DesktopSessions: true}
	from.KeepOwn(Settings{})
	if from.DesktopSessions {
		t.Error("another computer's turned it on here")
	}
	from = Settings{}
	from.KeepOwn(Settings{DesktopSessions: true})
	if !from.DesktopSessions {
		t.Error("another computer's turned it off here")
	}
}
