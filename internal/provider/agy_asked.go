package provider

// agy's usage, read when the user asks for it. magpie reads none of
// Antigravity's usage on its own (usageWithheld): no account row, routing,
// warm-up or quota history asks agy for it, and agy-cli's card only the
// account agy is on, every ten minutes, where agy has `agy usage`
// (agy_auto_read.go). Google's Antigravity team asked third-party tools to
// run agy through ACP or its headless `-p` (plugins#1824), so a refresh of
// agy-cli's card or account row, or `magpie quota refresh agy-cli
// [<account>]`, reads once, through agy's own /usage alone (the plugin's
// printOnly: `agy usage` on agy 1.5.22 and later, `agy -p /usage` before,
// never agy acp or agy's TUI): the account it names, which the plugin reads
// in that account's own home, or with none named the account agy is signed
// in to, so one command never reads every account (#8908, Q呀 on Discord).
// The reading is kept (keepLast) and shown, as of when it was read, until
// the next.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/update"
)

// agyPrintOnlyMin is the first agy-cli that reads with `agy -p /usage`
// alone when asked so (printOnly); an older one could start agy acp or
// agy's TUI for it, so it isn't asked.
const agyPrintOnlyMin = "0.1.186"

// errAgyNotAsked is what agy-cli's card and account rows say between the
// readings the user asks for: keepLast shows the one kept under it.
var errAgyNotAsked = errors.New("not read yet: magpie reads allowances only when you ask (for agy-cli, refresh the account)")

// ErrUsageNotAsked is errAgyNotAsked, for the menu bar's tests.
var ErrUsageNotAsked = errAgyNotAsked

// agyTUIID is the agy-tui plugin's provider: agy run in its own TUI, each
// account in a home of its own, so any of them can be read, not only one
// agy is on.
const agyTUIID = "agy-tui"

// errAgyTUINotAsked is what an agy-tui account's card and row say between
// the readings the user asks for: keepLast shows the one kept under it.
var errAgyTUINotAsked = errors.New("not read yet: magpie reads allowances only when you ask (for agy, refresh this account)")

// UsageReadWhenAsked says a usage card's provider (its PluginID) is read
// only when the user refreshes it: agy-cli's and agy-tui's. The menu bar
// says so in place of the card's not-read-yet line.
func UsageReadWhenAsked(cardProvider string) bool {
	return cardProvider == PluginID(agyCLIID) || cardProvider == PluginID(agyTUIID)
}

// UsageNotAsked says q is agy-cli's or agy-tui's card with no reading
// yet: nothing kept and none asked for.
func UsageNotAsked(q SubscriptionQuota) bool {
	return (q.Error == errAgyNotAsked.Error() || q.Error == errAgyTUINotAsked.Error()) && UsageReadWhenAsked(q.Provider)
}

// readWhenAsked are the plugin providers (by the plugin's id) whose usage
// a refresh the user asks for reads (agyAskedKey).
func readWhenAsked(id string) bool { return id == agyCLIID || id == agyTUIID }

// ErrUsageNotOn is errAgyNotOn, for the CLI.
const ErrUsageNotOn = errAgyNotOn

// errAgyNotOn is a refresh of an account agy isn't signed in to that has
// no home of its own, with Only switch agy's sign-in on (agyCanRefresh):
// only the keyring's account is read of those.
const errAgyNotOn = "agy isn't signed in to this account: magpie reads the usage of the account agy is on only"

// errAgyPluginOld is a refresh with an agy-cli too old to read with
// `agy -p /usage` alone.
var errAgyPluginOld = fmt.Sprintf("agy-cli's plugin is older than %s, which reads agy's usage with agy -p /usage alone: update it under Plugins", agyPrintOnlyMin)

// agyPluginOld says pp, agy-cli, is older than agyPrintOnlyMin or of no
// known version: it isn't asked for agy's usage.
func agyPluginOld(pp plugin.Provider) bool {
	v := agyPluginVersion(pp)
	return v == "" || update.Newer(agyPrintOnlyMin, v)
}

// agyPluginVersion is the agy-cli installed (tests set it).
var agyPluginVersion = func(pp plugin.Provider) string { return plugin.Version(pp.Spec) }

// agyOwnHomeUsers are agy-cli's accounts (lower-cased) whose sign-in names
// a home of their own (metadata.agyHome): the plugin runs their agy there,
// with the sign-in in that home's file, never the keyring, so their usage
// is read as theirs whoever agy is signed in to.
func agyOwnHomeUsers(pp plugin.Provider) map[string]bool {
	auths, err := plugin.AuthEntries()
	if err != nil {
		return nil // unknown: none counts as having a home
	}
	out := map[string]bool{}
	for _, x := range pluginLogins(pp) {
		raw, ok := auths[x.acct.Key]
		if !ok {
			continue
		}
		if _, homeID := agyAuthOf(raw); agyAccountHome(homeID) != "" {
			out[strings.ToLower(strings.TrimSpace(x.User))] = true
		}
	}
	return out
}

