package provider

import (
	"sync/atomic"
	"testing"
	"time"
)

// A key's limit that follows an account's window (ljayic on X) finds it
// in the account's last good reading, read again from disk after a
// restart: when it began and when it resets. Past its reset, or with no
// reading, it is unknown, never a window guessed, and the accounts are
// asked to be read again without waiting.
func TestAccountWindowFromLastReading(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	restart := func() {
		lastQuotas.Lock()
		lastQuotas.m, lastQuotas.loaded = nil, false
		lastQuotas.Unlock()
	}
	restart()
	defer restart()
	asked := 0
	was := readAccountWindows
	readAccountWindows = func(time.Time) { asked++ }
	defer func() { readAccountWindows = was }()

	now := time.Now().Round(time.Second)
	reset := now.Add(2 * time.Hour)
	week := now.Add(3 * 24 * time.Hour)
	keepLast(SubscriptionQuota{Provider: "codex", Name: "Codex", User: "Me@example.com", Windows: []QuotaWindow{
		{Name: "5h", Used: 40, ResetsAt: &reset, Span: 5 * time.Hour},
		{Name: "Weekly", Used: 10, ResetSecs: int64(week.Sub(now) / time.Second)},
		{Name: "Credits", Display: "12", Text: true},
	}}, "")
	restart() // from disk, as after a restart: the span isn't in the window's json

	start, end, known := AccountWindow("codex/me@example.com", "5H", now)
	if !known || !end.Equal(reset) || !start.Equal(reset.Add(-5*time.Hour)) {
		t.Fatalf("5h: %v – %v known %v", start, end, known)
	}
	start, end, known = AccountWindow("codex/me@example.com", "weekly", now)
	if !known || end.Sub(week).Abs() > 2*time.Second || end.Sub(start) != 7*24*time.Hour {
		t.Fatalf("weekly: %v – %v known %v", start, end, known)
	}
	if asked != 0 {
		t.Fatalf("read again with every window known: %d", asked)
	}

	// past the reset with no reading since: unknown, from the reset that
	// passed, which no later window begins before
	start, end, known = AccountWindow("codex/me@example.com", "5h", reset.Add(time.Minute))
	if known || !end.IsZero() || !start.Equal(reset) {
		t.Fatalf("over: %v – %v known %v", start, end, known)
	}
	// a window with no clock, an account with no reading, a window it hasn't
	for _, c := range [][2]string{{"codex/me@example.com", "Credits"}, {"codex/other@example.com", "5h"}, {"codex/me@example.com", "Monthly"}, {"codex", "5h"}} {
		if start, end, known := AccountWindow(c[0], c[1], now); known || !start.IsZero() || !end.IsZero() {
			t.Fatalf("%v: %v – %v known %v", c, start, end, known)
		}
	}
	if asked == 0 {
		t.Fatal("an unknown window wasn't read again")
	}
}

// readAccountWindows reads the accounts again at most once a minute,
// however many requests find a window unknown.
func TestReadAccountWindowsOnceAMinute(t *testing.T) {
	var reads atomic.Int32
	was := readAccounts
	readAccounts = func() { reads.Add(1) }
	defer func() { readAccounts = was }()
	accountWindowsAsked.Store(0)
	now := time.Now()
	for range 5 {
		readAccountWindows(now)
	}
	readAccountWindows(now.Add(30 * time.Second))
	readAccountWindows(now.Add(61 * time.Second))
	deadline := time.Now().Add(10 * time.Second)
	for reads.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if n := reads.Load(); n != 2 {
		t.Fatalf("%d reads, want 2", n)
	}
}

// A key's stop at a share of an account's window (pppuuu on Discord)
// reads the share used from the account's last good reading, from disk
// after a restart, and asks the vendor nothing. Past the window's reset,
// with no such window or no reading, it is unknown, and the accounts are
// read again in the background; an old reading near the stop is read
// again too, a fresh one far from it is not.
func TestAccountWindowUsedFromLastReading(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	restart := func() {
		lastQuotas.Lock()
		lastQuotas.m, lastQuotas.loaded = nil, false
		lastQuotas.Unlock()
	}
	restart()
	defer restart()
	asked := 0
	was := readAccountWindows
	readAccountWindows = func(time.Time) { asked++ }
	defer func() { readAccountWindows = was }()

	now := time.Now().Round(time.Second)
	reset := now.Add(2 * time.Hour)
	week := now.Add(3 * 24 * time.Hour)
	keepLast(SubscriptionQuota{Provider: "codex", Name: "Codex", User: "Me@example.com", Windows: []QuotaWindow{
		{Name: "5h", Used: 40, ResetsAt: &reset, Span: 5 * time.Hour},
		{Name: "Weekly", Used: 82.5, ResetSecs: int64(week.Sub(now) / time.Second)},
		{Name: "Credits", Display: "12", Used: 100, Text: true},
	}}, "")
	restart()

	used, end, known := AccountWindowUsed("codex/me@example.com", "5H", 80, now)
	if !known || used != 40 || !end.Equal(reset) {
		t.Fatalf("5h: %v%% until %v known %v", used, end, known)
	}
	used, _, known = AccountWindowUsed("codex/me@example.com", "weekly", 80, now)
	if !known || used != 82.5 {
		t.Fatalf("weekly: %v%% known %v", used, known)
	}
	if asked != 0 {
		t.Fatalf("a fresh reading was read again: %d", asked)
	}
	// two minutes on, 40% is 20 points from a stop at 60: read again;
	// from a stop at 90 it isn't
	if _, _, known := AccountWindowUsed("codex/me@example.com", "5h", 90, now.Add(2*time.Minute)); !known || asked != 0 {
		t.Fatalf("far from the stop: known %v, read %d times", known, asked)
	}
	if _, _, known := AccountWindowUsed("codex/me@example.com", "5h", 60, now.Add(2*time.Minute)); !known || asked != 1 {
		t.Fatalf("near the stop: known %v, read %d times", known, asked)
	}
	// ten minutes old: read again, however far from the stop
	if _, _, known := AccountWindowUsed("codex/me@example.com", "5h", 100, now.Add(11*time.Minute)); !known || asked != 2 {
		t.Fatalf("old: known %v, read %d times", known, asked)
	}

	// past the reset with no reading since: what the window running now
	// has used isn't known
	if used, end, known := AccountWindowUsed("codex/me@example.com", "5h", 80, reset.Add(time.Minute)); known || used != 0 || !end.IsZero() {
		t.Fatalf("over: %v%% until %v known %v", used, end, known)
	}
	// a text row's Used is no reading; another account, a window it hasn't
	for _, c := range [][2]string{{"codex/me@example.com", "Credits"}, {"codex/other@example.com", "5h"}, {"codex/me@example.com", "Monthly"}, {"codex", "5h"}} {
		if used, _, known := AccountWindowUsed(c[0], c[1], 80, now); known || used != 0 {
			t.Fatalf("%v: %v%% known %v", c, used, known)
		}
	}
	if asked < 6 {
		t.Fatalf("an unknown share wasn't read again: %d", asked)
	}
}
