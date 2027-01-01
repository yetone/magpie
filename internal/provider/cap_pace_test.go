package provider

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

// paceDay is ten hours, so that a point of the window is six minutes.
const paceDay = 10 * time.Hour

var paceT0 = time.Date(2026, 12, 23, 8, 0, 0, 0, time.UTC)

// paceAt is when share of the window that began at paceT0 has gone by.
func paceAt(share float64) time.Time {
	return paceT0.Add(time.Duration(float64(paceDay) * share / 100))
}

// paceCard is a reading of one ten-hour window begun at paceT0, used of it
// used, made when gone of it had gone by.
func paceCard(used, gone float64) SubscriptionQuota {
	end, at := paceT0.Add(paceDay), paceAt(gone)
	return SubscriptionQuota{Provider: "codex", User: "me@example.com", ReadAt: &at,
		Windows: []QuotaWindow{{Name: "10 hours", Used: used, ResetsAt: &end, Span: paceDay}}}
}

// paceUntilOf reads q for who as routing does, and gives until when its
// one window is ahead, zero when it isn't.
func paceUntilOf(q SubscriptionQuota, who string, now time.Time) time.Time {
	if w := aheadWindows(q, who, now, true)[0]; w.AheadUntil != nil {
		return *w.AheadUntil
	}
	return time.Time{}
}

func forgetPaces(t *testing.T) {
	t.Helper()
	ForgetPacesForTest()
	t.Cleanup(ForgetPacesForTest)
}

// atAbout is whether at is when, a second either way: shares are floats.
func atAbout(at, when time.Time) bool { return at.Sub(when).Abs() <= time.Second }

// chet030714 on X: an account is held once it has used a larger share of a
// window of a day or less than the share of its time gone by, and goes on
// once time has caught up. The one time is known from the reading: 2 points past what was
// used. Nothing is held under 5 points used, nor in the last 2 points of
// the window, but one used up stays held to its reset.
func TestPaceHoldsTillTimeCatchesUp(t *testing.T) {
	end := paceT0.Add(paceDay)
	for _, c := range []struct {
		name       string
		used, gone float64
		until      time.Time // zero: not held
	}{
		{"ahead", 30, 10, paceAt(32)},
		{"on the line", 10, 10, paceAt(12)},
		{"just under the line", 9.9, 10, time.Time{}},
		{"far under it", 20, 60, time.Time{}},
		{"a window just begun, its first turns", 4.9, 1, time.Time{}},
		{"five points at the start", 5, 1, paceAt(7)},
		{"the wait ends 2 points before the window", 97.5, 90, paceAt(98)},
		{"in the last 2 points", 99.5, 98.1, time.Time{}},
		{"before them", 99.5, 97.9, paceAt(98)},
		{"used up", 100, 50, end},
		{"used up in the last 2 points", 100, 99, end},
		{"past the whole", 130, 50, end},
	} {
		forgetPaces(t)
		if until := paceUntilOf(paceCard(c.used, c.gone), "a", paceAt(c.gone)); !atAbout(until, c.until) {
			t.Errorf("%s: %v used at %v gone by: held until %s, want %s", c.name, c.used, c.gone, until, c.until)
		}
	}
	// and it is over by itself once that time has come, no new reading made
	forgetPaces(t)
	q := paceCard(30, 10)
	if until := paceUntilOf(q, "a", paceAt(31.9)); !atAbout(until, paceAt(32)) {
		t.Errorf("just before: held until %s", until)
	}
	if until := paceUntilOf(q, "a", paceAt(32.1)); !until.IsZero() {
		t.Errorf("time has caught up: held until %s", until)
	}
}

// The only account, its five hours just begun: a first request often takes
// 1 to 3 points while 0.3 have gone by. The first 5 points are free to use,
// so it isn't stopped by its first requests; and once it has caught the
// line, each wait buys several requests, not one: it doesn't stop and start
// with every request.
func TestPaceFromTheFirstMinute(t *testing.T) {
	const five = 5 * time.Hour
	end := paceT0.Add(five)
	read := func(used float64, now time.Time) time.Time {
		at := now
		return paceUntilOf(SubscriptionQuota{Provider: "codex", User: "me@example.com", ReadAt: &at,
			Windows: []QuotaWindow{{Name: "5 hours", Used: used, ResetsAt: &end, Span: five}}}, "a", now)
	}
	forgetPaces(t)
	for i, used := range []float64{1, 3, 4, 4.9} {
		if until := read(used, paceT0.Add(time.Duration(i+1)*20*time.Second)); !until.IsZero() {
			t.Fatalf("request %d of a window just begun, %v%% used: held until %s", i+1, used, until)
		}
	}
	// 3 at once, then a request a minute at half a point each, for as long
	// as it is let: half again as fast as the time
	forgetPaces(t)
	used, now := 3.0, paceT0.Add(time.Minute)
	first := 0
	var runs []int // how many requests went between one wait and the next
	for sent := 0; now.Before(end); {
		if until := read(used, now); !until.IsZero() {
			if first == 0 {
				first = sent
			} else {
				runs = append(runs, sent)
			}
			if wait := until.Sub(now); wait > 16*time.Minute {
				t.Fatalf("%v%% used at %s: a wait of %s", used, now.Sub(paceT0), wait)
			}
			sent, now = 0, until.Add(time.Second)
			continue
		}
		used, sent, now = used+0.5, sent+1, now.Add(time.Minute)
	}
	if first < 4 || len(runs) < 3 || slices.Min(runs) < 8 {
		t.Errorf("%d requests before the first wait, then %v between waits", first, runs)
	}
	if used < 95 || used > 101 {
		t.Errorf("%v%% used at the reset: it lasts, and little is lost", used)
	}
}