// agyCanRefresh says a refresh the user asks for reads agy-cli's account
// l: any account with Only switch agy's sign-in off, as magpie serves each
// in its own home then; with it on, one with a home of its own (ownHome,
// agyOwnHomeUsers) or the one in agy's keyring, on. Another, a sign-in of
// agy's own that agy has since left for an account signed in outside
// magpie, isn't asked.
func agyCanRefresh(l, on Login, switches bool, ownHome func() map[string]bool) bool {
	if !switches || on.User != "" && strings.EqualFold(l.User, on.User) {
		return true
	}
	return ownHome()[strings.ToLower(strings.TrimSpace(l.User))]
}

// oneCardKey marks a read as a refresh of one card the user asked for
// (RefreshUsage, RefreshReport), not of all of them (RefreshEach).
type oneCardKey struct{}

func oneCardAsked(ctx context.Context) context.Context {
	return context.WithValue(ctx, oneCardKey{}, true)
}

// agyAskedKey marks the ctx of the one reading of agy's usage a refresh
// makes (agyAskedCard): pluginLoginQuota lets it by, as printOnly.
type agyAskedKey struct{}

func isAgyAsked(ctx context.Context) bool {
	on, _ := ctx.Value(agyAskedKey{}).(bool)
	return on
}

// agyRefreshed is the refresh of agy-cli's card ctx is, if it is one the
// user asked for of that card alone.
func agyRefreshed(ctx context.Context, pp plugin.Provider) (cardRefresh, bool) {
	r, ok := refreshing(ctx)
	if !ok || r.provider != PluginID(pp.ID) {
		return r, false
	}
	one, _ := ctx.Value(oneCardKey{}).(bool)
	return r, one
}

// agyOnAmong is ls with the account agy is signed in to marked Active
// (MarkAgyOn), and why none is when none can be.
func agyOnAmong(ls []Login) (Login, string) {
	var s AgySignIn
	if agySwitchesKeyring() { // not while agy-tui's accounts are switched
		s = MarkAgyOn(ls)
	}
	if s.Unread != "" {
		return Login{}, "agy's sign-in couldn't be read (" + s.Unread + "), so the account it is on is unknown"
	}
	for _, l := range ls {
		if l.Active {
			return l, ""
		}
	}
	if s.On != "" {
		return Login{}, fmt.Sprintf("agy is signed in to %s, which isn't one of agy-cli's accounts in magpie", s.On)
	}
	return Login{}, "agy is signed in to no agy-cli account magpie has"
}

// agyCardFetches are agy-cli's cards: on a refresh of its card the user
// asked for, the one reading of the account it names (of the account agy
// is on, naming none); otherwise what was kept of each account, the one
// agy is on read every agyAutoReadEvery where agy has `agy usage`
// (agyAutoReading), each other saying it is read when the user refreshes
// it.
func agyCardFetches(ctx context.Context, via func(string) context.Context, hidden map[string]bool) []cardFetch {
	pp, ok := agyCLIPlugin()
	if !ok || hidden[PluginID(pp.ID)] || hidden[pp.ID] {
		return nil
	}
	ls := pluginAskableLogins(pp)
	if len(ls) == 0 {
		return nil
	}
	face := pluginCardFace(pp)
	named := func(q SubscriptionQuota, user string) SubscriptionQuota {
		q.Name, q.Icon, q.User = face.name, face.icon, user
		return q
	}
	if r, ok := agyRefreshed(ctx, pp); ok {
		if r.user != "" && !slices.ContainsFunc(ls, func(l Login) bool { return strings.EqualFold(l.User, r.user) }) {
			return nil // no such account: no card, as agy-tui's
		}
		return []cardFetch{{read: func() SubscriptionQuota {
			q, user := agyAskedCard(via(PluginID(pp.ID)), pp, ls, r.user)
			return named(q, user)
		}}}
	}
	on, _ := agyOnAmong(ls)
	var out []cardFetch
	for user, q := range keptAgyUsage(pp, ls) {
		if on.User != "" && strings.EqualFold(user, on.User) {
			// where agy has `agy usage`, magpie reads it by itself
			// (agy_auto_read.go)
			ctx := via(PluginID(pp.ID))
			out = append(out, cardFetch{read: func() SubscriptionQuota { return named(agyAutoReading(ctx, pp, on), user) }})
			continue
		}
		out = append(out, cardFetch{read: func() SubscriptionQuota { return named(q, user) }})
	}
	return out
}

