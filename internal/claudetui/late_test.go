package claudetui

import (
	"strings"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/tuidrive"
)

// The caller's deadline passes while Claude Code shows the message pasted
// and the answer under way (#9355): the line say writes first, which the
// gateway keeps in the stderr tail it puts into the 502, holds neither the
// message nor the answer, only what Claude Code was doing and the rows
// under its prompt. The screen goes on the screen| rows, which the gateway
// drops (unscreened).
func TestLateSaysNoWordOfTheMessage(t *testing.T) {
	rule := strings.Repeat("─", 40)
	screen := "> rotate DB_PASSWORD=hunter2zebra in prod.env\r\n" +
		"⏺ Reading prod.env to find otterline-key\r\n" +
		rule + "\r\n" +
		"> and also the lemurcode token\r\n" +
		rule + "\r\n" +
		"  ⏵⏵ accept edits on (shift+tab to cycle)\r\n"
	s := drawn([]byte(screen), 0)
	s.doing.Store("hadn't answered")

	var b strings.Builder
	s.say(&b, s.late(90*time.Second))
	said := b.String()
	if !strings.Contains(said, "hunter2zebra") {
		t.Fatalf("the screen| rows lost the screen, nothing is tested:\n%s", said)
	}
	var kept strings.Builder
	for line := range strings.Lines(said) {
		if !strings.HasPrefix(line, "claude-tui: screen| ") {
			kept.WriteString(line)
		}
	}
	tail := kept.String()
	for _, w := range []string{"hunter2zebra", "DB_PASSWORD", "otterline", "lemurcode"} {
		if strings.Contains(tail, w) {
			t.Errorf("%q reaches the error's tail:\n%s", w, tail)
		}
	}
	for _, w := range []string{"hadn't answered", "1m30s", "accept edits on"} {
		if !strings.Contains(tail, w) {
			t.Errorf("the error's tail doesn't say %q:\n%s", w, tail)
		}
	}
}

// With nothing drawn the line still says so, and what was read: the one
// thing a person reading the 502 has to go on (sowhynot, #4830).
func TestLateSaysNothingWasDrawn(t *testing.T) {
	for _, s := range []*shim{{}, {Term: tuidrive.New()}} {
		got := s.late(3 * time.Second)
		if want := "Claude Code showed no prompt in the 3s its caller waits for it: nothing on its screen (0 bytes read)"; !strings.HasPrefix(got, want) {
			t.Errorf("late = %q, want it to start %q", got, want)
		}
	}
}
