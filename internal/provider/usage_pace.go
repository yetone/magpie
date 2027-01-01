package provider

import (
	"context"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yetone/magpie/internal/settings"
)

// When each account's allowance is asked for.
//
// Every read of a subscription's accounts used to ask for all of them in
// the same second, once a minute with a page open and every three minutes
// with the menu bar's number on. Two or more accounts of one vendor are
// now asked one after another, and one nobody is using is asked less
// often than the one in use.
//
// A pass is one look at several accounts (the Usage page's, routing's, the
// editor's). plan gives each account it reads a turn: those in use first
// and at once, the rest usageGap apart. Each still reads by itself, so a
// slow account holds back none after it, and a whole pass has asked
// everyone within usageSpread however many there are. An account read on
// its own (one card's refresh, the switch when one runs out) takes no
// turn, nor do those a command reads (Together), nor Claude, whose accounts
// magpie asks nobody about by itself.
var (
	usageGap    = pacedOutsideTests(1200 * time.Millisecond)
	usageSpread = 8 * time.Second
)

// pacedOutsideTests is d, and nothing under a test: one that is about the
// turns sets a gap of its own, and the others read as if there were none.
func pacedOutsideTests(d time.Duration) time.Duration {
	if testing.Testing() {
		return 0
	}
	return d
}

// usagePass is one look at several accounts, carried by the ctx of its
// reads (inPass).
type usagePass struct {
	// idle has an account not in use read only every so often
	// (usageIdleEvery); otherwise all of them are read
	idle bool
	// since is how long before this pass the one before it began, as good
	// a guess as any of when the next one comes
	since time.Duration

	turns map[string]usageTurn // by loginKey; written by plan alone

	mu   sync.Mutex
	rush chan struct{} // closed: someone is waiting for all of it (hurry)
	// waited is when the first who waited for it did (hurry)
	waited time.Time
}

// usageTurn is when a pass reads an account.
type usageTurn struct {
	at   time.Time
	kept bool // not due: the reading there is stands
	late bool // after the accounts in use
}

type togetherKey struct{}

// Together is ctx for the reads of a command that prints nothing until
// every account has answered (magpie quota, magpie accounts): they are all
// asked at once, with no turns.
func Together(ctx context.Context) context.Context {
	return context.WithValue(ctx, togetherKey{}, true)
}

func together(ctx context.Context) bool {
	on, _ := ctx.Value(togetherKey{}).(bool)
	return on
}

// PaceForTest gives the accounts turns in a test, gap apart and all within
// spread.
func PaceForTest(gap, spread time.Duration) (restore func()) {
	oldGap, oldSpread := usageGap, usageSpread
	usageGap, usageSpread = gap, spread
	return func() { usageGap, usageSpread = oldGap, oldSpread }
}

type usagePassKey struct{}

func inPass(ctx context.Context, p *usagePass) context.Context {
	return context.WithValue(ctx, usagePassKey{}, p)
}

// turnOf is the turn ctx's pass gave the account l, false when it takes
// none.
func turnOf(ctx context.Context, l Login) (usageTurn, bool) {
	p := passOf(ctx)
	if p == nil {
		return usageTurn{}, false
	}
	t, ok := p.turns[loginKey(l)]
	return t, ok
}

// awaitTurn waits for l's turn in ctx's pass, if it has one. As while a
// read waits for its slot, a refresh's time for its reads doesn't run.
func awaitTurn(ctx context.Context, l Login) {
	if t, ok := turnOf(ctx, l); ok {
		defer queued(ctx)()
		passOf(ctx).wait(ctx, t.at)
	}
}

// passOf is ctx's pass, nil when it has none.
func passOf(ctx context.Context) *usagePass {
	p, _ := ctx.Value(usagePassKey{}).(*usagePass)
	return p
}

// hurried closes once hurry is called.
func (p *usagePass) hurried() chan struct{} {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.rush == nil {
		p.rush = make(chan struct{})
	}
	return p.rush
}

// hurry has every account of the pass still to come read now: something
// waits for them all.
func (p *usagePass) hurry() {
	if p == nil {
		return
	}
	c := p.hurried()
	p.mu.Lock()
	defer p.mu.Unlock()
	select {
	case <-c:
	default:
		p.waited = time.Now()
		close(c)
	}
}

