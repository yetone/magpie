package provider

// Signing Codex or Claude Code in to the next of its accounts when the one
// it is on has used its allowance up. Codex's requests on its own models go
// through magpie while more of its accounts are on there, and move on to
// the next account when one is out — but the Codex app, once it knows the
// account it is signed in to is out, may not send at all, so no request
// reaches magpie to move on. Claude Code on its own models never comes
// through magpie: it asks Anthropic as the account it is signed in to, and
// that account being out ends its turns with "You've hit your session
// limit" while the gateway has long moved on to another (#208). So
// whichever magpie runs the gateway signs the agent in to the next account
// that is on and has room, as switching it on the Accounts page would: a
// session started after that is on it from the first turn.
//
// It moves at the share Smart routing counts an account spent at, so the
// account the agent is signed in to and the one the gateway goes to agree
// on which is out (#209): the sign-in follows Smart; Smart doesn't follow
// the sign-in. In order, the gateway goes to the first until it is used
// up or refused, so the sign-in moves only once it is used up (#530).
//
// The account it moved from is the one the user made first, and where the
// sign-in follows the gateway it stays that: once it is no longer low
// (backShare) the agent is signed back in to it, as Smart gives it
// requests again then (#408). Where the sign-in alone spends the accounts
// (returnsToFirst), or the gateway itself stays on the next (Until used
// up), the agent stays on the one it moved to till that is spent too. A
// switch the user makes meanwhile ends that. With KeepLogin on the subscription, the agent
// stays signed in to the first, whatever it has left (#524); with
// KeepLoginAs, to that account, wherever it stands in the order. Not while
// magpie only switches the sign-in (SwitchOnly): moving it is then all
// magpie is asked to do, and kept on one account nothing would ever move
// (#1907, keepsLogin).

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/lastgood"
)

// ClaudeThroughMagpie is set by the agent package: whether Claude Code's
// settings send its requests to magpie's gateway (ANTHROPIC_BASE_URL),
// whatever its model and however it signs in there. NextLogin then never
// moves its sign-in (claudeOnGateway). false until it is set, and in a
// process without the agent package.
var ClaudeThroughMagpie = func() bool { return false }

// ClaudeFolderThroughMagpie is ClaudeThroughMagpie for the Claude Code of
// the config folder dir (CLAUDE_CONFIG_DIR): whether its settings.json
// sends its requests to magpie's gateway. Set by the agent package; false
// until then.
var ClaudeFolderThroughMagpie = func(dir string) bool { return false }

// claudeOnGateway says whether agent is Claude Code sending its requests
// to the gateway, which serves them from magpie's accounts (not
// SwitchOnly): its own sign-in is then the user's alone, and nothing
// magpie does by itself moves it (NextLogin, a new order, a "Keep signed
// in as" let go).
func claudeOnGateway(agent string) bool {
	return agent == "claude" && ClaudeThroughMagpie() && !SwitchOnly(agent)
}

// loginSwitchEvery is how often the account each agent is on is looked at.
const loginSwitchEvery = 5 * time.Minute

// codexNearOutEvery is how often the account Codex is signed in to is read
// while it is near out (codexNearOut) or out: the Codex app greys its Send
// from its own reading, and magpie takes the turns over only once its
// reading says the account is out too, so five minutes apart left Send
// grey for up to five (Ethereal499 on X). Read again as soon after the
// reset, magpie gives the app its ChatGPT side back as soon.
const codexNearOutEvery = time.Minute

// codexNearShare is the share of a window past which the account counts
// near out.
const codexNearShare = 90

// codexLookEvery is when KeepOnAnAccountWithRoom looks again, after
// reading u: codexNearOutEvery while the account Codex is signed in to is
// near out or out, or as near its usage cap, else loginSwitchEvery.
func codexLookEvery(u map[string]SubscriptionQuota) time.Duration {
	now := time.Now()
	for _, l := range Logins("codex") {
		q, ok := u[l.User]
		if !l.Active || !ok || q.Error != "" {
			continue
		}
		if q.Held {
			return codexNearOutEvery
		}
		for _, w := range q.Windows {
			if !w.Unlimited && !w.Text && w.Used >= codexNearShare {
				return codexNearOutEvery
			}
		}
		// a cap under codexNearShare is near as many points before it:
		// with only the fixed share, an account capped at 90 was read
		// every five minutes until it was already at its cap, and a run
		// of turns in those minutes took it past to 100 before the
		// switch saw it (yalifesign on X)
		if capNear(q, AccountCapsOf("codex", l.User), 100-codexNearShare, now) {
			return codexNearOutEvery
		}
	}
	return piLookEvery(u)
}

