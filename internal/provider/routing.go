package provider

// Routing: how the gateway spreads requests over the keys or accounts a
// provider has on (see Provider.Routing). Choosing by use needs to know the
// use without waiting for it, so a subscription's allowance is read from
// what was fetched last, and fetched again behind the request when it has
// gone stale — or when an account says it has run out.

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/lazyre"
)

// The routings besides the default, smart, in order.
const (
	Ordered   = "order"
	Rotate    = "rotate"
	LeastUsed = "usage"
	Pace      = "pace"
	// Weighted spreads a provider's requests over its keys by each key's
	// weight (KeyAccount.Weight, #841), or a subscription's over its
	// accounts by each account's (AccountWeights), smoothly: 3 and 1 go
	// a, a, b, a…
	Weighted = "weight"
	// FreeFirst spends what costs nothing first: the models its vendor
	// serves at no cost to the subscription's allowance or credits, before
	// the ones that spend it (routes.FreeFirst).
	FreeFirst = "free"
	// Fastest goes by speed: the one that has answered the model fastest
	// lately — first token, then how fast it wrote — first; one not
	// measured lately gets a turn now and then to be (routes.Fastest).
	Fastest = "fast"
	// Cheapest goes by price: the member whose model costs least at the
	// request's time first — its vendor's peak hours and the provider's
	// rate windows read then — those alike in their listed order
	// (routes.Cheapest). A group's only: a provider's keys and accounts
	// all bill its one price.
	Cheapest = "cheap"
	// Drain stays on one key or account until it is used up, then goes
	// on to the next in the listed order, and stays on that one: one
	// before it that renews meanwhile doesn't take its requests back
	// (dzxx0496 on Discord; routes.Drain).
	Drain = "drain"
	// PaceDrain picks the key or account as Pace does, the one with the
	// most left per hour until it renews, and then stays on it as Drain
	// does until it is used up or refused, when it picks again
	// (guhailin3 on X; routes.PaceDrain).
	PaceDrain = "pace-drain"
	// FreeExpiring spends free quota before paid, the free quota that is
	// lost soonest first: a free account (FreePlan, or a model that costs
	// nothing there, FreeModel) at its next reset or its credits' expiry,
	// then the paid ones as Smart orders them, and the used up last
	// (routes.FreeExpiring; wowbbs on Discord: five check-in accounts of
	// WorkBuddy, MiniMax, Trae and Qoder in one group). A group's only.
	FreeExpiring = "expiring"
	// FreeCheapest spends free quota first as FreeExpiring does, the
	// soonest lost first, then the paid by price as Cheapest prices them,
	// the cheapest first and, of those that cost the same, the one whose
	// quota is lost soonest (routes.FreeCheapest; aaron0x10 on X). A
	// group's only.
	FreeCheapest = "free-cheap"
	// SmallFirst sends a request to the member with the smallest context
	// window that holds it, so the big ones are kept for long requests
	// (routes.SmallFirst; yg6888 on X: Composer's 200K and Grok 4.7's
	// 256K never answered in a group of 1M models under Smart). Members
	// too small are left out as under every routing (roomy). A group's
	// only: a provider's keys and accounts serve one window.
	SmallFirst = "fit"
)

// FreePlan says whether an account's plan, as its vendor or plugin names
// it, is a free one: "Free", "Free plan", a trial. FreeExpiring spends
// such an account's quota before a paid one's.
func FreePlan(plan string) bool {
	p := strings.ToLower(plan)
	for _, w := range []string{"free", "trial", "免费", "试用", "體驗", "体验"} {
		if strings.Contains(p, w) {
			return true
		}
	}
	return false
}

// pluginRouting is a routing a plugin serves: "<plugin>/<name>".
var pluginRouting = lazyre.New(`^[A-Za-z0-9._-]+/[A-Za-z0-9][A-Za-z0-9._-]*$`)

// PluginRouting says whether routing is one a plugin serves,
// "<plugin>/<name>" (a JS gateway plugin's strategies). providers.json
// keeps one as saved, served now or not: one no plugin serves is tried in
// its listed order.
func PluginRouting(routing string) bool { return pluginRouting.MatchString(routing) }

// GroupRouting says whether routing is one a routing group can be routed
// by besides Smart (""): a built-in one, Manual, Dynamic, or a plugin's.
func GroupRouting(routing string) bool {
	switch routing {
	case Ordered, Rotate, LeastUsed, Pace, Weighted, FreeFirst, Fastest, Cheapest, Drain, PaceDrain, FreeExpiring, FreeCheapest, SmallFirst, Manual, Dynamic:
		return true
	}
	return PluginRouting(routing)
}

// SetRouting changes how a provider's requests spread over its keys or
// accounts.
func SetRouting(id, routing string) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	p.Routing = routing
	return Save(*p)
}

// SetSink sends a provider's keys or accounts rate limited with quota
// left to the back of its order, or lets them keep their place
// (Provider.Sink).
func SetSink(id string, sink bool) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	p.Sink = sink
	return Save(*p)
}

// SetUseFirst puts a provider's keys or accounts ahead of the other
// providers' where Smart weighs them together, or back in Smart's own
// order (Provider.UseFirst).
func SetUseFirst(id string, on bool) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	p.UseFirst = on
	return Save(*p)
}

// SetNoStandIn keeps another model's request off a provider, or lets it
// stand in for any again (Provider.NoStandIn).
func SetNoStandIn(id string, on bool) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	p.NoStandIn = on
	return Save(*p)
}

// SetCapStop has a subscription answer 429 while every account is held at
// its usage cap, rather than go on to its fallbacks (Provider.CapStop), or
// go on to them again.
func SetCapStop(id string, on bool) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	p.CapStop = on
	return Save(*p)
}

// SetCapCareful has a subscription's capped accounts read again near
// their cap and held while their usage can't be told
// (Provider.CapCareful), or go by the last reading again.
func SetCapCareful(id string, on bool) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	p.CapCareful = on
	return Save(*p)
}

// SetCountFree has every model of a provider count as free for the
// routings that weigh it, or go by its vendor's word again
// (Provider.CountFree).
func SetCountFree(id string, on bool) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	p.CountFree = on
	return Save(*p)
}

// SetKeepLogin keeps Codex or Claude Code signed in to the account the
// user made first (Provider.KeepLogin), or lets magpie move it on again.
// Either way it is no longer kept on one of the user's choosing
// (KeepLoginAs): it is signed in to the first again.
func SetKeepLogin(id string, keep bool) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	if p.Account == nil || p.Account.Agent != p.ID || !slices.Contains(switchedAgents, p.ID) {
		return fmt.Errorf("magpie doesn't sign %s in to another of its accounts", p.Name)
	}
	if keep && p.SwitchOnly {
		return errSwitchOnly(*p)
	}
	if keep && claudeApart(p.ID) {
		return errClaudeIsolated
	}
	chosen := p.keepsLogin() && p.KeepLoginAs != ""
	p.KeepLogin, p.KeepLoginAs = keep, ""
	if err := Save(*p); err != nil {
		return err
	}
	// switching on again asks for the sign-in to be moved on: an account
	// the user signed it in to by hand is held no longer (noteSignIn)
	defer switchAskedFor(p.ID)
	if chosen {
		return signInToFirst(p.ID)
	}
	return nil
}

// SetSwitchOnly has magpie only move Codex's, Claude Code's or agy's own
// sign-in between its accounts (Provider.SwitchOnly): Codex's requests
// never sent through the gateway for account failover, Claude's and
// Antigravity CLI's accounts serving no request through the gateway
// (KeptToAgent). Antigravity (agy TUI)'s accounts, each with a home of its
// own, go on serving. agy has one sign-in, so one of agy-cli and agy-tui
// switches it: ticked for one, the other's is unticked. Off, each is as
// before.
func SetSwitchOnly(id string, on bool) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	agy := agySwitchable(p)
	if !agy && (p.Account == nil || p.Account.Agent != p.ID || p.ID != "codex" && p.ID != "claude") {
		return fmt.Errorf("magpie doesn't route %s's own requests for account failover", p.Name)
	}
	if on && p.ID == "claude" && p.Isolated {
		return errClaudeIsolated
	}
	p.SwitchOnly = on
	if on {
		// moving the sign-in is then all magpie is asked to do: an
		// account the user signed it in to by hand is held no longer
		defer switchAskedFor(p.ID)
	}
	if !on && agy {
		// ticked again, it starts off: switching by itself is asked for
		// each time (#1908)
		p.AutoSwitch = false
	}
	if agy {
		defer forgetAgyOn() // AgyOnHeld reads the keyring again once ticked
	}
	if on && agy {
		other := agyTUIID
		if p.ID == agyTUIID {
			other = agyCLIID
		}
		if o, err := Find(other); err == nil && o.IsPlugin() && o.SwitchOnly {
			o.SwitchOnly, o.AutoSwitch = false, false
			if err := Save(*o); err != nil {
				return err
			}
		}
	}
	return Save(*p)
}

// AutoSwitchOn reports the automatic switch in force. Codex and Claude
// Code configurations saved before the choice existed (#8542; Claude's,
// xiaoyumuxi on Discord) had none, and keep #1907's automatic switch.
// agy keeps its off-by-default choice (#1908).
func (p *Provider) AutoSwitchOn() bool {
	if slices.Contains(switchedAgents, p.ID) {
		return !p.AutoSwitchSet || p.AutoSwitch
	}
	return p.AutoSwitch
}

// autoSwitchOn says whether magpie moves agent's own sign-in (Codex's or
// Claude Code's) to another account by itself. Only under SwitchOnly can
// the user turn it off here; outside it the switch is KeepLogin, and the
// ordinary failover and sign-in rules are unchanged.
func autoSwitchOn(agent string) bool {
	for _, p := range storedProviders() {
		if p.ID == agent {
			return !p.SwitchOnly || p.AutoSwitchOn()
		}
	}
	return true
}

