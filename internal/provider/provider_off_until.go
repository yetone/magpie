package provider

// A provider switched off for a while (KaCli Core H on Discord: a relay
// turned off from the Routing page for an hour, then on by itself), as a
// key (key_off_until.go) or an account (login_off_until.go) is. It is off
// as any provider is, Provider.Off, with the time it is on again in
// OffUntil: on a provider of the user's own, or with a signed-in
// account's picks. Once that time is reached every build of the providers
// has it on again (allProviders, wakeProvidersDue), and the gateway's loop
// writes it so (KeepTimedOffWoken). A time that doesn't read is reached:
// a provider is never left off for good by a value no one can see.

import (
	"slices"
	"time"
)

// SetOffFor switches a provider off until the time until, as SetOff(true)
// does: then it is on again by itself. A time already reached switches it
// on.
func SetOffFor(id string, until time.Time) error {
	if !until.After(offClock()) {
		return SetOff(id, false)
	}
	p, err := Find(id)
	if err != nil {
		return err
	}
	p.Off, p.OffUntil = true, until.UTC().Format(time.RFC3339)
	return Save(*p)
}

// OffUntilAt is when a provider switched off for a while is on again, for
// its row: nil while it is on, or off with no time.
func (p *Provider) OffUntilAt() *time.Time {
	if !p.Off {
		return nil
	}
	return offUntilAt(p.OffUntil)
}

// providersTimed says a provider of own, or an account's picks, has a
// timed stop, over or not.
func providersTimed(own []Provider, picks map[string]Provider) bool {
	timed := func(p Provider) bool { return p.OffUntil != "" }
	if slices.ContainsFunc(own, timed) {
		return true
	}
	for _, p := range picks {
		if timed(p) {
			return true
		}
	}
	return false
}

// wakeProvidersDue switches on, in ps, each provider whose timed stop is
// over at now, and says whether there was one. ps is a build's own list:
// a Provider is a value, so the memo it was copied from is left as it is.
func wakeProvidersDue(ps []Provider, now time.Time) bool {
	woke := false
	for i := range ps {
		if offDueAt(ps[i].OffUntil, now) {
			// as SetOff(false) would
			ps[i].Off, ps[i].OffUntil = false, ""
			woke = true
		}
	}
	return woke
}

// wakeTimedOffProviders writes the providers whose timed stop is over as
// on, and says whether there was one.
func wakeTimedOffProviders() bool {
	own := ownStored()
	if !own.timed {
		return false
	}
	now := offClock()
	var due []string
	for _, p := range own.own {
		if offDueAt(p.OffUntil, now) {
			due = append(due, p.ID)
		}
	}
	for id, p := range own.picks {
		if offDueAt(p.OffUntil, now) {
			due = append(due, id)
		}
	}
	woke := false
	for _, id := range due {
		p, err := Find(id)
		if err != nil {
			continue
		}
		// Find's build has it on already; a list held from before the
		// time came may not
		ps := []Provider{*p}
		wakeProvidersDue(ps, now)
		if saveKept(ps[0]) == nil { // its time came: no edit of the user's
			woke = true
		}
	}
	if woke {
		ForgetBalances() // its balance is asked again, as when switched on
	}
	return woke
}