// codexIdleAfter is how long no Codex session file has been written for
// Codex to count idle, and codexIdleLookEvery how often the account Codex
// is signed in to is read then, in place of loginSwitchEvery: nothing
// runs on the account, so a reading every five minutes told nothing new
// and asked chatgpt.com 288 times a day (dludream on Discord). Requests
// magpie sends on the account keep its windows current from what each
// reply says (NoteCodexLimits), and a session written to again has the
// next look read it at once (codexDue).
const (
	codexIdleAfter     = 30 * time.Minute
	codexIdleLookEvery = 30 * time.Minute
)

// codexIdle says whether Codex has written no session in codexIdleAfter.
// A var so tests can say.
var codexIdle = func(now time.Time) bool {
	return codexSessionsQuiet(codexHome(), now, codexIdleAfter)
}

// codexDue says whether a full look of KeepOnAnAccountWithRoom reads
// Codex's accounts at now: next, when the last look set it, has come, or
// that look found Codex idle (idle) and it no longer is.
func codexDue(now, next time.Time, idle bool) bool {
	return !now.Before(next) || idle && !codexIdle(now)
}

// codexEveryAt is how long after a look at now the next reads Codex's
// accounts, given every (codexLookEvery), and whether that is for Codex
// being idle: only an account not near out waits the longer while idle.
func codexEveryAt(every time.Duration, now time.Time) (time.Duration, bool) {
	if every >= loginSwitchEvery && codexIdle(now) && !piHasActiveAccount() {
		return codexIdleLookEvery, true
	}
	return every, false
}

// CodexOutUntil is when the ChatGPT account Codex is signed in to has room
// again, as last read: the latest reset of the windows used up. Zero when
// it isn't out or the reading doesn't say.
func CodexOutUntil() time.Time { return codexOutUntil(knownLoginUsage("codex")) }

// codexOutUntil is CodexOutUntil over the readings u.
func codexOutUntil(u map[string]SubscriptionQuota) time.Time {
	var until time.Time
	for _, l := range Logins("codex") {
		q, ok := u[l.User]
		if !l.Active || !ok || q.Error != "" || !q.Held {
			continue
		}
		for _, w := range q.Windows {
			if w.Unlimited || w.Text || w.Used < 100 || w.ResetsAt == nil {
				continue
			}
			if w.ResetsAt.After(until) {
				until = *w.ResetsAt
			}
		}
	}
	return until
}

// SpentShare is the share of an allowance past which an account is all
// but used up: Smart routing keeps it for when no other can take a
// request, and the agent signed in to it is signed in to another.
const SpentShare = 98

// SpentShareOf is the share past which routing counts an account spent:
// SpentShare, but In order sends requests to the first until a window of it
// is used up or the vendor refuses it, so there an account at 98% is still
// tried in its turn (#530); Until used up, and Before expiry, one by one,
// stay on one until then too.
func SpentShareOf(routing string) float64 {
	if routing == Ordered || routing == Drain || routing == PaceDrain {
		return 100
	}
	return SpentShare
}

// loginSwitching is how magpie moves agent's sign-in, as its subscription
// says: the share the account it is on is moved off at, and whether it is
// kept on the first instead (keepsLogin).
func loginSwitching(agent string) (share float64, keep bool) {
	for _, p := range storedProviders() {
		if p.ID == agent {
			return SpentShareOf(p.Routing), p.keepsLogin()
		}
	}
	return SpentShare, false
}

// returnsToFirst says whether magpie signs agent back in to the account
// it moved it off once that has room again (#408), rather than leaving it
// on the one it moved it to till that is spent in turn. The sign-in goes
// back where it follows the gateway: Codex's requests go through magpie,
// whose Smart and In order give the first account requests again once it
// has room (#209), and In order on any subscription is the user's word
// that the first comes first. Where the sign-in is what spends the
// accounts — Claude Code asks Anthropic itself, and Codex whose sign-in
// alone magpie switches (SwitchOnly) — going back at the first's reset
// left the account moved to part used and started the first's next
// window early, which is not "use one up, then the next" (hxy920830 on
// X): there it stays, unless the user said the first comes first. Nor
// does Codex's go back when it is routed Until used up: the gateway then
// keeps its requests on the account it moved to (routes.Drain), so Codex
// signed back in to the first showed that one in use while the other's
// allowance was spent (WalterAIBuilder on X); it stays with the requests,
// and so under Before expiry, one by one, which stays on one as well.
func returnsToFirst(agent string) bool {
	for _, p := range storedProviders() {
		if p.ID == agent {
			// kept on the first (KeepLogin), set aside under SwitchOnly,
			// is still the user's word that the first comes first; asked
			// for the one that resets soonest, they said otherwise since
			if p.soonest() {
				return false
			}
			return p.Routing == Ordered || p.KeepLogin || agent == "codex" && !p.SwitchOnly && p.Routing != Drain && p.Routing != PaceDrain
		}
	}
	return agent == "codex"
}