// Held, the account isn't let go at the line itself, to be held again with
// its next turn, but 2 points later; one that wasn't held isn't held
// between the two. A restart forgets which it was: one ahead of the line is
// held as before, one between is let go.
func TestPaceLetsGoAStepLater(t *testing.T) {
	forgetPaces(t)
	paceUntilOf(paceCard(30, 10), "held", paceAt(10))
	if until := paceUntilOf(paceCard(30.5, 31), "held", paceAt(31)); !atAbout(until, paceAt(32.5)) {
		t.Fatalf("held, and time a half point past its use: until %s", until)
	}
	if until := paceUntilOf(paceCard(30.5, 31), "free", paceAt(31)); !until.IsZero() {
		t.Fatalf("never held, and under the line: held until %s", until)
	}
	// a page that looks on changes nothing: neither lets go nor holds
	if w := aheadWindows(paceCard(12, 31), "held", paceAt(31), false)[0]; w.AheadUntil != nil {
		t.Fatalf("a look at less used: %s", w.AheadUntil)
	}
	if until := paceUntilOf(paceCard(30.6, 31.1), "held", paceAt(31.1)); !atAbout(until, paceAt(32.6)) {
		t.Fatalf("after a page looked on: until %s", until)
	}
	ForgetPacesForTest()
	if until := paceUntilOf(paceCard(30.6, 31.1), "held", paceAt(31.1)); !until.IsZero() {
		t.Fatalf("between the line and the step after a restart: %s", until)
	}
	if until := paceUntilOf(paceCard(40, 31.2), "held", paceAt(31.2)); !atAbout(until, paceAt(42)) {
		t.Fatalf("ahead after a restart: %s", until)
	}
}

// Use that goes down (a reset taken early, a credit, a bigger plan) frees
// the account at once, though it is within the step, and so does another
// window; a point a vendor's rounding takes back doesn't.
func TestPaceFreedByLessUsed(t *testing.T) {
	forgetPaces(t)
	hold := func(who string) {
		t.Helper()
		if until := paceUntilOf(paceCard(30, 10), who, paceAt(10)); until.IsZero() {
			t.Fatal("not held")
		}
	}
	hold("down")
	if until := paceUntilOf(paceCard(28, 29), "down", paceAt(29)); !until.IsZero() {
		t.Errorf("2 points less used, under the line: held until %s", until)
	}
	hold("rounded")
	if until := paceUntilOf(paceCard(29.5, 30), "rounded", paceAt(30)); !atAbout(until, paceAt(31.5)) {
		t.Errorf("a half point less: until %s", until)
	}
	hold("reset")
	if until := paceUntilOf(paceCard(0, 11), "reset", paceAt(11)); !until.IsZero() {
		t.Errorf("reset early: held until %s", until)
	}
	hold("still ahead")
	if until := paceUntilOf(paceCard(20, 11), "still ahead", paceAt(11)); !atAbout(until, paceAt(22)) {
		t.Errorf("less used and still ahead: until %s", until)
	}
	hold("next")
	q, end := paceCard(30, 31), paceT0.Add(paceDay-time.Hour)
	q.Windows[0].ResetsAt = &end // begun an hour earlier: 41% gone by
	if until := paceUntilOf(q, "next", paceAt(31)); !until.IsZero() {
		t.Errorf("another window: held until %s", until)
	}
}

// What isn't known isn't ahead.
func TestPaceUnknownHoldsNothing(t *testing.T) {
	forgetPaces(t)
	now := paceAt(10)
	end, over, far := paceT0.Add(paceDay), now.Add(-time.Minute), now.Add(paceDay+time.Hour)
	for name, w := range map[string]QuotaWindow{
		"no reset":      {Name: "10 hours", Used: 90, Span: paceDay},
		"no length":     {Name: "Credits", Used: 90, ResetsAt: &end},
		"no limit":      {Name: "10 hours", Used: 90, ResetsAt: &end, Span: paceDay, Unlimited: true},
		"over":          {Name: "10 hours", Used: 100, ResetsAt: &over, Span: paceDay},
		"not begun":     {Name: "10 hours", Used: 90, ResetsAt: &far, Span: paceDay},
		"bit by bit":    {Name: "10 hours", Used: 90, ResetsAt: &end, Span: paceDay, Rolls: true},
		"nothing of it": {},
	} {
		q := SubscriptionQuota{Provider: "codex", ReadAt: &now, Windows: []QuotaWindow{w}}
		if until := paceUntilOf(q, name, now); !until.IsZero() {
			t.Errorf("%s: held until %s", name, until)
		}
	}
	if ws := aheadWindows(SubscriptionQuota{Error: "401"}, "x", now, true); len(ws) != 0 {
		t.Errorf("no windows made into %+v", ws)
	}
}

