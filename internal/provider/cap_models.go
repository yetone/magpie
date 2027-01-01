package provider

// A usage cap that stops chosen models only (qzcn2 on X: a team shares one
// ChatGPT Pro; at 80% of the week the big model alone should stop, and the
// others go on). AccountCapModels lists, per account or key, the models all
// of its caps stop: its cap, its windows' own, their amounts and their
// pace. With no list a cap stops every model, as it always did. An older
// magpie doesn't know the list and stops every model too.
//
// A listed model past the cap is held as by any cap. Any other goes on past
// it, as though the account had none: it isn't held, isn't kept to one turn
// at a time near the cap, and isn't read again for it. What isn't the
// user's cap still holds every model: a window the vendor has used up, a
// rest, a budget, an account set not to spend its credits or extra usage.
// So does a cap on a Claude account's "Usage credits" (Limit.extra): it is
// money, and reached it keeps the plan's used-up windows from being billed,
// as ClaudeNoExtraUsage does, whatever the model (WindowCaps.whole).
//
// A question about the account and no model (which one Codex should be
// signed in to, whether a row is greyed out) takes such an account for one
// with no cap: it still serves the models not listed.

import (
	"maps"
	"slices"
	"strings"
	"time"
)

// extraUsageWindow is the name of the window a Claude account's extra usage
// is read as (claudeExtraWindow, Limit.extra).
const extraUsageWindow = "Usage credits"

// CapsOn is caps, the caps of an account of p (CapsOf, HoldCaps), as they
// are for a request of model: as they stand when they stop every model or
// this one is on their list, else only what holds every model. model is as
// a request names it, by any id p's model goes by. "" is no model: the
// account as a whole.
func (p *Provider) CapsOn(caps WindowCaps, model string) WindowCaps {
	if len(caps.Models) == 0 {
		return caps
	}
	if p.capStops(caps.Models, model) {
		caps.Models, caps.Some = nil, true
		return caps
	}
	return caps.whole()
}

// capStops says whether models, a cap's list, has p's model, by any of the
// ids it goes by (CountedAs, as a limit on a model is asked), in any case.
func (p *Provider) capStops(models []string, model string) bool {
	if model = p.modelAsked(model); model == "" {
		return false
	}
	n := p.CountedAs(model)
	return slices.ContainsFunc(models, func(m string) bool {
		m = p.ID + "/" + p.modelAsked(m)
		same := func(id string) bool { return strings.EqualFold(id, m) }
		return slices.ContainsFunc(n.IDs, same) || slices.ContainsFunc(n.Spelled, same)
	})
}

// modelAsked is model without how it is asked for: Claude Code's 1M mark,
// and the speed, effort and account a group's member names after it.
func (p *Provider) modelAsked(model string) string {
	model = strings.TrimSuffix(strings.TrimSpace(model), "[1m]")
	if !strings.ContainsAny(model, ":"+AccountMark) || p.listsItself(model) {
		return model
	}
	id, _ := MemberFast(p.ID + "/" + model)
	id, _ = MemberEffort(id) // and the account after it
	return strings.TrimPrefix(id, p.ID+"/")
}

// whole is what of c holds the account whatever the model, when c stops
// some models only: the credits it is set not to spend, and the cap on its
// extra usage. c itself when it stops every model.
func (c WindowCaps) whole() WindowCaps {
	if len(c.Models) == 0 {
		return c
	}
	return c.always()
}

// always is what of c holds every model of the account, whichever c stops.
func (c WindowCaps) always() WindowCaps {
	out, id := WindowCaps{Credits: c.Credits, user: c.user}, WindowCapID(extraUsageWindow)
	if v := c.Windows[id]; v > 0 {
		out.Windows = map[string]int{id: v}
		if pm := c.Permille[id]; pm > 0 {
			out.Permille = map[string]int{id: pm}
		}
	}
	if a := c.Amounts[id]; a > 0 {
		out.Amounts = map[string]float64{id: a}
	}
	return out
}

// StopsSome says whether c has a cap that stops its Models alone: one set,
// and not on a Claude account's extra usage only, which holds every model.
func (c WindowCaps) StopsSome() bool {
	if len(c.Models) == 0 {
		return false
	}
	id := WindowCapID(extraUsageWindow)
	own := WindowCaps{All: c.All, Windows: maps.Clone(c.Windows), Amounts: maps.Clone(c.Amounts), Paces: maps.Clone(c.Paces)}
	delete(own.Windows, id)
	delete(own.Amounts, id)
	delete(own.Paces, id)
	return own.Holds()
}

// KeyCapStops is how the key k of p, whose usage cap stops chosen models
// only, is held for them at now, and those of them that are, by the windows
// read gives (as KeyCapHeld); nil when its cap stops every model
// (KeyCapHeld says it then) or holds none of them.
func (p *Provider) KeyCapStops(k KeyAccount, now time.Time, read func(Provider) (Allowance, bool)) (h *CapHold, models []string) {
	caps := p.CapsOf(keyID(k.Key))
	if len(caps.Models) == 0 || !caps.Holds() {
		return nil, nil
	}
	al, ok := p.readKey(k, read)
	if !ok {
		return nil, nil
	}
	for _, m := range caps.Models {
		if x := al.CapHeld(m, p.CapsOn(caps, m), now); x != nil {
			models = append(models, m)
			if h == nil || x.Back.After(h.Back) {
				h = x
			}
		}
	}
	return h, models
}

// CapModelsOf is the models alone the caps of the account or key ref of the
// provider id stop; none when they stop every model.
func CapModelsOf(id, ref string) ([]string, error) {
	p, k, err := accountToCap(id, ref)
	if err != nil {
		return nil, err
	}
	return p.AccountCapModels[k], nil
}

// SetAccountCapModels has every cap of the account or key ref of the
// provider id stop models only; none, every model again. A model is kept by
// the id the provider lists it by, and one it doesn't list as it is
// written: it may be listed again.
func SetAccountCapModels(id, ref string, models []string) error {
	p, k, err := accountToCap(id, ref)
	if err != nil {
		return err
	}
	var ms []string
	for _, m := range normalModels(models) {
		if m = strings.TrimPrefix(m, p.ID+"/"); m == "" {
			continue
		}
		if id, _ := p.listedModel(m); !slices.Contains(ms, id) {
			ms = append(ms, id)
		}
	}
	if slices.Equal(ms, p.AccountCapModels[k]) {
		return nil
	}
	all := normalAccountModels(p.AccountCapModels) // its own copy
	if all == nil {
		all = map[string][]string{}
	}
	all[k] = ms
	p.AccountCapModels = normalAccountModels(all)
	return Save(*p)
}

// CapModelListed says whether m, a model on a cap's list, is one p has now:
// on its list, or typed in by the user.
func (p *Provider) CapModelListed(m string) bool {
	_, ok := p.listedModel(m)
	return ok
}

// listedModel is the id p has model by, on its list or typed in by the user
// (Exposed); model itself and false for one it doesn't have.
func (p *Provider) listedModel(model string) (string, bool) {
	model = p.modelAsked(model)
	avail := p.Available()
	all := slices.Concat(avail, p.ExposedOf(avail))
	if id := listedAs(all, model); id != "" {
		return id, true
	}
	n := p.CountedAs(model)
	for _, id := range slices.Concat(n.IDs, n.Spelled) {
		if l := listedAs(all, strings.TrimPrefix(id, p.ID+"/")); l != "" {
			return l, true
		}
	}
	return model, false
}
