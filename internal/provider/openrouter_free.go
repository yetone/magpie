package provider

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"
)

// openRouterFreeDaily is the name of OpenRouter's window of the free
// models' requests a day (readOpenRouterFreeDaily).
const openRouterFreeDaily = "Free models"

// openRouterFreeKey says p is an OpenRouter key whose free models'
// requests a day /key tells: one asked for its balance at OpenRouter, not
// at a Balance URL of the user's own. Said without asking anything.
func openRouterFreeKey(p Provider) bool {
	if p.Account != nil || p.Key == "" || strings.TrimSpace(p.BalanceURL) != "" {
		return false
	}
	src, ok := balanceSourceOf(p)
	return ok && src.url == openRouterCredits
}

// openRouterFreeWindows asks OpenRouter's /key with p's key for its free
// models' requests a day. A read that failed is an error, never "no
// windows"; a reply that doesn't tell them is none.
func openRouterFreeWindows(ctx context.Context, p Provider) ([]QuotaWindow, error) {
	src, ok := balanceSourceOf(p)
	if !ok {
		return nil, errNoBalance
	}
	b, err := balanceAsk(ctx, p, src, openRouterKey, http.MethodGet)
	if err != nil {
		return nil, err
	}
	w, ok := readOpenRouterFreeDaily(b, time.Now())
	if !ok {
		return nil, nil
	}
	return []QuotaWindow{w}, nil
}

// openRouterFreeOnly is ws, an OpenRouter key's windows, as routing goes
// by them: the free models' requests a day, set aside on the card since
// using them up doesn't stop the key, holds the free models at its cap and
// once used up, and no other (coeo91 on Discord, #12243). The window
// doesn't count model "", the key itself.
func openRouterFreeOnly(ws []QuotaWindow) []QuotaWindow {
	out := slices.Clone(ws)
	for i, w := range out {
		if openRouterFreeWindow(w) {
			out[i].Aside, out[i].matches = false, openRouterFreeModel
		}
	}
	return out
}

// openRouterFreeWindow says w, of an OpenRouter key's card, is its free
// models' requests a day.
func openRouterFreeWindow(w QuotaWindow) bool {
	return w.Aside && !w.Text && w.Name == openRouterFreeDaily && w.Unit == "requests" && w.Span == 24*time.Hour && w.Model == "" && w.matches == nil
}

// openRouterFreeModel says model, as routing asks for it, is one whose
// requests OpenRouter counts as free: an id ending in ":free"
// (candidate.isOpenRouterFree in the gateway says the same).
func openRouterFreeModel(model string) bool {
	return strings.HasSuffix(strings.ToLower(strings.TrimSpace(model)), ":free")
}

// KeyCapFree is how the usage cap of k, an OpenRouter key of p, holds its
// free models at now, by the windows read gives (as KeyCapHeld): the key
// itself isn't held, its paid models going on. Nil when it holds none of
// them, on any other key, and when the cap stops chosen models only
// (KeyCapStops names those).
func (p *Provider) KeyCapFree(k KeyAccount, now time.Time, read func(Provider) (Allowance, bool)) *CapHold {
	caps := p.CapsOf(keyID(k.Key))
	if len(caps.Models) > 0 || !caps.Holds() || !openRouterFreeKey(p.WithKey(k)) {
		return nil
	}
	al, ok := p.readKey(k, read)
	if !ok {
		return nil
	}
	return al.CapHeld(":free", caps, now) // any of them: the window counts them alike
}