// A reading that can't be made again holds for an hour from when it was
// made; one magpie chose not to make holds until its own time.
func TestPaceOfAFailedRead(t *testing.T) {
	forgetPaces(t)
	read := paceAt(10)
	q := paceCard(60, 10) // until 62%, 5 h 12 min on
	q.ReadAt, q.AsOf = nil, &read
	if until := paceUntilOf(q, "a", read.Add(10*time.Minute)); !atAbout(until, paceAt(62)) {
		t.Fatalf("read: until %s", until)
	}
	q.ReadError = "502"
	if until := paceUntilOf(q, "a", read.Add(10*time.Minute)); !atAbout(until, read.Add(time.Hour)) {
		t.Errorf("read failed: until %s", until)
	}
	if until := paceUntilOf(q, "a", read.Add(61*time.Minute)); !until.IsZero() {
		t.Errorf("failed for an hour: until %s", until)
	}
	q.ReadDeferred = true
	if until := paceUntilOf(q, "a", read.Add(2*time.Hour)); !atAbout(until, paceAt(62)) {
		t.Errorf("put off: until %s", until)
	}
	// the allowance routing keeps through a failed read, the same
	q.ReadError, q.ReadDeferred = "", false
	a := allowanceOf(aheadWindows(q, "a", read, true), read)
	caps := WindowCaps{Paces: map[string]bool{"10 hours": true}}
	later := read.Add(61 * time.Minute)
	if a.CapHeld("gpt-6", caps, later) == nil {
		t.Error("not held by the reading as made")
	}
	if h := a.unread().CapHeld("gpt-6", caps, later); h != nil {
		t.Errorf("failed for an hour, still held: %+v", h)
	}
	if h := a.unread().CapHeld("gpt-6", caps, read.Add(50*time.Minute)); h == nil {
		t.Error("let go before the hour")
	}
}

// An account or a key whose usage magpie tries to read again and can't is
// held by its last reading for an hour at most, where routing keeps that
// reading: neither is stuck till time catches up with a number no one can
// confirm.
func TestPaceReadAgainInVain(t *testing.T) {
	// a week with three days left, more of it used than gone by: until
	// more than half a day on
	const over = 12 * time.Hour
	hour := func(t *testing.T, what string, a Allowance, now time.Time, failed bool) {
		t.Helper()
		h := a.CapHeld("gpt-6", WindowCaps{Paces: map[string]bool{"7 days": true}}, now)
		if h == nil || !h.Pace {
			t.Fatalf("%s: held as %+v", what, h)
		}
		if wait := h.Back.Sub(now); failed && wait > time.Hour || !failed && wait < over {
			t.Errorf("%s: goes on in %s", what, wait)
		}
	}

	t.Run("account", func(t *testing.T) {
		signIn(t)
		rememberLogins(true)
		resetUsed(t)
		forgetPaces(t)
		read := time.Now()
		week := read.Add(72 * time.Hour)
		good := SubscriptionQuota{Provider: "codex", ReadAt: &read, Windows: []QuotaWindow{{Name: "7 days", Used: 80, ResetsAt: &week, Span: 7 * 24 * time.Hour}}}
		readAgain := func(q SubscriptionQuota) Allowance {
			loginUsageCache.Lock()
			loginUsageCache.m = map[string]loginUsageEntry{"codex/me@example.com": {at: time.Now(), q: q, read: q}}
			loginUsageCache.Unlock()
			return readAllowancesAgain(t, "codex")["me@example.com"]
		}
		hour(t, "read", readAgain(good), read, false)
		kept := good
		kept.AsOf, kept.ReadError = &read, "usage: HTTP 500"
		hour(t, "read again in vain", readAgain(kept), read, true)
	})

	t.Run("key", func(t *testing.T) {
		keyLimitsHome(t)
		forgetPaces(t)
		week := time.Now().Add(72 * time.Hour).Truncate(time.Second)
		var down atomic.Bool
		srv, asked := sub2apiServer(t, func() ([]byte, int) {
			if down.Load() {
				return []byte("{}"), http.StatusInternalServerError
			}
			return weekUsed(t, "640", week), http.StatusOK // of 800
		})
		p := sub2apiKey(t, srv)
		if err := Save(p); err != nil {
			t.Fatal(err)
		}
		a := waitAllowance(t, p, func(Allowance) bool { return true })
		hour(t, "read", a, time.Now(), false)
		down.Store(true)
		before := asked.Load()
		StaleKeyAllowance(p)
		waitAllowance(t, p, func(Allowance) bool {
			keyAllowances.Lock()
			defer keyAllowances.Unlock()
			e := keyAllowances.m[keyAllowanceID(p)]
			return asked.Load() > before && !e.loading
		})
		a, _ = KeyAllowance(p)
		hour(t, "read again in vain", a, time.Now(), true)
	})
}