// SetAutoSwitch has magpie move Codex's or Claude Code's sign-in, or sign
// agy in, to the next account with room by itself. Codex's and Claude
// Code's explicit choice also works as an off switch under Only switch,
// while their account rows remain the manual pick: a user who wants one
// account used up before another is never moved off it (xiaoyumuxi on
// Discord). agy keeps its #1908 off-by-default choice.
func SetAutoSwitch(id string, on bool) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	if slices.Contains(switchedAgents, p.ID) && p.Account != nil && p.Account.Agent == p.ID {
		if on && !p.SwitchOnly {
			return fmt.Errorf("turn on \"Only switch %s's sign-in\" first: magpie switches %s's account by itself only then", loginAgentName(p.ID), loginAgentName(p.ID))
		}
		p.AutoSwitch, p.AutoSwitchSet = on, true
		return Save(*p)
	}
	if !agySwitchable(p) {
		return fmt.Errorf("magpie switches no sign-in of %s's by itself this way", p.Name)
	}
	if on && !p.SwitchOnly {
		return fmt.Errorf("tick \"Only switch agy's sign-in\" under %s first: magpie switches agy's own account only then", p.Name)
	}
	p.AutoSwitch = on
	return Save(*p)
}

// SwitchSoonest is the SwitchNext that moves the sign-in to the account
// whose longest allowance resets soonest: what it has left is lost first.
const SwitchSoonest = "soonest"

// SetSwitchNext is which account magpie moves Codex's or Claude Code's
// sign-in to when the one it is on is spent, under Only switch: "" the
// next in the list's order, SwitchSoonest the one whose longest allowance
// resets soonest (nidhogg1024 on X). Without Only switch the accounts'
// Routing says which takes the requests, so it can't be set there.
func SetSwitchNext(id, next string) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	if !slices.Contains(switchedAgents, p.ID) || p.Account == nil || p.Account.Agent != p.ID {
		return fmt.Errorf("magpie switches no sign-in of %s's by itself this way", p.Name)
	}
	if next != "" && next != SwitchSoonest {
		return fmt.Errorf("unknown order %q: use %q, or none for the list's order", next, SwitchSoonest)
	}
	if next != "" && !p.SwitchOnly {
		return fmt.Errorf("turn on \"Only switch %s's sign-in\" first: without it the accounts' Routing says which is used", loginAgentName(p.ID))
	}
	p.SwitchNext = next
	return Save(*p)
}

// soonest says whether the sign-in is moved to the account whose longest
// allowance resets soonest: only under SwitchOnly, whatever was chosen
// before that was unticked.
func (p *Provider) soonest() bool { return p.SwitchOnly && p.SwitchNext == SwitchSoonest }

// switchesSoonest is soonest for agent's subscription.
func switchesSoonest(agent string) bool {
	for _, p := range storedProviders() {
		if p.ID == agent {
			return p.soonest()
		}
	}
	return false
}

// SetRestartApp has magpie restart the Codex app's app-server when it
// changes Codex's account by itself, or leave the app on its account till
// it is restarted (Provider.RestartApp).
func SetRestartApp(id string, on bool) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	if p.ID != "codex" || p.Account == nil || p.Account.Agent != p.ID {
		return fmt.Errorf("magpie restarts no app of %s's", p.Name)
	}
	p.RestartApp = on
	return Save(*p)
}

// CodexRestartsApp is codexRestartsApp, for the agent package: a change
// of Codex's route magpie makes by itself restarts the Codex app's
// app-server (moving the chats it has open first, CodexBeforeAppEnd) only
// when it says so.
func CodexRestartsApp() bool { return codexRestartsApp() }

// codexRestartsApp is whether the user had magpie restart the Codex app's
// app-server for a change it makes by itself (Provider.RestartApp). While
// providers.json can't be read it is unknown, and the app is left be: a
// restart missed is the user's to make, one made shows as a crash.
var codexRestartsApp = func() bool {
	f, err := read()
	if err != nil {
		return false
	}
	for _, p := range f.Providers {
		if p.ID == "codex" {
			return p.RestartApp
		}
	}
	return false
}

// SwitchOnly reports whether magpie only moves agent's own sign-in between
// its accounts, sending none of its requests through the gateway for
// account failover (Provider.SwitchOnly). While providers.json can't be
// read the user's choice is unknown, and failover, magpie's own idea, is
// not taken up on it.
func SwitchOnly(agent string) bool {
	f, err := read()
	if err != nil {
		return true
	}
	for _, p := range f.Providers {
		if p.ID == agent {
			return p.SwitchOnly && !(p.ID == "claude" && p.Isolated)
		}
	}
	return false
}

// SetAffinity changes how long a provider's conversations stay with the key
// or account that answered them.
func SetAffinity(id, affinity string) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	p.Affinity = affinity
	return Save(*p)
}

var usedCache struct {
	sync.Mutex
	m       map[string]map[string]Allowance // agent → user → allowance
	at      map[string]time.Time
	loading map[string]chan struct{} // closed when the fetch in flight is done
	// renewed: the generation when an account's windows were started
	// again. Read/reset order cannot use the clock: two events can have
	// the same timestamp, even with its monotonic part.
	renewed    map[string]uint64
	generation uint64
	// seen: each account's windows as last read, and when, by
	// agent/user, kept through a reading that failed, for the next to be
	// told renewed by (renewedFrom)
	seen map[string]reading
	// stale: made stale (StaleAllowance) while a reading was out, by
	// agent; that reading was asked before an account said it was out,
	// so what it tells is kept only until the next ask reads again
	stale map[string]bool
	// passes: the reading out now of each agent's accounts (loading)
	passes map[string]*usagePass
	// named: generation as each account was last read by itself
	// (readNamed), by agent/user; a reading asked for before then doesn't
	// replace it
	named map[string]uint64
	// read: when each account's allowance was last read well, and whether
	// the last try failed, by agent/user (UsageRead)
	read map[string]readState
	// heard: accounts no reading has told the windows of (it failed, was
	// held, or named none) that a reply told them of, by agent/user
	// (NoteCodexLimits): known from that until a reading tells them
	heard map[string]heardOnly
}

// ForgetAllowances makes the next ask for any account's allowance read it
// afresh, for a caller whose accounts are others under the same names (a
// test's home): kept, an account past its cap in one test is held in the
// next (#12113). Call it with no reading out (ReadsOutEnded).
func ForgetAllowances() {
	c := &usedCache
	c.Lock()
	defer c.Unlock()
	clear(c.m)
	clear(c.at)
	clear(c.stale)
	clear(c.seen)
	clear(c.renewed)
	clear(c.named)
	clear(c.read)
	clear(c.heard)
}

// firstWait is how long a request waits for an agent's allowances the
// first time they are asked for, so the first requests after magpie
// starts are routed by them too; later ones never wait. It is counted from
// the first who waited, for all who ask before the reading is in
// (usagePass.waitLeft).
var firstWait = 3 * time.Second

// unwaited counts the callers under Unwaited.
var unwaited atomic.Int32

// Unwaited has Allowances answer from what is last known, without the
// first ask's wait, until release: for a caller that only asks whether a
// model is there, not which account a request goes to. Every agent's model
// list asks the gateway whether a model sees images, and the migrations at
// start read Pi's effort, which builds its list: each agent's first ask
// waited firstWait for its accounts' usage over the network, and magpie's
// gateway listened ~9 s after start.
func Unwaited() (release func()) {
	unwaited.Add(1)
	return sync.OnceFunc(func() { unwaited.Add(-1) })
}

// readsOut counts the allowance and usage reads a caller left running
// in the background (Allowances past firstWait, SubscriptionUsage with a
// stale copy to serve, a key's allowance, one account's reading its asker
// gave up on), for a test to wait for at its end: what such a read finds
// — Claude Code's sign-in in whatever home is set by then — lands in the
// next test's caches otherwise (#3174), and what it writes (an account's
// plan in logins.json) in a folder being removed (#10390). plugin.Settle
// waits for them too.
var readsOut struct {
	sync.Mutex
	n    int
	idle chan struct{} // closed when n drops to 0
}

// ReadsOutEnded waits up to within for the reads left out (readsOut) to
// end, and answers how many still run. For tests: a read a test of
// another package started (the gateway's, through KeyAllowance) runs on
// into the next test's home and its swapped globals otherwise (#9373).
func ReadsOutEnded(within time.Duration) int {
	deadline := time.After(within)
	for {
		readsOut.Lock()
		n, idle := readsOut.n, readsOut.idle
		readsOut.Unlock()
		if n == 0 {
			return 0
		}
		select {
		case <-idle:
		case <-deadline:
			return n
		}
	}
}

// goRead runs f as a read left out (readsOut).
func goRead(f func()) {
	readsOut.Lock()
	if readsOut.n == 0 {
		readsOut.idle = make(chan struct{})
	}
	readsOut.n++
	readsOut.Unlock()
	go func() {
		defer func() {
			readsOut.Lock()
			if readsOut.n--; readsOut.n == 0 {
				close(readsOut.idle)
			}
			readsOut.Unlock()
		}()
		f()
	}()
}

// Allowance is an account's allowance windows as last known.
type Allowance []Limit