// backShare is the share below which the account magpie moved the agent
// off is signed back in to: no longer low, as Smart counts it (the
// gateway's lowShare), so it doesn't go back and forth at the edge.
const backShare = 90

// switchedAgents are the agents whose account magpie moves on.
var switchedAgents = []string{"codex", "claude"}

// usedUp reports whether an account's allowance is used up at now: a
// window that stops the account, for every model, at 100%.
func usedUp(q SubscriptionQuota, now time.Time) bool {
	return usedPast(q, 100, now)
}

// UsedUp is usedUp for the CLI's magpie quota wait, so what it waits out
// is what stops an account here. A window the account goes on past on
// its credits (GoesOnCredits) doesn't stop it: a Kiro account whose month
// is used up while a bonus has credits left is still answering, and
// waiting for the month's reset would wait for nothing.
func UsedUp(q SubscriptionQuota, now time.Time) bool {
	for _, w := range q.Windows {
		if !w.Aside && w.Model == "" && w.Used >= 100 && !resetPassed(w, now) && !GoesOnCredits(q, w) {
			return true
		}
	}
	return false
}

// GoesOnCredits says whether the account of q goes on past w, used up,
// on credits it holds (QuotaWindow.Credits): a plugin's account whose
// plugin says so, or a ChatGPT account the user lets spend them
// (CodexCredits).
func GoesOnCredits(q SubscriptionQuota, w QuotaWindow) bool {
	return w.Credits && (q.Provider != "codex" || CodexCredits(q.User))
}

// BackAt is when a used-up account has room again: when the last of the
// windows that stop it (UsedUp's) starts again, a window's seconds to go
// counted from now. Zero when one of them doesn't say.
func BackAt(q SubscriptionQuota, now time.Time) time.Time { return backAt(q, now, true) }

// backAt is BackAt; credits false counts a window the account goes on
// past on its credits too, as usedUp does.
func backAt(q SubscriptionQuota, now time.Time, credits bool) time.Time {
	var back time.Time
	for _, w := range q.Windows {
		if w.Aside || w.Model != "" || w.Used < 100 || resetPassed(w, now) || credits && GoesOnCredits(q, w) {
			continue
		}
		var at time.Time
		switch {
		case w.ResetsAt != nil:
			at = *w.ResetsAt
		case w.ResetSecs > 0:
			at = now.Add(time.Duration(w.ResetSecs) * time.Second)
		default:
			return time.Time{}
		}
		if at.After(back) {
			back = at
		}
	}
	return back
}

// resetPassed says whether w has started again by now: its reset time has
// passed, whatever share it was read at. One that gives no reset time
// can't say.
func resetPassed(w QuotaWindow, now time.Time) bool {
	return w.ResetsAt != nil && !now.Before(*w.ResetsAt)
}

// usedPast reports whether one of q's windows that stop the account for
// every model is at share or past at now. A window whose reset has passed
// has started again, whatever share it was read at: a reading kept from
// before, or one the vendor gave late (Claude Code's /usage tells a reset
// to the minute), says nothing of now.
func usedPast(q SubscriptionQuota, share float64, now time.Time) bool {
	for _, w := range q.Windows {
		if !w.Aside && w.Model == "" && w.Used >= share && !resetPassed(w, now) {
			return true
		}
	}
	return false
}

// claudeUsedUp says a Claude account is used up: Claude Code said it hit
// its limit (out), or a window of its reading q is at 100% (its "Extra
// usage" window too: it is spending overage). Codex's never is here.
func claudeUsedUp(agent string, out, known bool, q SubscriptionQuota, now time.Time) bool {
	return agent == "claude" && (out || known && q.Error == "" && usedPast(q, 100, now))
}