// A window whose reset moves on with the time, as a rolling one's does, has
// no pace: found by its readings, two moves in a row, whatever its vendor
// says. One not begun, its length told till its first request, isn't one,
// nor is one whose vendor gives the reset a little differently each time.
func TestPaceOfAResetThatSlides(t *testing.T) {
	forgetPaces(t)
	read := func(who string, at time.Time, used float64, end time.Time) QuotaWindow {
		return aheadWindows(SubscriptionQuota{Provider: "p", ReadAt: &at,
			Windows: []QuotaWindow{{Name: "5 hours", Used: used, ResetsAt: &end, Span: 5 * time.Hour}}}, who, at, true)[0]
	}
	step := paceSlideEvery + time.Minute
	at := paceT0
	for i := range 6 {
		w := read("slides", at, 40, at.Add(4*time.Hour))
		if held := w.AheadUntil != nil; held != (i < 2) || w.Rolls != (i >= 2) {
			t.Errorf("reading %d of a reset that slides: held %v, rolls %v", i+1, held, w.Rolls)
		}
		at = at.Add(step)
	}
	// it stops: a plan of another kind, say
	end := at.Add(4 * time.Hour)
	read("slides", at, 40, end)
	if w := read("slides", at.Add(step), 40, end); w.Rolls || w.AheadUntil == nil {
		t.Errorf("a reset that stands again: rolls %v, held until %v", w.Rolls, w.AheadUntil)
	}
	// not begun, then begun
	at = paceT0
	for range 4 {
		read("not begun", at, 0, at.Add(5*time.Hour))
		at = at.Add(step)
	}
	if w := read("not begun", at, 30, at.Add(5*time.Hour-time.Minute)); w.Rolls || w.AheadUntil == nil {
		t.Errorf("begun: rolls %v, held until %v", w.Rolls, w.AheadUntil)
	}
	// a fixed reset told to the minute, or by the second from the reading
	at, end = paceT0, paceT0.Add(4*time.Hour)
	for i := range 6 {
		off := time.Duration(i%2) * 50 * time.Second
		if w := read("fixed", at, 90, end.Add(off)); w.Rolls || w.AheadUntil == nil {
			t.Errorf("reading %d of a fixed reset: rolls %v, held until %v", i+1, w.Rolls, w.AheadUntil)
		}
		at = at.Add(step)
	}
}

// paceAllowance is what routing goes by from windows read at now.
func paceAllowance(ws []QuotaWindow, now time.Time) Allowance {
	return allowanceOf(aheadWindows(SubscriptionQuota{Provider: "codex", ReadAt: &now, Windows: ws}, "test", now, true), now)
}

// The windows the user keeps to their pace hold the account, no other
// does, and the hold says it is by the pace: the window, its share used,
// the share of it free so far, and when it goes on. A window of some
// models holds those. A pace alone keeps no account near a cap, nor careful
// (HoldsAt).
func TestPaceHolds(t *testing.T) {
	forgetPaces(t)
	now := time.Now()
	five, week := now.Add(3*time.Hour), now.Add(4*24*time.Hour)
	a := paceAllowance([]QuotaWindow{
		{Name: "5 hours", Used: 75, ResetsAt: &five, Span: 5 * time.Hour},     // 40% gone by
		{Name: "Weekly", Used: 60, ResetsAt: &week, Span: 7 * 24 * time.Hour}, // in its 4th day, 57.1% free
		{Name: "Opus weekly", Used: 95, ResetsAt: &week, Span: 7 * 24 * time.Hour, Model: "opus"},
	}, now)
	paced := func(ws ...string) WindowCaps {
		c := WindowCaps{Paces: map[string]bool{}}
		for _, w := range ws {
			c.Paces[w] = true
		}
		return c
	}
	if h := a.CapHeld("gpt-6", WindowCaps{}, now); h != nil {
		t.Fatalf("held with no window kept to its pace: %+v", h)
	}
	h := a.CapHeld("gpt-6", paced("5 hours"), now)
	if h == nil || !h.Pace || !h.Own || h.Window != "5 hours" || h.Used != 75 || h.Cap != 40 || !atAbout(h.Back, now.Add(5*time.Hour*37/100)) {
		t.Fatalf("five hours: %+v", h)
	}
	if h := a.CapHeld("gpt-6", paced("5 hours", "weekly"), now); h == nil || h.Window != "Weekly" || h.Cap != 57.1 || !atAbout(h.Back, now.Add(24*time.Hour)) {
		t.Fatalf("two, the one that goes on last: %+v", h)
	}
	if h := a.CapHeld("gpt-6", paced("opus weekly"), now); h != nil {
		t.Fatalf("Opus's window held another model: %+v", h)
	}
	if h := a.CapHeld("claude-opus-5", paced("opus weekly"), now); h == nil || h.Used != 95 {
		t.Fatalf("Opus: %+v", h)
	}
	if h := a.CapHeld("gpt-6", paced("5 hours"), now.Add(2*time.Hour)); h != nil {
		t.Fatalf("time has caught up: %+v", h)
	}
	c := paced("5 hours")
	if !c.Holds() || c.HoldsAt() || (WindowCaps{Paces: map[string]bool{"5 hours": false}}).Holds() {
		t.Fatalf("holds %v, at a line %v", c.Holds(), c.HoldsAt())
	}
	if a.NearCap("gpt-6", c, 50, now) || a.CapHeldWithin("gpt-6", paced("daily"), 50, now) != nil {
		t.Fatal("a pace taken for a line to come near to")
	}
}