// agyAskedCard is the reading a refresh of agy-cli's card makes, and the
// account it is of, read once, as printOnly: the account user names, or
// the account agy is on when it names none, so one refresh never reads
// every account. An account agyCanRefresh doesn't read, or with none named
// agy's account unknown, reads nothing and says why.
func agyAskedCard(ctx context.Context, pp plugin.Provider, ls []Login, user string) (SubscriptionQuota, string) {
	refused := func(l Login, err string) (SubscriptionQuota, string) {
		q := keptAgyReading(l)
		if q.AsOf == nil {
			q.Error = err
		} else {
			q.ReadError = err // the reading kept stands, and why none was made
		}
		return q, l.User
	}
	on, why := agyOnAmong(ls)
	target := on
	if user != "" {
		i := slices.IndexFunc(ls, func(l Login) bool { return strings.EqualFold(l.User, user) })
		if i < 0 {
			return refused(Login{Agent: pluginAgent(pp), User: user}, errAgyNotOn)
		}
		target = ls[i]
		switches := agySwitchesKeyring()
		if !agyCanRefresh(target, on, switches, func() map[string]bool { return agyOwnHomeUsers(pp) }) {
			if why == "" {
				why = errAgyNotOn
			}
			return refused(target, why)
		}
	} else if why != "" {
		return SubscriptionQuota{Provider: PluginID(pp.ID), Windows: []QuotaWindow{}, Error: why}, user
	}
	if agyPluginOld(pp) {
		return refused(target, errAgyPluginOld)
	}
	forgetLoginReading(target)
	agyAutoAsked(target.User, time.Now())
	rctx := context.WithValue(ctx, agyAskedKey{}, true)
	q := readNow(namedFor(target, agyReadLoginQuota(rctx, target)))
	return agyKeep(rctx, pp, target.User, q), target.User
}

// agyKeep keeps q, a reading of agy's account user that the user asked
// for (or agy-cli's own read of the account agy is on, agy_auto_read.go):
// what it finds room for is told (agyAskedRoom), and routing takes it at
// its next ask (keptForRouting), so a usage cap it finds reached holds
// from then on.
func agyKeep(ctx context.Context, pp plugin.Provider, user string, q SubscriptionQuota) SubscriptionQuota {
	agyAskedRoom(pp, user, q)
	q = keepReading(ctx, q, user)
	allowancesAgain(pluginAgent(pp))
	return q
}

// keptForRouting is what routing knows of the accounts of a provider
// whose usage magpie reads only when asked (usageWithheld), agent its
// plugin's: each account's last reading kept, as its card and row show
// it, asking no one; nil for any other agent. An account with nothing
// kept is not known. Before, routing knew nothing of them, so a usage cap
// set on one of an Antigravity account's windows never held it: its
// Gemini week read 91.4% used past a 90% cap and the account still had
// every Gemini request (chet030714 on X).
func keptForRouting(agent string) map[string]SubscriptionQuota {
	pp, ok := pluginOfAgent(agent)
	if !ok || !usageWithheld[pp.ID] {
		return nil
	}
	out := map[string]SubscriptionQuota{}
	if settings.AccountDiscoveryOff() || leftAlone(agent) {
		return out
	}
	for _, l := range pluginAskableLogins(pp) {
		q := keptAgyReading(l)
		if pp.ID == agyTUIID {
			q = keptAgyTUIReading(l)
		}
		if q.AsOf != nil && q.Error == "" && len(q.Windows) > 0 {
			out[l.User] = q
		}
	}
	return out
}

// agyReadLoginQuota reads one agy-cli account's usage (tests set it).
var agyReadLoginQuota = pluginLoginQuota

// agyAskedRoom tells the gateway (OnEased) what a reading the user asked
// for found room for: routing reads none of agy's usage itself
// (usageWithheld), so a refusal agy timed (Resets in 115h) was held till
// that time though the plan was upgraded and the user's refresh showed
// the room (mayne_wong on X). A model the reading finds room for is asked once again; one it
// finds full, and every model after a reading that failed or read no
// window, is not. agy-cli's reading and each agy-tui account's tell it.
func agyAskedRoom(pp plugin.Provider, user string, q SubscriptionQuota) {
	if q.Error != "" || len(q.Windows) == 0 {
		return
	}
	now := time.Now()
	a := allowanceOf(q.Windows, now)
	if len(a) == 0 {
		return
	}
	agent := pluginAgent(pp)
	tellEased(agent, user, a.roomFor(renewalShare(agent), now))
}