// NextLogin is the account agent should be signed in to instead of the
// one it is on: the account magpie moved it off, once that has room again
// (back); else, when the one it is on is spent, the first of its other
// accounts that are on in magpie, in the order they were saved (or the one
// that resets soonest first, SwitchSoonest), whose allowance is known and
// not spent, or, when every one is past its line too, the one with the
// most room left (roomLeft). A saved Claude account not read yet is read
// then (readSpare). ok is false when the agent should stay.
func NextLogin(ctx context.Context, agent string) (from, to string, back, ok bool) {
	if leftAlone(agent) || claudeApart(agent) {
		return "", "", false, false // magpie has no say in its sign-in, or was told to leave it be
	}
	if !autoSwitchOn(agent) {
		// the user keeps the account to the picker: Codex (#8542), Claude
		// Code used up on one account first (xiaoyumuxi on Discord)
		return "", "", false, false
	}
	if agent == "claude" && claudeTokenInUse() != "" {
		// on a setup-token the user switched it to, whose allowance can't
		// be read: it stays there till they switch it again
		return "", "", false, false
	}
	var spares []Login
	var first *Login
	ls := Logins(agent)
	for i, l := range ls {
		switch {
		case l.Active:
			from = l.User
		case l.Returns && switchable(l):
			first = &ls[i]
		}
		// never one Codex keeps signed in in another folder (switchSavedLogin)
		// nor one added by a setup-token, which Claude Code can't be
		// signed in to, nor one kept access token only (switchable)
		if !l.Active && l.On && l.Lapsed == "" && switchable(l) {
			spares = append(spares, l)
		}
	}
	// kept on an account of the user's choosing, the agent goes back to
	// it whenever it is on another, and never moves off it (#524)
	if as := keptAs(agent); as != "" {
		i := slices.IndexFunc(ls, func(l Login) bool { return strings.EqualFold(l.User, as) })
		if from == "" || strings.EqualFold(from, as) || i < 0 || ls[i].Lapsed != "" {
			return "", "", false, false
		}
		return from, ls[i].User, true, true
	}
	if from == "" || len(spares) == 0 {
		return "", "", false, false
	}
	// kept on the first, the agent goes back to it at once, however little
	// that has left (#524)
	share, keep := loginSwitching(agent)
	if keep && first != nil && first.On && first.Lapsed == "" {
		return from, first.User, true, true
	}
	// Claude Code sending its requests to the gateway: the gateway moves
	// them on to an account with room by itself, so the sign-in moved off
	// a spent account served nothing and only took away what Claude Code
	// has as that account, its claude.ai connectors (MCP) among them. The
	// user set Claude Code back to their main account over and over, and
	// magpie moved it to their quota account again each time (oreoft on
	// Discord). It stays where the user put it then, and is not taken
	// back to the account magpie moved it off before it went through the
	// gateway either: Claude Code's sessions record the account they began
	// on, and that return asked "This session belongs to another account"
	// in every open one (billprestigio on X). Moving it is all magpie is
	// asked to do under SwitchOnly, whose accounts the gateway doesn't
	// serve.
	if claudeOnGateway(agent) {
		return "", "", false, false
	}
	// the account it is on, and the one it goes back to, are read; the
	// spares only once the one it is on is spent (below): every account
	// read at once on each look was a burst no official client makes
	var firstUser string
	if first != nil && returnsToFirst(agent) {
		firstUser = first.User
	}
	u := someLoginUsage(ctx, agent, from, firstUser)
	now := time.Now()
	// the model families Claude Code is on: an account out for one
	// family's limit alone (Claude Code's "You've hit your Fable limit")
	// is out only for Claude Code on that family (claudeSaidOutFor)
	var fams []string
	if agent == "claude" {
		fams = claudeOnFamilies(now)
	}
	// an account at its usage cap is spent as one at the share below
	// (account_caps.go): it is moved off, and none is moved to or back to
	// till the window it filled renews
	capped := func(user string, q SubscriptionQuota) bool {
		return capReached(q, AccountCapsOf(agent, user), now)
	}
	// an account the Codex app holds (codexHeld: not allowed, no credits
	// to go on with) is spent whatever its windows read: the app sends
	// nothing for it, and a workspace seat at its owner's limit or a spend
	// cap is held with every window under the share
	if first != nil && first.On && first.Lapsed == "" && returnsToFirst(agent) {
		if q, known := u[first.User]; known && q.Error == "" && !q.Held && !usedPast(q, backShare, now) && !capped(first.User, q) &&
			(agent != "claude" || !claudeSaidOutFor(first.User, fams, now)) {
			return from, first.User, true, true
		}
	}
	// kept on the first, it stays there however little that has left; and
	// it moves on at the share its routing counts the account spent at.
	// A window whose reset has passed counts as started again (usedPast),
	// on every account, however its reading came
	q, known := u[from]
	// a Claude account /usage can't read that Claude Code was refused on
	// for its limit is spent as one read past the share (claudeOutUnread)
	// and so is one Claude Code said hit its limit, till the reset it
	// named (claudeSaidOut), whatever an older reading says
	out := agent == "claude" && (claudeOutUnread(from, fams, known, q, now) || claudeSaidOutFor(from, fams, now))
	// one the user signed the agent in to themselves stays while it is
	// spent: moved off at once, their sign-in was undone at the next look
	// (hey_akie on X). Found with room, it is moved on as any other once
	// it runs out (sign_in_chosen.go). A Claude account used up (a window
	// at 100%, or Claude Code said it hit its limit) is moved on to one
	// with room all the same: Claude Code answers nothing on it but "You've
	// hit your limit", or spends its extra usage, and the user signed in
	// to it when every account was out was left there a week after another
	// had room again (the owner). A Codex account goes on on its credits.
	if !keep && choseSignIn(agent, from) && !claudeUsedUp(agent, out, known, q, now) {
		if !known || q.Error != "" || q.Held || usedPast(q, share, now) || capped(from, q) {
			return "", "", false, false
		}
		forgetChosenSignIn(agent)
	}
	if keep || !out && (!known || q.Error != "" || !q.Held && !usedPast(q, share, now) && !capped(from, q)) {
		return "", "", false, false
	}
	if agent == "codex" && !q.Held && !capped(from, q) && spendsFirst(from, q) {
		// set to spend its credits before another account, and holding
		// some: Codex stays on it (jojonas_xyz on X)
		return "", "", false, false
	}
	users := make([]string, 0, len(spares))
	for _, l := range spares {
		users = append(users, l.User)
	}
	for user, q := range someLoginUsage(ctx, agent, users...) {
		u[user] = q
	}
	if switchesSoonest(agent) {
		soonestFirst(spares, u, now)
	}
	// every spare past its line too: the one with the most room left, when
	// it has more than the one it is on by roomMargin, so that the agent
	// isn't moved to and fro between two all but even; else it stays
	best, most := "", math.Inf(-1)
	if !q.Held && !out {
		most = roomLeft(q, share, AccountCapsOf(agent, from), now) + roomMargin
	}
	stale := ""
	for _, l := range spares {
		q, known := u[l.User]
		old := false
		if agent == "claude" {
			// a saved Claude account magpie has no reading of, or one too
			// old to go by: read now, by Claude Code's /usage in its own
			// directory, one account at a time and only till one has room
			var out bool
			if q, known, old, out = claudeSpare(ctx, l, fams, q, known, now); out {
				continue
			}
		}
		if !known || q.Error != "" || q.Held {
			continue
		}
		if !usedPast(q, share, now) && !capped(l.User, q) {
			if old {
				// still too old to go by: every spare read freshly first
				if stale == "" {
					stale = l.User
				}
				continue
			}
			return from, l.User, false, true
		}
		if r := roomLeft(q, share, AccountCapsOf(agent, l.User), now); r > most && !old {
			best, most = l.User, r
		}
	}
	if best != "" {
		return from, best, false, true
	}
	if stale != "" {
		return from, stale, false, true
	}
	return "", "", false, false
}