// Limit is one window of an allowance.
type Limit struct {
	Used   float64       // share used, 0–100
	Resets time.Time     // zero when not known
	Span   time.Duration // how long the window runs; zero when not known
	Model  string        // the only models it counts, by a word in their ids
	// Amount of Of in Unit: the window's own count, used, when the vendor
	// counts it so (QuotaWindow.Amount)
	Amount, Of float64
	Unit       string
	matches    func(string) bool
	notModels  []string // QuotaWindow.notModels, when matches is all models but these
	partial    bool     // of a reading that may leave windows out (QuotaWindow.partial)
	Name       string   // QuotaWindow.Name: which window it is, one reading to the next (WindowCapID)
	// pool is the windows of the pool a model's own window draws on
	// (Antigravity's "Gemini · 7 days"), which hold the account at its
	// caps only (capLimits): routing goes on by the model's own window
	pool []Limit
	// beside is the account's windows of listed models a plugin shows and
	// sets aside, its own estimate of a free model's tokens (WorkBuddy
	// AI's): on each window alike, for FreeEnds alone. They tell when a
	// free model's quota is lost, never how much is used.
	beside []Limit
	// aside is set on a window set aside for routing (QuotaWindow.Aside)
	// that a cap the user set on it while it counted still holds the
	// account at (WindowCaps.own); it rides in pool, never in the
	// allowance itself
	aside bool
	// extra is set beside aside on a Claude account's extra usage
	// (QuotaWindow.Extra): its cap holds the account as
	// ClaudeNoExtraUsage would (Allowance.extraCapped), not outright
	extra bool
	// ResetRunsOut is when the reset the account spends by itself before
	// it runs out does (resetRunsOut): spent then, it starts this window
	// again — at Restarts, which routing takes for the window's renewal
	// when it is the sooner. Zero when none will be spent so.
	ResetRunsOut time.Time
	// RunsOut is when the soonest of what the window has left is lost,
	// apart from its reset (QuotaWindow.RunsOutAt): zero when not known.
	RunsOut time.Time
	// RunsOutLeft is how much, in Unit, is lost at RunsOut
	// (QuotaWindow.RunsOut): zero when not told
	RunsOutLeft float64
	// Outlasts is how much of what is left, in Unit, outlasts Resets
	// (QuotaWindow.Outlasts): zero when all of it is lost there
	Outlasts float64
	// Credits: the account goes on past this window on its credits
	// (QuotaWindow.Credits)
	Credits bool
	// Free: what is left in it was given for nothing (QuotaWindow.Free);
	// set on a window in pool too, which may be one set aside
	// (Allowance.FreeLeft)
	Free bool
	// Balance is how much is left in Unit, a wallet's reading with no
	// share (QuotaWindow.Balance); nil when not told
	Balance *float64
	// whole is what the whole window holds, as magpie reckoned it from
	// its own calls (QuotaWindow.Holds, else the last kept: KeptWhole);
	// nil when not known. ShortRatio weighs a short window by it.
	whole *WindowHolds
	// part is the whole window's share of the plan's month
	// (QuotaWindow.part); zero when not told
	part float64
	// ahead is until when the window is ahead of its pace, zero when it
	// isn't (QuotaWindow.AheadUntil); pace the line it was judged by, as
	// read at pacedAt
	ahead   time.Time
	pace    paceLine
	pacedAt time.Time
}

// OnCredits says whether the account goes on past its allowance on its
// credits, as its last reading says (a ChatGPT account holding them,
// QuotaWindow.Credits): a window used up doesn't stop it. Whether it is
// let spend them is the user's (CodexCredits).
func (a Allowance) OnCredits() bool {
	for _, l := range a {
		if l.Credits {
			return true
		}
	}
	return false
}

// WeekUsedUp says whether the allowance's week, a window of a day or more
// that counts every model, is used up at now, as its last reading says:
// weekUsedUp's rule (AutoUseCodexReset) on an allowance, credits or none.
func (a Allowance) WeekUsedUp(now time.Time) bool {
	for _, l := range a {
		if l.Span >= 24*time.Hour && l.Model == "" && l.matches == nil && l.Used >= 100 && l.Resets.After(now) {
			return true
		}
	}
	return false
}

// Restarts is when an auto-used reset starts the account's windows again,
// as the Codex reset about to run out is spent (expiringResetSpent):
// resetLead before it runs out, or now when the account is held up
// past then. What they have left then is lost, as at their own reset, so
// Use before expiry and Smart take it for their renewal when it comes sooner
// (#717, #718). Zero when none will be.
func (a Allowance) Restarts(now time.Time) time.Time {
	for _, l := range a {
		if !l.ResetRunsOut.IsZero() {
			stopped, back := a.heldUp()
			return expiringResetSpent(l.ResetRunsOut, now, stopped, back)
		}
	}
	return time.Time{}
}

// heldUp is usedUp and BackAt by an allowance: whether a window that
// stops the account, for every model, is used up, and when the last of
// those starts again (zero when one doesn't say).
func (a Allowance) heldUp() (stopped bool, back time.Time) {
	for _, l := range a {
		if l.Model != "" || l.matches != nil || l.Used < 100 {
			continue
		}
		if l.Resets.IsZero() {
			return true, time.Time{}
		}
		if !stopped || l.Resets.After(back) {
			back = l.Resets
		}
		stopped = true
	}
	return stopped, back
}

// restarted is when a window that renews at renews (zero: not known) is
// started again: at restart (Restarts) when that is the sooner.
func restarted(renews, restart time.Time) time.Time {
	if !restart.IsZero() && (renews.IsZero() || restart.Before(renews)) {
		return restart
	}
	return renews
}

func (l Limit) applies(model string) bool {
	return (l.Model == "" || strings.Contains(model, l.Model)) && (l.matches == nil || l.matches(model))
}

// Applies reports whether at least one window of a counts model. An
// allowance whose every window is scoped to other models (models or
// notModels, e.g. WorkBuddy AI's credits excluding a x0.00 free model)
// says nothing about what model has left.
func (a Allowance) Applies(model string) bool {
	model = strings.ToLower(model)
	for _, l := range a {
		if l.applies(model) {
			return true
		}
	}
	return false
}

// For is what an allowance leaves a request for model at now: the share
// used of the fullest window that counts it, and when those windows renew,
// the biggest first — the longest, the week before the five hours in it.
// A window whose reset has passed is empty again, its next reset not known.
func (a Allowance) For(model string, now time.Time) (used float64, renews []time.Time) {
	model = strings.ToLower(model)
	var ls []Limit
	for _, l := range a {
		if !l.applies(model) {
			continue
		}
		if !l.Resets.IsZero() && !l.Resets.After(now) {
			l.Used, l.Resets = 0, time.Time{}
		}
		used = max(used, l.Used)
		ls = append(ls, l)
	}
	sort.SliceStable(ls, func(i, j int) bool {
		if ls[i].Span != ls[j].Span {
			return ls[i].Span > ls[j].Span
		}
		return ls[i].Resets.After(ls[j].Resets)
	})
	for _, l := range ls {
		renews = append(renews, l.Resets)
	}
	return used, renews
}

// CapUsed is For's share over the windows that count model other than a
// budget known to run a day or longer: a rate cap (the five hours), or a
// window that doesn't say how long it runs. Smart and Use before expiry
// hold an account back at routes.LowShare of these only: a rate cap near
// full refuses the requests sent into it before the allowance is read
// again, while what a week has left is lost at its reset, so a week at
// 90% renewing today is spent first, not kept for last
// (ysicing_01858 on Discord). A window whose reset has passed is empty.
// Credits with no reset and no span that tell when they expire
// (Limit.RunsOut) are a budget too, not a rate cap: what is left is lost
// as they expire, so an account at 93% of them whose daily credits end
// this week is spent first, not kept behind one with a third left that
// keeps for months (bitssly, plugins#2298: 小浣熊's daily pool).
func (a Allowance) CapUsed(model string, now time.Time) float64 {
	used := 0.0
	a.routingLimits(model, func(l Limit) {
		if l.Span >= budgetSpan {
			return
		}
		if l.Span == 0 && l.Resets.IsZero() && !l.RunsOut.IsZero() {
			return // credits that expire on their own days: a budget
		}
		if !l.Resets.IsZero() && !l.Resets.After(now) {
			return
		}
		used = max(used, l.Used)
	})
	return used
}

// Fullest is when the window For's share is of renews: the fullest that
// counts model, the later of those as full. A display pairs the two, so
// it names one window: a Factory account 32% into its week and 16% into
// its month is 32% used, renewing with the week, not the month (#1778).
// Zero when that window's reset isn't known, or has passed (it is empty
// again then, its next reset not known).
func (a Allowance) Fullest(model string, now time.Time) time.Time {
	at, _ := a.fullest(model, now)
	return at
}

// FullestName is the name of the window For's share is of (Fullest's),
// when more than one window counts model: the share alone ("41% used")
// read as the five hours on the Routing page while it was the week's,
// the five hours at 0% (Wing8Aqua on X). Empty when one window, or none,
// counts it, or the vendor didn't name it.
func (a Allowance) FullestName(model string, now time.Time) string {
	_, name := a.fullest(model, now)
	return name
}

func (a Allowance) fullest(model string, now time.Time) (time.Time, string) {
	model = strings.ToLower(model)
	used, at, name, n := -1.0, time.Time{}, "", 0
	for _, l := range a {
		if !l.applies(model) {
			continue
		}
		n++
		if !l.Resets.IsZero() && !l.Resets.After(now) {
			l.Used, l.Resets = 0, time.Time{}
		}
		if l.Used > used || l.Used == used && l.Resets.After(at) {
			used, at, name = l.Used, l.Resets, l.Name
		}
	}
	if n < 2 {
		name = ""
	}
	return at, name
}

// Count is the count of the window For's share is of — the fullest that
// counts model — when the vendor counts it (WorkBuddy's credits): how much
// of of is used, in unit; of is zero when it isn't counted so. A window
// whose reset has passed is empty again.
func (a Allowance) Count(model string, now time.Time) (amount, of float64, unit string) {
	model = strings.ToLower(model)
	used := -1.0
	for _, l := range a {
		if !l.applies(model) {
			continue
		}
		if !l.Resets.IsZero() && !l.Resets.After(now) {
			l.Used, l.Amount = 0, 0
		}
		if l.Used > used {
			used, amount, of, unit = l.Used, l.Amount, l.Of, l.Unit
		}
	}
	return amount, of, unit
}

// Renewal is For's renews as routing ranks them: a window not started,
// or whose reset has passed, that says how long it runs is taken to
// renew that long from now — a five hours not started renews within five
// hours, the soonest of an account that has nothing longer (#576). One
// whose credits left run out before it renews (Limit.RunsOut) renews
// then, as what is left is lost then all the same: WorkBuddy's accounts,
// whose credits have no reset, go by the package that ends first
// (cdredfox on X). One all of whose left outlasts its reset
// (Limit.Outlasts) loses nothing there: it renews when its credits run
// out, and is not known to renew when that isn't told (yegetables,
// plugins#1731: WorkBuddy's Total credits, the plan's spent).
func (a Allowance) Renewal(model string, now time.Time) []time.Time {
	ls := a.renewing(model, now)
	out := make([]time.Time, len(ls))
	for i, l := range ls {
		out[i] = l.Resets
	}
	return out
}

// renewing is the windows that count model as Renewal ranks them, the
// biggest first, each Resets its renewal.
func (a Allowance) renewing(model string, now time.Time) []Limit {
	restart := a.Restarts(now)
	var ls []Limit
	a.routingLimits(model, func(l Limit) {
		ls = append(ls, l.renewing(now, restart))
	})
	sort.SliceStable(ls, func(i, j int) bool {
		if ls[i].Span != ls[j].Span {
			return ls[i].Span > ls[j].Span
		}
		return ls[i].Resets.After(ls[j].Resets)
	})
	return ls
}

