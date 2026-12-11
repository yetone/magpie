package provider

import (
	"fmt"
	"time"
)

// TakesLimitRestOff says LimitRestOff can be set for p in its editor: a
// provider the user added, and a plugin's provider, a moved built-in's
// among them. A plugin in front of a vendor whose 429 isn't a real limit
// (SenseNova's, on X) is better asked again than rested. A preset
// vendor's and a signed-in subscription's limits are the vendor's own,
// and they keep resting for them.
func (p Provider) TakesLimitRestOff() bool {
	if p.IsPlugin() {
		return true
	}
	return p.Account == nil && p.Preset == "" && hasEndpoint(p) && !subscriptionID(p.ID)
}

// LimitRestMost is the most one of p's keys or accounts sits out for a
// limit (LimitRestCap), 0 for no cap of the user's: the vendor's time and
// magpie's own guesses stand.
func (p Provider) LimitRestMost() time.Duration {
	if c := min(max(p.LimitRestCap, 0), MaxQuotaRest); c > 0 {
		return time.Duration(c) * time.Minute
	}
	return 0
}

// SetLimitRestCap sets the most, in minutes, the provider's keys and
// accounts sit out for a limit (LimitRestCap), 0 for the vendor's time.
func SetLimitRestCap(id string, minutes int) error {
	if minutes < 0 || minutes > MaxQuotaRest {
		return fmt.Errorf("the longest rest for a limit is from 0 (the vendor's time) to %d minutes (8 days), not %d", MaxQuotaRest, minutes)
	}
	p, err := Find(id)
	if err != nil {
		return err
	}
	p.LimitRestCap = minutes
	return Save(*p)
}