// soonestFirst orders spares by when the longest allowance of each (the
// week's, a workspace seat's month) resets, soonest first: what is left of
// it then is lost first. One that hasn't been read, or whose reset has
// passed since, so that all of it is there again, comes after them, in the
// order they were saved. It goes by the readings there are and asks for
// none: a reset told earlier stays right until it comes.
func soonestFirst(spares []Login, u map[string]SubscriptionQuota, now time.Time) {
	resets := func(l Login) (at time.Time) {
		var span time.Duration
		for _, w := range u[l.User].Windows {
			if w.Aside || w.Model != "" || w.Unlimited || w.ResetsAt == nil || w.Span <= span {
				continue
			}
			at, span = *w.ResetsAt, w.Span
		}
		if !at.After(now) {
			return time.Time{}
		}
		return at
	}
	slices.SortStableFunc(spares, func(a, b Login) int {
		x, y := resets(a), resets(b)
		if x.IsZero() || y.IsZero() {
			return cmp.Compare(btoi(x.IsZero()), btoi(y.IsZero()))
		}
		return x.Compare(y)
	})
}

// spendsFirst says whether the Codex account user, read as q, is set to
// spend its credits before another account (CodexCreditsFirst) and holds
// some, as its windows say (QuotaWindow.Credits).
func spendsFirst(user string, q SubscriptionQuota) bool {
	return CodexCreditsFirst(user) && slices.ContainsFunc(q.Windows, func(w QuotaWindow) bool { return w.Credits })
}

// roomMargin is how much more room (roomLeft) an account past its line
// needs than the one the agent is on, past its line too, to be moved to.
const roomMargin = 1

// roomLeft is how far the fullest of q's windows that stop the account for
// every model is below the line it is moved off at: its own usage cap
// (account_caps.go) when that is lower, else share. Below zero when it is
// past the line; a window renewed since it was read, or none, leaves the
// whole line.
func roomLeft(q SubscriptionQuota, share float64, caps WindowCaps, now time.Time) float64 {
	caps = caps.whole()
	room := share
	for _, w := range q.Windows {
		if w.Aside || w.Model != "" || w.Unlimited || resetPassed(w, now) {
			continue
		}
		line := share
		if c, _, _ := caps.limitShare(w.Name, w.Limit, false); c > 0 && c < line {
			line = c
		}
		room = min(room, line-w.Used)
	}
	return room
}