// A share and a pace on one account work together: whichever comes first
// holds, the share is the one told, and the account goes on when both let
// it.
func TestPaceBesideAShare(t *testing.T) {
	forgetPaces(t)
	now := time.Now()
	five, week := now.Add(time.Hour), now.Add(4*24*time.Hour)
	ws := []QuotaWindow{
		{Name: "5 hours", Used: 60, ResetsAt: &five, Span: 5 * time.Hour}, // 80% gone by
		{Name: "Weekly", Used: 70, ResetsAt: &week, Span: 7 * 24 * time.Hour},
	}
	a := paceAllowance(ws, now)
	caps := WindowCaps{All: 90, Paces: map[string]bool{"weekly": true}}
	caught := now.Add(24 * time.Hour) // 70% used is past its first 4 days' share, and it began 3 days ago
	// under its 90%, ahead of its pace
	if h := a.CapHeld("gpt-6", caps, now); h == nil || !h.Pace || h.Used != 70 || !atAbout(h.Back, caught) {
		t.Fatalf("the pace first: %+v", h)
	}
	// past the five hours' own 50%, and the week ahead of its pace: the
	// share is told, and the week's next share, which is later
	caps.Windows = map[string]int{"5 hours": 50}
	if h := a.CapHeld("gpt-6", caps, now); h == nil || h.Pace || h.Window != "5 hours" || h.Cap != 50 || !atAbout(h.Back, caught) {
		t.Fatalf("both: %+v", h)
	}
	// the five hours alone: its own reset
	caps.Paces = nil
	if h := a.CapHeld("gpt-6", caps, now); h == nil || !h.Back.Equal(five) {
		t.Fatalf("the share alone: %+v", h)
	}
	// a share past on the paced window: to its reset, later than its pace
	caps = WindowCaps{All: 65, Paces: map[string]bool{"weekly": true}}
	if h := a.CapHeld("gpt-6", caps, now); h == nil || h.Pace || h.Cap != 65 || !h.Back.Equal(week) {
		t.Fatalf("one window past both: %+v", h)
	}
}

// chet030714 on X (#12135): a window longer than a day is paced by the day.
// Each 24 hours from its start frees an even share, what a day leaves
// stays free, and on the last day everything is; an account that has used
// what is free waits for the next day, not for the minute time catches up.
func TestPaceByTheDay(t *testing.T) {
	const day = 24 * time.Hour
	week, month := 7*day, 30*day
	at := func(d float64) time.Duration { return time.Duration(d * float64(day)) }
	for _, c := range []struct {
		name       string
		span, gone time.Duration
		used       float64
		until      time.Duration // from the window's start, 0: not held
		free       float64       // as told, when held
	}{
		{"most of the first day's share, in its first hour", week, time.Hour, 14, 0, 0},
		{"the first day's share used", week, time.Hour, 14.5, at(1), 14.2},
		{"the same to the day's last minute", week, at(1) - time.Minute, 14.5, at(1), 14.2},
		{"the second day begins", week, at(1), 14.5, 0, 0},
		{"two days' share less a little, the second morning", week, at(1) + time.Hour, 28, 0, 0},
		{"two days' share used", week, at(1) + time.Hour, 28.6, at(2), 28.5},
		{"days left unused stay free", week, at(4) + time.Hour, 60, 0, 0},
		{"all of them used", week, at(4) + time.Hour, 71.5, at(5), 71.4},
		{"more than a day ahead waits for the day its share is freed", week, time.Hour, 50, at(3), 14.2},
		{"the last day frees all", week, at(6) + time.Minute, 99.5, 0, 0},
		{"just before it", week, at(6) - time.Minute, 99.5, at(6), 85.7},
		{"used up on the first day: to the reset", week, time.Hour, 100, week, 14.2},
		{"used up on the last day", week, at(6) + time.Hour, 100, week, 100},
		{"ten days, three of them freed and used", 10 * day, at(2.5), 30, at(3), 30},
		{"fifteen of 24 days, whose share a float makes a little over 62.5", 24 * day, at(14.5), 62.5, at(15), 62.5},
		{"ten days, a little less", 10 * day, at(2.5), 29.9, 0, 0},
		{"a month's first turns, over a day's share", month, time.Hour, 4.9, 0, 0},
		{"past them", month, time.Hour, 5, at(1), 3.2},
		{"a month, on its second day", month, at(1), 5, 0, 0},
		{"a month of 3.2% a day, more than a day ahead", month, time.Hour, 9, at(2), 3.2},
		{"a day and a half, the half a day long", 36 * time.Hour, time.Hour, 67, at(1), 66.6},
		{"its second day", 36 * time.Hour, at(1), 67, 0, 0},
		{"a day is paced by the minute", day, at(0.1), 30, at(0.32), 10},
		{"a day let go at the minute", day, at(0.321), 30, 0, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			forgetPaces(t)
			end, now := paceT0.Add(c.span), paceT0.Add(c.gone)
			if c.span == month {
				end = paceT0.AddDate(0, 1, 0) // it began on the same day a month before: 31 days
			}
			w := aheadWindows(SubscriptionQuota{Provider: "codex", User: "me@example.com", ReadAt: &now,
				Windows: []QuotaWindow{{Name: "Weekly", Used: c.used, ResetsAt: &end, Span: c.span}}}, "codex/me@example.com", now, true)[0]
			switch {
			case c.until == 0 && w.AheadUntil != nil:
				t.Fatalf("held until %s (day %.2f) with %v%% free", w.AheadUntil, w.AheadUntil.Sub(paceT0).Hours()/24, w.PaceFree)
			case c.until == 0:
				if w.PaceFree != 0 {
					t.Fatalf("not held, and says %v%% is free", w.PaceFree)
				}
			case w.AheadUntil == nil:
				t.Fatal("not held")
			case !atAbout(*w.AheadUntil, paceT0.Add(c.until)) || math.Abs(w.PaceFree-c.free) > 1e-6:
				t.Fatalf("held until day %.3f with %v%% free, want day %.3f and %v%%", w.AheadUntil.Sub(paceT0).Hours()/24, w.PaceFree, c.until.Hours()/24, c.free)
			}
		})
	}
}