// renewing is l with Resets its renewal as Renewal tells it; restart is
// Allowance.Restarts.
func (l Limit) renewing(now, restart time.Time) Limit {
	if !l.Resets.After(now) {
		l.Used, l.Amount = 0, 0 // its reset has passed: empty again
		l.Resets = time.Time{}
		if l.Span > 0 {
			l.Resets = now.Add(l.Span)
		}
	}
	if l.Outlasts > 0 && l.atReset(min(100, max(0, l.Used))) <= 0 {
		// all it has left outlasts its reset: nothing is lost then,
		// so it renews when its credits run out, if that is told
		l.Resets = time.Time{}
	}
	if l.RunsOut.After(now) && (l.Resets.IsZero() || l.RunsOut.Before(l.Resets)) {
		l.Resets = l.RunsOut
	}
	l.Resets = restarted(l.Resets, restart)
	return l
}

// LostAt is when the soonest of what the windows that count model have
// left is lost: the first of their renewals (Renewal). A window shorter
// than a day beside a longer one that counts model too only caps how fast
// that one is spent: what it has left at its reset is still there in the
// week or the month, so it tells no loss (asterwyx on X: a token plan's
// five hours are a speed limit, and only the month's end loses anything).
// In the last hours before the week or the month renews, that renewal is
// the soonest by itself. A window that doesn't say how long it runs is
// taken for a longer one, as Pace takes it; a wallet's balance isn't, as
// the cap is no part of it. With a cap left out so and the longer window's
// reset not told, or not started, or not read where a reading may leave it
// out (partial), when anything is lost isn't known: zero. An account with
// nothing longer than its five hours loses what they have left at their
// reset.
func (a Allowance) LostAt(model string, now time.Time) time.Time {
	restart := a.Restarts(now)
	var first, longer time.Time
	var capped, budget bool
	a.routingLimits(model, func(l Limit) {
		at := l.renewing(now, restart).Resets
		first = sooner(first, at)
		switch {
		case l.Span > 0 && l.Span < budgetSpan:
			capped = true
			budget = budget || l.partial // a week may be there, not read
		case l.Balance != nil:
			longer = sooner(longer, at)
		default:
			budget = true
			l.Span = 0 // not started, its end isn't set: not a span from now
			longer = sooner(longer, l.renewing(now, restart).Resets)
		}
	})
	if capped && budget {
		return longer
	}
	return first
}

// FreeEnds is when the tokens of model, one that costs nothing at the
// account, are lost by the plugin's own estimate of its window, which it
// shows and sets aside: at the window's reset, or a whole window from now
// where none is open, as the next request opens it. Zero when it tells no
// such window. It is for the order free quota is spent in (issenn on
// Discord), never a word on what is used up.
func (a Allowance) FreeEnds(model string, now time.Time) time.Time {
	if len(a) == 0 || len(a[0].beside) == 0 { // alike on every window
		return time.Time{}
	}
	model = strings.ToLower(model)
	var first time.Time
	for _, l := range a[0].beside {
		if l.applies(model) {
			first = sooner(first, l.renewing(now, time.Time{}).Resets)
		}
	}
	return first
}

// sooner is the earlier of two times, zero being not known.
func sooner(a, b time.Time) time.Time {
	if a.IsZero() || !b.IsZero() && b.Before(a) {
		return b
	}
	return a
}

// Unreached is how many of Renewal's windows, the biggest first, Smart
// passes over, ranking the account by the next one: a window whose left
// the next shorter window can no longer let through before it renews,
// once that one renews, unless what that one has left is used first.
// Both are counted in one unit (Limit.Of): a Volcengine Agent Plan's
// month of 20,000 with 18,372 left, renewing two weeks after its week of
// 7,000 does, can take at most 14,000 after the week renews, so what the
// week has left is lost at its reset as a weekly plan's is, and it ranks
// by its week (#5639, louisgreen0726). While the weeks still to come can
// carry what the month has left, the month is the real cap, as when the
// month holds less than its weeks add up to (#1778), and it ranks by the
// month as before. A week partly before the month renews counts for the
// share of it that is. Only a budget window ranks so (budgetSpan): what
// five hours leave at their reset is never taken for lost, as
// everywhere in Smart. Windows that don't tell their counts, or tell
// them in different units, are never compared: 0.
func (a Allowance) Unreached(model string, now time.Time) int {
	ls := a.renewing(model, now)
	n := 0
	for ; n+1 < len(ls); n++ {
		big, next := ls[n], ls[n+1]
		if big.Of <= 0 || next.Of <= 0 || big.Unit != next.Unit || next.Span < budgetSpan || big.Span <= next.Span ||
			big.Resets.IsZero() || !next.Resets.Before(big.Resets) {
			break
		}
		left := big.Of * (100 - min(100, max(0, big.Used))) / 100
		after := next.Of * float64(big.Resets.Sub(next.Resets)) / float64(next.Span)
		if left <= after {
			break
		}
	}
	return n
}

// Left is how much a wallet that counts model has left, in unit
// (Limit.Balance): the least of its windows that tell a balance. ok is
// false when none does. Only balances in the same unit of one provider are
// compared (routes.Seat.Left).
func (a Allowance) Left(model string) (left float64, unit string, ok bool) {
	model = strings.ToLower(model)
	for _, l := range a {
		if l.Balance == nil || !l.applies(model) {
			continue
		}
		if !ok || *l.Balance < left {
			left, unit, ok = *l.Balance, l.Unit, true
		}
	}
	return left, unit, ok
}

// Lapse is the soonest moment credits left in a window that counts model
// are lost (Limit.RunsOut), zero when none is told or all have passed.
// Smart goes by it when the renewals tie: two WorkBuddy free accounts
// renew together, at the end of the month every one shares, but the
// credits one was given lapse before the other's, and spent first they
// aren't lost (zhaocai_83020 on Discord). Renewal already takes it when it
// comes before the window renews; this tells apart those that come after.
func (a Allowance) Lapse(model string, now time.Time) time.Time {
	model = strings.ToLower(model)
	var t time.Time
	for _, l := range a {
		if l.applies(model) && l.RunsOut.After(now) && (t.IsZero() || l.RunsOut.Before(t)) {
			t = l.RunsOut
		}
	}
	return t
}

// lapseHorizon is how far ahead credits about to be lost count as spent
// already: all of them within a week, none past it (Allowance.Lapsing).
// They were faded across the week before, so a daily check-in reward of a
// few dozen credits, a fraction of a point of a 5000-credit pool, fell
// under the threshold until its last hours (kudi3699 on X).
const lapseHorizon = 7 * 24 * time.Hour

// Lapsing is the share of an allowance, in points of the 0–100 used share,
// that is lost soon whatever is done: what a window that counts model
// loses at RunsOut (RunsOutLeft of Of, never more than it has left), when
// that is within lapseHorizon. Credits that are
// lost unspent cost nothing to spend, so a ranking by the share used takes
// them off it, and an account whose month is half used but whose check-in
// credits lapse tomorrow is not kept behind a fresh one (kudi3699 on X).
// Zero when no window says how much lapses: the amount is never guessed
// from what is left. The most of any window's, as they overlap.
func (a Allowance) Lapsing(model string, now time.Time) float64 {
	model = strings.ToLower(model)
	best := 0.0
	for _, l := range a {
		if !l.applies(model) || !l.RunsOut.After(now) || l.RunsOutLeft <= 0 || l.Of <= 0 {
			continue
		}
		if l.RunsOut.Sub(now) >= lapseHorizon {
			continue
		}
		u := min(100, max(0, l.Used))
		best = max(best, min(100*l.RunsOutLeft/l.Of, 100-u))
	}
	return best
}

// Full is when an account used up for model can take it again: the last
// reset of its windows that are full, zero when none is or it isn't known.
func (a Allowance) Full(model string, share float64, now time.Time) time.Time {
	model = strings.ToLower(model)
	var t time.Time
	for _, l := range a {
		if l.applies(model) && l.Used >= share && l.Resets.After(now) && l.Resets.After(t) {
			t = l.Resets
		}
	}
	return t
}

// Scoped says whether some window of the allowance counts some models only
// and counts model: Opus's or Fable's own week. A refusal of model with none
// of its windows read full may be that window's, read before it filled.
func (a Allowance) Scoped(model string) bool {
	model = strings.ToLower(model)
	return slices.ContainsFunc(a, func(l Limit) bool { return (l.Model != "" || l.matches != nil) && l.applies(model) })
}

// PoolOf names the windows of the allowance that count some models only
// and count model ("" when only the whole account's do): two models of one
// account with the same PoolOf draw on one allowance, so a conversation
// moved from one to the other spends what it would have spent anyway.
func (a Allowance) PoolOf(model string) string {
	model = strings.ToLower(model)
	var ps []string
	for i, l := range a {
		if (l.Model != "" || l.matches != nil) && l.applies(model) {
			ps = append(ps, cmp.Or(l.Name, l.Model, fmt.Sprint("#", i)))
		}
	}
	slices.Sort(ps)
	return strings.Join(slices.Compact(ps), "+")
}

// Pooled says whether a refusal of model for its allowance leaves the
// account's other models alone: the windows that count model and are full
// at share are each of some models only (Opus's own week, Cursor's Other
// Models pool) — or, none known full, no window of the whole account
// counts it, only pools. Then it is that model which is out, not the
// account: Cursor's Other Models used up leaves Auto and Composer in
// theirs (Xiaopodev on X).
func (a Allowance) Pooled(model string, share float64, now time.Time) bool {
	model = strings.ToLower(model)
	full, pooled, whole := false, false, false
	for _, l := range a {
		if !l.applies(model) {
			continue
		}
		scoped := l.Model != "" || l.matches != nil
		if l.Used >= share && (l.Resets.IsZero() || l.Resets.After(now)) {
			if !scoped {
				return false
			}
			full = true
		}
		pooled = pooled || scoped
		whole = whole || !scoped
	}
	if !pooled && !whole {
		// no window counts model, as Antigravity's Gemini models that
		// fetchAvailableModels gives no quota (#3737): when every window
		// the account has is some models' only, nothing is known to be
		// the whole account's, and the refusal is the model's
		return len(a) > 0 && !slices.ContainsFunc(a, func(l Limit) bool { return l.Model == "" && l.matches == nil })
	}
	return full || pooled && !whole
}