// NextInOrder is the account `magpie accounts switch <agent> next` signs
// agent in to: of its other accounts the agent can be signed in to, taken
// in their order from the one after the account it is on, the first whose
// allowance is known and has room; when none has, the one with the most
// room left (roomLeft), and over says so. A saved Claude account not read
// yet is read then, as NextLogin's spares are.
//
// An account off in magpie is taken too, as switching to it by name or
// from the accounts list is: on/off is whether the gateway's requests go
// to it, not whether the agent may be signed in to it. An account the
// agent signed itself in to (Claude Code's /login, codex login) starts
// off, and next passed over it (StringKe, #4532). The automatic switch
// (NextLogin) still takes only accounts that are on.
func NextInOrder(ctx context.Context, agent string) (to string, over bool, err error) {
	if !slices.Contains(loginAgents, agent) {
		return "", false, fmt.Errorf("next switches Claude Code's and Codex's accounts; name the %s account to switch to", agent)
	}
	ls := Logins(agent)
	at := slices.IndexFunc(ls, func(l Login) bool { return l.Active })
	var order []Login
	for i := range ls {
		l := ls[(at+1+i)%len(ls)]
		if !l.Active && l.Lapsed == "" && switchable(l) {
			order = append(order, l)
		}
	}
	if len(order) == 0 {
		return "", false, fmt.Errorf("%s has no other account in magpie to switch to", agent)
	}
	users := make([]string, 0, len(order))
	for _, l := range order {
		users = append(users, l.User)
	}
	share, _ := loginSwitching(agent)
	u := someLoginUsage(ctx, agent, users...)
	now := time.Now()
	var fams []string
	if agent == "claude" {
		fams = claudeOnFamilies(now)
	}
	best, most := "", math.Inf(-1)
	stale := ""
	for _, l := range order {
		q, known := u[l.User]
		old := false
		if agent == "claude" {
			var out bool
			if q, known, old, out = claudeSpare(ctx, l, fams, q, known, now); out {
				continue
			}
		}
		if !known || q.Error != "" || q.Held {
			continue
		}
		caps := AccountCapsOf(agent, l.User)
		if !usedPast(q, share, now) && !capReached(q, caps, now) {
			if old {
				if stale == "" {
					stale = l.User
				}
				continue
			}
			return l.User, false, nil
		}
		if r := roomLeft(q, share, caps, now); r > most && !old {
			best, most = l.User, r
		}
	}
	if best == "" && stale != "" {
		return stale, false, nil
	}
	if best == "" {
		return "", false, fmt.Errorf("magpie has no reading of %s's other accounts' usage: name the one to switch to (magpie accounts switch %s <email>)", agent, agent)
	}
	return best, true, nil
}

// claudeSpare is the saved Claude account l's reading for the switch,
// read (q as routing has it, known: there is one): read again now
// (readSpare) when there is none to go by (unreadSpare) or it is too old
// (staleSpare). out says Claude Code said the account hit its limit and
// the reset it named hasn't come (claudeSaidOut), whatever the reading:
// it is passed over. old says the reading is still too old after.
func claudeSpare(ctx context.Context, l Login, fams []string, q SubscriptionQuota, known bool, now time.Time) (_ SubscriptionQuota, _ bool, old, out bool) {
	if claudeSaidOutFor(l.User, fams, now) {
		return q, known, false, true
	}
	if !known || unreadSpare(q) || staleSpare(q, now) {
		q, known = readSpare(ctx, l)
		if claudeSaidOutFor(l.User, fams, now) {
			return q, known, false, true
		}
	}
	return q, known, known && staleSpare(q, now), false
}

// unreadSpare says q, a saved Claude account's reading, has nothing to go
// by: never read (a /usage not run), or a read that failed for a reason
// not the account's own. Its /usage is then run (readSpare).
func unreadSpare(q SubscriptionQuota) bool {
	return q.Error != "" && (readDeferred(q.Error) || !claudeDenied(q.Error))
}

// readSpare is the reading of the saved Claude account l, its /usage run
// now when claudeWindows allows (spareRead: once, then again only after a
// wait), rather than the minute's cached "not read yet".
func readSpare(ctx context.Context, l Login) (SubscriptionQuota, bool) {
	forgetLoginReading(l)
	q, known := someLoginUsage(readingSpare(ctx), l.Agent, l.User)[l.User]
	return q, known
}