// waitLeft is how long one who asks now still waits for the pass: what is
// left of firstWait since the first who waited for it did. Each ask once
// waited all of it, so a page or a request that asked an account's
// allowance once a model waited 3 s again each time: 13 to 19 s for the
// Settings page (AXmake110 on X, #12168), and a request held past half a
// minute (#6227).
func (p *usagePass) waitLeft() time.Duration {
	if p == nil {
		return firstWait
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.waited.IsZero() {
		return firstWait
	}
	return firstWait - time.Since(p.waited)
}

// late is whether l is read after the accounts in use.
func (p *usagePass) late(l Login) bool { return p != nil && p.turns[loginKey(l)].late }

// loginKey is what an account's reading is kept under (loginUsageCache).
func loginKey(l Login) string { return l.Agent + "/" + strings.ToLower(l.User) }

// wait waits until at, the turn of an account of the pass, or until ctx
// ends or the pass is hurried.
func (p *usagePass) wait(ctx context.Context, at time.Time) {
	d := time.Until(at)
	if d <= 0 {
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
	case <-p.hurried():
	case <-ctx.Done():
	}
}

// usageFreshFor is how long a reading stands for the next pass: a minute,
// less the time a pass takes. The last account's reading is that much
// younger than the first's, and would otherwise be left out of the next
// pass and read in one of its own a few seconds later.
func usageFreshFor() time.Duration { return time.Minute - usageSpread }

// plan gives the accounts ls their turns, before any of them is read. It
// says whether one was left as it is for not being in use.
func (p *usagePass) plan(ctx context.Context, ls []Login) (left bool) {
	if usageGap <= 0 || len(ls) < 2 || holding(ctx) || together(ctx) {
		return false
	}
	select {
	case <-p.hurried():
		return false
	default:
	}
	agents, hosts := map[string][]Login{}, map[string][]Login{}
	for _, l := range ls {
		if l.Agent == "claude" {
			continue
		}
		agents[l.Agent] = append(agents[l.Agent], l)
		hosts[usageHost(l)] = append(hosts[usageHost(l)], l)
	}
	now, used := loginNow(), map[string]bool{}
	served, every := LastServed(), usageIdleEvery()
	for agent, of := range agents {
		for _, l := range usageInUse(agent, of, served, now) {
			used[loginKey(l)] = true
		}
	}
	was := map[string]loginUsageEntry{}
	reading := map[string]bool{}
	loginUsageCache.Lock()
	for _, l := range ls {
		k := loginKey(l)
		if e, ok := loginUsageCache.m[k]; ok {
			was[k] = e
		}
		reading[k] = loginUsageCache.pending[k] != nil
	}
	loginUsageCache.Unlock()
	turns := map[string]usageTurn{}
	for host, of := range hosts {
		var due []string
		for _, l := range of {
			k := loginKey(l)
			if reading[k] {
				continue // joined, not asked again
			}
			e, ok := was[k]
			switch {
			case !ok || e.at.IsZero():
			case now.Sub(e.at) < usageFreshFor():
				turns[k] = usageTurn{kept: true}
				continue
			case p.idle && !used[k] && !p.idleDue(e, every, now):
				turns[k] = usageTurn{kept: true}
				left = true
				continue
			}
			due = append(due, k)
		}
		// those in use, then the one read longest ago
		slices.SortStableFunc(due, func(a, b string) int {
			if used[a] != used[b] {
				if used[a] {
					return -1
				}
				return 1
			}
			return was[a].at.Compare(was[b].at)
		})
		first := 0
		for _, k := range due {
			if used[k] {
				first++
			}
		}
		start := time.Now()
		for i, at := range takeTurns(host, due, first, start) {
			turns[due[i]] = usageTurn{at: at, late: i >= first && at.After(start)}
		}
	}
	p.turns = turns
	return left
}

// idleDue is whether an account not in use, last read as e, is read in
// this pass: it would be older than every by the next one, its last read
// failed, or a window of it has started again since.
func (p *usagePass) idleDue(e loginUsageEntry, every time.Duration, now time.Time) bool {
	if e.read.Error != "" || e.read.ReadError != "" || e.read.AsOf != nil {
		return true
	}
	for _, w := range e.q.Windows {
		if w.ResetsAt != nil && w.ResetsAt.After(e.at) && !w.ResetsAt.After(now) {
			return true
		}
	}
	return now.Sub(e.at)+min(max(p.since, time.Minute), every) >= every
}

// usageComing are the turns given out and not yet come, by account, so
// two passes that overlap (the Usage page's and routing's) read an account
// once and don't ask for two in the same second.
var usageComing struct {
	sync.Mutex
	m map[string]comingTurn
}

type comingTurn struct {
	host string
	at   time.Time
}

// takeTurns gives keys, accounts of one vendor's host, their turns from
// now: the first ones, in use, a gap apart from now on whatever else is
// coming; each other a gap after the last turn given out, or the turn it
// has already. The gap is usageGap, or less with many accounts: the last
// turn is within usageSpread.
func takeTurns(host string, keys []string, first int, now time.Time) []time.Time {
	if len(keys) == 0 {
		return nil
	}
	gap := min(usageGap, usageSpread/time.Duration(len(keys)))
	c := &usageComing
	c.Lock()
	defer c.Unlock()
	if c.m == nil {
		c.m = map[string]comingTurn{}
	}
	last := now.Add(-gap)
	for k, t := range c.m {
		switch {
		case !t.at.After(now):
			delete(c.m, k)
		case t.host == host && t.at.After(last):
			last = t.at
		}
	}
	out := make([]time.Time, len(keys))
	for i, k := range keys {
		mine, has := c.m[k]
		at := last.Add(gap)
		switch {
		case i < first:
			at = now.Add(time.Duration(i) * gap)
			if has && mine.at.Before(at) {
				at = mine.at
			}
		case has:
			at = mine.at
		case at.After(now.Add(usageSpread)):
			at = now.Add(usageSpread)
		}
		if at.After(last) {
			last = at
		}
		if at.After(now) {
			c.m[k] = comingTurn{host: host, at: at}
		}
		out[i] = at
	}
	return out
}

// How old the number of an account not in use may get: usageIdleShown with
// the cards in sight or an alert set, usageIdleAge otherwise. The account
// in use is read as often as ever.
const (
	usageIdleAge   = 15 * time.Minute
	usageIdleShown = 5 * time.Minute
)

// usageSeen is when the cards were last asked for by something that shows
// them (UsageSeen), in UnixNano.
var usageSeen atomic.Int64

// usageSeenFor is how long after UsageSeen the cards count as in sight:
// a page that shows them asks again every minute.
const usageSeenFor = 90 * time.Second

// UsageSeen notes that the accounts' cards are being shown now (the
// window's pages, the menu bar's panel, the terminal's).
func UsageSeen() { usageSeen.Store(loginNow().UnixNano()) }

// usageIdleEvery is how often an account not in use is read now: no less
// often than the user has every allowance read (QuotaEvery).
func usageIdleEvery() time.Duration {
	every := usageIdleAge
	seen := loginNow().UnixNano() - usageSeen.Load()
	if seen < int64(usageSeenFor) || quotaAlertsOn(settings.Shared()) {
		every = usageIdleShown
	}
	if set := QuotaEvery(); set > 0 {
		every = min(every, set)
	}
	return every
}

// usageWanted is when something last asked for an account's number that
// it found too old (wantUsage), by lastQuotas' key.
var usageWanted struct {
	sync.Mutex
	at map[string]time.Time
}

// usageWantedFor is how long that has the account read as one in use: the
// pass it begins, or the one after.
const usageWantedFor = 2 * time.Minute

// wantUsage has the next pass read provider's account user, though it
// isn't in use: a gateway key's limit goes by a window of it.
func wantUsage(provider, user string) {
	usageWanted.Lock()
	defer usageWanted.Unlock()
	if usageWanted.at == nil {
		usageWanted.at = map[string]time.Time{}
	}
	usageWanted.at[strings.ToLower(provider)+"/"+strings.ToLower(user)] = loginNow()
}

func usageIsWanted(l Login, now time.Time) bool {
	usageWanted.Lock()
	defer usageWanted.Unlock()
	at, ok := usageWanted.at[strings.ToLower(loginProvider(l))+"/"+strings.ToLower(l.User)]
	return ok && now.Sub(at) < usageWantedFor
}

// usageServedFor is how long after it last answered an account still
// counts as in use.
const usageServedFor = 15 * time.Minute

// usageInUse are the accounts ls of agent's whose number has to be as
// fresh as it can be: the one the agent is signed in to, those the gateway
// has used lately, the last one it used and the one it would go to next,
// those the menu bar shows, and those a key's limit goes by (wantUsage).
// The first one when there is none.
func usageInUse(agent string, ls []Login, served map[string]time.Time, now time.Time) []Login {
	at := func(l Login) time.Time {
		return served[loginProvider(l)+"@"+strings.ToLower(l.User)]
	}
	var last time.Time
	for _, l := range ls {
		if t := at(l); t.After(last) {
			last = t
		}
	}
	next := inUseOf(ls, loginRoom(agent))
	picked := settings.Ref().TrayUsages
	var out []Login
	for _, l := range ls {
		t := at(l)
		if l.Active || l.first ||
			!t.IsZero() && (t.Equal(last) || now.Sub(t) < usageServedFor) ||
			next != "" && strings.EqualFold(l.User, next) || usageIsWanted(l, now) ||
			slices.Contains(picked, QuotaCardID(SubscriptionQuota{Provider: loginProvider(l), User: l.User})) {
			out = append(out, l)
		}
	}
	if len(out) == 0 {
		return ls[:min(1, len(ls))]
	}
	return out
}

type pacedKey struct{}

// paced is ctx for fetching the models of a vendor's accounts with nobody
// waiting for them: those behind the one in use a gap apart (spaceAsk).
func paced(ctx context.Context) context.Context {
	return context.WithValue(ctx, pacedKey{}, true)
}

// spaceAsk waits before the next of the n asks a paced ctx makes of one
// vendor, as takeTurns has the turns of n accounts, and no time without
// one. False when ctx ended.
func spaceAsk(ctx context.Context, n int) bool {
	if on, _ := ctx.Value(pacedKey{}).(bool); on && usageGap > 0 {
		new(usagePass).wait(ctx, time.Now().Add(min(usageGap, usageSpread/time.Duration(n))))
	}
	return ctx.Err() == nil
}
