package gui

import (
	"testing"
	"time"
)

// Another account answering reads the menu bar's cards again only when a
// card follows the account in use, and a run of such answers (nearly every
// one under "rotate") reads them once every trayServedGap: each read put
// the image up on the Mac's main thread, and every window hitched as
// requests ended (unscientific-9 on Discord). A switch after a quiet spell
// still shows at once (#1516).
func TestTrayServedWait(t *testing.T) {
	for _, c := range []struct {
		name  string
		ids   []string
		since time.Duration
		run   bool
		wait  time.Duration
	}{
		{"no card follows the account in use", []string{"claude@a@b.c", "usage:today"}, time.Hour, false, 0},
		{"no cards", nil, time.Hour, false, 0},
		{"after a quiet spell", []string{"claude|*"}, time.Minute, true, 0},
		{"right after the last read", []string{"usage:today", "claude|*"}, 500 * time.Millisecond, true, trayServedGap - 500*time.Millisecond},
		{"just read", []string{"claude|*"}, 0, true, trayServedGap},
	} {
		run, wait := trayServedWait(c.ids, c.since)
		if run != c.run || wait != c.wait {
			t.Errorf("%s: run %v wait %v, want %v %v", c.name, run, wait, c.run, c.wait)
		}
	}
	if trayServedGap < time.Second {
		t.Errorf("trayServedGap %v: a run of answers reads the cards that often", trayServedGap)
	}
}