// budgetSpan is the shortest window that is a budget rather than a rate
// cap: the week (Kiro's month too), not the five hours in it — what the
// five hours leave at their reset is nothing lost.
const budgetSpan = 24 * time.Hour

// weekSpan is the budget window an account is taken to have when its
// vendor tells none a day or longer, or tells one without saying how long
// it runs or when it renews.
const weekSpan = 7 * 24 * time.Hour

// FreshPace is the pace of an account with a whole week ahead of it:
// what one not known counts as.
const FreshPace = 100 / (7 * 24.0)

// Pace is the share of its week an account has left for model, per hour
// until that week renews: the rate it would have to be used at to spend
// the week just in time, so the account with the highest has the most to
// lose at its reset. Of several budget windows that count the model
// (Opus's own beside the general), the tightest; due is when that one
// renews, zero when it isn't known. A window not started, or whose reset
// isn't known, is taken to run its whole span from now; one that doesn't
// say how long it runs (a plugin may not) is a budget, for as long as its
// reset says, else a week, or until its soonest credits lapse when it
// tells that and it is later (Limit.RunsOut: nothing it has is lost
// before, #9706). The hours until a reset are never taken as
// fewer than one, or a window a minute from renewing would outweigh all
// the rest. An account whose vendor tells no budget window, only a short
// one (Claude Enterprise's five hours), has nothing longer to keep for:
// what its five hours have left is lost at their reset, so it goes by
// that, per hour until then — the whole span when not started (#576):
// ahead of nearly every week, behind only one with more of it to lose
// sooner. Where the reading may leave a week out (a Claude account only
// heard of as Claude Code answered, partial) it is instead taken to have
// a week not started with the share its fullest window has used: those
// go by what they have used, among the rest as the fresh are. An
// account whose windows an auto-used reset starts again sooner than they
// renew (Restarts) goes by that instead, and due is then that time: what
// it has left is lost there. Credits in a budget window that expire
// before it renews (Limit.RunsOut) are lost sooner still: the window goes
// by those that expire first, per hour until they do, when that is the
// more — what expires as a share of the window (RunsOutLeft of Of), or
// all it has left when the amount isn't told, as Renewal takes it. A
// WorkBuddy account whose check-in credits expire tomorrow goes ahead of
// one whose month has more left but nothing expiring (lcyksp on
// Discord); due is then the expiry. What of a window's left outlasts its
// reset (Limit.Outlasts) is not lost there: only the rest is spread over
// the hours until it, and what of the outlasting part runs out later
// (RunsOutLeft) over the hours until then, when that is the more
// (yegetables, plugins#1731: WorkBuddy's Total credits renew with the
// plan's a day away, while the extra credits in them end in a week).
//
// Beside the week, a short window of an hour or more (Codex's and
// Claude's five hours) caps what of the week can be spent before it
// renews: what it has left, as a share of the week (left / ShortRatio),
// per hour until it renews, is the account's pace when that is the less,
// and due is then its renewal (xianhongtao on Discord: an account near
// the end of its five hours went first on a healthy week, and was sent
// into its cap). With the five hours fresh this is seldom the less: 100
// / 7 / 5 h is about 2.9, against a fresh week's 0.6.
func (a Allowance) Pace(model string, now time.Time) (pace float64, due time.Time) {
	r := a.pace(model, now)
	return r.pace, r.due
}

// PaceShort is, when Pace went by a short window beside the week (its
// five hours), that window's own share left at its reset; ok is false
// when Pace went by the week, or by the short window alone.
func (a Allowance) PaceShort(model string, now time.Time) (left float64, ok bool) {
	r := a.pace(model, now)
	return r.shortLeft, r.short
}

type paceRead struct {
	pace      float64
	due       time.Time
	short     bool    // the short window beside the week decided it
	shortLeft float64 // that window's share left at its reset
}

func (a Allowance) pace(model string, now time.Time) paceRead {
	model = strings.ToLower(model)
	restart := a.Restarts(now)
	// until is how long a window runs from now and renews when; a restart
	// sooner cuts it short
	cut := func(until time.Duration, renews time.Time) (time.Duration, time.Time) {
		if !restart.IsZero() && restart.Before(now.Add(until)) {
			return restart.Sub(now), restart
		}
		return until, renews
	}
	type shortOne struct {
		l      Limit
		left   float64
		until  time.Duration
		renews time.Time
	}
	var shorts []shortOne
	var pace float64
	var due time.Time
	var week Limit // the budget window pace went by
	any, used := false, 0.0
	short, partial, shortPace, shortDue := false, false, 0.0, time.Time{}
	a.routingLimits(model, func(l Limit) {
		partial = partial || l.partial
		u := min(100, max(0, l.Used))
		if !l.Resets.IsZero() && !l.Resets.After(now) {
			u = 0 // its reset has passed: empty again
		}
		if l.Span != 0 && l.Span < budgetSpan {
			used = max(used, u)
			until, renews := l.Span, time.Time{}
			if l.Resets.After(now) {
				until, renews = l.Resets.Sub(now), l.Resets
			}
			until, renews = cut(until, renews)
			if p := l.atReset(u) / max(until, time.Hour).Hours(); !short || p < shortPace {
				shortPace, shortDue, short = p, renews, true
			}
			shorts = append(shorts, shortOne{l, l.atReset(u), until, renews})
			return
		}
		until, renews := l.Span, time.Time{}
		if until == 0 {
			until = weekSpan
			// credits that lapse on their own days, with no reset: none
			// of what is left is lost before the soonest of them lapse,
			// so a purchase that keeps for months goes by those months,
			// not a week, behind daily credits that end this week
			// (bitssly, plugins#2298; #9706)
			if l.Resets.IsZero() && l.RunsOut.After(now.Add(weekSpan)) {
				until, renews = l.RunsOut.Sub(now), l.RunsOut
			}
		}
		if l.Resets.After(now) {
			until, renews = l.Resets.Sub(now), l.Resets
		}
		until, renews = cut(until, renews)
		p := l.atReset(u) / max(until, time.Hour).Hours()
		if q, at, ok := l.expiring(u, now, now.Add(until)); ok && q > p {
			p, renews = q, at
		}
		if !any || p < pace {
			pace, due, any, week = p, renews, true, l
		}
	})
	if !any {
		if short && !partial {
			return paceRead{pace: shortPace, due: shortDue}
		}
		return paceRead{pace: (100 - used) / weekSpan.Hours()}
	}
	// the short windows beside the week (xianhongtao on Discord): what
	// the account can spend of its week before a short one renews is at
	// most what that one has left, as a share of the week (ShortRatio),
	// so an account nearly out of its five hours goes by that, per hour
	// until they renew, when it is the less
	r := paceRead{pace: pace, due: due}
	for _, s := range shorts {
		if s.l.Span < time.Hour {
			continue // a rate cap of minutes, not an allowance
		}
		if p := s.left / ShortRatio(week, s.l) / max(s.until, time.Hour).Hours(); p < r.pace {
			r = paceRead{pace: p, due: s.renews, short: true, shortLeft: s.left}
		}
	}
	return r
}

// shortPerWeek is how many of its five hours an account's week holds
// when neither the vendor nor magpie's own calls tell (xianhongtao on
// Discord: 1:7).
const shortPerWeek = 7.0

// ShortRatio is how many times short's whole the budget window week
// holds, both read as shares: the vendor's own counts of the two, when
// it tells both in one unit; else what its docs say each is of the
// plan's month (QuotaWindow.part); else the wholes magpie reckoned from
// its own calls (WindowHolds, Limit.whole: by API-priced cost when both are
// priced, else by tokens); else shortPerWeek for five hours in a week,
// scaled to the spans they have (a month holds four and a bit weeks, an
// hour a fifth of five). A told or reckoned ratio below one, or above
// the number of short windows the week could hold, isn't believed.
func ShortRatio(week, short Limit) float64 {
	ws := week.Span
	if ws == 0 {
		ws = weekSpan
	}
	ss := short.Span
	if ss <= 0 {
		ss = 5 * time.Hour
	}
	sane := func(r float64) bool { return r >= 1 && r <= float64(ws)/float64(ss) }
	if week.Of > 0 && short.Of > 0 && week.Unit == short.Unit {
		if r := week.Of / short.Of; sane(r) {
			return r
		}
	}
	if week.part > 0 && short.part > 0 {
		if r := week.part / short.part; sane(r) {
			return r
		}
	}
	if r, ok := wholeRatio(week.whole, short.whole); ok && sane(r) {
		return r
	}
	return shortPerWeek * (float64(ws) / float64(weekSpan)) * (float64(5*time.Hour) / float64(ss))
}

// wholeRatio is w's whole over s's, by cost at API prices when both are
// priced (their base rates when told), else by tokens.
func wholeRatio(w, s *WindowHolds) (float64, bool) {
	if w == nil || s == nil {
		return 0, false
	}
	cost := func(h *WindowHolds) float64 {
		if h.BaseCost > 0 {
			return h.BaseCost
		}
		return h.Cost
	}
	if w.Priced && s.Priced && cost(w) > 0 && cost(s) > 0 {
		return cost(w) / cost(s), true
	}
	if w.Tokens > 0 && s.Tokens > 0 {
		return float64(w.Tokens) / float64(s.Tokens), true
	}
	return 0, false
}

// expiring is the pace of what a window loses at RunsOut, when that
// comes after now and before ends, the window's renewal: the share that
// expires (RunsOutLeft of Of, at most all), else all it has left (100-u),
// per hour until then, never fewer than one. Past ends it is what of
// that outlasts the reset (Outlasts of Of), when some does: WorkBuddy's
// extra credits that end a week after the plan's month renews.
func (l Limit) expiring(u float64, now, ends time.Time) (pace float64, at time.Time, ok bool) {
	if !l.RunsOut.After(now) {
		return 0, time.Time{}, false
	}
	share := 100 - u
	if l.RunsOutLeft > 0 && l.Of > 0 {
		share = min(100, 100*l.RunsOutLeft/l.Of)
	}
	if !l.RunsOut.Before(ends) {
		if l.Outlasts <= 0 || l.Of <= 0 {
			return 0, time.Time{}, false
		}
		share = min(share, 100*l.Outlasts/l.Of)
	}
	return share / max(l.RunsOut.Sub(now), time.Hour).Hours(), l.RunsOut, true
}