// SwitchWhenSpent signs agent in to the next of its accounts when the one
// it is on is spent, or back to the one it moved off once that has room
// (NextLogin), and answers the account it signed it in to, "" when it
// stayed.
func SwitchWhenSpent(ctx context.Context, agent string) (string, error) {
	if claudeApart(agent) {
		return "", nil // no sign-in of Claude Code's to move (claude_isolated.go)
	}
	// a sign-in the user made since the last look is theirs (noteSignIn)
	noteSignIn(agent)
	from, to, back, ok := NextLogin(ctx, agent)
	if !ok {
		return "", nil
	}
	// the first moved off, not one moved to on the way
	r, _ := loginReturnOf(agent, from)
	if err := switchLoginBy(agent, to, true); err != nil {
		return "", err
	}
	signedInByMagpie(agent, to)
	if back {
		setLoginReturn(agent, loginReturn{})
		if keptAs(agent) != "" {
			log.Printf("%s: kept signed in to %s; signed it back in to it from %s", agent, to, from)
		} else {
			log.Printf("%s: %s has room again; signed it back in to it", agent, to)
		}
	} else {
		if r.Back == "" {
			r.Back = from
		}
		r.To = to
		setLoginReturn(agent, r)
		share, _ := loginSwitching(agent)
		log.Printf("%s: %s has used %g%% or more of its allowance; signed it in to %s", agent, from, share, to)
		if agent == "codex" {
			codexAppSwitched(true, true)
			noteCodexContinue(from, to, time.Now())
		}
	}
	if agent == "codex" {
		if was := CodexAppStale(); was != "" {
			// a switch off a spent account restarts it either way: left on
			// that account, the app greys Send for every model
			if codexRestartsApp() || !back {
				log.Printf("codex: the Codex app is still signed in to %s, and shows its limits, until its app-server is restarted once no Codex turn runs", was)
			} else {
				log.Printf("codex: the Codex app is still signed in to %s, and shows its limits, until it is restarted: magpie restarts it for a switch back only with \"Restart the Codex app to follow\" on", was)
			}
		}
	}
	// the models the agent is offered are the new account's plan's
	catalog.Touched()
	return to, nil
}

// loginReturn is the account magpie signed an agent out of when it was
// spent (Back), and the one it signed it in to (To): while the agent is
// still on To, Back is signed in again once it has room.
type loginReturn struct {
	Back string `json:"back"`
	To   string `json:"to"`
}

var loginReturnsMu sync.Mutex

func loginReturnsPath() string { return filepath.Join(filepath.Dir(Path()), "login-returns.json") }

func readLoginReturns() map[string]loginReturn {
	m := map[string]loginReturn{}
	if b, err := os.ReadFile(loginReturnsPath()); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

// loginReturnOf is the account to sign agent back in to, when it is still
// on the one magpie moved it to (active): one signed in otherwise since,
// by the user or the agent itself, is the user's choice.
func loginReturnOf(agent, active string) (loginReturn, bool) {
	loginReturnsMu.Lock()
	defer loginReturnsMu.Unlock()
	r, ok := readLoginReturns()[agent]
	if !ok || r.Back == "" || !strings.EqualFold(r.To, active) || strings.EqualFold(r.Back, active) {
		return loginReturn{}, false
	}
	return r, true
}

// setLoginReturn keeps r for agent; an empty one forgets it.
func setLoginReturn(agent string, r loginReturn) {
	loginReturnsMu.Lock()
	defer loginReturnsMu.Unlock()
	m := readLoginReturns()
	if _, had := m[agent]; !had && r.Back == "" {
		return
	}
	if r.Back == "" {
		delete(m, agent)
	} else {
		m[agent] = r
	}
	b, err := json.MarshalIndent(m, "", "  ")
	if err == nil {
		// readLoginReturns reads a file that doesn't parse as none: it is
		// kept aside before it is written over
		err = lastgood.KeepUnparsed(loginReturnsPath(), lastgood.Into[map[string]loginReturn])
	}
	if err == nil {
		err = writePrivate(loginReturnsPath(), append(b, '\n'))
	}
	if err != nil {
		log.Printf("%s: keeping the account to go back to: %v", agent, err)
	}
}

// codexWasUsedUp is whether the account Codex is signed in to was out
// (CodexUsedUp) at the last look.
var codexWasUsedUp atomic.Bool

// noteCodexUsedUp tells the agents' files when the account Codex is signed
// in to runs out (CodexUsedUp: of its allowance and its credits), or has
// room again: the Codex app sends nothing at all for an account that is
// out, a magpie model's turn included, so the agent package then makes
// magpie Codex's provider, and puts it back beside the sign-in after
// (#540). Only a change is told: from the last look's answer, or from
// known, what CodexUsedUpKnown said before this look read again, which
// is what the sync last went by. Codex signed in by hand to an account
// whose kept reading said held made magpie its provider at that sync,
// and the look's fresh "room" was the same as its last answer (for the
// account Codex was on before), so nothing told the sync again.
func noteCodexUsedUp(known, now bool) {
	if codexWasUsedUp.Swap(now) != now || known != now {
		catalog.Touched()
	}
}

// KeepOnAnAccountWithRoom runs SwitchWhenSpent for Codex and Claude Code a
// minute after it starts and every loginSwitchEvery after that (Codex's
// codexLookEvery), until ctx ends, and keeps Claude Code's proxy that of
// its account (SyncClaudeProxyEnv). Between those looks Claude's sign-in is
// looked at every claudeLookEvery when claudeLookDue: Claude Code asks
// Anthropic itself, and an account burnt fast was out minutes before the
// next look (#4443).
func KeepOnAnAccountWithRoom(ctx context.Context) {
	t := time.NewTimer(firstSignInLook)
	defer t.Stop()
	live := false
	defer func() {
		if live {
			codexLiveChecks.Add(-1)
		}
	}()
	var full time.Time // when the next full look is due; zero: now
	// when a full look next reads Codex's accounts (zero: the first), and
	// whether the last that did found Codex idle
	var codexNext time.Time
	codexWasIdle := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		// a reply's word that the account is out is read at once only
		// while this loop, which reads the vendor itself, has started
		// reading and still runs: a test's short-lived gateway never does
		if !live {
			live = true
			codexLiveChecks.Add(1)
		}
		claudeDue := claudeLookDue()
		if time.Now().Before(full) {
			if claudeDue {
				lookAtSignIn(ctx, "claude")
			}
			signInsLooked(false)
			t.Reset(min(time.Until(full), claudeLookEvery))
			continue
		}
		now := time.Now()
		readCodex := codexDue(now, codexNext, codexWasIdle)
		// what the sync last went by, before this look reads again
		known := readCodex && CodexUsedUpKnown()
		for _, agent := range switchedAgents {
			if agent == "codex" && !readCodex {
				continue
			}
			lookAtSignIn(ctx, agent)
		}
		if readCodex {
			lookAtPiSignIn(ctx)
		}
		// a sign-in made in Claude Code itself, or a proxy picked since,
		// takes its account's proxy too (#1807)
		syncClaudeProxyEnvNow()
		if readCodex {
			c, cancel := context.WithTimeout(ctx, time.Minute)
			noteCodexUsedUp(known, CodexUsedUp(c))
			restartCodexAppLeftOnSpent(c)
			cancel()
			var codexEvery time.Duration
			codexEvery, codexWasIdle = codexEveryAt(codexLookEvery(knownLoginUsage("codex")), time.Now())
			codexNext = time.Now().Add(codexEvery)
		}
		// Codex's own sign-in refused for good, or signed in again since
		noteCodexGoneNow()
		every := min(loginSwitchEvery, max(time.Until(codexNext), 0))
		full = time.Now().Add(every)
		signInsLooked(true)
		t.Reset(min(every, claudeLookEvery))
	}
}

