package provider

// agy's usage, read when the user asks for it. magpie reads none of
// Antigravity's usage on its own (usageWithheld): no account row, routing,
// warm-up or quota history asks agy for it, and agy-cli's card only the
// account agy is on, every ten minutes, where agy has `agy usage`
// (agy_auto_read.go). Google's Antigravity team asked third-party tools to
// run agy through ACP or its headless `-p` (plugins#1824), so a refresh of
// agy-cli's card or account row, or `magpie quota refresh agy-cli`, reads
// once: the account agy is signed in to and no other, through agy's own
// /usage alone (the plugin's printOnly: `agy usage` on agy 1.5.22 and
// later, `agy -p /usage` before, never agy acp or agy's TUI). The reading
// is kept (keepLast) and shown, as of when it was read, until the next.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/update"
)

// agyPrintOnlyMin is the first agy-cli that reads with `agy -p /usage`
// alone when asked so (printOnly); an older one could start agy acp or
// agy's TUI for it, so it isn't asked.
const agyPrintOnlyMin = "0.1.186"

// errAgyNotAsked is what agy-cli's card and account rows say between the
// readings the user asks for: keepLast shows the one kept under it.
var errAgyNotAsked = errors.New("not read yet: magpie reads allowances only when you ask (for agy, of the account it is on: refresh it)")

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

// errAgyNotOn is a refresh of an account agy isn't signed in to: only
// that one's usage is read.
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
	s := MarkAgyOn(ls)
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
// asked for, the one reading of the account agy is on; otherwise what was
// kept of each account, the one agy is on read every agyAutoReadEvery
// where agy has `agy usage` (agyAutoReading), else saying it is read when
// the user refreshes it.
func agyCardFetches(ctx context.Context, via func(string) context.Context, hidden map[string]bool) []func() SubscriptionQuota {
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
		return []func() SubscriptionQuota{func() SubscriptionQuota {
			q, user := agyAskedCard(via(PluginID(pp.ID)), pp, ls, r.user)
			return named(q, user)
		}}
	}
	on, _ := agyOnAmong(ls)
	var out []func() SubscriptionQuota
	for user, q := range keptAgyUsage(ls) {
		if on.User != "" && strings.EqualFold(user, on.User) {
			// where agy has `agy usage`, magpie reads it by itself
			// (agy_auto_read.go)
			ctx := via(PluginID(pp.ID))
			out = append(out, func() SubscriptionQuota { return named(agyAutoReading(ctx, pp, on), user) })
			continue
		}
		out = append(out, func() SubscriptionQuota { return named(q, user) })
	}
	return out
}

// agyAskedCard is the reading a refresh of agy-cli's card makes, and the
// account it is of: the account agy is on, read once, as printOnly. A
// refresh of another account, or with agy's account unknown, reads
// nothing and says why.
func agyAskedCard(ctx context.Context, pp plugin.Provider, ls []Login, user string) (SubscriptionQuota, string) {
	on, why := agyOnAmong(ls)
	refused := func(l Login, err string) (SubscriptionQuota, string) {
		q := keptAgyReading(l)
		if q.AsOf == nil {
			q.Error = err
		} else {
			q.ReadError = err // the reading kept stands, and why none was made
		}
		return q, l.User
	}
	if user != "" && !strings.EqualFold(user, on.User) {
		l := Login{Agent: pluginAgent(pp), User: user}
		for _, x := range ls {
			if strings.EqualFold(x.User, user) {
				l = x
			}
		}
		if why == "" {
			why = errAgyNotOn
		}
		return refused(l, why)
	}
	if why != "" {
		return SubscriptionQuota{Provider: PluginID(pp.ID), Windows: []QuotaWindow{}, Error: why}, user
	}
	if agyPluginOld(pp) {
		return refused(on, errAgyPluginOld)
	}
	forgetLoginReading(on)
	agyAutoAsked(on.User, time.Now())
	rctx := context.WithValue(ctx, agyAskedKey{}, true)
	q := readNow(namedFor(on, pluginLoginQuota(rctx, on)))
	agyAskedRoom(pp, on.User, q)
	return keepReading(rctx, q, on.User), on.User
}

// agyAskedRoom tells the gateway (OnEased) what a reading the user asked
// for found room for: routing reads none of agy's usage (usageWithheld),
// so a refusal agy timed (Resets in 115h) was held till that time though
// the plan was upgraded and the user's refresh showed the room (mayne_wong
// on X). A model the reading finds room for is asked once again; one it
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
// each account's last reading, as of when it was made, and the account
// agy is on, which says it is read when the user refreshes it.
func keptAgyUsage(ls []Login) map[string]SubscriptionQuota {
	on, _ := agyOnAmong(ls)
	out := map[string]SubscriptionQuota{}
	for _, l := range ls {
		q := keptAgyReading(l)
		isOn := on.User != "" && strings.EqualFold(l.User, on.User)
		if isOn {
			q = agyAutoShown(l)
		}
		if q.AsOf != nil || isOn {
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

// isAgyCard is whether q is agy-cli's or agy-tui's card: agy's usage,
// read only when the user asks, keeps no history (noteCardHistory) and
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
func agyTUICardFetches(ctx context.Context, via func(string) context.Context, hidden map[string]bool) []func() SubscriptionQuota {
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
	var out []func() SubscriptionQuota
	for _, l := range ls {
		switch {
		case !refresh:
			q := keptAgyTUIReading(l)
			out = append(out, func() SubscriptionQuota { return named(q, l.User) })
		case r.user == "" || strings.EqualFold(l.User, r.user):
			out = append(out, func() SubscriptionQuota {
				forgetLoginReading(l)
				rctx := context.WithValue(via(PluginID(pp.ID)), agyAskedKey{}, true)
				q := readNow(namedFor(l, pluginLoginQuota(rctx, l)))
				agyAskedRoom(pp, l.User, q)
				return named(keepReading(rctx, q, l.User), l.User)
			})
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
	q.ReadWhenAsked = q.AsOf != nil
	return q
}
