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
func (p *Provider) TakesLimitRestOff() bool {
	if p.IsPlugin() {
		return true
	}
	return p.Account == nil && p.Preset == "" && hasEndpoint(*p) && !subscriptionID(p.ID)
}

// What a provider's keys and accounts rest for, as its editor, the TUI
// and `magpie provider limit-rest` offer it: LimitRestBoth, the default,
// LimitRestQuota (RateRestOff) or LimitRestNever (LimitRestOff).
const (
	LimitRestBoth  = "both"
	LimitRestQuota = "quota"
	LimitRestNever = "never"
)

// LimitRests is which of the three p is set to.
func (p *Provider) LimitRests() string {
	switch {
	case p.LimitRestOff:
		return LimitRestNever
	case p.RateRestOff:
		return LimitRestQuota
	}
	return LimitRestBoth
}

// RestsOnlySpent says p's keys and accounts rest for a limit only once a
// quota is used up: a 429 with quota left sets none aside.
func (p *Provider) RestsOnlySpent() bool { return p.LimitRests() == LimitRestQuota }

// WithLimitRests is p set to one of the three.
func (p Provider) WithLimitRests(to string) (Provider, error) {
	switch to {
	case LimitRestBoth, LimitRestQuota, LimitRestNever:
	default:
		return p, fmt.Errorf("%q isn't one of both, quota, never", to)
	}
	p.LimitRestOff, p.RateRestOff = to == LimitRestNever, to == LimitRestQuota
	return p, nil
}

// SetLimitRests sets what the provider's keys and accounts rest for, one
// its editor offers the choice for (TakesLimitRestOff).
func SetLimitRests(id, to string) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	if !p.TakesLimitRestOff() {
		return fmt.Errorf("%s's limits are the vendor's own: it always rests for them", p.Name)
	}
	q, err := p.WithLimitRests(to)
	if err != nil {
		return err
	}
	return Save(q)
}

// LimitRestMost is the most one of p's keys or accounts sits out for a
// limit (LimitRestCap), 0 for no cap of the user's: the vendor's time and
// magpie's own guesses stand.
func (p *Provider) LimitRestMost() time.Duration {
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
