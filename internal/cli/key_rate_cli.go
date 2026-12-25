package cli

import (
	"math"
	"strconv"

	"github.com/yetone/magpie/internal/provider"
	fmt "github.com/yetone/magpie/internal/termsafe/termfmt"
)

const keyRateUsage = "magpie provider key-rate <id> [key [rate|default | factor <f>|default]]"

// keyRateCmd shows, or sets, the price rate each of a provider's API keys
// bills at (@tnt12231 on X: one relay, keys in groups at 0.5× and 1.2×):
// a key's own, or the provider's (provider/key_rate.go). factor sets what
// a key's rate read from its relay is multiplied by (@YIXIE233 on X).
func keyRateCmd(rest []string) error {
	if len(rest) < 1 || len(rest) > 4 || (len(rest) == 4) != (len(rest) > 2 && rest[2] == "factor") {
		return fmt.Errorf("%s", keyRateUsage)
	}
	p, err := provider.Find(rest[0])
	if err != nil {
		return err
	}
	if p.Account != nil {
		return fmt.Errorf("%s is a subscription: a price rate of its own is for an API key (the provider's is in its editor)", p.Name)
	}
	if len(rest) == 4 {
		f, err := provider.ParseKeyRateFactor(rest[3])
		if err != nil {
			return err
		}
		if err := provider.SetKeyRateFactor(p.ID, rest[1], f); err != nil {
			return err
		}
		if p, err = provider.Find(p.ID); err != nil {
			return err
		}
	} else if len(rest) > 2 {
		r, err := provider.ParseKeyPriceRate(rest[2])
		if err != nil {
			return err
		}
		if err := provider.SetKeyPriceRate(p.ID, rest[1], r); err != nil {
			return err
		}
		if p, err = provider.Find(p.ID); err != nil {
			return err
		}
	}
	keys := p.KeyList()
	if len(rest) > 1 {
		ref, ok := p.AccountRefOf(rest[1])
		if !ok {
			return fmt.Errorf("%s has no key %q", p.Name, rest[1])
		}
		for _, k := range keys {
			if k.ID == ref {
				keys = []provider.KeyInfo{k}
				break
			}
		}
	}
	if len(keys) == 0 {
		fmt.Println(muted.Render(p.Name + " has no key"))
		return nil
	}
	for _, k := range keys {
		name := keyLabel(k)
		r, own := p.KeyPriceRate(k.ID)
		g, read := p.KeyGroupRate(k.ID)
		rg, relayRead := p.KeyRelayGroupRate(k.ID)
		switch {
		case own:
			fmt.Println(name, "· ×"+rateText(r))
		case read && p.TopUpRate > 0:
			factor := ""
			if f := p.KeyRateFactor(k.ID); f != 1 {
				factor = " × factor " + rateText(f)
			}
			fmt.Println(name, muted.Render("· ×"+rateText(r)+", its group's ×"+rateText(g)+" read from the relay, at the top-up rate ×"+rateText(p.TopUpRate)+factor))
		case relayRead && p.TopUpRate > 0:
			// a new-api relay's: its own price for each model, not the
			// official one, times this (cheez_ai on X)
			factor := ""
			f := p.KeyRateFactor(k.ID)
			if f != 1 {
				factor = " × factor " + rateText(f)
			}
			at := math.Round(rg*p.TopUpRate*f*1e6) / 1e6
			fmt.Println(name, muted.Render("· the relay's own prices ×"+rateText(at)+", its group's ×"+rateText(rg)+" read from the relay, at the top-up rate ×"+rateText(p.TopUpRate)+factor))
		case r > 0:
			fmt.Println(name, muted.Render("· ×"+rateText(r)+", the provider's"))
		default:
			fmt.Println(name, muted.Render("· ×1, the provider's (the official price)"))
		}
	}
	return nil
}

// rateText is a price rate as a line tells it: 0.8, 1.25, 2.
func rateText(r float64) string { return strconv.FormatFloat(r, 'f', -1, 64) }