// atReset is the share of the window, in points of the 0–100 used share,
// that is lost at its reset with u used: all it has left, less what
// outlasts the reset (Outlasts of Of). WorkBuddy's Total credits renew
// with the plan's credits, while the extra credits in them run on to
// their own ends: with the plan's spent, nothing of the 57% left is lost
// at the reset a day away (yegetables, plugins#1731).
//
// Less than lostNothing of Unit is nothing: the used share and Outlasts
// are two sums of the vendor's 8-decimal counts, read from two lists, and
// a few millionths of a credit apart kept the reset as the renewal of an
// account whose plan's credits were spent, every extra credit it had
// left outlasting it, so Free quota by expiry kept it first beside
// accounts whose plan's credits were still to lose at the same hour
// (joeshen2021, plugins#1498).
func (l Limit) atReset(u float64) float64 {
	left := 100 - u
	if l.Outlasts > 0 && l.Of > 0 {
		left = max(0, left-100*l.Outlasts/l.Of)
		if left*l.Of/100 < lostNothing {
			left = 0
		}
	}
	return left
}

// lostNothing is how little of a window's Unit, lost at its reset, is
// taken as nothing (atReset): under a hundredth, what the vendor's own
// panel rounds to.
const lostNothing = 0.01

// Allowances is each of an agent's accounts' allowance by user, as last
// known, asked for again in the background when that was over a minute
// ago. Only the very first ask waits, and not for long. An account
// missing is one not known yet. A ChatGPT API account is known by the
// same ChatGPT account's Codex reading (samePlanAllowances).
func Allowances(agent string) map[string]Allowance {
	m := readAllowances(agent)
	if agent == ChatGPTAPIID {
		m = samePlanAllowances(m)
	}
	return m
}

// readAllowances is Allowances as agent's own readings tell it.
func readAllowances(agent string) map[string]Allowance {
	c := &usedCache
	c.Lock()
	if c.m == nil {
		c.m, c.at, c.loading = map[string]map[string]Allowance{}, map[string]time.Time{}, map[string]chan struct{}{}
	}
	done := c.loading[agent]
	if done == nil && time.Since(c.at[agent]) > time.Minute {
		done = make(chan struct{})
		c.loading[agent] = done
		began := c.generation
		// the first ask is waited for (below): every account at once then,
		// one after another otherwise (usage_pace.go)
		pass := &usagePass{}
		if c.m[agent] == nil && unwaited.Load() == 0 {
			pass.hurry()
		}
		if c.passes == nil {
			c.passes = map[string]*usagePass{}
		}
		c.passes[agent] = pass
		goRead(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second+usageSpread)
			defer cancel()
			share := renewalShare(agent) // read before the lock: it reads providers.json
			readings, readAt, states := loginUsageParts(ctx, agent, nil, pass, func(q map[string]SubscriptionQuota, st map[string]readState) {
				landAllowances(agent, q, st, landing{began: began, share: share})
			})
			landAllowances(agent, readings, states, landing{began: began, share: share, whole: true, at: readAt})
			close(done)
		})
	}
	_, known := c.m[agent]
	pass := c.passes[agent]
	c.Unlock()
	if !known && done != nil && unwaited.Load() == 0 {
		pass.hurry() // begun by one that didn't wait
		if left := pass.waitLeft(); left > 0 {
			select {
			case <-done:
			case <-time.After(left):
			}
		}
	}
	c.Lock()
	m, known := c.m[agent]
	c.Unlock()
	if !known {
		// the first reading is still out: what each account said last
		return lastAllowances(agent)
	}
	return m
}

// Waits says whether who asks for an allowance waits for its first
// reading now: not while it is for display (Unwaited).
func Waits() bool { return unwaited.Load() == 0 }

// FirstAskWaits says whether an ask of agent's allowances now would wait
// for their first reading, for one about to ask several agents' to ask
// them all at once: each waits for its own, so one after another they add
// up (#6227).
func FirstAskWaits(agent string) bool {
	if !Waits() {
		return false
	}
	c := &usedCache
	c.Lock()
	defer c.Unlock()
	if _, known := c.m[agent]; known {
		return false
	}
	if c.loading[agent] == nil {
		return time.Since(c.at[agent]) > time.Minute
	}
	return c.passes[agent].waitLeft() > 0
}

// landing is how readings of an agent's accounts are taken into the
// allowances known (landAllowances).
type landing struct {
	began uint64  // the generation when they were asked for
	share float64 // renewalShare
	// whole: they are all of the agent's accounts, and what is known of
	// any other is dropped; otherwise the others stay as they are
	whole bool
	at    time.Time // whole: when the oldest was read
	// alone: they were asked for by name (readNamed)
	alone bool
}

// allowancesBegan is the generation allowances asked for now are of, for
// landing.began: a reading made by name since stands over them.
func allowancesBegan() uint64 {
	usedCache.Lock()
	defer usedCache.Unlock()
	return usedCache.generation
}

// landAllowances takes readings of agent's accounts into the allowances
// known, and tells the hooks what they found.
func landAllowances(agent string, readings map[string]SubscriptionQuota, states map[string]readState, l landing) {
	c := &usedCache
	all := map[string]Allowance{}
	// an Antigravity account's usage is read only when the user asks: what
	// was kept of it is what routing knows of it
	kept := keptForRouting(agent)
	if kept != nil {
		readings = kept
	}
	for user, q := range readings {
		if q.Error != "" || len(q.Windows) == 0 {
			continue
		}
		if a, ok := readAllowance(agent, user, q, time.Now()); ok {
			all[user] = a
		}
	}
	c.Lock()
	first := !l.whole && c.m[agent] == nil
	c.Unlock()
	var told map[string]Allowance // of the others, in a first reading
	if first {
		told = lastAllowances(agent)
	}
	c.Lock()
	now := time.Now()
	// as old as its oldest reading: one the Usage page made 50s ago, taken
	// here, is read again in 10s, not kept a minute more — near its cap an
	// account was sent on a reading two minutes old (#1295)
	at := l.at
	if c.seen == nil {
		c.seen = map[string]reading{}
	}
	if c.read == nil {
		c.read = map[string]readState{}
	}
	// read by itself since these were asked for (readNamed): that reading
	// stands
	since := func(user string) bool { return c.named[agent+"/"+strings.ToLower(user)] > l.began }
	for user, st := range states {
		if since(user) {
			continue
		}
		key := agent + "/" + strings.ToLower(user)
		if was := c.read[key].at; st.failed && was.After(st.at) {
			st.at = was // the last good one's time stands
		}
		c.read[key] = st
	}
	var renewed, restarts, credits []string
	moved := map[string][]time.Time{}
	eased := map[string]func(string) bool{}
	for user, a := range all {
		key := agent + "/" + strings.ToLower(user)
		if since(user) {
			delete(all, user) // may have gone unknown since
			if was, ok := knownAllowance(c.m[agent], user); ok {
				all[user] = was
			}
			continue
		}
		if readings[user].AsOf != nil && kept == nil {
			// a read that failed hands back the last good reading
			// (keepLast, AsOf), which hasn't what replies told since
			// (NoteCodexLimits): the allowance known stands. Taken
			// instead, an account told at 84% by a reply went back
			// to 80% and an eighth four-point turn took it to 92%
			// of its 90% cap (#9237)
			if was, ok := knownAllowance(c.m[agent], user); ok {
				if q := readings[user]; q.ReadError != "" && !q.ReadDeferred {
					was = was.unread() // held by its pace no longer than an hour
				}
				all[user] = was
				continue
			}
		}
		if c.renewed[key] > l.began {
			// started again while this was read: not known till
			// it is read again, at once
			delete(all, user)
			at = time.Time{}
			continue
		}
		if was, ok := c.seen[key]; ok {
			if a.renewedFrom(was.a, was.at, l.share, now) {
				renewed = append(renewed, user)
			} else if a.eased(was.a, now) {
				eased[user] = a.roomFor(l.share, now)
			}
			if a.startedAgain(was.a, was.at, l.share, now) {
				restarts = append(restarts, user)
			} else if gone := a.movedFrom(was.a, l.share, now); len(gone) > 0 {
				moved[user] = gone
			}
			if a.OnCredits() && !was.a.OnCredits() {
				// credits it was not read to hold: bought once
				// its allowance ran out (NoteCodexCredits)
				credits = append(credits, user)
			}
		}
		c.seen[key] = reading{a, now}
	}
	// an account no reading told is known from what its replies
	// said, until one does: else Smart and Use before expiry kept
	// it, as not known, behind every account known, its week
	// running out unspent (peterpark8527 on Discord)
	for key, h := range c.heard {
		if !strings.HasPrefix(key, agent+"/") {
			continue
		}
		if slices.ContainsFunc(slices.Collect(maps.Keys(all)), func(u string) bool { return strings.EqualFold(u, h.user) }) {
			delete(c.heard, key)
		} else {
			all[h.user] = h.a
		}
	}
	if l.whole {
		if c.stale[agent] {
			// kept, as weigh counts an account not known unused, but
			// read again at the next ask
			delete(c.stale, agent)
			at = time.Time{}
		}
		c.m[agent], c.at[agent] = all, at
		delete(c.loading, agent)
		delete(c.passes, agent)
	} else {
		// those not read now stay as they are. A new map: the one handed
		// out is read without the lock
		read := map[string]bool{}
		for u := range states {
			read[strings.ToLower(u)] = !since(u)
		}
		was := c.m[agent]
		if was == nil {
			was = told
		}
		for u, a := range was {
			if _, ok := knownAllowance(all, u); !ok && !read[strings.ToLower(u)] {
				all[u] = a
			}
		}
		c.m[agent] = all
	}
	if l.alone {
		if c.named == nil {
			c.named = map[string]uint64{}
		}
		c.generation++
		for user := range states {
			c.named[agent+"/"+strings.ToLower(user)] = c.generation
		}
	}
	c.Unlock()
	// told once the lock is let go (a hook may ask for these
	// again), and before those waiting for them are let go
	for _, user := range renewed {
		tellRenewed(agent, user)
	}
	for _, user := range restarts {
		tellStarted(agent, user)
	}
	for user, was := range moved {
		tellMoved(agent, user, was)
	}
	for user, room := range eased {
		tellEased(agent, user, room)
	}
	for _, user := range credits {
		if agent != "codex" || CodexCredits(user) {
			tellCredits(agent, user)
		}
	}
}

