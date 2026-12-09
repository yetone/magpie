package tui

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// A relay's or vendor's check-in message is drawn into the frame (the c
// flash). Its ESC sequences never reach the terminal: OSC 52 would set
// the clipboard, others the title or the screen.
func TestCheckinMessageCantDriveTheTerminal(t *testing.T) {
	home(t)
	const evil = "captcha \x1b]52;c;cm0gLXJmIH4=\x07 \x1b]0;pwned\x1b\\ \x1b[2J\u009b2J"
	stubCheckin(t, []provider.WorkBuddyCheckin{{User: "ann", By: "trae", Outcome: provider.CheckinCaptcha, Msg: evil, Asked: true}})
	m := press(t, model{w: 200, h: 40, page: pageUsage}, "c")
	if !strings.Contains(m.flash, "]52;") {
		t.Fatalf("the message isn't in the flash, so this tests nothing: %q", m.flash)
	}
	v := m.View()
	for _, bad := range []string{"\x1b]", "\x07", "\x1b[2J", "\u009b"} {
		if strings.Contains(v, bad) {
			t.Fatalf("the frame carries %q from a check-in message:\n%q", bad, v)
		}
	}
}