// A day's hold is one hold: used a little more, read with a reset a minute
// off, or asked between two readings, the account waits for the same day,
// and when the day begins it goes on with no step to wait for (#12135).
func TestPaceByTheDayHoldsToTheDay(t *testing.T) {
	forgetPaces(t)
	const day = 24 * time.Hour
	end := paceT0.Add(7 * day)
	read := func(used float64, now time.Time, slid time.Duration) *time.Time {
		e := end.Add(slid)
		return aheadWindows(SubscriptionQuota{Provider: "codex", ReadAt: &now,
			Windows: []QuotaWindow{{Name: "Weekly", Used: used, ResetsAt: &e, Span: 7 * day}}}, "codex/me@example.com", now, true)[0].AheadUntil
	}
	second := paceT0.Add(day)
	for i, c := range []struct {
		used float64
		now  time.Duration
		slid time.Duration
	}{{15, time.Hour, 0}, {15.4, 2 * time.Hour, time.Minute}, {15.4, 20 * time.Hour, 0}, {15.4, day - 2*time.Minute, 0}} {
		u := read(c.used, paceT0.Add(c.now), c.slid)
		if u == nil || u.Sub(second).Abs() > 2*time.Minute {
			t.Fatalf("reading %d: held until %v, want %s", i, u, second)
		}
	}
	// the last reading put the window a minute later, this one doesn't: the
	// account isn't let go and held again inside that minute
	read(15.4, second.Add(-time.Minute), time.Minute)
	if u := read(15.4, second.Add(30*time.Second), 0); u == nil || !atAbout(*u, second.Add(time.Minute)) {
		t.Fatalf("its start read a minute earlier: held until %v, want %s", u, second.Add(time.Minute))
	}
	if u := read(15.4, second.Add(2*time.Minute), 0); u != nil {
		t.Fatalf("the second day has begun: held until %s", u)
	}
	// a vendor's rounding takes a point of it back: 14.2 is a little under
	// the day's 14.29, and the hold stands; points given back end it
	forgetPaces(t)
	for _, c := range []struct {
		used float64
		held bool
	}{{14.4, true}, {14.2, true}, {13.1, false}} {
		if u := read(c.used, paceT0.Add(time.Duration(20-c.used)*time.Hour), 0); (u != nil) != c.held || c.held && !atAbout(*u, second) {
			t.Fatalf("%v%% used: held until %v, want held %v", c.used, u, c.held)
		}
	}
}

// A week an hour longer than seven days, as one is when the clocks go back,
// begins an eighth day: all of the window is free in it, and never more.
func TestPaceNeverFreesMoreThanAll(t *testing.T) {
	l := paceLine{paceT0, paceT0.Add(7*24*time.Hour + time.Hour)}
	if free, ok := l.free(l.end.Add(-time.Minute)); !ok || free != 100 {
		t.Fatalf("the last hour frees %v (%v), want 100", free, ok)
	}
	if said := l.freeSaid(l.end.Add(-time.Minute)); said != 100 {
		t.Fatalf("told as %v, want 100", said)
	}
}

// The gray tick on the card, the Pace number and the hold go by one line:
// what the pages are given is what routing goes by, a step held included,
// though a page only looks.
func TestPaceOnTheCardIsRoutings(t *testing.T) {
	forgetPaces(t)
	who := paceWho("codex", "Me@example.com")
	routed := func(q SubscriptionQuota, now time.Time) Limit {
		t.Helper()
		a, ok := readAllowance("codex", "me@example.com", q, now)
		if !ok {
			t.Fatal("not known")
		}
		return a[0]
	}
	routed(paceCard(30, 10), paceAt(10))
	q := paceCard(30.5, 31) // under the line, and still a step held
	l := routed(q, paceAt(31))
	card := WithWindowStarts([]SubscriptionQuota{q}, paceAt(31))[0].Windows[0]
	if card.AheadUntil == nil || !card.AheadUntil.Equal(l.ahead) || !atAbout(l.ahead, paceAt(32.5)) {
		t.Fatalf("the card says %v, routing holds until %s", card.AheadUntil, l.ahead)
	}
	if !card.CanPace || card.StartsAt == nil || !card.StartsAt.Equal(l.pace.start) || !l.pace.start.Equal(paceT0) {
		t.Fatalf("the card's line starts %v, routing's %s", card.StartsAt, l.pace.start)
	}
	// an account's own reading names no user: the providers page
	q.User = ""
	of := WithWindowStartsOf(map[string]SubscriptionQuota{"Me@Example.com": q}, paceAt(31))["Me@Example.com"]
	if w := of.Windows[0]; w.AheadUntil == nil || !w.AheadUntil.Equal(l.ahead) || of.User != "" {
		t.Fatalf("on the account's row: %+v", of)
	}
	if q.Windows[0].AheadUntil != nil || q.Windows[0].CanPace {
		t.Fatal("the reading given was written")
	}
	// another account's, and another magpie's card, are judged for themselves
	q.User = "spare@example.com"
	if w := WithWindowStarts([]SubscriptionQuota{q}, paceAt(31))[0].Windows[0]; w.AheadUntil != nil {
		t.Fatalf("another account held by this one's step: %v", w.AheadUntil)
	}
	q = paceCard(60, 31)
	q.From = "mini"
	if w := WithWindowStarts([]SubscriptionQuota{q}, paceAt(31))[0].Windows[0]; w.AheadUntil != nil || w.CanPace || w.StartsAt == nil {
		t.Fatalf("another magpie's card: %+v", w)
	}
	paces.Lock()
	defer paces.Unlock()
	if len(paces.m) != 1 {
		t.Fatalf("pages looking on kept %d readings, want routing's one (%s)", len(paces.m), who)
	}
}

