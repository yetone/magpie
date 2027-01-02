package provider

// An account stopped for a while (infiniter on Discord: an account whose
// month's free allowance is spent, turned off by hand and on again by
// memory), and an API key the same way (key_off_until.go). It is off as any account is, savedLogin.On or Paused, with
// the time it is used again in OffUntil. Once that time is reached every
// reader of logins.json finds it on again (sharedLogins), and the
// gateway's loop writes it so (KeepTimedOffWoken). A time that doesn't
// read is reached: the account was on before it was stopped, and is
// never left off for good by a value no one can see.

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/beat"
	"github.com/yetone/magpie/internal/settings"
)

// offClock is the time a stop is measured against; a test holds it.
var offClock = time.Now

// OffClockForTest holds the clock timed stops are measured against, for
// another package's tests (the gateway's routing past a stopped account).
func OffClockForTest(now func() time.Time) (restore func()) {
	old := offClock
	offClock = now
	return func() { offClock = old }
}

// offDue says a saved account's timed stop is over at now: its time
// reached, or one that doesn't read.
func offDue(l savedLogin, now time.Time) bool { return offDueAt(l.OffUntil, now) }

// offDueAt says a timed stop saved as until (RFC 3339, "" for none) is
// over at now, an account's or a key's (key_off_until.go).
func offDueAt(until string, now time.Time) bool {
	if until == "" {
		return false
	}
	at, err := time.Parse(time.RFC3339, until)
	return err != nil || !now.Before(at)
}

// offUntilAt is a saved timed stop's time, nil for none or one that
// doesn't read.
func offUntilAt(until string) *time.Time {
	if until == "" {
		return nil
	}
	at, err := time.Parse(time.RFC3339, until)
	if err != nil {
		return nil
	}
	return &at
}

// wakeDue is ls with each account whose timed stop is over on again, and
// whether there was one. ls itself is left as it is: it is the memo every
// reader shares.
func wakeDue(ls []savedLogin, now time.Time) ([]savedLogin, bool) {
	var out []savedLogin
	for i := range ls {
		if !offDue(ls[i], now) {
			continue
		}
		if out == nil {
			out = slices.Clone(ls)
		}
		// as SetLoginOn(true) would: the one the agent is signed in to
		// was paused, any other turned off
		if out[i].Paused {
			out[i].Paused = false
		} else {
			out[i].On = true
		}
		out[i].OffUntil = ""
	}
	if out == nil {
		return ls, false
	}
	return out, true
}

// offUntilOf is the time a saved account is off until, for its row: nil
// while it is on (on), or off with no time.
func offUntilOf(l savedLogin, on bool) *time.Time {
	if on {
		return nil
	}
	return offUntilAt(l.OffUntil)
}

// SetLoginOffFor takes an account out of use until the time until, as
// SetLoginOn(false) does: then it is used again by itself.
func SetLoginOffFor(agent, user string, until time.Time) error {
	if !until.After(offClock()) {
		return SetLoginOn(agent, user, true)
	}
	if err := setLoginOn(agent, user, false); err != nil {
		return err
	}
	return setOffUntil(agent, user, until.UTC().Format(time.RFC3339))
}

// setOffUntil sets, or with "" clears, the time the user's account of
// agent is off until: on the saved accounts of that name that are off,
// or on every one of them to clear it. Nothing is written when nothing
// changes, as for nearly every SetLoginOn.
func setOffUntil(agent, user, at string) error {
	saved := agent
	if pp, ok := pluginOfAgent(agent); ok {
		saved = pluginAgent(pp)
	}
	match := func(l savedLogin) bool {
		return l.Agent == saved && strings.EqualFold(l.User, user) && l.Hidden == "" &&
			(at == "" || !l.On || l.Paused) && l.OffUntil != at
	}
	if !slices.ContainsFunc(sharedLogins(), match) {
		return nil
	}
	loginsMu.Lock()
	defer loginsMu.Unlock()
	ls := readLogins()
	changed := false
	for i := range ls {
		if match(ls[i]) {
			ls[i].OffUntil, changed = at, true
		}
	}
	if !changed {
		return nil
	}
	return writeLogins(ls)
}

// wakeTimedOff writes the accounts whose timed stop is over as on, and
// says whether there was one.
func wakeTimedOff() bool {
	if settings.AccountDiscoveryOff() {
		return false
	}
	if _, due := wakeDue(rawLogins(), offClock()); !due {
		return false
	}
	loginsMu.Lock()
	defer loginsMu.Unlock()
	// read afresh under the lock: woken as it is read
	if _, due := wakeDue(rawLogins(), offClock()); !due {
		return false
	}
	return writeLogins(readLogins()) == nil
}

// KeepTimedOffWoken writes each account, API key and provider whose
// timed stop is over as on, within a minute of its time, and then calls
// woke: an agent goes through magpie again once more of its accounts are
// on, and the catalog is built with this one's models.
func KeepTimedOffWoken(ctx context.Context, woke func()) {
	for {
		accounts := wakeTimedOff()
		keys := wakeTimedOffKeys()
		providers := wakeTimedOffProviders()
		if (accounts || keys || providers) && woke != nil {
			woke()
		}
		select {
		case <-ctx.Done():
			return
		case <-beat.Next(time.Minute):
		}
	}
}
