package provider

// An API key stopped for a while, as an account is (login_off_until.go;
// infiniter on Discord: nine keys on one provider, each turned off by hand
// when its allowance is spent and on again by memory). It is off as any
// key is, KeyAccount.Off, with the time it is used again in OffUntil. Once
// that time is reached every build of the providers has it on again
// (allProviders, wakeKeysDue), and the gateway's loop writes it so
// (KeepTimedOffWoken). A time that doesn't read is reached, as an
// account's: a key is never left off for good by a value no one can see.

import (
	"slices"
	"time"
)

// SetKeyOffFor takes a key out of use until the time until, as
// SetKeyOn(false) does: then it is used again by itself. The last key on
// stays on, as for SetKeyOn.
func SetKeyOffFor(id, keyRef string, until time.Time) error {
	if !until.After(offClock()) {
		return SetKeyOn(id, keyRef, true)
	}
	return setKeyOn(id, keyRef, false, until.UTC().Format(time.RFC3339))
}

// keyOffUntil is when a key stopped for a while is used again, for its
// row: nil while it is on, or off with no time.
func keyOffUntil(k KeyAccount) *time.Time {
	if !k.Off {
		return nil
	}
	return offUntilAt(k.OffUntil)
}

// keysTimed says a key of ps has a timed stop, over or not.
func keysTimed(ps []Provider) bool {
	return slices.ContainsFunc(ps, func(p Provider) bool {
		return slices.ContainsFunc(p.Keys, func(k KeyAccount) bool { return k.OffUntil != "" })
	})
}

// wakeKeysDue turns on, in ps, each key whose timed stop is over at now,
// and says whether there was one. A provider's keys are copied before one
// changes: ps holds the file's memo's lists.
func wakeKeysDue(ps []Provider, now time.Time) bool {
	woke := false
	for i := range ps {
		copied := false
		for j, k := range ps[i].Keys {
			if !offDueAt(k.OffUntil, now) {
				continue
			}
			if !copied {
				ps[i].Keys, copied = slices.Clone(ps[i].Keys), true
			}
			// as SetKeyOn(true) would
			ps[i].Keys[j].Off, ps[i].Keys[j].OffUntil = false, ""
			woke = true
		}
	}
	return woke
}

// wakeTimedOffKeys writes the keys whose timed stop is over as on, and
// says whether there was one.
func wakeTimedOffKeys() bool {
	own := ownStored()
	if !own.timed {
		return false
	}
	now := offClock()
	woke := false
	for _, q := range own.own {
		if !slices.ContainsFunc(q.Keys, func(k KeyAccount) bool { return offDueAt(k.OffUntil, now) }) {
			continue
		}
		p, err := Find(q.ID)
		if err != nil {
			continue
		}
		// Find's build has it on already; a list held from before the
		// time came may not
		ps := []Provider{*p}
		wakeKeysDue(ps, now)
		if saveKept(ps[0]) == nil { // its time came: no edit of the user's
			woke = true
		}
	}
	return woke
}