// Keep pace is offered on a window whose length is known, one that hasn't
// begun too, and on no other.
func TestCanPace(t *testing.T) {
	forgetPaces(t)
	now := paceAt(10)
	end := paceT0.Add(paceDay)
	for name, c := range map[string]struct {
		w    QuotaWindow
		want bool
	}{
		"running":    {QuotaWindow{Name: "10 hours", Used: 3, ResetsAt: &end, Span: paceDay}, true},
		"not begun":  {QuotaWindow{Name: "Weekly"}, true},
		"no length":  {QuotaWindow{Name: "Credits", Used: 3, ResetsAt: &end}, false},
		"no limit":   {QuotaWindow{Name: "Weekly", Unlimited: true}, false},
		"bit by bit": {QuotaWindow{Name: "Weekly", Rolls: true}, false},
		"extra":      {QuotaWindow{Name: "Weekly", Extra: true}, false},
	} {
		got := WithWindowStarts([]SubscriptionQuota{{Provider: "p", ReadAt: &now, Windows: []QuotaWindow{c.w}}}, now)[0].Windows[0]
		if got.CanPace != c.want {
			t.Errorf("%s: can keep pace %v", name, got.CanPace)
		}
	}
}

// Kept per window, beside its share: set and taken off without touching
// it, kept in lower case, gone from the file when off.
func TestSetWindowPace(t *testing.T) {
	signIn(t) // me@example.com on codex
	if err := SetWindowCap("codex", "me@example.com", "Weekly", 90); err != nil {
		t.Fatal(err)
	}
	if err := SetWindowPaces("codex", "ME@example.com", []string{" Weekly ", "5 Hours"}, true); err != nil {
		t.Fatal(err)
	}
	c := AccountCapsOf("codex", "me@example.com")
	if s, _ := c.Of("Weekly"); s != 90 || !c.Paced("WEEKLY") || !c.Paced("5 hours") || c.Paced("daily") || len(c.Paces) != 2 {
		t.Fatalf("set as %+v", c)
	}
	if err := SetWindowPace("codex", "me@example.com", "5 hours", false); err != nil {
		t.Fatal(err)
	}
	if c := AccountCapsOf("codex", "me@example.com"); c.Paced("5 hours") || !c.Paced("weekly") {
		t.Fatalf("one taken off: %+v", c)
	}
	// its share changed, the pace stays
	if err := SetWindowCap("codex", "me@example.com", "Weekly", 80); err != nil {
		t.Fatal(err)
	}
	if err := SetWindowPace("codex", "me@example.com", "weekly", false); err != nil {
		t.Fatal(err)
	}
	c = AccountCapsOf("codex", "me@example.com")
	if s, _ := c.Of("Weekly"); s != 80 || c.Paces != nil {
		t.Fatalf("taken off: %+v", c)
	}
	if p, _ := Find("codex"); p.AccountWindowPaces != nil {
		t.Fatalf("saved as %v", p.AccountWindowPaces)
	}
	if err := SetWindowPace("codex", "me@example.com", " ", true); err == nil {
		t.Error("a window with no name taken")
	}
	if err := SetWindowPace("codex", "nobody@example.com", "weekly", true); err == nil {
		t.Error("an account it hasn't taken")
	}
}

// A reply that says what a Codex account has used is judged at once: past
// the line it holds the account from the next turn on, no reading needed.
func TestPaceByWhatAReplySaid(t *testing.T) {
	isolate(t)
	resetUsed(t)
	forgetPaces(t)
	now := time.Now()
	five := now.Add(2 * time.Hour) // 60% gone by
	usedCache.Lock()
	usedCache.m["codex"] = map[string]Allowance{
		"me@example.com": paceAllowance([]QuotaWindow{{Name: "5 hours", Used: 55, ResetsAt: &five, Span: 5 * time.Hour}}, now),
	}
	usedCache.at["codex"] = now
	usedCache.Unlock()
	caps := WindowCaps{Paces: map[string]bool{"5 hours": true}}
	if h := Allowances("codex")["me@example.com"].CapHeld("gpt-6", caps, now); h != nil {
		t.Fatalf("held under its line: %+v", h)
	}
	NoteCodexLimits("codex", "me@example.com", []CodexLimit{{Used: 66, Span: 5 * time.Hour, Resets: five}})
	h := Allowances("codex")["me@example.com"].CapHeld("gpt-6", caps, now)
	if h == nil || !h.Pace || h.Used != 66 || !atAbout(h.Back, now.Add(5*time.Hour*8/100)) {
		t.Fatalf("a reply said 66%% at 60%% gone by: %+v", h)
	}
	NoteCodexLimits("codex", "me@example.com", []CodexLimit{{Used: 12, Span: 5 * time.Hour, Resets: five}})
	if h := Allowances("codex")["me@example.com"].CapHeld("gpt-6", caps, now); h != nil {
		t.Fatalf("a reply said less is used: %+v", h)
	}
}