// readNamed reads agent's accounts users by themselves, at once and
// whatever pass is out (usage_pace.go), into the allowances known. ok is
// false when the agent's allowances have never been read: Allowances reads
// them all then. done closes once they are in.
func readNamed(agent string, users []string) (done chan struct{}, ok bool) {
	c := &usedCache
	c.Lock()
	defer c.Unlock()
	if c.m[agent] == nil {
		return nil, false
	}
	began := c.generation
	done = make(chan struct{})
	goRead(func() {
		defer close(done)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		share := renewalShare(agent)
		only := map[string]bool{}
		for _, u := range users {
			only[strings.ToLower(u)] = true
		}
		readings, _, states := loginUsageOf(ctx, agent, func(user string) bool { return only[strings.ToLower(user)] })
		landAllowances(agent, readings, states, landing{began: began, share: share, alone: true})
	})
	return done, true
}

// toldAllowances is each of agent's accounts' allowance as last read, or
// told by a reply since, without asking any vendor.
func toldAllowances(agent string, now time.Time) func(user string) (Allowance, bool) {
	if agent == "claude" {
		m := Allowances(agent) // read on this computer
		return func(user string) (Allowance, bool) { return knownAllowance(m, user) }
	}
	c := &usedCache
	c.Lock()
	routed, read := c.m[agent] // never changed once handed out
	c.Unlock()
	withheld := keptForRouting(agent) != nil
	last := sync.OnceValue(func() map[string]Allowance { return lastAllowances(agent) })
	same := sync.OnceValue(SamePlanAccounts)
	return func(user string) (Allowance, bool) {
		if withheld {
			return knownAllowance(last(), user)
		}
		loginUsageCache.Lock()
		e, ok := loginUsageCache.m[agent+"/"+strings.ToLower(user)]
		loginUsageCache.Unlock()
		if ok && e.q.Error == "" && len(e.q.Windows) > 0 {
			if a, ok := routedAllowance(agent, user, e.asOf(now).q, now); ok {
				return a, true
			}
		}
		if a, ok := knownAllowance(routed, user); ok {
			return a, true
		}
		if !read {
			if a, ok := knownAllowance(last(), user); ok {
				return a, true
			}
		}
		if agent == ChatGPTAPIID {
			// one plan with a Codex account: that one's (samePlanAllowances)
			if to, ok := strings.CutPrefix(same()[ChatGPTAPIID+"\x00"+strings.ToLower(user)], "codex\x00"); ok {
				return toldAllowances("codex", now)(to)
			}
		}
		return nil, false
	}
}

// UsageRead is when user's allowance under agent was last read well, and
// whether the last try to read it failed (or was held back); ok is false
// when it hasn't been tried since magpie started. A careful provider holds
// an account whose reading is too old or failed (Provider.CapCareful).
func UsageRead(agent, user string) (at time.Time, failed, ok bool) {
	c := &usedCache
	c.Lock()
	defer c.Unlock()
	st, ok := c.read[agent+"/"+strings.ToLower(user)]
	return st.at, st.failed, ok
}

// ReadUsageNow has agent's accounts users read again now, past the
// minute their readings are kept and though allowances are read only when
// asked, and waits, till ctx ends, for a reading begun after it asked. It
// says whether one came back (UsageRead then tells how it went).
func ReadUsageNow(ctx context.Context, agent string, users ...string) bool {
	for _, u := range users {
		StaleAllowance(agent, u)
	}
	if done, ok := readNamed(agent, users); ok {
		select {
		case <-done:
			return true
		case <-ctx.Done():
			return false
		}
	}
	c := &usedCache
	for range 3 {
		readAllowances(agent)
		c.Lock()
		done, back := c.loading[agent], !c.at[agent].IsZero()
		c.Unlock()
		if done == nil {
			return back // read already, the first ask waiting for it; or nothing to read it with
		}
		select {
		case <-done:
		case <-ctx.Done():
			return false
		}
		c.Lock()
		back = !c.at[agent].IsZero() // zero: asked before it went stale
		c.Unlock()
		if back {
			return true
		}
	}
	return false
}

// OnRenewed has f told when an account's usage windows were started again
// (a Codex reset spent), or a reading of them (Allowances) finds one it
// was full in full no more, so what sat out waiting for them can come
// back; agent is the one its usage is read under (Account.UsageAgent).
// And, as agent "" and the key's KeyAllowanceID, when a reading of a key's
// own windows finds one it was full in full no more: its limit raised in
// its panel, or its usage reset.
func OnRenewed(f func(agent, user string)) {
	renewedHooks.Lock()
	renewedHooks.fs = append(renewedHooks.fs, f)
	renewedHooks.Unlock()
}

var renewedHooks struct {
	sync.Mutex
	fs []func(agent, user string)
}

// OnStarted has f told as OnRenewed is, and by the same tellings, but
// only when a window stands started again in fact: a reading finding one
// it was full in full no more with its reset gone by, or standing a new,
// later cycle, or a reset spent on them. What a vendor itself gave the
// time of waits for that, not for a reading that merely finds its window
// less than full while the vendor's own word stands (#2718).
func OnStarted(f func(agent, user string)) {
	startedHooks.Lock()
	startedHooks.fs = append(startedHooks.fs, f)
	startedHooks.Unlock()
}

var startedHooks struct {
	sync.Mutex
	fs []func(agent, user string)
}

// OnMoved has f told when a reading finds a window started again before
// the reset it last had, though it wasn't read full then
// (Allowance.movedFrom): was are the resets those windows had. A refusal
// that named one of them was for a window that has ended; any other
// refusal's word stands. agent and user are OnRenewed's.
func OnMoved(f func(agent, user string, was []time.Time)) {
	movedHooks.Lock()
	movedHooks.fs = append(movedHooks.fs, f)
	movedHooks.Unlock()
}

var movedHooks struct {
	sync.Mutex
	fs []func(agent, user string, was []time.Time)
}

// tellMoved tells those OnMoved asked.
func tellMoved(agent, user string, was []time.Time) {
	movedHooks.Lock()
	fs := movedHooks.fs
	movedHooks.Unlock()
	for _, f := range fs {
		f(agent, user, was)
	}
}

// OnEased has f told when a reading finds an account's window clearly
// roomier than the last did (Allowance.eased) while not telling it
// renewed, or when a reading the user asked for finds room in an account
// routing reads nothing of (agy-cli's, agyAskedCard): what the vendor
// gave the time of is asked once again, its refusal standing otherwise.
// agent and user are OnRenewed's; room says whether the reading leaves
// model (or, for "", the whole account) room, so a rest of a model still
// read full isn't asked for another's window.
func OnEased(f func(agent, user string, room func(model string) bool)) {
	easedHooks.Lock()
	easedHooks.fs = append(easedHooks.fs, f)
	easedHooks.Unlock()
}

var easedHooks struct {
	sync.Mutex
	fs []func(agent, user string, room func(model string) bool)
}

// tellEased tells those OnEased asked.
func tellEased(agent, user string, room func(model string) bool) {
	easedHooks.Lock()
	fs := easedHooks.fs
	easedHooks.Unlock()
	for _, f := range fs {
		f(agent, user, room)
	}
}

// renewedNow tells those OnRenewed asked, and forgets the account's
// allowance as last read: its windows are not known till read again, and
// what holds an account at a share of them (a cap, credits not spent)
// holds it no more. Those OnStarted asked are told too: a reset spent is
// a window started again in fact.
func renewedNow(agent, user string) {
	forgetAllowance(agent, user)
	tellRenewed(agent, user)
	tellStarted(agent, user)
}

// tellRenewed tells those OnRenewed asked.
func tellRenewed(agent, user string) {
	renewedHooks.Lock()
	fs := renewedHooks.fs
	renewedHooks.Unlock()
	for _, f := range fs {
		f(agent, user)
	}
}

// tellStarted tells those OnStarted asked.
func tellStarted(agent, user string) {
	startedHooks.Lock()
	fs := startedHooks.fs
	startedHooks.Unlock()
	for _, f := range fs {
		f(agent, user)
	}
}

// AwaitAllowance has agent's account user read again, by itself, and
// waits for that, till ctx ends: after a reset is spent, routing then
// counts the account's windows started again, rather than not known and
// behind the rest till a later request reads them (#1491). A reading out
// already, begun before the reset, doesn't count it. With nothing of the
// agent's read yet, all its accounts are, three times at most. It says
// whether user is known now.
func AwaitAllowance(ctx context.Context, agent, user string) bool {
	c := &usedCache
	knows := func() bool {
		c.Lock()
		defer c.Unlock()
		for u := range c.m[agent] {
			if strings.EqualFold(u, user) {
				return true
			}
		}
		return false
	}
	if done, ok := readNamed(agent, []string{user}); ok {
		select {
		case <-done:
		case <-ctx.Done():
		}
		return knows()
	}
	for range 3 {
		readAllowances(agent)
		c.Lock()
		done := c.loading[agent]
		c.Unlock()
		if done != nil {
			select {
			case <-done:
			case <-ctx.Done():
				return knows()
			}
		}
		if knows() {
			return true
		}
		if done == nil {
			return false // read lately, and user wasn't in it
		}
	}
	return knows()
}

// forgetAllowance leaves agent's account user out of the allowances last
// read, and has the next Allowances read them again.
func forgetAllowance(agent, user string) {
	c := &usedCache
	c.Lock()
	defer c.Unlock()
	if c.renewed == nil {
		c.renewed = map[string]uint64{}
	}
	c.generation++
	c.renewed[agent+"/"+strings.ToLower(user)] = c.generation
	delete(c.seen, agent+"/"+strings.ToLower(user)) // told already, by renewedNow
	if c.at != nil {
		c.at[agent] = time.Time{}
	}
	m, ok := c.m[agent]
	if !ok {
		return
	}
	// a new map: the one handed out is read without the lock
	kept := make(map[string]Allowance, len(m))
	for u, a := range m {
		if !strings.EqualFold(u, user) {
			kept[u] = a
		}
	}
	c.m[agent] = kept
}

