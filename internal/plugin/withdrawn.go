package plugin

import (
	"context"
	"fmt"
	"slices"
)

// Withdrawal is an official package magpie gives to nobody new: a user
// who has it keeps it, updated as before, and is told the risk and what
// to use instead; everyone else is turned away at Add.
type Withdrawal struct {
	// ID and Name are the provider the package serves
	ID   string `json:"id"`
	Name string `json:"name"`
	// Instead is the provider to use in its place, InsteadID its id, and
	// Package its plugin
	Instead   string `json:"instead"`
	InsteadID string `json:"insteadId"`
	Package   string `json:"package"`
	// Spec and Off are this magpie's entry of the withdrawn package, set
	// by WithdrawnKept: the page turns it off by its spec
	Spec string `json:"spec,omitempty"`
	Off  bool   `json:"off,omitempty"`
}

// withdrawn, by package name.
var withdrawn = map[string]Withdrawal{
	// Google suspends accounts it sees calling Code Assist through
	// Antigravity's own client, as this plugin does (the owner, 11-15:
	// 正在使用的继续正常，加个提示，新用户不让下载). What to use instead is
	// agy-tui, the only plugin magpie suggests for Antigravity (the
	// owner, 12-11: 只建议用 agy-tui); agy-cli, which it pointed to before,
	// isn't on npm (heldBack). Its accounts still move into an agy-cli
	// the user has (provider.MoveToAgy: agy-tui has no import), and the
	// page names agy-cli as the one that holds them then (gui's
	// withdrawnLines).
	"@magpie-community/opencode-antigravity-auth": {ID: "antigravity", Name: "Antigravity", Instead: "Antigravity (agy TUI)", InsteadID: "agy-tui", Package: "@magpie-community/opencode-agy-tui-auth"},
}

// heldBack, by package name: official packages magpie offers to nobody
// new, with no risk to tell the users who have them. Discover leaves one
// out unless this magpie has it listed (Offered), Add turns it away from
// anyone else and names Instead, and a user who has it keeps it, updated
// as before.
var heldBack = map[string]Withdrawal{
	// agy-cli isn't on npm; only the community repo's dist branch has it,
	// so its install from Discover failed with npm's 404 and then a dist
	// branch that couldn't be read (iGuangAI on X). A new Antigravity
	// sign-in goes through agy-tui, the only plugin magpie suggests for
	// Antigravity (the owner, 12-11: 只建议用 agy-tui). The withdrawn
	// plugin's accounts move into an agy-cli the user has
	// (provider.MoveToAgy), never into one installed for the move.
	"@magpie-community/opencode-agy-cli-auth": {ID: "agy-cli", Name: "Antigravity (local agy CLI)", Instead: "Antigravity (agy TUI)", InsteadID: "agy-tui", Package: "@magpie-community/opencode-agy-tui-auth"},
}

// HeldBack is the hold on the package name, if magpie offers it to
// nobody new: Instead and Package say what to use in its place.
func HeldBack(name string) (Withdrawal, bool) {
	w, ok := heldBack[name]
	return w, ok
}

// Offered is ls without the held-back packages this magpie doesn't have
// listed (on or off): what Discover suggests.
func Offered(ls []Listing) []Listing {
	var have map[string]bool
	out := make([]Listing, 0, len(ls))
	for _, l := range ls {
		if _, held := heldBack[l.Package]; held {
			if have == nil {
				have = map[string]bool{}
				for _, e := range Load().Plugins {
					have[PackageName(e.Spec)] = true
				}
			}
			if !have[l.Package] {
				continue
			}
		}
		out = append(out, l)
	}
	return out
}

// WithdrawnOf is the withdrawal of the package name, if it is withdrawn.
func WithdrawnOf(name string) (Withdrawal, bool) {
	w, ok := withdrawn[name]
	return w, ok
}

// WithdrawnKept are the withdrawn packages this magpie still has listed,
// on or off: their users, who are told the risk.
func WithdrawnKept() []Withdrawal {
	var out []Withdrawal
	for _, e := range Load().Plugins {
		w, ok := withdrawn[PackageName(e.Spec)]
		if !ok || slices.ContainsFunc(out, func(o Withdrawal) bool { return o.ID == w.ID }) {
			continue
		}
		w.Spec, w.Off = e.Spec, e.Off
		out = append(out, w)
	}
	return out
}

type keepWithdrawnKey struct{}

// KeepWithdrawn lets an Add under ctx install a withdrawn package: the
// move of the user's own accounts onto it, or keeping a moved user's
// plugin current.
func KeepWithdrawn(ctx context.Context) context.Context {
	return context.WithValue(ctx, keepWithdrawnKey{}, true)
}

// RefuseWithdrawn turns away an add of a withdrawn or held-back package
// that this magpie doesn't have listed already.
func RefuseWithdrawn(ctx context.Context, spec string) error {
	if IsPath(spec) {
		return nil
	}
	name := PackageName(spec)
	w, ok := withdrawn[name]
	h, held := heldBack[name]
	if (!ok || ctx.Value(keepWithdrawnKey{}) != nil) && !held {
		return nil
	}
	if slices.ContainsFunc(Load().Plugins, func(e Entry) bool { return PackageName(e.Spec) == name }) {
		return nil
	}
	if held {
		return fmt.Errorf("%s is no longer installed for anyone new: npm doesn't have it. Use %s instead: magpie plugin add %s", name, h.Instead, h.Package)
	}
	return fmt.Errorf("%s is no longer installed: its vendor suspends accounts it sees used this way. Use %s instead: magpie plugin add %s", name, w.Instead, w.Package)
}