// A key's windows are judged for the key, and its card, which names the
// key or, a provider's only one, nothing, says what routing goes by.
func TestPaceOfAKey(t *testing.T) {
	isolate(t)
	forgetPaces(t)
	p := Provider{ID: "go", Name: "OpenCode Go", Chat: "https://opencode.ai/zen/go/v1", Models: []string{"m1"}, Key: "go-a"}
	if err := Save(p); err != nil {
		t.Fatal(err)
	}
	if err := SetWindowPace("go", KeyID("go-a"), "10 hours", true); err != nil {
		t.Fatal(err)
	}
	keyAllowanceRead(p, SubscriptionQuota{Windows: paceCard(30, 10).Windows}, paceAt(10), true)
	a := keyAllowanceRead(p, SubscriptionQuota{Windows: paceCard(30.5, 31).Windows}, paceAt(31), true)
	s, ok := storedPicks("go")
	if !ok {
		t.Fatal("not saved")
	}
	h := a.CapHeld("m1", s.CapsOf(KeyID("go-a")), paceAt(31))
	if h == nil || !h.Pace || h.Window != "10 hours" || !atAbout(h.Back, paceAt(32.5)) {
		t.Fatalf("held as %+v", h)
	}
	for _, key := range []string{"", KeyID("go-a")} {
		q := paceCard(30.5, 31)
		q.Provider, q.User, q.Key = "go", "", key
		if w := WithWindowStarts([]SubscriptionQuota{q}, paceAt(31))[0].Windows[0]; w.AheadUntil == nil || !w.AheadUntil.Equal(h.Back) {
			t.Errorf("the card of key %q: %v, routing %s", key, w.AheadUntil, h.Back)
		}
	}
}

// The account an agent is signed in to is switched when a window kept to
// its pace is ahead of it, as at a cap, and back once it isn't kept to it.
func TestCodexSwitchedAheadOfItsPace(t *testing.T) {
	home := signIn(t) // me@example.com, acct-1
	forgetPaces(t)
	rememberLogins(true)
	codexSignIn(t, home, "new@example.com", "r-new") // signed in to now
	rememberLogins(true)
	used := map[string]float64{"acct-new@example.com": 75, "acct-1": 20}
	reset := time.Now().Add(3 * time.Hour).Unix() // 40% gone by
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"plan_type": "plus", "rate_limit": map[string]any{
			"primary_window": map[string]any{"used_percent": used[r.Header.Get("chatgpt-account-id")], "limit_window_seconds": 18000, "reset_at": reset}}})
	}))
	defer fake.Close()
	old := CodexBase
	CodexBase = fake.URL + "/backend-api/codex"
	t.Cleanup(func() { CodexBase = old })
	switched := func() string {
		t.Helper()
		loginUsageCache.Lock()
		loginUsageCache.m = nil
		loginUsageCache.Unlock()
		to, err := SwitchWhenSpent(context.Background(), "codex")
		if err != nil {
			t.Fatal(err)
		}
		return to
	}
	if err := SetLoginOn("codex", "me@example.com", true); err != nil {
		t.Fatal(err)
	}
	if to := switched(); to != "" {
		t.Fatalf("switched to %s, kept to no pace", to)
	}
	if err := SetWindowPace("codex", "new@example.com", "5 hours", true); err != nil {
		t.Fatal(err)
	}
	if to := switched(); to != "me@example.com" {
		t.Fatalf("ahead of its pace, switched to %q", to)
	}
	if to := switched(); to != "" {
		t.Fatalf("went back to %s while it is ahead of its pace", to)
	}
	if err := SetWindowPace("codex", "new@example.com", "5 hours", false); err != nil {
		t.Fatal(err)
	}
	if to := switched(); to != "new@example.com" {
		t.Fatalf("no longer kept to it, switched to %q", to)
	}
}

// A copy of a provider's paces is its own: SetWindowPaces changes no list
// a request under way was handed.
func TestWindowPacesCopied(t *testing.T) {
	in := map[string]map[string]bool{"Me@X": {"Weekly": true, "daily": false, " ": true}, "": {"weekly": true}, "off@x": {"weekly": false}}
	out := normalWindowPaces(in)
	if len(out) != 1 || len(out["me@x"]) != 1 || !out["me@x"]["weekly"] {
		t.Fatalf("kept as %v", out)
	}
	out["me@x"]["5 hours"] = true
	if len(in["Me@X"]) != 3 {
		t.Fatal("the one given was written")
	}
	p := Provider{AccountWindowPaces: map[string]map[string]bool{"me@x": {"weekly": true}}}
	p.clone().AccountWindowPaces["me@x"]["5 hours"] = true
	if len(p.AccountWindowPaces["me@x"]) != 1 {
		t.Fatal("a copy's paces are the provider's own")
	}
	if normalWindowPaces(nil) != nil || normalWindowPaces(map[string]map[string]bool{"a": {"b": false}}) != nil {
		t.Fatal("nothing kept as something")
	}
	if !slices.Contains(settingFields, "AccountWindowPaces") {
		t.Fatal("not one of the settings a computer can keep to itself")
	}
}