// StaleAllowance makes the next Allowances ask the vendor again for user's
// allowance rather than trust what it last said, or what a reading out
// now, asked before, comes back with: the account just answered that it
// has run out.
func StaleAllowance(agent, user string) { staleAllowance(agent, user, true) }

// allowanceHeard is StaleAllowance for a Claude account a reply told
// something of, or a warm-up just ran on: with allowances read only when
// asked, what was heard is taken in and Claude Code's /usage isn't run for
// it. Every reply's headers had it run each few minutes there.
func allowanceHeard(user string) { staleAllowance("claude", user, false) }

func staleAllowance(agent, user string, refused bool) {
	key := agent + "/" + strings.ToLower(user)
	if readsAsked() {
		markStaleRead(agent, user, refused) // read though allowances are read only when asked (#1518)
	}
	loginUsageCache.Lock()
	delete(loginUsageCache.m, key)
	delete(loginUsageCache.pending, key) // nor a reading asked for before
	loginUsageCache.Unlock()
	allowancesAgain(agent)
}

// allowancesAgain has agent's allowances read again at the next ask,
// past their minute, and once more after a reading out now is back: it
// was asked before.
func allowancesAgain(agent string) {
	usedCache.Lock()
	defer usedCache.Unlock()
	if usedCache.at != nil {
		usedCache.at[agent] = time.Time{}
	}
	if usedCache.loading[agent] != nil {
		if usedCache.stale == nil {
			usedCache.stale = map[string]bool{}
		}
		usedCache.stale[agent] = true
	}
}

// restartedBy marks every window as started again by a reset spent
// before it runs out at runsOut (Limit.ResetRunsOut); zero leaves a as it
// is.
func (a Allowance) restartedBy(runsOut time.Time) Allowance {
	for i := range a {
		a[i].ResetRunsOut = runsOut
	}
	return a
}

// routedAllowance is the allowance routing goes by from an account's
// reading. ok is false when it tells no share at all — every window its
// text or set aside, as a plugin's that doesn't say how much is used
// (#3650): the account is then not known, as one never read, rather than
// one with all of it left, ahead of the rest.
func routedAllowance(agent, user string, q SubscriptionQuota, now time.Time) (Allowance, bool) {
	return allowanceRead(agent, user, q, now, false)
}

// readAllowance is routedAllowance of a reading just made, kept for the
// next one to be judged by (aheadWindows).
func readAllowance(agent, user string, q SubscriptionQuota, now time.Time) (Allowance, bool) {
	return allowanceRead(agent, user, q, now, true)
}

func allowanceRead(agent, user string, q SubscriptionQuota, now time.Time, keep bool) (Allowance, bool) {
	ws := aheadWindows(q, paceWho(q.Provider, user), now, keep) // its own copy
	// each window's whole, for ShortRatio: the reading's own, else the
	// last kept
	for i, w := range ws {
		if w.Holds != nil || w.Aside || w.Text {
			continue
		}
		if h := KeptWhole(q.Provider, q.User, w.LineName()); h != nil {
			ws[i].Holds = h
		}
	}
	a := allowanceOf(ws, now)
	if len(a) == 0 {
		return nil, false
	}
	return a.restartedBy(resetRunsOut(agent, user, q.Windows, q.Resets)), true
}

// KeptWhole is the whole of an account's window, as magpie last reckoned
// it from its own calls (package usage keeps them across a reset, by the
// card's provider, the account and the window's LineName); nil when none
// was. Set by package usage.
var KeptWhole = func(card, user, line string) *WindowHolds { return nil }

// allowanceOf keeps the windows that can stop an account.
func allowanceOf(ws []QuotaWindow, now time.Time) Allowance {
	// Antigravity keeps the vendor's ids in its windows (and on disk),
	// while requests can name the collapsed model. Use the same families
	// as the picker, without needing the live catalog to have been saved.
	var raw []catalog.Model
	for _, w := range ws {
		if w.Family != "" && w.Model != "" && !w.Aside {
			raw = append(raw, catalog.Model{ID: w.Model})
		}
	}
	families := map[string]map[string]bool{}
	for _, f := range antigravityFamilies(raw) {
		if len(f.variants) > 1 {
			ids := map[string]bool{f.id: true}
			for _, v := range f.variants {
				ids[v.ID] = true
			}
			for _, v := range f.variants {
				families[v.ID] = ids
			}
		}
	}
	resets := func(w QuotaWindow) time.Time {
		switch {
		case w.ResetsAt != nil:
			return *w.ResetsAt
		case w.ResetSecs > 0:
			return now.Add(time.Duration(w.ResetSecs) * time.Second)
		}
		return time.Time{}
	}
	var a Allowance
	at := map[string]int{} // a model's own window, by its model
	for _, w := range ws {
		if w.Aside || w.Text {
			continue
		}
		l := Limit{Used: w.Used, Span: w.Span, Model: w.Model, Amount: w.Amount, Of: w.Limit, Unit: w.Unit, matches: w.matches, notModels: w.notModels, partial: w.partial, Name: w.Name, Credits: w.Credits, Resets: resets(w), whole: w.Holds, part: w.part}
		if ids := families[w.Model]; ids != nil && w.Family != "" && w.matches == nil {
			l.Model = ""
			l.matches = func(model string) bool { return ids[model] }
		}
		if w.Family != "" && w.Model != "" {
			at[w.Model] = len(a)
		}
		if w.RunsOutAt != nil {
			l.RunsOut, l.RunsOutLeft = *w.RunsOutAt, w.RunsOut
		}
		l.Outlasts, l.Free = w.Outlasts, w.Free
		if w.Balance != nil {
			// a wallet is known by its balance, with no share invented:
			// one with nothing left is used up, as the vendor refuses it
			b := *w.Balance
			l.Balance = &b
			if b <= 0 {
				l.Used = max(l.Used, 100)
			}
		}
		a = append(a, l.paced(w))
	}
	// a pool's own windows, set aside for routing, hold its models at
	// their caps (pluviophile714 on Discord), under their LineName, and
	// are what routing goes by where a model's own only copies one of them
	// (routingLimits, #11851)
	for _, w := range ws {
		if !w.PoolWindow() || w.Text {
			continue
		}
		pl := Limit{Used: w.Used, Span: w.Span, Name: w.LineName(), Resets: resets(w), partial: w.partial, Credits: w.Credits, whole: w.Holds, part: w.part, Outlasts: w.Outlasts, Free: w.Free}
		if w.RunsOutAt != nil {
			pl.RunsOut, pl.RunsOutLeft = *w.RunsOutAt, w.RunsOut
		}
		pl = pl.paced(w)
		for _, m := range PoolMembers(ws, w) {
			if i, ok := at[m.Model]; ok {
				a[i].pool = append(a[i].pool, pl)
			}
		}
	}
	// a window set aside since the user capped it (WorkBuddy's "Credits"
	// once the plan's and the extra credits are counted together, ferock
	// on Discord) holds at that cap still: the user's value outlives the
	// plugin's change of which window stops the account
	for _, w := range ws {
		if !w.Aside || w.Text || w.Model != "" || w.PoolWindow() {
			continue
		}
		// with its count, so a cap of an amount of its unit holds too
		al := Limit{Used: w.Used, Span: w.Span, Name: w.Name, Resets: resets(w), aside: true,
			Amount: w.Amount, Of: w.Limit, Unit: w.Unit, extra: w.Extra, Free: w.Free}.paced(w)
		for i := range a {
			a[i].pool = append(a[i].pool, al)
		}
	}
	for _, w := range ws {
		if !w.Aside || w.Text || w.Model != "" || w.models == nil {
			continue
		}
		b := Limit{Used: w.Used, Span: w.Span, Name: w.Name, Resets: resets(w), matches: w.matches, aside: true}
		for i := range a {
			a[i].beside = append(a[i].beside, b)
		}
	}
	return a
}

// FreeLeft says whether a window that counts model, or one set aside
// beside it, holds quota given for nothing that isn't used up
// (QuotaWindow.Free): a daily check-in's credits or a monthly free grant
// on an account whose plan isn't free (Jiabubu on Discord: Trae CN's,
// Qoder CN's and MiniMax's, routed free quota by expiry). Routing that
// spends free quota first counts such an account as on a free plan.
func (a Allowance) FreeLeft(model string) bool {
	for _, l := range a.capLimits(model) {
		if l.Free && l.Used < 100 {
			return true
		}
	}
	return false
}

// routingLimits visits the windows of a that count model, for its pace,
// renewal, loss and rate caps: the windows of the pool it draws on
// (QuotaWindow.PoolWindow) come in place of its own when its own is only
// a copy of one of them, as agy-tui's and agy-cli's is of the fullest, so
// a fuller 5 hours doesn't hide the pool's 7 days (#11851). One read
// apart from them, as an Antigravity Starter plan's model with a 5 hours
// of its own beside a pool of 7 days only, still counts beside them.
func (a Allowance) routingLimits(model string, fn func(Limit)) {
	model = strings.ToLower(model)
	for _, l := range a {
		if !l.applies(model) {
			continue
		}
		copied := false
		for _, pl := range l.pool {
			if pl.aside {
				continue
			}
			copied = copied || l.copyOf(pl)
			fn(pl)
		}
		if !copied {
			fn(l)
		}
	}
}

// copyOf says whether l reads as p does: the same share used and the same
// reset, or, where one tells no reset, no other span.
func (l Limit) copyOf(p Limit) bool {
	if math.Abs(l.Used-p.Used) > 0.5 {
		return false
	}
	if l.Resets.IsZero() || p.Resets.IsZero() {
		return l.Span == 0 || p.Span == 0 || l.Span == p.Span
	}
	return l.Resets.Sub(p.Resets).Abs() < time.Minute
}

// capLimits are the windows of a that count model, each with the windows
// of the pool it draws on, which hold it at caps only.
func (a Allowance) capLimits(model string) []Limit {
	var out []Limit
	for _, l := range a {
		if l.applies(model) {
			out = append(append(out, l), l.pool...)
		}
	}
	return out
}

// knownAllowance is user's allowance in m, the allowances last known,
// matched as accounts are, without regard to case.
func knownAllowance(m map[string]Allowance, user string) (Allowance, bool) {
	for u, a := range m {
		if strings.EqualFold(u, user) {
			return a, true
		}
	}
	return nil, false
}