// restartCodexAppLeftOnSpent has the Codex app's app-server restarted, as
// a switch off a used-up account has it (codexAppSwitched spent), when it
// is still on an account Codex was switched off (CodexAppStale) and that
// account is now held (codexHeld). magpie's switch back to the first, or to
// the account Codex is kept signed in to, leaves the app running unless
// RestartApp is on, and the app-server keeps the account it started on:
// once that one ran out, the app greyed Send for every model, magpie's and
// another provider's too, while magpie read only the account Codex is
// signed in to, which had room, and never restarted it (nb5p on Discord:
// B first in magpie, the app on A). Once for each app-server left.
func restartCodexAppLeftOnSpent(ctx context.Context) {
	was := CodexAppStale()
	if was == "" {
		return
	}
	codexDaemonMu.Lock()
	left := codexAppLeft
	done := left == codexAppLeftRestarted
	codexDaemonMu.Unlock()
	if done || !strings.EqualFold(left.user, was) {
		return
	}
	for user, q := range someLoginUsage(ctx, "codex", was) {
		if !strings.EqualFold(user, was) || q.Error != "" || !q.Held {
			continue
		}
		codexDaemonMu.Lock()
		codexAppLeftRestarted = left
		codexDaemonMu.Unlock()
		log.Printf("codex: the Codex app is still signed in to %s, which is used up; its app-server is restarted once no Codex turn runs, for the app to read the account Codex is signed in to", was)
		codexAppSwitched(true, false)
		return
	}
}

// codexAppLeftRestarted is the app-server left on an account that
// restartCodexAppLeftOnSpent last had restarted. codexDaemonMu is held.
var codexAppLeftRestarted leftDaemon

// firstSignInLook is when KeepOnAnAccountWithRoom first looks. A var so
// tests can say.
var firstSignInLook = time.Minute

// signInsLooked is told after each of KeepOnAnAccountWithRoom's looks,
// whether it was a full one. A var so tests can wait on it.
var signInsLooked = func(full bool) {}

// lookAtSignIn is one look of KeepOnAnAccountWithRoom at agent's sign-in.
func lookAtSignIn(ctx context.Context, agent string) {
	c, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	if _, err := SwitchWhenSpent(c, agent); err != nil {
		log.Printf("%s: switching to an account with room: %v", agent, err)
	}
}