// keptAgyUsage is what was kept of agy-cli's accounts ls, asking no one:
// each account's last reading, as of when it was made, and each account a
// refresh reads (agyCanRefresh), which says it is read when the user
// refreshes it.
func keptAgyUsage(pp plugin.Provider, ls []Login) map[string]SubscriptionQuota {
	on, _ := agyOnAmong(ls)
	switches := agySwitchesKeyring()
	var homes map[string]bool
	ownHome := func() map[string]bool {
		if homes == nil {
			homes = agyOwnHomeUsers(pp)
		}
		return homes
	}
	out := map[string]SubscriptionQuota{}
	for _, l := range ls {
		q := keptAgyReading(l)
		isOn := on.User != "" && strings.EqualFold(l.User, on.User)
		if isOn {
			q = agyAutoShown(l)
		}
		if q.AsOf != nil || agyCanRefresh(l, on, switches, ownHome) {
			out[l.User] = q
		}
	}
	return out
}

// keptAgyReading is the reading kept of l, as of the refresh that made
// it: the last one the user asked for, not one put off this time.
func keptAgyReading(l Login) SubscriptionQuota {
	q := keepLast(cutShort(l, errAgyNotAsked), l.User)
	q.ReadWhenAsked = q.AsOf != nil
	return q
}

// isAgyCard is whether q is agy-cli's or agy-tui's card: agy's usage
// routes nothing (ToldRouting). The prefix is checked first: PluginID
// reads the saved custom providers.
func isAgyCard(q SubscriptionQuota) bool {
	return strings.HasPrefix(q.Provider, "agy-") && UsageReadWhenAsked(q.Provider)
}

// agyCLIPlugin is agy-cli's plugin provider, when it is here.
func agyCLIPlugin() (plugin.Provider, bool) { return cachedPluginProvider(agyCLIID) }

// cachedPluginProvider is the plugin provider id, when it is here.
func cachedPluginProvider(id string) (plugin.Provider, bool) {
	for _, pp := range plugin.Cached() {
		if pp.ID == id {
			return pp, true
		}
	}
	return plugin.Provider{}, false
}

// agyTUICardFetches are agy-tui's cards, one for each account. agy-tui
// runs each account's agy in that account's own home, so a refresh of
// its card the user asked for reads the account it is of (every one, for
// a refresh naming none), each through its own `agy usage`; otherwise
// each account shows what was kept of it, or that it is read when the
// user refreshes it. Only a refresh asks agy (swag15183972801 on X asked
// where agy-tui's quota is).
func agyTUICardFetches(ctx context.Context, via func(string) context.Context, hidden map[string]bool) []cardFetch {
	pp, ok := cachedPluginProvider(agyTUIID)
	if !ok || hidden[PluginID(pp.ID)] || hidden[pp.ID] {
		return nil
	}
	ls := pluginAskableLogins(pp)
	face := pluginCardFace(pp)
	named := func(q SubscriptionQuota, user string) SubscriptionQuota {
		q.Name, q.Icon, q.User = face.name, face.icon, user
		return q
	}
	r, refresh := agyRefreshed(ctx, pp)
	var out []cardFetch
	for _, l := range ls {
		switch {
		case !refresh:
			q := keptAgyTUIReading(l)
			out = append(out, cardFetch{read: func() SubscriptionQuota { return named(q, l.User) }})
		case r.user == "" || strings.EqualFold(l.User, r.user):
			forgetLoginReading(l)
			out = append(out, cardFetch{l, func() SubscriptionQuota {
				awaitTurn(ctx, l)
				rctx := context.WithValue(via(PluginID(pp.ID)), agyAskedKey{}, true)
				// each its own agy, usageReadsAtOnce at a time, each from
				// when it has its slot as long as any account's read
				rctx, release, _ := takeUsageSlot(rctx, l)
				rctx, cancel := context.WithTimeout(rctx, subscriptionTimeout)
				defer cancel()
				context.AfterFunc(rctx, release)
				q := readNow(namedFor(l, pluginLoginQuota(rctx, l)))
				return named(agyKeep(rctx, pp, l.User, q), l.User)
			}})
		}
	}
	return out
}

// keptAgyTUIUsage is what was kept of agy-tui's accounts ls, asking no
// one: each account's last reading the user asked for, or that it is
// read when they refresh it.
func keptAgyTUIUsage(ls []Login) map[string]SubscriptionQuota {
	out := map[string]SubscriptionQuota{}
	for _, l := range ls {
		out[l.User] = keptAgyTUIReading(l)
	}
	return out
}

// keptAgyTUIReading is keptAgyReading of an agy-tui account.
func keptAgyTUIReading(l Login) SubscriptionQuota {
	q := keepLast(cutShort(l, errAgyTUINotAsked), l.User)
	if l.Plan != "" {
		q.Plan = l.Plan
	}
	q.ReadWhenAsked = q.AsOf != nil
	return q
}
