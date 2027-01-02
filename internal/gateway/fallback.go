package gateway

// Fallback: a provider can name models to use when it can't take a request
// — a coding plan out of quota, a rate limit, an overloaded or failing
// vendor. The request goes to the next one only while none of the reply has
// been sent, so an agent sees one clean answer from whoever gave it, never a
// half from each. A provider that just failed that way waits at the back of
// the line for a minute, rather than costing every request a doomed try.
//
// A provider with several keys on is several candidates, one per key, in
// order, and so is a subscription with several accounts on: when one
// account runs out, the next account of the same provider takes the
// request before any fallback model does. A key can be made for one
// protocol only, as some relays hand them out; see perKey.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/jsonread"
	"github.com/yetone/magpie/internal/lazy"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/plugin"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/routes"
	"github.com/yetone/magpie/internal/settings"
	"github.com/yetone/magpie/internal/usage"
)

const fallbackCooldown = time.Minute

// groupBudget is how long a group's serial walk may wait on members that
// are slow to start, in all: below the 600s a client gives up at, so the
// error comes from magpie and names the budget, and no member is blamed
// for the client hanging up first (#5113). A var for tests.
var groupBudget = 540 * time.Second

type candidate struct {
	p     provider.Provider
	model string
	rest  string // what rests after a failure: the provider, or one of its keys
	// media, decides say what the request is when it isn't a chat: one for
	// an image, a video, speech, a transcription, an embedding or a rerank,
	// or a decision (weighRouted)
	media, decides bool
	// size is the request's body as the agent sent it, in bytes, for Speed
	// first to count its upload (speed.go); 0 for one it doesn't
	size int
	// effort is the reasoning the group's member it is of is fixed at
	// ("provider/model:low"); "" for one that follows the agent or the group
	effort string
	// levels are the reasoning levels the member follows the agent among
	// (Member.Levels, "provider/model:low+high"): what the agent asks is
	// sent at the nearest of them. nil for one fixed or following the group.
	levels []string
	// effortMap is, for a member following the group, the level it sends
	// in place of the one asked for (Member.EffortMap); nil sends it as
	// asked
	effortMap map[string]string
	// fast is set on a member the group sends in its vendor's fast mode
	// (Group.Fast); ultra on an agent's fast pick sent Ultrafast (#1954)
	fast, ultra bool
	// rank is its place in its provider's own list of accounts or keys,
	// the order the provider's page shows and a drag sets (#217)
	rank int
	// capped is set on an account left out as held at its usage cap
	capped *capHold
	// letPast is set on an account a reset was just spent for
	// (autoReset): let in past its usage cap on purpose, so not held
	// there as it is tried though a reading still says it is at it.
	// Another account at its cap as its try begins came to it after it
	// was planned, and is held (#6958)
	letPast bool
	// pastCap is set on one at or past the usage cap set on it, which
	// holds no request that passes the caps (provider.Provider.CapsPassed)
	pastCap bool
	// noURL is the protocol its provider's keys are all set to that the
	// provider has no URL for (#1702): the provider is tried whole, on the
	// URLs it has, and the routing trace says why
	noURL provider.Protocol
	// seats are its places in the rounds of the groups routed by weight
	// it is in (weightedUnits), for affinity to charge the member that
	// keeps a conversation (weightedKept)
	seats []wrrSeat
	// probes are the pools routed Speed first whose orders counted the
	// request toward their next probe (routes.Probing), for affinity to
	// take back when it keeps a conversation where it was (speedKept)
	probes []speedProbe
	// firstToken is the FirstToken of the innermost group of those the
	// member is in that sets one (#2246): a group in a group times its own
	// members' first tokens, the group asked for only those that set none
	firstToken int
	// patience is the Patience of the innermost group of those the member
	// is in that sets one (#2410): a group in a group waits out its own
	// members' busy failures, the group asked for only those that set none;
	// 0 falls back to the asked group's Waits, PatienceOff skips replan
	patience int
	// member is the member of the group asked for it is of, as the group
	// spells it (Member.Path[0]): a group in the group is one member.
	// place is that member's place in the group's list, 1 for its first,
	// 0 for one not of a group (planGroup): what the user put first is
	// what a member listed after it stands in for (standsInFor)
	member string
	place  int
	// rerouted is when the user last changed, in the group asked for or
	// in one of its groups this one is reached through, how it routes or
	// what it lists ahead of this one (provider.Member.ReroutedAt)
	rerouted time.Time
	// amounts are the amounts of the pause rules that hold for the member
	// now, none gone as it was planned (provider.Member.Amounts): checked
	// again as it is asked (amountTake)
	amounts []provider.PauseAmount
	// caps are the caps on requests at once (Group.Caps) of the members
	// it is of, the group asked for's first and a group in it's after:
	// each a lane of its own, taken before its key's or account's
	// (memberLanes)
	caps []memberCap
	// redact is what the groups the member is in say of masking
	// (Member.Masking): "" for one that is in none, or none says
	redact string
	// reserve is set, to the provider's AtOnce, on an account or key held
	// back past the first that many (keepAtOnce): tried after them, never
	// given a request for want of a slot (laneMate) nor kept on by a
	// conversation (affine)
	reserve int
	// samePlan is a ChatGPT account whose own list lacks the model while one
	// on its plan has it (samePlanAside): tried after those that list it
	samePlan bool
	// off is an account or key the user turned off, sent a request pinned
	// to it (pinOff): its failure rests nothing, as a test sent to it
	// writes nothing, and routing goes on leaving it out
	off bool
	// everyOne is set on one only the fallbacks every provider goes on
	// to (settings' Fallback) reached: the routing groups the user built
	// around the model asked come before it (onlyEveryOnes)
	everyOne bool
	// retryDeclined is the upstream reply's hint on this try only.
	retryDeclined bool
	// limits is what the limit being rested rests, set by restAfterMarked
	// on its own copy (unsaidLimit).
	limits restScope
}

// Either the user or the upstream can rule out another try (#10269).
func (c *candidate) retryInPlaceOff() bool {
	return c.p.RetryInPlaceOff || c.retryDeclined
}

// onlyEveryOnes says nothing in cs is the provider's own nor one of its
// own fallbacks: none, or only those every provider falls back to.
func onlyEveryOnes(cs []candidate) bool {
	return !someOf(cs, func(c *candidate) bool { return !c.everyOne })
}

// unmasked says a request to the try goes as written: its groups say so,
// or none says otherwise and its provider is set to (provider.UnmaskedBy).
func (c *candidate) unmasked() bool { return provider.UnmaskedBy(c.redact, c.p) }

// capHold is how an account is held at its usage cap: the cap of the
// fullest window at or past its own cap, that window's share used, and when the last such window
// renews (zero when one doesn't say). noCredits: it is a Codex account
// held at 100% as it is set not to spend its credits (cap is 100 then),
// or with extra a Claude account as it is set not to spend extra usage
// (provider.ClaudeExtraUsage) or its extra usage is at its cap, or with
// wallet a plugin's account as it isn't let spend its vendor's wallet past
// the plan (provider.HoldsWallet).
type capHold struct {
	cap  float64
	used float64
	// amount: held at a window's fixed amount (provider.CapHold.Amount),
	// count of it used, in unit
	amount, count float64
	unit          string
	back          time.Time
	noCredits     bool
	extra         bool
	wallet        bool
	// credits: beside noCredits, the account's last reading says it still
	// holds credits, so only the switch keeps them from being spent
	// (sunlin1234 on X)
	credits bool
	// unread: held by a careful provider as its usage can't be told, why
	// (carefulDoubt), cap then the account's own
	unread string
	// turn: held short of cap, as a turn there is taken to spend this
	// many points, and those come back no reading has yet (nearCapHeld);
	// ahead of it what those are taken to spend
	turn, ahead float64
	// spend: a key held at the spend cap set on it (provider.SpendCap),
	// cap then 100 and used the share of it spent
	spend *spendHold
	// window: the window holding it (provider.CapHold.Window), own when
	// the cap there is that window's own; spends: what the account is
	// set to spend past its vendor's 100% ("credits", "extra usage"),
	// which a cap below 100 holds it before (zwm_vincent on X: credits
	// on, a 99% cap, every turn refused at 98%)
	window string
	own    bool
	spends string
	// pace: held by the pace that window is kept to (provider.CapHold.Pace):
	// cap is then the share of it free to use so far, back when more is
	pace bool
	// some: the cap stops chosen models only, the one asked among them
	// (provider.CapHold.Some)
	some bool
}

// capHoldOf is the hold h of the account a, its caps caps, puts on it:
// the window and the cap there, what a cap the user set keeps it from
// spending past its vendor's 100%, and whether its readings al say it
// holds the credits it is set not to spend.
func capHoldOf(h *provider.CapHold, a *provider.Account, al provider.Allowance, caps provider.WindowCaps) *capHold {
	id, plugin := strings.CutPrefix(a.UsageAgent(), "plugin:")
	wallet := plugin && provider.WalletPastPlan(id)
	out := &capHold{cap: h.Cap, used: h.Used, back: h.Back, noCredits: h.Credits, credits: h.Credits && a.Agent == "codex" && al.OnCredits(), extra: h.Credits && a.Agent == "claude", wallet: h.Credits && wallet, amount: h.Amount, count: h.Count, unit: h.Unit, window: h.Window, own: h.Own, pace: h.Pace, some: h.Some}
	if !h.Credits && !h.Pace && !caps.Credits {
		switch {
		case a.Agent == "codex":
			out.spends = "credits"
		case a.Agent == "claude":
			out.spends = "extra usage"
		case wallet:
			out.spends = "wallet balance"
		}
	}
	return out
}

// spendHold is how a key is held at its spend cap: the cap, what magpie
// counted spent in its period, and the period (its start for one in all).
// amount and cur are the cap as the user typed it and its currency, so a
// cap set in yuan is told in yuan; rate is the yuan a dollar counted at.
type spendHold struct {
	usd, spent float64
	period     string
	since      time.Time
	amount     float64
	cur        string
	rate       float64
	// budget: the provider's budget, not a key's spend cap
	// (provider_budget.go); flight what requests under way are held at
	// in it
	budget bool
	flight float64
	// unread: why what was spent can't be told (usage.LogFault), "" when
	// it can
	unread string
	// tokens: a budget of tokens (usd 0), tokensUsed of it used and
	// tokensFlight held by requests under way; cacheReads that they count
	tokens, tokensUsed, tokensFlight int64
	cacheReads                       bool
}

// spendHeld is how the key k of p is held at the spend cap set on it at
// now, nil when it has none or is below it. One whose spend can't be told
// is held too, as a provider at a budget is (budgetHoldOf).
func spendHeld(p *provider.Provider, k provider.KeyAccount, now time.Time) *capHold {
	sc, ok := p.KeySpendCap(provider.KeyID(k.Key))
	if !ok {
		return nil
	}
	start, reset := sc.Window(now)
	spent, err := usage.KeySpent(provider.KeyID(k.Key), start, reset)
	if err == nil && spent < sc.USD {
		return nil
	}
	amount, cur := sc.Amount()
	sp := &spendHold{usd: sc.USD, spent: spent, period: sc.Period, since: start}
	if sc.CNY != nil {
		// a cap typed in yuan is told in yuan, at the rate it was set at
		sp.amount, sp.cur, sp.rate = amount, cur, sc.Rate
	}
	if err != nil {
		reset, sp.unread = now.Add(budgetUnreadRetry), err.Error()
	}
	return &capHold{cap: 100, used: 100 * spent / sc.USD, back: reset, spend: sp}
}

// keyCapHeld is how the key k of p is held at the usage cap set on it (the
// share of its own windows, provider/account_caps.go) for model at now, nil
// when nothing holds it. A key whose windows aren't known (not read yet, or
// the read failed) is not held: unknown is not spent.
func keyCapHeld(p *provider.Provider, k provider.KeyAccount, model string, now time.Time) *capHold {
	h := p.KeyCapHeld(k, model, now, keyAllowance)
	if h == nil {
		return nil
	}
	out := &capHold{cap: h.Cap, used: h.Used, back: h.Back, amount: h.Amount, count: h.Count, unit: h.Unit, some: h.Some}
	if h.Pace {
		// which window is told: nothing else says what it is ahead in
		out.window, out.own, out.pace = h.Window, true, true
	}
	return out
}

// label names a candidate in a call's record: the provider, and the
// account or key when it has several on, as each is shown (AccountShown,
// KeyShown). Display only: nothing matches on it.
func (c *candidate) label() string {
	if c.rest == c.p.ID {
		return c.p.ID
	}
	if c.p.Account != nil {
		return c.p.ID + " (" + c.p.AccountShown(c.p.Account.User) + ")"
	}
	return c.p.ID + " (" + provider.KeyShown(c.p.KeyName, c.p.Key) + ")"
}

// restKey is what a candidate rests by: an account by its user, whether
// or not the agent is signed in to it — magpie can sign Codex in to the
// next account when the one it is on is out, and the one out stays out.
func (c *candidate) restKey() string {
	if a := c.p.Account; a != nil && a.User != "" {
		return c.p.ID + "@" + strings.ToLower(a.User)
	}
	return c.rest
}

// seat is the candidate as one of a group's members has it: its key or
// account, the model, and the effort the member is fixed at.
func (c *candidate) seat() string {
	return provider.WithMemberEffort(c.rest+"/"+c.model, cmp.Or(c.effort, strings.Join(c.levels, "+")))
}

func (c *candidate) isOpenRouterFree() bool {
	return c.p.VendorPreset() == "openrouter" && strings.HasSuffix(c.model, ":free")
}

// restID is the candidate's model's own rest key: a free OpenRouter
// model's, whose rate limit is its free-tier limit, a subscription's, out
// of a pool of its allowance that counts some models only (pooled), any
// key's or account's model its vendor said it doesn't serve it
// (modelRefused) or named as the one limited (modelNamed), and a custom
// provider's or a relay's model limited with nothing said of whose limit
// it is (unsaidLimit). An account-level rest stays on restKey.
func (c *candidate) restID() string {
	return c.restKey() + "/" + c.model
}

// pooled says whether the candidate's subscription, refused for its
// allowance, is out for its model alone (provider.Allowance.Pooled).
func (c *candidate) pooled(now time.Time) bool { return c.pooledIn(allowances, now) }

// pooledIn is pooled with the account's windows read through read.
func (c *candidate) pooledIn(read func(string) map[string]provider.Allowance, now time.Time) bool {
	if c.p.Account == nil {
		return false
	}
	return read(c.p.Account.UsageAgent())[c.p.Account.User].Pooled(c.windowsModel(), provider.SpentShareOf(c.p.Routing), now)
}

// who is the key or account itself, however many the provider has on: a
// provider's one key rests as the provider, and as itself once another
// is added, and a conversation it answered stays with it all the same.
// An account is its user, signed in to or not: rest names the one the
// agent is on by the provider's id alone, which a switch of the agent's
// account hands to another (#209).
func (c *candidate) who() string {
	if c.p.Account == nil && c.p.Key != "" {
		return c.p.ID + "#" + provider.KeyID(c.p.Key)
	}
	return c.restKey()
}

// remoteUpstream is, for a remote magpie's model, the provider there that
// serves it, its id's first part (anthropic of anthropic/claude-…), or a
// group of the remote's, its whole id; "" for any other provider's model,
// and for a remote's model named without one. The remote magpie is one
// key here, but each of its providers is a vendor of its own, with its
// own cache and its own seals (fremontdango on Discord: a group of one
// model from two of the remote's providers kept a conversation on the
// second when the first was resting, as one account, where the same
// group on the remote moved it as gone).
func remoteUpstream(p provider.Provider, model string) string {
	if !p.IsRemoteMagpie() {
		return ""
	}
	if strings.HasPrefix(model, provider.GroupPrefix) {
		return model
	}
	up, _, _ := strings.Cut(model, "/")
	if up == model {
		return ""
	}
	return up
}

// vendor is who as the vendor a conversation is with knows it: the key or
// account, and behind a remote magpie the provider there (remoteUpstream).
// What a vendor keeps of a conversation — its cache, the reasoning and
// compactions it sealed — goes by it; what the user limits on the key
// here — its lanes, requests a minute — still goes by who.
func (c *candidate) vendor() string {
	if up := remoteUpstream(c.p, c.model); up != "" {
		return c.who() + ">" + up
	}
	return c.who()
}

// sameVendor says whether c is with the vendor that who, asked for model,
// was: the same key or account, and behind a remote magpie the same
// provider there. With no model known (an answer the usage log has) it
// is the key or account alone.
func (c *candidate) sameVendor(who, model string) bool {
	return c.who() == who && (model == "" || remoteUpstream(c.p, c.model) == remoteUpstream(c.p, model))
}

// perKey is a provider once per key it has on, in order — or, for a
// signed-in agent, once per account it has on, its own first. A key made
// for one protocol only serves on that one's endpoint, and the keys that
// suit the request go first: the Anthropic key for a Claude model, the
// OpenAI one for a GPT model, else the key that speaks what the agent
// spoke, so nothing is translated that needn't be.
func perKey(p provider.Provider, model string, from provider.Protocol) []candidate {
	out, aside, _ := perKeyOf(p, model, from)
	return append(out, aside...)
}

// perKeyOf is perKey, split: the keys routing goes over, those made for
// another protocol, and the accounts or keys it left out as not listing
// the model. Keys made for different protocols are not one pool: routing
// weighs, rotates and keeps conversations over those made for the
// protocol that suits the request best, and the others are tried only
// after them, in the order they suit it.
func perKeyOf(p provider.Provider, model string, from provider.Protocol) (out, aside, left []candidate) {
	out, aside, left, _ = perKeyBarred(&p, model, from)
	return out, aside, left
}

// perKeyBarred is perKeyOf, and the accounts or keys the user set not to
// serve the model (provider.AccountModels, #474): never tried, whatever
// else there is — none, when every one of them is.
func perKeyBarred(p *provider.Provider, model string, from provider.Protocol) (out, aside, left, barred []candidate) {
	out, aside, left, barred = perKeyEvery(p, model, from)
	out, aside = keepAtOnce(p.AtOnce(), out, aside)
	aside, left = samePlanAside(p.AtOnce(), model, out, aside, left, barred)
	return out, aside, left, barred
}

// keepAtOnce keeps, of a provider's accounts or keys routed over, the
// first n in the user's own order (rank, the order the provider's page
// shows and a drag sets), and holds the rest back as reserves: tried after
// them, the way a key for another protocol is (aside), and marked so
// (candidate.reserve). 01huadalang on Discord: ZCode bans the address
// that three of its accounts are used from at once, while two are let
// be, and In order alone still spread over all three under load (a full
// lane gave way to the next account, laneMate, and every busy refusal
// rested one). The ones kept are those not resting first, so an account
// at the end of its quota hands its seat to the next in the list, and
// gets it back once it is back, and so does one whose window of requests
// is used up (request_window.go); those resting fill seats only when fewer
// than n are not, and those signed out only after them (signed_out.go).
// The user's order, not routing's, says who is first, so the set stays the
// same request to request under In turn or By usage. n of 0 keeps them all.
func keepAtOnce(n int, out, aside []candidate) ([]candidate, []candidate) {
	if n <= 0 || len(out)+len(aside) <= n {
		return out, aside
	}
	all := append(slices.Clone(out), aside...)
	byRank := make([]int, len(all))
	for i := range byRank {
		byRank[i] = i
	}
	slices.SortStableFunc(byRank, func(a, b int) int { return all[a].rank - all[b].rank })
	const ready, spent, rests, gone = 0, 1, 2, 3
	signedOut := provider.SignedOut()
	now := rpmNow().Round(0)
	state := make([]int, len(all))
	for i := range all {
		c := &all[i]
		if _, resting := c.resting(); signedOut.Out(&c.p) {
			state[i] = gone
		} else if resting {
			state[i] = rests
		} else if _, used := c.windowSpent(now); used {
			state[i] = spent
		}
	}
	keep := make([]bool, len(all))
	kept := 0
	for _, st := range []int{ready, spent, rests, gone} {
		for _, i := range byRank {
			if kept < n && state[i] == st && !keep[i] {
				keep[i], kept = true, kept+1
			}
		}
	}
	var reserves []candidate
	for _, i := range byRank {
		if !keep[i] {
			reserves = append(reserves, all[i:i+1]...)
			reserves[len(reserves)-1].reserve = n
		}
	}
	keptOf := func(cs []candidate, from int) []candidate {
		var o []candidate
		for i := range cs {
			if keep[from+i] {
				o = append(o, cs[i:i+1]...)
			}
		}
		return o
	}
	return keptOf(out, 0), append(keptOf(aside, len(out)), reserves...)
}

// accountsOn are the accounts of p (signed in: p.Account) a request may
// take, in the user's order (provider.AccountsOn). A search API that
// signs in as a plugin's provider takes its accounts so too
// (search_signin.go).
func accountsOn(p provider.Provider, model string) []candidate {
	var all []candidate
	for _, a := range p.AccountsOn() {
		all = withAccount(all, &p, &a, model, nil, false)
	}
	return all
}

// withAccount is to with a, one of p's accounts, after it as a candidate
// for model; past is that its caps are passed for this once (pastCap).
//
//go:noinline
func withAccount(to []candidate, p *provider.Provider, a *provider.AccountOn, model string, capped *capHold, past bool) []candidate {
	rest := p.ID
	if !a.Own {
		rest += "@" + a.Account.User
	}
	return append(to, candidate{p: a.Provider, model: model, rest: rest, rank: a.Rank, capped: capped, pastCap: past})
}

// withKeyOn is withAccount of k, one of p's keys.
//
//go:noinline
func withKeyOn(to []candidate, p *provider.Provider, k *provider.KeyOn, model string, capped *capHold, past bool) []candidate {
	rest := p.ID
	if k.Of > 1 {
		rest += "#" + provider.KeyID(k.Key)
	}
	// written where it stays: a candidate is over 2 KB, and one made here
	// first, of a provider made here first, took three of them on the stack
	to = append(to, blank[:]...)
	c := &to[len(to)-1]
	c.p = *p
	c.p.TakeKey(&k.KeyAccount)
	c.model, c.rest, c.rank = model, rest, k.Rank
	c.capped, c.pastCap = capped, past
	return to
}

// blank is a candidate nothing is set on, for one written in its list.
var blank [1]candidate

// wholeProvider is p itself as the one candidate for model: held (capped),
// or with no URL for any of its keys.
//
//go:noinline
func wholeProvider(p *provider.Provider, model string, capped *capHold, noURL provider.Protocol) []candidate {
	return []candidate{{p: *p, model: model, rest: p.ID, capped: capped, noURL: noURL}}
}

// perKeyEvery is perKeyBarred with every account or key routed over, the
// provider's AtOnce aside. Which accounts or keys take the model, and in
// what order, is provider.AccountsFor and provider.KeysFor, which a
// model's test takes them from too (#4992); the usage and spend caps are
// the gateway's own.
func perKeyEvery(p *provider.Provider, model string, from provider.Protocol) (out, aside, left, barred []candidate) {
	if _, off := provider.ModelDisabled(p, model); off || provider.DisabledUnknown() {
		return nil, nil, nil, nil // the user disabled it (#1867): never planned, a fallback no more than the model asked
	}
	if p.Account != nil {
		// an account at its usage cap is used up for routing until the
		// window it filled renews: never tried, so groups, fallbacks and
		// the other accounts take the request (provider/account_caps.go);
		// so is a Codex account at 100% set not to spend its credits
		// (provider/codex_credits.go)
		now := time.Now()
		caps := map[int]*capHold{}
		past := map[int]bool{}
		on, unlisted, off := p.AccountsFor(model, func(a provider.AccountOn) bool {
			h := capHeld(p, &a.Provider, model, now)
			if h != nil {
				caps[a.Rank] = h
			} else if p.CapsPassed {
				// what the caps would have held, for the trace
				past[a.Rank] = capPassed(p, &a.Provider, model, now)
			}
			return h != nil
		})
		for i := range on {
			a := &on[i]
			out = withAccount(out, p, a, model, nil, past[a.Rank])
		}
		for i := range unlisted {
			a := &unlisted[i]
			left = withAccount(left, p, a, model, nil, past[a.Rank])
		}
		for i := range off {
			a := &off[i]
			barred = withAccount(barred, p, a, model, caps[a.Rank], false)
		}
		return out, nil, left, barred
	}
	// a key at the spend cap set on it is used up for routing until the
	// period renews: never tried, so the other keys and the fallbacks
	// take the request (provider/key_spend.go)
	now := time.Now()
	// a provider at a budget set on it is used up for routing as a whole
	// until that period renews, its keys with it: the group's next member
	// and the fallbacks take the request (provider/budget.go, #1410)
	if h := budgetHeld(p, now); h != nil {
		return nil, nil, nil, wholeProvider(p, model, h, "")
	}
	spends := map[int]*capHold{}
	past := map[int]bool{}
	on, unlisted, off, noURL := p.KeysFor(model, func(k provider.KeyOn) bool {
		h := spendHeld(p, k.KeyAccount, now)
		if h == nil {
			h = keyCapHeld(p, k.KeyAccount, model, now)
		}
		if h != nil {
			spends[k.Rank] = h
		} else if p.CapsPassed {
			// what the caps would have held, for the trace
			past[k.Rank] = keyCapPassed(p, k.KeyAccount, model, now)
		}
		return h != nil
	})
	for i := range off {
		k := &off[i]
		barred = withKeyOn(barred, p, k, model, spends[k.Rank], false)
	}
	if len(on) == 0 && len(barred) > 0 {
		return nil, nil, nil, barred
	}
	if len(on) == 0 {
		// every key is set to a protocol the provider has no URL for (or
		// it has none on): the provider as it is, on the URLs it has,
		// marked so Routing says so rather than sending it there quietly
		return wholeProvider(p, model, nil, noURL), nil, nil, nil
	}
	for i := range on {
		k := &on[i]
		out = withKeyOn(out, p, k, model, nil, past[k.Rank])
	}
	var rest []candidate
	for i := range unlisted {
		k := &unlisted[i]
		rest = withKeyOn(rest, p, k, model, nil, past[k.Rank])
	}
	sort.SliceStable(out, func(i, j int) bool { return keyFit(&out[i].p, model, from) < keyFit(&out[j].p, model, from) })
	same := func(c *candidate) bool { return c.p.KeyProtocol == out[0].p.KeyProtocol }
	pool := out
	for i := range out {
		if same(&out[i]) {
			continue
		}
		// the first set aside: those before it are the pool
		pool = append(out[:0:0], out[:i]...)
		for j := i; j < len(out); j++ {
			if same(&out[j]) {
				pool = append(pool, out[j:j+1]...)
			} else {
				aside = append(aside, out[j:j+1]...)
			}
		}
		break
	}
	return pool, aside, rest, barred
}

// keyFit ranks how well a key suits a request, best first: 0 fits, 1 needs
// the request translated, 2 is made for another vendor's models.
func keyFit(q *provider.Provider, model string, from provider.Protocol) int {
	if q.KeyProtocol == "" {
		return 0
	}
	switch modelFamily(model) {
	case provider.Anthropic:
		if q.KeyProtocol == provider.Anthropic {
			return 0
		}
		return 2
	case provider.Chat:
		if q.KeyProtocol != provider.Anthropic && q.KeyProtocol != provider.Gemini {
			return 0
		}
		return 2
	case provider.Gemini:
		// a key made for the Gemini API before any other (corddis_114
		// on Discord); the others keep their order behind it
		if q.KeyProtocol == provider.Gemini {
			return 0
		}
		if q.Base(from) != "" {
			return 1
		}
		return 2
	}
	if q.Base(from) != "" {
		return 0
	}
	return 1
}

// modelFamily is the protocol a model is at home in, when its name says:
// Anthropic for Claude, Chat (standing for OpenAI's) for GPT and the o-series,
// Gemini for Gemini.
func modelFamily(model string) provider.Protocol {
	m := strings.ToLower(model)
	if i := strings.LastIndex(m, "/"); i >= 0 {
		m = m[i+1:]
	}
	switch {
	case strings.HasPrefix(m, "claude"):
		return provider.Anthropic
	case strings.HasPrefix(m, "gpt-"), strings.Contains(m, "codex"), len(m) > 1 && m[0] == 'o' && m[1] >= '1' && m[1] <= '9':
		return provider.Chat
	case strings.HasPrefix(m, "gemini"):
		return provider.Gemini
	}
	return ""
}

// candidates is the primary and then its fallbacks, each provider's keys
// or accounts as its routing orders them, those resting after a recent
// failure moved behind the rest.
func (s *Server) candidates(p provider.Provider, model string, from provider.Protocol) []candidate {
	out, _ := s.plan(p, model, from)
	return out
}

// plan is candidates, and for the routing trace what each stood where it
// did by, and those left out.
func (s *Server) plan(p provider.Provider, model string, from provider.Protocol) ([]candidate, planned) {
	return s.planPaused(p, model, from, nil)
}

// planPaused is plan, a routing group among the fallbacks (01huadalang on
// Discord) less the models paused leaves out of it: its pause rules, as
// a request to the group would have them; nil pauses none.
func (s *Server) planPaused(p provider.Provider, model string, from provider.Protocol, paused func(provider.Group, []provider.Member) []provider.Member) ([]candidate, planned) {
	return s.planFor(p, model, from, paused, planned{})
}

// planMedia is plan for a media request (candidate.media).
func (s *Server) planMedia(p provider.Provider, model string) ([]candidate, planned) {
	return s.planFor(p, model, provider.Chat, nil, planned{media: true})
}

// planFor is planPaused of the request pl says: a media one's, a
// decision's.
func (s *Server) planFor(p provider.Provider, model string, from provider.Protocol, paused func(provider.Group, []provider.Member) []provider.Member, pl planned) ([]candidate, planned) {
	add := func(q *provider.Provider, m string, fallback bool) []candidate {
		cs, aside, left, barred := perKeyBarred(q, m, from)
		for i := range cs {
			cs[i].media, cs[i].decides, cs[i].size = pl.media, pl.decides, pl.size
		}
		pl.left = append(pl.left, barredOf(barred, q, fallback, from, nil)...)
		pl.held = append(pl.held, creditsHeld(barred)...)
		pl.capped = append(pl.capped, capHeldOnly(barred)...)
		cs, wg := weighAs(q, cs, m, from, takesTurn)
		for i := range cs {
			pl.order = withWeighed(pl.order, &cs[i], q, &wg, fallback, from)
			pl.order[len(pl.order)-1].Turn = i == 0 && goesRound(q.Routing) && len(cs) > 1
		}
		pl.order = append(pl.order, asideOf(aside, q, fallback, from)...)
		cs = append(cs, aside...)
		for i := range left {
			if fallback && q.NoStandIn && !p.NoStandIn {
				continue // no last resort for another's request either
			}
			pl.left = withWeighed(pl.left, &left[i], q, &weighing{}, fallback, from)
			last := len(pl.left) - 1
			pl.left[last].Unlisted = true
			pl.unlisted = append(pl.unlisted, left[i:i+1]...)
			pl.unlistedW = append(pl.unlistedW, pl.left[last:]...)
		}
		return cs
	}
	askChain(&p, model, paused)
	out := add(&p, model, false)
	if p.CapStop && len(out) == 0 && len(pl.capped)+len(pl.held) > 0 {
		// every account held at its cap: the user set the provider to end
		// there (plugins#349), answered 429 rather than sent on
		return restLast(out, pl)
	}
	seen := map[string]bool{p.ID + "/" + model: true}
	// its own fallbacks, then those every provider goes on to; a
	// fallback's own fallbacks are never followed, so neither list can
	// lead back to one tried already
	everyAt := -1
	for n, id := range provider.Fallbacks(p) {
		if n == len(p.Fallback) {
			everyAt = len(out)
		}
		out = append(out, planFallback(&p, id, from, paused, &pl, seen, add)...)
	}
	if everyAt >= 0 {
		for i := range out[everyAt:] {
			out[everyAt+i].everyOne = true
		}
	}
	out, pl.order, pl.left, _ = standInsOut(out, pl.order, pl.left, !p.NoStandIn)
	return restLast(out, pl)
}

// planFallback is one of p's fallbacks as planFor adds them, nil for one
// that is no more or that seen has already: by add, or for a routing group
// its members. It is apart from planFor, whose frame is under the whole of
// a plan, for the provider and the group it holds (in_place.go).
//
//go:noinline
func planFallback(p *provider.Provider, id string, from provider.Protocol, paused func(provider.Group, []provider.Member) []provider.Member, pl *planned, seen map[string]bool, add func(*provider.Provider, string, bool) []candidate) []candidate {
	if g, ms, ok := provider.FallbackGroup(id); ok {
		// a routing group: its members as a request to it has them,
		// in its order, routing and sink, less any model tried
		// already (this provider's own, another fallback's); a
		// member's fallbacks are not followed, so nothing leads back
		if paused != nil {
			ms = paused(g, ms)
		}
		if p.CapsPassed {
			ms = capsPassing(ms)
		}
		ms = slices.DeleteFunc(ms, func(m provider.Member) bool {
			k := m.Provider.ID + "/" + m.Model
			if seen[k] {
				return true
			}
			seen[k] = true
			return false
		})
		return planFallbackGroup(g, ms, from, pl)
	}
	fp, fm, ok := provider.ResolveRoute(id)
	if !ok || seen[fp.ID+"/"+fm] {
		return nil
	}
	seen[fp.ID+"/"+fm] = true
	fp.CapsPassed = p.CapsPassed
	return add(&fp, fm, true)
}

// standInsOut leaves out, of cs in the order planned (before a failure
// rests one or a rate limit sinks it, so a local model that is down still
// counts as first), each key or account of a provider set never to take
// another model's request (provider.NoStandIn) that comes after one of a
// provider not so set, and says so on left (sonnnnnnnnnnnna on X: a local
// uncensored model that fails must not hand its request to a vendor that
// bans for it). other is true when the request went first to a provider
// not so set, which may have nothing planned (its model off, its accounts
// at their caps), and comes back true once one such was seen. order is
// cs's rows, as restLast takes them.
func standInsOut(cs []candidate, order, left []Weighed, other bool) ([]candidate, []Weighed, []Weighed, bool) {
	// a candidate is some 3 KB: a list nothing is left out of goes on as
	// it is
	stands, seen := false, other
	for i := range cs {
		none := cs[i].p.NoStandIn
		stands, seen = stands || none && seen, seen || !none
	}
	if !stands {
		return slices.Clip(cs), slices.Clip(order), left, seen
	}
	keep := cs[:0:0]
	kept := order[:0:0]
	for i, c := range cs {
		if !c.p.NoStandIn {
			other = true
		} else if other {
			w := order[i]
			w.StandIn, w.Unlisted = true, true
			left = append(left, w)
			continue
		}
		keep, kept = append(keep, c), append(kept, order[i])
	}
	return keep, append(kept, order[len(cs):]...), left, other
}

// groupsAfter is p with the routing groups the user built that have p's
// model in them (provider.GroupsAfter), then also, added after its own
// fallbacks, those it has already left out; nil when there are none to
// add.
func groupsAfter(p provider.Provider, model string, also ...string) *provider.Provider {
	var add []string
	for _, id := range append(provider.GroupsAfter(p.ID+"/"+model), also...) {
		if !slices.Contains(p.Fallback, id) && !slices.Contains(add, id) {
			add = append(add, id)
		}
	}
	if len(add) == 0 {
		return nil
	}
	q := new(provider.Provider)
	*q = p
	q.Fallback = append(slices.Clone(p.Fallback), add...)
	return q
}

// planFallbackGroup is planGroup for a routing group a provider falls back
// to, its rows added to pl as fallbacks reached through g: the group's
// keys and accounts in its own order, sunk by its own Sink, those set
// aside after them.
func planFallbackGroup(g provider.Group, ms []provider.Member, from provider.Protocol, pl *planned) []candidate {
	if len(ms) == 0 {
		return nil
	}
	at, leftAt, unlistedAt := len(pl.order), len(pl.left), len(pl.unlistedW)
	var asides []candidate
	var wAsides []Weighed
	askTogether(ms)
	out := planLevel(g, g, ms, 0, from, pl, &asides, &wAsides, []provider.Group{g})
	if peaks(g.Routing) {
		var order []Weighed
		out, order = peakBehind(out, pl.order[at:], peakClock(), 0)
		pl.order = append(pl.order[:at], order...)
	}
	if sinks(g.Sinks(), g.Routing) {
		var order []Weighed
		out, order = sinkPlanned(out, pl.order[at:])
		pl.order = append(pl.order[:at], order...)
	}
	out, pl.order = append(out, asides...), append(pl.order, wAsides...)
	via := func(ws []Weighed) {
		for i := range ws {
			ws[i].Fallback = true
			ws[i].Via = append([]string{g.ID}, ws[i].Via...)
		}
	}
	via(pl.order[at:])
	via(pl.left[leftAt:])
	via(pl.unlistedW[unlistedAt:])
	return out
}

// planGroup is plan for a routing group: every member's keys or accounts
// weighed together as the group's routing says — in order, member by
// member, each as its own provider's routing orders it; else all as one,
// so a subscription whose allowance renews soonest goes first whichever
// provider it is of, but for a provider set to route another way, which
// is planned as a group in the group is (ownRouting). A group in the group is planned by its own routing
// alone, whatever the group's (#576): in order, in its place; else as
// one, weighed with the rest by the one it would try first, and tried
// whole where that one goes — the group's routing picks between its
// groups, never within them. A group in the group sinks by its own Sink
// too, within its own order (#2255), before g's Sink orders the whole.
// A member's fallbacks are not the group's.
func (s *Server) planGroup(g provider.Group, ms []provider.Member, from provider.Protocol) ([]candidate, planned) {
	return planGroupAs(g, ms, from, false)
}

// planGroupAs is planGroup, dry for a preview (PlanGroup): every pool's
// strategy, the group's and each member's, orders from its state and
// changes none of it (weighAs). A dry preview has no request carrying
// heldByGroup, so it holds to g's own accounts (Group.Accounts) here as
// planFallbackGroup does (abcd___1 on Discord).
func planGroupAs(g provider.Group, ms []provider.Member, from provider.Protocol, dry bool) ([]candidate, planned) {
	return planGroupFor(g, ms, from, planned{dry: dry})
}

// planMediaGroup is planGroup for a media request: its members are weighed
// by what such a request tells (candidate.media).
func (s *Server) planMediaGroup(g provider.Group, ms []provider.Member) ([]candidate, planned) {
	return planGroupFor(g, ms, provider.Chat, planned{media: true})
}

// planGroupFor is planGroup of the request pl says: a preview's (dry), a
// media one's, a decision's.
func planGroupFor(g provider.Group, ms []provider.Member, from provider.Protocol, pl planned) ([]candidate, planned) {
	pl.routing, pl.grouped = g.Routing, true
	var asides []candidate
	var wAsides []Weighed
	var hold []provider.Group
	if pl.dry && len(g.Accounts) > 0 {
		hold = []provider.Group{g}
	}
	askTogether(ms)
	out := planLevel(g, g, ms, 0, from, &pl, &asides, &wAsides, hold)
	// a member never another's stand-in goes only where the group's
	// first, or those before it, are so set too
	var other bool
	out, pl.order, pl.left, other = standInsOut(out, pl.order, pl.left, false)
	asides, wAsides, pl.left, _ = standInsOut(asides, wAsides, pl.left, other)
	// the account the user put first (Group.First) ahead of the order the
	// routing chose; the rules below still move it behind
	out, pl.order = jumpFirst(g.First, out, pl.order)
	if peaks(g.Routing) {
		out, pl.order = peakBehind(out, pl.order, peakClock(), 0)
	}
	if sinks(g.Sinks(), g.Routing) {
		out, pl.order = sinkPlanned(out, pl.order)
	}
	out, pl.order = append(out, asides...), append(pl.order, wAsides...)
	if len(out) == 0 {
		return nil, pl
	}
	placed(ms, out)
	placed(ms, pl.unlisted)
	return restLast(out, pl)
}

// jumpFirst is out, a group's candidates as its routing planned them,
// with what the user pinned first (Group.First) moved ahead of the rest,
// and order, what the trace says of each, kept with them. Group.First is
// either one account/key ("<provider>/<account id>", xiaoyumuxi on
// Discord) or a folded parent member group ("member:<provider>/<model>"
// or with ":<effort>", chen on Discord), which puts every account/key of
// that member first in its planned order so routing stays within that
// member's accounts while any can answer. Every routing's order is so
// jumped: the user picked it by hand, over what Smart, a turn or a weight
// would choose. The others keep their order, and the pinned ones keep
// theirs among themselves. It runs before the rules that move one behind
// (peakBehind, sinkPlanned, restLast) and leaves the used up and set aside
// where they are, so a pinned seat (or every seat of a pinned member) that
// is out of its allowance, rate limited or resting goes behind as any other
// would, and a request it fails goes on to the next as planned. account ""
// or of no candidate leaves out as it is.
func jumpFirst(account string, out []candidate, order []Weighed) ([]candidate, []Weighed) {
	if account == "" || len(order) < len(out) {
		return out, order
	}
	// matched as the trace names it, which is what the Routing page
	// sends back (either "<provider>/<accountId>" for one row, or
	// "member:<provider>/<model>[:<fixed>]" for a folded parent group)
	var first func(int) bool
	if prov, model, fixed, ok := provider.FirstMember(account); ok {
		first = func(i int) bool {
			w := order[i]
			return !w.Fallback && strings.EqualFold(w.Provider, prov) &&
				strings.EqualFold(w.Model, model) && strings.EqualFold(w.Fixed, fixed)
		}
	} else {
		first = func(i int) bool {
			w := order[i]
			return w.AccountID != "" && strings.EqualFold(w.Provider+"/"+w.AccountID, account)
		}
	}
	cs, ws := make([]candidate, 0, len(out)), make([]Weighed, 0, len(order))
	for i, c := range out {
		if first(i) {
			cs, ws = append(cs, c), append(ws, order[i])
		}
	}
	if len(cs) == 0 {
		return out, order
	}
	for i, c := range out {
		if !first(i) {
			cs, ws = append(cs, c), append(ws, order[i])
		}
	}
	// what the trace says past the candidates stays as it was
	return cs, append(ws, order[len(out):]...)
}

// placed sets each of cs's place: where its member is in ms, the group's
// models in the order its list has them, a group in the group by its first.
func placed(ms []provider.Member, cs []candidate) {
	at := map[string]int{}
	for _, m := range ms {
		if len(m.Path) > 0 && at[m.Path[0]] == 0 {
			at[m.Path[0]] = len(at) + 1
		}
	}
	for i := range cs {
		cs[i].place = at[cs[i].member]
	}
}

// innerFirstToken is the FirstToken of the innermost group m is in
// (m.Via, the outermost first) that sets one, 0 for none:
// provider.FirstTokenWait counts as set, so an inner Wait waits.
func innerFirstToken(m provider.Member) int {
	for i := len(m.Via) - 1; i >= 0; i-- {
		if m.Via[i].FirstToken != 0 {
			return m.Via[i].FirstToken
		}
	}
	return 0
}

// innerPatience is the Patience of the innermost group m is in (m.Via,
// the outermost first) that sets one (#2410), 0 for none: PatienceOff
// (-1) counts as set, so an inner Off stops replan for that member.
func innerPatience(m provider.Member) int {
	for i := len(m.Via) - 1; i >= 0; i-- {
		if m.Via[i].Patience != 0 {
			return m.Via[i].Patience
		}
	}
	return 0
}

// planLevel orders the models ms of g, a group depth groups down from the
// one asked for (root), adding to pl's order as it goes: those set aside and
// those unlisted it gathers for planGroup to put last.
func planLevel(root, g provider.Group, ms []provider.Member, depth int, from provider.Protocol, pl *planned, asides *[]candidate, wAsides *[]Weighed, hold []provider.Group) []candidate {
	rowsOf := func(m *provider.Member, cs []candidate) []Weighed {
		ws := asideOf(cs, &m.Provider, false, from)
		for i := range ws {
			ws[i].Via = m.Groups()
		}
		return ws
	}
	setAside := func(m *provider.Member, cs []candidate) {
		*asides = append(*asides, cs...)
		*wAsides = append(*wAsides, rowsOf(m, cs)...)
	}
	// a model's keys or accounts, and its accounts of the same plan
	// (samePlanAside): right after those where they go in an order of their
	// own, after every model of the group where each is weighed by itself
	keys := func(m *provider.Member) (pool, alike []candidate) {
		cs, aside, left, barred := perKeyBarred(&m.Provider, m.Model, from)
		caps := memberCaps(root, *m)
		rerouted := m.ReroutedAt(&root)
		// a group the member is reached through that is held to some
		// accounts (Group.Accounts) holds it to them: one it leaves out
		// is said on the plan's left, held, as a gateway key's are
		// and a member on one account of its own (EastonXvii on X) is
		// sent on it alone, never on its provider's others
		if by := append(slices.Clip(hold), m.Via...); m.Account != "" || slices.ContainsFunc(by, func(h provider.Group) bool { return len(h.Accounts) > 0 }) {
			out := func(l []candidate) []candidate {
				return lessThose(l, func(c *candidate) bool {
					own := memberHeld(c, *m, g)
					name := cmp.Or(own, groupHeld(c, by))
					if name == "" {
						return false
					}
					w := weighedAt(c, &m.Provider, &weighing{}, false, from)
					w.Held, w.HeldBy, w.HeldOwn, w.Via = true, name, own != "", m.Groups()
					pl.left = append(pl.left, w)
					return true
				})
			}
			cs, aside, left, barred = out(cs), out(aside), out(left), out(barred)
		}
		// the effort the member is fixed at goes with each of its keys:
		// the same model at another effort is another member's
		for _, l := range [][]candidate{cs, aside, left, barred} {
			for i := range l {
				l[i].effort, l[i].levels, l[i].effortMap, l[i].fast, l[i].ultra = m.Effort, m.Levels, m.EffortMap, m.Fast, m.Ultra
				l[i].firstToken = innerFirstToken(*m)
				l[i].redact = m.Masking()
				l[i].patience = innerPatience(*m)
				l[i].caps = caps
				l[i].amounts = m.Amounts
				l[i].rerouted = rerouted
				l[i].media, l[i].decides, l[i].size = pl.media, pl.decides, pl.size
				if len(m.Path) > 0 {
					l[i].member = m.Path[0]
				}
			}
		}
		for _, w := range barredOf(barred, &m.Provider, false, from, m.Groups()) {
			// it passed the group's hold above: one the group may use
			// (groupsHeldError, #8603)
			w.groupMay = true
			pl.left = append(pl.left, w)
		}
		pl.held = append(pl.held, creditsHeld(barred)...)
		pl.capped = append(pl.capped, capHeldOnly(barred)...)
		aside, alike = samePlanOut(aside)
		setAside(m, aside)
		for i := range left {
			w := weighedAt(&left[i], &m.Provider, &weighing{}, false, from)
			w.Unlisted, w.Via = true, m.Groups()
			pl.left = append(pl.left, w)
			pl.unlisted = append(pl.unlisted, left[i:i+1]...)
			pl.unlistedW = append(pl.unlistedW, w)
		}
		return cs, alike
	}
	if routingOf(g.Routing) != provider.Ordered {
		// what the group weighs: each of its models' keys or accounts,
		// and each group in it as one — planned by its own routing, put
		// where the one it would try first is, the rest of it after
		type unit struct {
			m      *provider.Member // the model, for one of its keys
			cs     []candidate      // a group in g, or a provider routed its own way: its own order
			order  []Weighed
			member string // as g spells it, for a unit of a group routed by weight
		}
		// a group routed by weight weighs its members, each whole: a
		// model's keys in its provider's order, a group in it in its own
		byWeight := routingOf(g.Routing) == provider.Weighted
		var units []unit
		var heads []candidate
		at := map[string][]int{}                // a head's seat → its units, in turn
		add := func(u unit, head []candidate) { // head is one
			at[head[0].seat()] = append(at[head[0].seat()], len(units))
			units, heads = append(units, u), append(heads, head...)
		}
		for i := 0; i < len(ms); {
			m := &ms[i]
			if len(m.Path) > depth+1 {
				j := i + 1
				for j < len(ms) && len(ms[j].Path) > depth+1 && ms[j].Path[depth] == m.Path[depth] {
					j++
				}
				sub := planned{dry: pl.dry, turned: pl.turned, media: pl.media, decides: pl.decides, size: pl.size}
				cs := planLevel(root, m.Via[depth], ms[i:j], depth+1, from, &sub, asides, wAsides, hold)
				pl.turned = sub.turned
				cs, sub.order = sinkOwn(m.Via[depth], cs, sub.order, depth+1)
				pl.left = append(pl.left, sub.left...)
				pl.capped = append(pl.capped, sub.capped...)
				pl.unlisted = append(pl.unlisted, sub.unlisted...)
				pl.unlistedW = append(pl.unlistedW, sub.unlistedW...)
				if len(cs) > 0 {
					add(unit{cs: cs, order: sub.order, member: m.Path[depth]}, firstAwake(cs))
				}
				i = j
				continue
			}
			if ownRouting(m.Provider, g) || byWeight {
				// a provider routed its own way keeps it, as a group
				// in the group does: weighed as one by the first it
				// would try, and tried whole in its own order (kchen0x
				// on X: Antigravity in order inside a Smart group)
				pool, alike := keys(m)
				cs, wg := weighAs(&m.Provider, pool, m.Model, from, pl.turnOf(&m.Provider, m.Model, len(pool) > 1))
				var order []Weighed
				for k := range cs {
					w := weighedAt(&cs[k], &m.Provider, &wg, false, from)
					w.Turn = k == 0 && goesRound(m.Provider.Routing) && len(cs) > 1
					w.Via = m.Groups()
					order = append(order, w)
				}
				cs, order = append(cs, alike...), append(order, rowsOf(m, alike)...)
				if len(cs) > 0 {
					add(unit{cs: cs, order: order, member: m.Path[depth]}, firstAwake(cs))
				}
				i++
				continue
			}
			ks, alike := keys(m)
			setAside(m, alike)
			for k := range ks {
				add(unit{m: m}, ks[k:k+1])
			}
			i++
		}
		if byWeight {
			members := make([]string, len(units))
			for i := range units {
				members[i] = units[i].member
			}
			as := &provider.Provider{ID: provider.GroupPrefix + g.ID, Routing: provider.Weighted}
			var out []candidate
			for i, k := range weightedUnits(g, members, heads, pl.turnOf(as, "", true)) {
				u := &units[k]
				seat := wrrSeat{round: provider.GroupPrefix + g.ID, member: u.member}
				n := len(out)
				out = append(out, u.cs...)
				for j := range out[n:] {
					c := &out[n+j]
					c.seats = append(slices.Clip(c.seats), seat)
				}
				order := slices.Clone(u.order)
				if i == 0 && len(units) > 1 && len(order) > 0 {
					order[0].Turn = true
				}
				pl.order = append(pl.order, order...)
			}
			return out
		}
		routing := g.Routing
		if routing == provider.Manual || routing == provider.Dynamic {
			routing = "" // manual's pick or dynamic's underlying pool: accounts/keys weighed smartly
		}
		as := &provider.Provider{ID: provider.GroupPrefix + g.ID, Routing: routing}
		weighedHeads, wg := weighAs(as, heads, "", from, pl.turnOf(as, "", len(heads) > 1))
		var out []candidate
		var priceSet *settings.Settings
		var priceAt time.Time
		for i := range weighedHeads {
			c := &weighedHeads[i]
			k := at[c.seat()][0]
			at[c.seat()] = at[c.seat()][1:]
			u := &units[k]
			if u.cs != nil {
				// what the group's order counted, its head carries: each
				// of the unit's carries it too, for affinity (speedKept),
				// and under a price-routed group each row keeps the price
				// it was weighed at (enocxzlw on X)
				for j := range u.cs {
					out = append(out, u.cs[j:j+1]...)
					uc := &out[len(out)-1]
					uc.probes = append(slices.Clip(uc.probes), c.probes...)
					if wg.price != nil && j < len(u.order) && u.order[j].Price == nil {
						pr, ok := wg.price[uc.restID()]
						if !ok {
							if priceAt.IsZero() {
								priceSet, priceAt = settings.Ref(), priceClock()
							}
							pr, ok = seatPriceOf(uc, priceSet, priceAt)
						}
						if ok {
							u.order[j].Price = pr.tell()
						}
					}
				}
				pl.order = append(pl.order, u.order...)
				continue
			}
			w := weighedAt(c, &u.m.Provider, &wg, false, from)
			w.Routing, w.Via = g.Routing, u.m.Groups()
			w.Sunk = nil // weighed as the group's, whose own Sink tells
			w.Turn = i == 0 && routingOf(g.Routing) == provider.Rotate && len(weighedHeads) > 1
			pl.order = append(pl.order, w)
			out = append(out, weighedHeads[i:i+1]...)
		}
		return out
	}
	var out []candidate
	for i := 0; i < len(ms); {
		m := &ms[i]
		if len(m.Path) > depth+1 {
			// a group in g: its models, planned by its routing and
			// sunk by its Sink
			j := i + 1
			for j < len(ms) && len(ms[j].Path) > depth+1 && ms[j].Path[depth] == m.Path[depth] {
				j++
			}
			at := len(pl.order)
			cs := planLevel(root, m.Via[depth], ms[i:j], depth+1, from, pl, asides, wAsides, hold)
			var order []Weighed
			cs, order = sinkOwn(m.Via[depth], cs, pl.order[at:], depth+1)
			pl.order = append(pl.order[:at], order...)
			out = append(out, cs...)
			i = j
			continue
		}
		pool, alike := keys(m)
		cs, wg := weighAs(&m.Provider, pool, m.Model, from, pl.turnOf(&m.Provider, m.Model, len(pool) > 1))
		for k := range cs {
			w := weighedAt(&cs[k], &m.Provider, &wg, false, from)
			w.Turn = k == 0 && goesRound(m.Provider.Routing) && len(cs) > 1
			w.Via = m.Groups()
			pl.order = append(pl.order, w)
		}
		pl.order = append(pl.order, rowsOf(m, alike)...)
		out = append(append(out, cs...), alike...)
		i++
	}
	return out
}

// turning is what ordering a pool does to whose turn it is in it.
type turning int

const (
	takesTurn   turning = iota // the request takes the pool's turn
	looksOnly                  // a preview: nothing moves (routes.Peek)
	retakesTurn                // the request took one already, and takes it anew (routes.Again)
)

// of is pool's name as a strategy is given it for t. Only a pool in turn
// or by weight counts its requests: another is ordered anew as it was.
func (t turning) of(pool, routing string) string {
	switch {
	case t == looksOnly:
		return routes.Peek(pool)
	case t == retakesTurn && goesRound(routing):
		return routes.Again(pool)
	}
	return pool
}

// turnOf is how the pool p's model is routed by is ordered, counts being
// whether that counts a request in it (one alone in turn doesn't): a
// request that plans a group a second time (replanMovedGroups) takes its
// turn there anew, not a second one. Moved on twice by each request, of a
// pool of four in turn two would never go first.
func (pl *planned) turnOf(p *provider.Provider, model string, counts bool) turning {
	if pl.dry {
		return looksOnly
	}
	if !counts || !goesRound(p.Routing) {
		return takesTurn
	}
	pool := p.ID + "/" + model
	if slices.Contains(pl.turned, pool) {
		return retakesTurn
	}
	pl.turned = append(slices.Clip(pl.turned), pool)
	return takesTurn
}

// sinkOwn is cs, the keys and accounts of sub, a group in a group depth
// groups down from the one asked for, as planLevel planned them, with
// those in their plan's peak hours behind the others of their model as
// sub's routing lets (peakBehind), then those that sank behind the others
// when sub's own Sink is on, and order, what the trace says of each, kept
// with them (#2255, ggbdpq): a nested group is planned by its own routing
// (#576) and rules, and its Sink was left unread, only the group the
// agent asked for sinking.
func sinkOwn(sub provider.Group, cs []candidate, order []Weighed, depth int) ([]candidate, []Weighed) {
	if peaks(sub.Routing) {
		cs, order = peakBehind(cs, order, peakClock(), depth)
	}
	if !sinks(sub.Sinks(), sub.Routing) {
		return cs, order
	}
	return sinkPlanned(cs, order)
}

// firstAwake is the first of cs that isn't resting nor signed out, else
// the first: what a group in a group, or a provider routed its own way, is
// weighed by.
func firstAwake(cs []candidate) []candidate {
	for i := range cs {
		if !cs[i].rests() {
			return cs[i : i+1]
		}
	}
	return cs[:1]
}

// ownRouting: p, a model's provider in g, is routed by its own routing
// rather than weighed key by key with the rest of g. One left on Smart,
// the default, or routed as g is, is weighed with g's other keys and
// accounts as one pool, so a subscription whose allowance renews soonest
// goes first whichever provider it is of; one set another way keeps it,
// as the user set it, whatever g's routing.
func ownRouting(p provider.Provider, g provider.Group) bool {
	return p.Routing != "" && p.Routing != g.Routing
}

// capsSet is p with the usage caps the user set holding it, for a request
// that passes them (provider.Provider.CapsPassed): what they would hold.
func capsSet(p provider.Provider) provider.Provider {
	p.CapsPassed = false
	return p
}

// capPassed says whether the caps set on p's account would have held it,
// were they not passed (CapsPassed), for the trace.
//
//go:noinline
func capPassed(p, acct *provider.Provider, model string, now time.Time) bool {
	q, a := capsSet(*p), capsSet(*acct)
	return capHeld(&q, &a, model, now) != nil
}

// keyCapPassed is capPassed of a key.
//
//go:noinline
func keyCapPassed(p *provider.Provider, k provider.KeyAccount, model string, now time.Time) bool {
	q := capsSet(*p)
	return keyCapHeld(&q, k, model, now) != nil
}

// capHeld is how the account acct of p is held at its usage cap for
// model at now — a window at or past its own cap, else the account's, or
// ahead of the pace it is kept to — or
// at 100% as a Codex account set not to spend its credits or a Claude
// account not to spend extra usage; nil when
// nothing holds it or every window is below its share. Its windows
// are those last read (allowances), as smart routing weighs them.
func capHeld(p, acct *provider.Provider, model string, now time.Time) *capHold {
	if acct.Account == nil {
		return nil
	}
	a := acct.Account
	caps := p.CapsOn(provider.HoldCaps(*p, a.Agent, a.User), model)
	if a.Agent == "codex" && freeOnChatGPT(model, a.Plan) {
		// a call ChatGPT counts in no window spends nothing a usage cap
		// keeps (#1593); credits set not to be spent still hold it at
		// 100%, as nothing says the backend answers it there
		caps = provider.WindowCaps{Credits: caps.Credits}
	}
	if !caps.Holds() {
		return nil
	}
	al, known := allowances(a.UsageAgent())[a.User]
	m := acct.OwnModelID(model)
	h := al.CapHeld(m, caps, now)
	if h == nil {
		if p.CapCareful && caps.HoldsAt() {
			// what can't be told is not spent (plugins#349)
			if why := carefulDoubt(a, al, known, m, caps, now); why != "" {
				used, _ := al.For(m, now)
				return &capHold{cap: capShare(caps), used: used, unread: why, some: caps.Some}
			}
		}
		return nil
	}
	return capHoldOf(h, a, al, caps)
}

// toldTo is ws as a request is told why they are held: one that came with a
// gateway key (keyed), whose holder may be someone else on the network,
// that the usage log can't be read and not where it is, which magpie's log
// and the Routing record keep, and that an account is set not to spend its
// credits and not whether it holds any.
func toldTo(keyed bool, ws []Weighed) []Weighed {
	if !keyed || !slices.ContainsFunc(ws, func(w Weighed) bool { return w.SpendUnread != "" || w.CreditsLeft }) {
		return ws
	}
	ws = slices.Clone(ws)
	for i := range ws {
		if ws[i].SpendUnread != "" {
			ws[i].SpendUnread = usage.LogUnreadable
		}
		ws[i].CreditsLeft = false
	}
	return ws
}

// withKey says the request of ctx came with a gateway key.
func withKey(ctx context.Context) bool { return access.Caller(ctx).KeyID != "" }

// cappedError says why a request for model went nowhere when every account
// that could take it is held at its usage cap, as the vendor's own refusal
// would when all are used up; the soonest one is back is the wait.
func cappedError(model string, ws []Weighed, now time.Time) (string, time.Time) {
	held, soonest := heldReasons(ws, now)
	if budgetOnly(ws) {
		if spendUnreadOnly(ws) {
			return fmt.Sprintf("budget unknown: every provider that serves %q has a budget set on it in magpie that can't be checked right now — %s. magpie reads its usage again in a minute; %s", model, strings.Join(held, "; "), budgetAdvice), soonest
		}
		// a budget of money is a spend magpie estimates; one of tokens is
		// the tokens its usage counted, no estimate (vkbr8958's mail)
		if !slices.ContainsFunc(ws, func(w Weighed) bool { return w.Budget && w.SpendCap > 0 }) {
			return fmt.Sprintf("budget reached: every provider that serves %q has used up a budget set on it in magpie%s — %s. magpie uses the provider again once that period renews; %s", model, orUnread(ws), strings.Join(held, "; "), budgetAdvice), soonest
		}
		return fmt.Sprintf("budget reached: every provider that serves %q has spent a budget set on it in magpie%s — %s. The spend is magpie's local estimate. magpie uses the provider again once that period renews; %s", model, orUnread(ws), strings.Join(held, "; "), budgetAdvice), soonest
	}
	if slices.ContainsFunc(ws, func(w Weighed) bool { return w.Capped > 0 && w.Budget }) {
		msg, _ := cappedError(model, slices.DeleteFunc(slices.Clone(ws), func(w Weighed) bool { return w.Budget }), now)
		var budgets []string
		for _, w := range ws {
			if w.Capped > 0 && w.Budget {
				r, _ := heldReasons([]Weighed{w}, now)
				budgets = append(budgets, r...)
			}
		}
		return msg + "; and " + strings.Join(budgets, "; ") + " (to use it, " + budgetAdvice + ")", soonest
	}
	if spendOnly(ws) {
		if spendUnreadOnly(ws) {
			return fmt.Sprintf("spend unknown: every key that serves %q has a spend cap set on it in magpie that can't be checked right now — %s. magpie reads its usage again in a minute; %s", model, strings.Join(held, "; "), spendAdvice), soonest
		}
		again := "once that period renews"
		if soonest.IsZero() {
			again = "once its cap is raised"
		}
		return fmt.Sprintf("spend cap reached: every key that serves %q has spent the spend cap set on it in magpie%s — %s. magpie uses it again %s; %s", model, orUnread(ws), strings.Join(held, "; "), again, spendAdvice), soonest
	}
	capped, noCredits := heldBy(ws)
	if slices.ContainsFunc(ws, func(w Weighed) bool { return w.SpendCap > 0 }) {
		msg, _ := cappedError(model, slices.DeleteFunc(slices.Clone(ws), func(w Weighed) bool { return w.SpendCap > 0 }), now)
		var spends []string
		for _, w := range ws {
			if w.SpendCap > 0 {
				r, _ := heldReasons([]Weighed{w}, now)
				spends = append(spends, r...)
			}
		}
		return msg + "; and " + strings.Join(spends, "; ") + " (to use it, " + spendAdvice + ")", soonest
	}
	if unread(ws) {
		return fmt.Sprintf("usage cap reached: every account that serves %q is held at the usage cap set on it in magpie, or held as its usage can't be told right now — %s. magpie reads it again at the next request and uses it once it is under its cap; %s, or turn off Check usage near the cap (Providers → the provider's accounts, or magpie provider pool <id> --careful off)", model, strings.Join(held, "; "), heldAdvice(ws)), soonest
	}
	switch {
	case !noCredits:
		return fmt.Sprintf("usage cap reached: every account that serves %q is held at the usage cap set on it in magpie — %s. magpie uses it again once %s; %s", model, strings.Join(held, "; "), heldUntil(ws, "that window"), heldAdvice(ws)), soonest
	case !capped:
		return fmt.Sprintf("usage limit reached: every account that serves %q has used up its allowance and is set in magpie not to spend %s — %s. magpie uses it again once that window renews; %s", model, notSpent(ws), strings.Join(held, "; "), heldAdvice(ws)), soonest
	}
	return fmt.Sprintf("usage limit reached: every account that serves %q is held by magpie — %s. magpie uses it again once %s; %s", model, strings.Join(held, "; "), heldUntil(ws, "that window"), heldAdvice(ws)), soonest
}

// checkpointCappedError is cappedError for a request whose native
// compaction only the account that sealed it can read (#1099), when that
// one is held: the other accounts that serve model weren't tried for it,
// not because they are held too (#2517). A ChatGPT account's may be read
// by the subscription's other accounts too (poolReader, #7384): those
// held are named with it.
func checkpointCappedError(model string, cp checkpointWriter, ws []Weighed, now time.Time) (string, time.Time) {
	held, soonest := heldReasons(ws, now)
	if pooled(cp) {
		which, them, window := "the one account", "it", "that window"
		if len(held) > 1 {
			which, them, window = "every account", "them", "a window"
		}
		return fmt.Sprintf("usage limit reached on %s this conversation can go to — %s. The conversation was compacted natively by %s, and only that account, or another account of the same subscription, can read the compaction it sealed, so magpie doesn't send it to another provider that serves %q, which would refuse it; the routing mode and how conversations stay don't change that. magpie uses %s again once %s; %s, or start a new conversation", which, strings.Join(held, "; "), provider.RestShown(cp.Who), model, them, heldUntil(ws, window), heldAdvice(ws)), soonest
	}
	return fmt.Sprintf("usage limit reached on the one account this conversation can go to — %s. The conversation was compacted natively by %s, and only that key or account can read the compaction it sealed, so magpie doesn't send it to another account that serves %q, which would refuse it; the routing mode and how conversations stay don't change that. magpie uses it again once %s; %s, or start a new conversation", strings.Join(held, "; "), provider.RestShown(cp.Who), model, heldUntil(ws, "that window"), heldAdvice(ws)), soonest
}

// heldUntil is what lets the accounts of ws held go on, as a refusal says
// it after "once": window renewing, for those at a share, more of their
// windows being free for those ahead of their pace.
func heldUntil(ws []Weighed, window string) string {
	share, pace := false, false
	for _, w := range ws {
		if w.Capped > 0 {
			share, pace = share || !w.CapPace, pace || w.CapPace
		}
	}
	switch {
	case !pace:
		return window + " renews"
	case !share:
		return "more of it is free to use"
	}
	return window + " renews, or more of it is free to use"
}

// heldReasons is what holds each account of ws held at a share, and the
// soonest one is back.
func heldReasons(ws []Weighed, now time.Time) ([]string, time.Time) {
	var held []string
	var soonest time.Time
	for _, w := range ws {
		if w.Capped == 0 {
			continue
		}
		capText := provider.FormatCap(w.capShare())
		of := "a usage window"
		if w.CapWindow != "" {
			of = "its " + strconv.Quote(w.CapWindow) + " window"
		}
		// a cap that stops chosen models only is the model's: the
		// account's others go on past it (provider/cap_models.go)
		on := ""
		if w.CapSome {
			on = " on " + w.Model
		}
		s := fmt.Sprintf("%s (%s) is at %s%% of %s, past its %s%% cap%s", w.Name, w.shown(), capUsedText(w.Used, w.capShare()), of, capText, on)
		if w.CapTurn > 0 && w.Used < w.capShare() {
			s = fmt.Sprintf("%s (%s) is at %s%% of %s, and its next turn would take it past its %s%% cap%s: %s", w.Name, w.shown(), capUsedText(w.Used, w.capShare()), of, capText, on, capTurnWhy(w.CapTurn, w.CapAhead))
		}
		if w.CapPace {
			s = fmt.Sprintf("%s (%s) is at %s%% of %s and kept to its pace%s, with %s%% of it free to use so far", w.Name, w.shown(), capUsedText(w.Used, w.capShare()), of, on, capText)
		}
		var spends string
		if w.CapSpends != "" && !w.NoCredits && w.SpendCap == 0 && !w.Budget && w.Unread == "" {
			// set to spend its credits, which the vendor spends only past
			// its own 100%: the user's cap below that holds it first, and
			// they are never reached (zwm_vincent on X)
			spends = fmt.Sprintf(". It is set to spend %s, which are spent only past 100%% of a window, so this cap holds it before any are", spendsText(w.CapSpends))
		}
		if w.CapAmount > 0 {
			s = fmt.Sprintf("%s (%s) has used %s %s of a usage window, past its cap of %s%s", w.Name, w.shown(), amountText(w.CapCount), w.CapUnit, amountText(w.CapAmount), on)
		}
		if w.SpendCap > 0 || w.BudgetTokens > 0 {
			capText, spentText := usd(w.SpendCap), usd(w.Spent)
			if w.SpendCur == "cny" {
				capText = moneyIn(w.SpendAmount, "cny")
				if w.SpendRate > 0 {
					spentText = moneyIn(w.Spent*w.SpendRate, "cny")
				}
			}
			s = fmt.Sprintf("%s (%s) has spent %s of the %s spend cap set on it %s, as magpie's usage prices its calls", w.Name, w.shown(), spentText, capText, spendPeriod(w.SpendPeriod, w.SpendSince, now))
			if w.SpendUnread != "" {
				s = fmt.Sprintf("%s (%s)'s spend cap of %s %s can't be checked, as %s, so the key is held rather than spend past it", w.Name, w.shown(), capText, spendPeriod(w.SpendPeriod, w.SpendSince, now), w.SpendUnread)
			}
			if w.Budget {
				s = budgetReason(w)
			}
		}
		if w.NoCredits {
			s = fmt.Sprintf("%s (%s) has used up a usage window and is set not to spend its credits", w.Name, w.shown())
			if w.CreditsLeft {
				s = fmt.Sprintf("%s (%s) has used up a usage window and still has credits, but Use credits is off for it in magpie", w.Name, w.shown())
			}
			if w.ExtraUsage {
				s = fmt.Sprintf("%s (%s) has used up a usage window and is set not to spend extra usage", w.Name, w.shown())
			}
			if w.Wallet {
				s = fmt.Sprintf("%s (%s) has used up a usage window, and magpie doesn't spend its wallet balance past the plan unless it is let", w.Name, w.shown())
			}
		}
		if w.Unread != "" {
			s = fmt.Sprintf("%s (%s) is held, as %s and its provider is set to check usage near the cap", w.Name, w.shown(), w.Unread)
		}
		if w.CapBack != nil {
			s += ", until " + heldClock(*w.CapBack, now)
			if soonest.IsZero() || w.CapBack.Before(soonest) {
				soonest = *w.CapBack
			}
		}
		if w.CapSome {
			s += " (the account's other models still go)"
		}
		held = append(held, s+spends)
	}
	return held, soonest
}

// spendAdvice is how to go on past a key's spend cap.
const spendAdvice = "raise or lift the key's spend cap in magpie (Providers → the key's spend cap, or magpie provider spend-cap), or add a fallback"

// spendOnly says whether every one of ws held is held at a key's spend
// cap.
func spendOnly(ws []Weighed) bool {
	n := 0
	for _, w := range ws {
		if w.Capped == 0 {
			continue
		}
		if w.SpendCap == 0 {
			return false
		}
		n++
	}
	return n > 0
}

// capTurnWhy says why an account near its cap is held short of it by
// turn points (Weighed.CapTurn): what a turn there has spent, and what
// turns its reading doesn't have yet are taken to spend (ahead, of turn).
func capTurnWhy(turn, ahead float64) string {
	var why []string
	if own := turn - ahead; own > 0.005 {
		why = append(why, "a turn there has spent up to "+pointsText(own))
	}
	if ahead > 0 {
		why = append(why, "turns its last reading doesn't have yet are taken to spend "+pointsText(ahead))
	}
	return strings.Join(why, ", and ")
}

// pointsText is v points of a usage window.
func pointsText(v float64) string {
	if t := amountText(v); t != "1" {
		return t + " points"
	}
	return "1 point"
}

// amountText is a window's count as a cap at a fixed amount says it: whole
// when it is, else to two places.
func amountText(v float64) string {
	return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64)
}

// usd is an amount in dollars as a spend cap is told: cents kept.
func usd(v float64) string {
	return "$" + strconv.FormatFloat(math.Floor(v*100+0.5)/100, 'f', 2, 64)
}

// moneyIn is an amount in cur ("cny" or "usd") as a spend cap is told:
// cents kept.
func moneyIn(v float64, cur string) string {
	sign := "$"
	if cur == "cny" {
		sign = "¥"
	}
	return sign + strconv.FormatFloat(math.Floor(v*100+0.5)/100, 'f', 2, 64)
}

// spendPeriod is the period a spend cap counts over, as a reason tells it.
func spendPeriod(period string, since *time.Time, now time.Time) string {
	switch period {
	case provider.SpendMonth:
		return "for this month"
	case provider.SpendTotal:
		if since == nil || since.IsZero() {
			return "in all"
		}
		return "in all since " + since.In(now.Location()).Format("Jan 2 2006")
	}
	return "for today"
}

// spendsText is what Weighed.CapSpends names, as a reason tells it.
func spendsText(spends string) string {
	if spends == "extra usage" {
		return "its extra usage"
	}
	return "its " + spends
}

// capAdvice is where the caps holding ws are changed: the account's Usage
// cap, or the meter of a window whose own cap holds it, by name when
// one account is held (zwm_vincent on X, with a cap on each window).
func capAdvice(ws []Weighed) string {
	off := ""
	if capSomeOnly(ws) {
		off = ", or take the model off those the cap stops"
	}
	if w := capHeldOne(ws); w != nil && w.CapWindow != "" {
		// the account by the name the reason gives it: one the user named
		// isn't told by its sign-in here either
		who := "<account>"
		if w.shown() == w.Who {
			who = shellWord(w.Who)
		}
		where, cmd := "Providers → the account's Usage cap", fmt.Sprintf("magpie provider account-cap %s %s <percent|off>", w.Provider, who)
		if w.CapPace {
			return fmt.Sprintf("turn off Keep pace on that window in magpie (Providers → the account's %s meter, or magpie provider account-cap %s %s --window %s no-pace)", strconv.Quote(w.CapWindow), w.Provider, who, shellWord(w.CapWindow)) + off
		}
		if w.CapOwn {
			where = fmt.Sprintf("Providers → the account's %s meter", strconv.Quote(w.CapWindow))
			cmd = fmt.Sprintf("magpie provider account-cap %s %s --window %s <percent|none>", w.Provider, who, shellWord(w.CapWindow))
		}
		return fmt.Sprintf("raise or lift the cap in magpie (%s, or %s)", where, cmd) + off
	}
	return "raise or lift the cap in magpie (Providers → the account's cap, or magpie provider account-cap)" + off
}

// capSomeOnly says whether every one of ws held is held at a cap that stops
// chosen models only (Weighed.CapSome).
func capSomeOnly(ws []Weighed) bool {
	some := false
	for _, w := range ws {
		if w.Capped > 0 {
			if !w.CapSome {
				return false
			}
			some = true
		}
	}
	return some
}

// heldAdvice is how to go on now past what heldBy says holds, by what
// ws holds back from being spent: a Codex account's credits, a Claude
// account's extra usage, or both.
func heldAdvice(ws []Weighed) string {
	capped, noCredits := heldBy(ws)
	if !noCredits {
		return capAdvice(ws)
	}
	credits, extra, wallet := heldSpends(ws)
	var let []string
	if wallet {
		let = append(let, "let the account spend its wallet balance past the plan (Usage → the account's Use wallet balance)")
	}
	switch {
	case credits && slices.ContainsFunc(ws, func(w Weighed) bool { return w.Capped > 0 && w.CreditsLeft }):
		let = append(let, "turn on Use credits for an account that still has credits (Usage → the account's Use credits, or magpie quota credits <account> on)")
	case credits:
		let = append(let, "if an account holds credits, let it spend them (Usage → the account's Use credits, or magpie quota credits <account> on)")
	}
	if extra {
		let = append(let, "let a Claude account spend extra usage (Providers → Claude → Advanced → Spend extra usage on, or magpie settings set claudeNoExtraUsage off) or lift the cap on its Usage credits")
	}
	if !capped {
		return "to go on now, " + strings.Join(let, ", or ")
	}
	return "to go on now, raise or lift a cap (Providers → the account's cap, or magpie provider account-cap) or " + strings.Join(let, ", or ")
}

// heldSpends says what the accounts of ws held at 100% are held from
// spending: a Codex account's credits, a Claude account's extra usage,
// a plugin account's wallet balance.
func heldSpends(ws []Weighed) (credits, extra, wallet bool) {
	for _, w := range ws {
		if w.Capped > 0 && w.NoCredits {
			credits = credits || !w.ExtraUsage && !w.Wallet
			extra, wallet = extra || w.ExtraUsage, wallet || w.Wallet
		}
	}
	return credits, extra, wallet
}

// notSpent names what heldSpends says ws's accounts don't spend.
func notSpent(ws []Weighed) string {
	credits, extra, wallet := heldSpends(ws)
	var them []string
	if credits {
		them = append(them, "its credits")
	}
	if extra {
		them = append(them, "extra usage")
	}
	if wallet {
		them = append(them, "its wallet balance")
	}
	if len(them) == 0 {
		return "its credits"
	}
	return strings.Join(them, " or ")
}

// heldBy says what holds the accounts of ws held at a share: a usage cap
// set on one, credits it is set not to spend, or both.
func heldBy(ws []Weighed) (capped, noCredits bool) {
	for _, w := range ws {
		if w.Capped > 0 {
			capped, noCredits = capped || !w.NoCredits, noCredits || w.NoCredits
		}
	}
	return capped, noCredits
}

// checkpointCappedRecord is the call's record of checkpointCappedError's
// refusal, told apart as cappedRecord's.
func checkpointCappedRecord(ws []Weighed) string {
	switch capped, noCredits := heldBy(ws); {
	case !noCredits:
		return "native compaction's account at its usage cap"
	case !capped:
		return "native compaction's account held: set not to spend " + notSpent(ws)
	}
	return "native compaction's account held: at its usage cap or set not to spend " + notSpent(ws)
}

// cappedRecord is the call's record of the same refusal as cappedError,
// told apart the same way.
func cappedRecord(ws []Weighed) string {
	if budgetOnly(ws) {
		if spendUnreadOnly(ws) {
			return "every provider at a budget that can't be checked"
		}
		return "every provider at its budget"
	}
	if spendOnly(ws) {
		if spendUnreadOnly(ws) {
			return "every key at a spend cap that can't be checked"
		}
		return "every key at its spend cap"
	}
	if unread(ws) {
		return "every account at its usage cap or its usage unread"
	}
	switch capped, noCredits := heldBy(ws); {
	case !noCredits:
		return "every account at its usage cap"
	case !capped:
		return "every account held: set not to spend " + notSpent(ws)
	}
	return "every account held: at its usage cap or set not to spend " + notSpent(ws)
}

// capHeldOne is the one of ws held at a usage cap the user set on it, a
// share of one of its windows, for the GUI to say why in the reader's own
// words, which window, its use, the cap, and where that cap is changed
// (Route.CapHeld, Call.CapHeld): cappedRecord's "every account at its
// usage cap" said none of it, at 98% of a 99% cap with credits on
// (zwm_vincent on X). nil when none or several are held, or one is held
// for something else: credits it won't spend, a spend cap or budget, an
// amount, usage that can't be read.
func capHeldOne(ws []Weighed) *Weighed {
	var one *Weighed
	for i, w := range ws {
		if w.Capped == 0 {
			continue
		}
		if one != nil || w.NoCredits || w.SpendCap > 0 || w.Budget || w.Unread != "" || w.CapAmount > 0 {
			return nil
		}
		one = &ws[i]
	}
	if one == nil {
		return nil
	}
	w := *one
	return &w
}

// unread says whether one of ws is held as its usage can't be told
// (carefulDoubt).
func unread(ws []Weighed) bool {
	for _, w := range ws {
		if w.Capped > 0 && w.Unread != "" {
			return true
		}
	}
	return false
}

// creditsHeld are those of cs held only as they won't spend their
// credits: out of their allowance at the vendor's own 100%, where one
// that spends its resets by itself spends one (codex_autoreset.go). One
// held at the user's cap never does.
func creditsHeld(cs []candidate) []candidate {
	var out []candidate
	for i := range cs {
		if h := cs[i].capped; h != nil && h.noCredits {
			out = append(out, cs[i:i+1]...)
		}
	}
	return out
}

// capHeldOnly are those of cs held at the usage cap the user set on them,
// not for credits they won't spend: a conversation kept strictly on one
// goes on there past the cap (provider.AffinityStrict, #1797).
func capHeldOnly(cs []candidate) []candidate {
	var out []candidate
	for i := range cs {
		if h := cs[i].capped; h != nil && !h.noCredits && h.spend == nil {
			out = append(out, cs[i:i+1]...)
		}
	}
	return out
}

// barredOf is how the trace tells the accounts or keys the user set not
// to serve the model: left out, as those not listing it are.
func barredOf(cs []candidate, q *provider.Provider, fallback bool, from provider.Protocol, via []string) []Weighed {
	var out []Weighed
	for i := range cs {
		c := &cs[i]
		w := weighedAt(c, q, &weighing{}, fallback, from)
		w.Unlisted, w.Via = true, via
		if h := c.capped; h != nil {
			w.Capped, w.CapShare = traceCap(h.cap)
			w.Used, w.NoCredits, w.ExtraUsage, w.Wallet, w.Unread, w.CapTurn, w.CapAhead = h.used, h.noCredits, h.extra, h.wallet, h.unread, h.turn, h.ahead
			w.CreditsLeft = h.credits
			w.CapAmount, w.CapCount, w.CapUnit = h.amount, h.count, h.unit
			w.CapWindow, w.CapOwn, w.CapSpends, w.CapPace, w.CapSome = h.window, h.own, h.spends, h.pace, h.some
			if sp := h.spend; sp != nil {
				w.SpendCap, w.Spent, w.SpendPeriod = sp.usd, sp.spent, sp.period
				w.SpendAmount, w.SpendCur, w.SpendRate = sp.amount, sp.cur, sp.rate
				w.Budget, w.SpendUnread, w.SpendFlight = sp.budget, sp.unread, sp.flight
				w.BudgetTokens, w.TokensUsed, w.TokensFlight, w.BudgetCacheReads = sp.tokens, sp.tokensUsed, sp.tokensFlight, sp.cacheReads
				if sp.period == provider.SpendTotal {
					w.SpendSince = &sp.since
				}
			}
			if !h.back.IsZero() {
				w.CapBack = &h.back
			}
		} else {
			w.Barred, w.barredAccount = true, [2]string{c.p.ID, c.p.AccountID()}
		}
		out = append(out, w)
	}
	return out
}

// barredError says why a request for model went nowhere when every account
// or key that could take it was set not to serve it.
func barredError(model string, ws []Weighed) string {
	var names []string
	for _, w := range ws {
		if !slices.Contains(names, w.Name) {
			names = append(names, w.Name)
		}
	}
	return fmt.Sprintf("model %q is set not to be served by any account or key of %s: each one's own list of models leaves it out. To let one serve it, in magpie's Providers click the model count on that account's or key's row (such as “2 models”), tick the model and Save, or choose All models; or pick another model", model, strings.Join(names, ", "))
}

// asideOf is how the trace tells the keys made for another protocol than
// those routed over: after them, in the order they suit the request.
func asideOf(cs []candidate, q *provider.Provider, fallback bool, from provider.Protocol) []Weighed {
	var out []Weighed
	for i := range cs {
		w := weighedAt(&cs[i], q, &weighing{}, fallback, from)
		w.Aside = !cs[i].samePlan
		out = append(out, w)
	}
	return out
}

// restLast moves those resting after a recent failure behind the rest,
// and a Codex account set to spend its credits last that has gone onto
// them (creditsLast) behind both, and one known to lack its model
// (lacking) behind all, those in their own order. Ahead of the
// resting, a model its plugin says is busier than the user's
// settings.BusyLoad (busyOf) goes behind the ready ones: it answers, only
// after a wait in its vendor's queue (axelburks on Discord). Behind that
// one goes a key or account whose window of requests is used up
// (windowSpent), until a quarter of it is free. An account
// signed out (provider.SignedOut) goes behind them all, whatever else it
// is: asked only when nothing else is left (signed_out.go).
func restLast(out []candidate, pl planned) ([]candidate, planned) {
	if len(out) == 1 {
		pl.order[0].Rest = restOn(&out[0]) // tried all the same: there is no other
		pl.order[0].CreditsLast = out[0].creditsLast(time.Now())
		pl.order[0].SignedOut = provider.SignedOut().Out(&out[0].p)
		pl.order[0].windowUsed(&out[0], rpmNow().Round(0))
		return out, pl
	}
	now := time.Now()
	clock := rpmNow().Round(0) // the one windows are counted on
	over := settings.Ref().BusyLoad
	signedOut := provider.SignedOut()
	const (
		ready = iota
		busy
		used
		rests
		last
		lack
		lackRests
		gone
		places
	)
	place := make([]uint8, len(out))
	moved := false
	for i := range out {
		c, w := &out[i], &pl.order[i]
		rest := restOn(c)
		if rest != nil {
			w.Rest = rest
		}
		load, isBusy := busyOf(c, over, now)
		switch {
		case signedOut.Out(&c.p):
			// its sign-in is gone (signed_out.go): behind everything, kept
			// for when nothing else is left
			w.SignedOut = true
			place[i] = gone
		case lacksModel(c, now):
			// of those, the resting go last too: when every candidate
			// lacks the model, each is asked (and rested) in turn, not
			// the same last one every time (#1235)
			place[i] = lack
			if rest != nil {
				place[i] = lackRests
			}
		case c.creditsLast(now):
			w.CreditsLast = true
			place[i] = last
		case rest != nil:
			place[i] = rests
		case w.windowUsed(c, clock):
			place[i] = used
		case isBusy:
			w.Busy = load
			place[i] = busy
		default:
			place[i] = ready
		}
		moved = moved || i > 0 && place[i] < place[i-1]
	}
	if !moved {
		return out, pl // in this order as they are: nothing copied
	}
	cs, order := make([]candidate, 0, len(out)), make([]Weighed, 0, len(out))
	for at := range uint8(places) {
		for i := range place {
			if place[i] == at {
				cs, order = append(cs, out[i:i+1]...), append(order, pl.order[i:i+1]...)
			}
		}
	}
	pl.order = order
	return cs, pl
}

// restOn is c's rest (resting), nil when it isn't resting: a Rest of
// its own on the heap only then.
//
//go:noinline
func restOn(c *candidate) *Rest {
	r, ok := c.resting()
	if !ok {
		return nil
	}
	kept := r
	return &kept
}

// busyOf is the load c's plugin last reported for its model on c's own
// account, else for the provider as a whole, and whether that is over the
// percent over (settings.BusyLoad; 0 is off). A model with no load
// reported, or none within plugin.LoadFresh, isn't busy: unknown is never
// taken for idle nor for busy. The plugin reports it by its own id of the
// model, so a model the user lists by another is looked up by that
// (axelburks on Discord); and by the account, so one account busy on a
// model leaves another of the same provider ready on it (Axel Burks on
// Discord: each account's plan, permissions and pool are its own).
func busyOf(c *candidate, over int, now time.Time) (float64, bool) {
	if over <= 0 {
		return 0, false
	}
	load, _, ok := plugin.AccountLoad(c.p.PluginProvider(), c.p.PluginAccountKey(), c.p.OwnModelID(c.model), now)
	return load, ok && load > float64(over)
}

// probeOne keeps, of the candidates resting after a failure, only the one
// back soonest (the first in order on a tie; one signed out only when they
// all are), at its place; the ready ones all stay (#1799). Before, every
// request asked each resting member in turn once those ahead of it failed,
// so a member that was down was asked by every request its rest was meant
// to spare it from, and in an outage of the whole group each request went
// to all of them. Now a request asks
// at most one resting member: the one whose rest is nearest its end,
// whose answer tells whether it is back, as AxonHub's error-aware
// balancing lets a failed channel's penalty decay rather than send it
// every request. A lone candidate is always kept, so a request still gets
// a real answer, and nothing about the request's own content or model
// rests a member (only the model, by restID), so it isn't left out over
// those. The trace keeps every member, the resting ones with their rest.
func probeOne(cs []candidate) []candidate {
	out, _ := probeLeft(cs)
	return out
}

// probeLeft is probeOne, with the resting candidates it left out too, in
// their order.
func probeLeft(cs []candidate) (asked, left []candidate) {
	if len(cs) < 2 {
		return cs, nil
	}
	// one known to lack its model isn't asked while one that may have it
	// is there, resting or not (lacking): its 404 told the agent, and the
	// one that has the model never asked, was DD's on Discord
	cs, lack := lackersApart(cs, time.Now())
	if len(lack) > 0 {
		asked, left = probeLeft(cs)
		return asked, append(left, lack...)
	}
	soonest, soonestOut := -1, false
	var until time.Time
	rests := 0
	rest := make([]bool, len(cs))
	signedOut := provider.SignedOut()
	now := time.Now()
	for i, c := range cs {
		r, ok := restOf(c.restKey())
		if !ok && c.restID() != c.restKey() {
			r, ok = restOf(c.restID())
		}
		if !ok {
			continue
		}
		rests, rest[i] = rests+1, true
		back := r.Until
		if accountCredit(&c, r) {
			// out of its credit, and a reading had it asked again
			// (creditAsked): back as of then, not when its rung ends
			back = r.asksAt(now)
		}
		if out := signedOut.Out(&c.p); soonest < 0 || soonestOut && !out || soonestOut == out && back.Before(until) {
			soonest, soonestOut, until = i, out, back
		}
	}
	if rests < 2 {
		return cs, nil
	}
	out := make([]candidate, 0, len(cs)-rests+1)
	for i, c := range cs {
		if i == soonest || !rest[i] {
			out = append(out, c)
		} else {
			left = append(left, c)
		}
	}
	return out, left
}

// briefLeftOf is, of the candidates probeLeft left out, those resting
// only for a while magpie guessed: a moment's rate limit (a 429 naming no
// time), an outage (a 5xx, a timeout, no connection) or a slow first
// token, each a minute and longer each time again. The one back soonest
// comes first. When the last candidate a request asks fails for anything
// about itself rather than the request, they are asked next, one at a
// time, before the last one is asked again or the agent is told
// (justforlxz on X: a group's member answered 429 again and again, and
// its other member, resting from a 429 of its own a while before, was
// never asked; "其他的错误码也要处理", a 5xx or a bad key the same). A
// rest for quota, credit, a refused key, a restriction, or till a time
// its vendor named still keeps its member out (#1799): a guess at one
// provider's moment says nothing of another's, and those say when.
func briefLeftOf(left []candidate) []candidate {
	type held struct {
		at    int // in left
		until time.Time
	}
	var hs []held
	for i := range left {
		c := &left[i]
		r, ok := restOf(c.restKey())
		if !ok && c.restID() != c.restKey() {
			r, ok = restOf(c.restID())
		}
		if !ok || r.Why != failRate && r.Why != failOther && r.Why != failSlow || r.there || r.By == byTurnedAway || vendorTimed(r) || overloadRested(r) || unservedRested(r) || lacksModel(c, time.Now()) {
			// (nor one its vendor said is overloaded: asked through its
			// rest, a ChatGPT account answering 529 was asked again on
			// every request, 希莉綾 on Discord; restOverload; nor one that
			// lacks the model, lacking)
			continue
		}
		hs = append(hs, held{i, r.Until})
	}
	slices.SortStableFunc(hs, func(a, b held) int { return a.until.Compare(b.until) })
	out := make([]candidate, 0, len(hs))
	for _, h := range hs {
		out = append(out, left[h.at:h.at+1]...)
	}
	return out
}

// resting is why c rests, by its own key or else its provider's, while
// it does. A key resting out of its own windows has them read again as it
// is planned, behind the request and once a minute at most: an ordered
// group weighs nothing by them, and a reading that finds them full no
// more is what brings it back (renewed).
func (c *candidate) resting() (Rest, bool) {
	r, ok := restOf(c.restKey())
	if !ok && c.restID() != c.restKey() {
		r, ok = restOf(c.restID())
	}
	if ok && r.agent == "" && r.user != "" {
		keyAllowance(c.p)
	}
	return r, ok
}

// quotaHeld is, when every candidate of cs is a key resting out of its
// allowance or its credit — refused with a 429 or a 402 for it, the
// vendor's words kept — the rest of the first, and when the first of them
// is asked again: asked before then, each would be refused the same
// (#1772). A key whose rest magpie guessed the length of, the vendor and
// the user naming no time, is asked again all the same after its first
// refusal, and a minute on after the next (Rest.asksAt): zoecats on Discord, a local aggregator said "quota
// exhausted" for the moment it switched upstreams, and every request,
// the agent's retry first, was answered from its 15-minute rest. A
// subscription account isn't held so: its resets may be spent for it
// (autoReset), and its windows are read again as it is planned; but one
// out of its credit is (accountCredit), as no reset brings credit back,
// and a reading that finds it renewed or roomier asks it again (eased):
// FarSignalX on X, a WorkBuddy account out of its credit package was
// asked, and refused, on every request its group's other member rested
// for. Nor is a
// model of another computer's magpie (Rest.there): that magpie holds its
// own rests, and the user may have changed what it serves since
// (zaidu259434 on X: a group there moved off a spent vendor, and its
// refusal was still given here until the time it named).
func quotaHeld(cs []candidate) (Rest, time.Time, bool) {
	var first Rest
	var back time.Time
	now := time.Now()
	for i, c := range cs {
		r, ok := c.resting()
		if !ok || c.p.Account != nil && !copilotHeld(&c, r) && !accountCredit(&c, r) || r.there || r.Why != failQuota && r.Why != failCredit || !quotaStatus(r.Status) || r.said == "" {
			return Rest{}, time.Time{}, false
		}
		at := r.asksAt(now)
		if !now.Before(at) {
			return Rest{}, time.Time{}, false
		}
		if i == 0 {
			first = r
		}
		if back.IsZero() || at.Before(back) {
			back = at
		}
	}
	return first, back, len(cs) > 0
}

// copilotHeld says c, a Copilot account, rests on GitHub's 402 for its
// allowance (copilotQuotaOut): held as a key is, as it spends no resets
// by itself, and asked again before its rest ends it is refused the same
// (AlanOpsLab, plugins#2123: a lone copilot/auto asked on every request,
// 6 to 12 seconds each, its Codex WebSocket again every quarter hour).
func copilotHeld(c *candidate, r Rest) bool {
	return copilotAccount(c.p) && r.Why == failQuota && r.Status == http.StatusPaymentRequired
}

// timedHeld is, when every candidate of cs rests on a 429 for as long as
// its vendor said (vendorTimed), the rest of the first, and when the first
// of them is back. Asked before then, each is refused the same, and asked
// every time the agent tries again it is the vendor's to judge: hsjzg58958
// on X, two accounts each limited for 300 seconds were asked again about
// every half a second, as the agent retried, until the vendor flagged them
// both. A key or an account alike, out of its rate or its allowance: the
// time is the vendor's own, not one magpie guessed (quotaHeld's first
// refusal asked again). A Codex account that spends its resets by itself
// too: autoReset looks at its reset on the held refusal. Not another
// computer's model (Rest.there).
func timedHeld(cs []candidate) (Rest, time.Time, bool) {
	var first Rest
	var back time.Time
	now := time.Now()
	for i, c := range cs {
		r, ok := c.resting()
		if !ok || !vendorTimed(r) {
			return Rest{}, time.Time{}, false
		}
		at := r.asksAt(now)
		if !now.Before(at) {
			return Rest{}, time.Time{}, false
		}
		if i == 0 {
			first = r
		}
		if back.IsZero() || at.Before(back) {
			back = at
		}
	}
	return first, back, len(cs) > 0
}

// overloadHeld is, when every candidate of cs rests and at least one
// of them because its vendor said it is overloaded (restOverload), the
// rest of the first overloaded one, and when the first of them is
// asked again. The others rest for a time their vendor named, or out
// of their allowance (vendorTimed, or a quota or credit rest not asked
// again before then): asked before then, an overloaded one is overloaded
// still, and asked as the agent retries — Codex retries a 529 by itself
// — it was asked again every few seconds for days (希莉綾 on Discord: two
// ChatGPT Business accounts banned after days of 529s). The agent is
// answered the 529 at once, with when the first is back as
// Retry-After. Not another computer's model (Rest.there): that magpie
// holds its own rests.
func overloadHeld(cs []candidate) (Rest, time.Time, bool) {
	var first Rest
	var back time.Time
	over := false
	now := time.Now()
	for _, c := range cs {
		r, ok := c.resting()
		if !ok || r.there {
			return Rest{}, time.Time{}, false
		}
		at := r.asksAt(now)
		if !now.Before(at) {
			return Rest{}, time.Time{}, false
		}
		switch {
		case overloadRested(r):
			if !over {
				first, over = r, true
			}
		case vendorTimed(r), r.Why == failQuota || r.Why == failCredit:
		default:
			return Rest{}, time.Time{}, false
		}
		if back.IsZero() || at.Before(back) {
			back = at
		}
	}
	return first, back, over
}

// overloadResting says c rests because its vendor said it is
// overloaded (restOverload), and isn't back yet.
func overloadResting(c *candidate) bool {
	r, ok := c.resting()
	return ok && !r.there && overloadRested(r) && time.Now().Before(r.asksAt(time.Now()))
}

// unservedHeld is, when every candidate of cs rests and at least one of
// them because its vendor said it doesn't serve the model
// (unservedRested), the rest of the first unserved one, and when the
// first of them is asked again. After a first refusal it asks once more
// to confirm (Rest.first); once confirmed, retries are answered here with
// Retry-After rather than hammering the vendor (AlanOpsLab, plugins#2780:
// 29 404 INVALID_MODEL_ID calls in a minute). Not another computer's
// model (Rest.there): that magpie holds its own rests.
func unservedHeld(cs []candidate) (Rest, time.Time, bool) {
	var first Rest
	var back time.Time
	unsv := false
	now := time.Now()
	for _, c := range cs {
		r, ok := c.resting()
		if !ok || r.there {
			return Rest{}, time.Time{}, false
		}
		at := r.asksAt(now)
		if !now.Before(at) {
			return Rest{}, time.Time{}, false
		}
		switch {
		case unservedRested(r):
			if !unsv {
				first, unsv = r, true
			}
		case overloadRested(r), vendorTimed(r), r.Why == failQuota || r.Why == failCredit:
		default:
			return Rest{}, time.Time{}, false
		}
		if back.IsZero() || at.Before(back) {
			back = at
		}
	}
	return first, back, unsv
}

// unservedResting says c rests because its vendor said it doesn't serve
// the model (unservedRested), and isn't back yet.
func unservedResting(c *candidate) bool {
	r, ok := c.resting()
	return ok && !r.there && unservedRested(r) && time.Now().Before(r.asksAt(time.Now()))
}

// creditResting says c is an account resting out of its credit
// (accountCredit) that isn't to be asked yet: its rest not over, and no
// reading of its windows has had it asked again (Rest.asksAt).
func creditResting(c *candidate) bool {
	r, ok := c.resting()
	now := time.Now()
	return ok && accountCredit(c, r) && now.Before(r.asksAt(now))
}

// overloadedFailure says a try's failure is its vendor too busy for the
// request, as restAfterMarked reads it to rest the model on the account
// (vendorOverloaded, restOverload).
func overloadedFailure(c *candidate, status int, header http.Header, body []byte) bool {
	status = failedNamed(header, carriedStatus(status, body))
	if c.model == "" || failureOf(c, status, body) != failOther {
		return false
	}
	if modelRefused(status, body) || codeAssistModelMissing(c.p, status, body) || zcodeTrialBlocked(c, status, body) {
		return false
	}
	return vendorOverloaded(status, body)
}

// vendorTimed says whether r, a rest, is a 429's for the time its vendor
// named: its Retry-After or rate-limit reset headers, or the reset its
// refusal gave (rateRest, Rest.By "retry-after" or "resets"). A Codex
// account that spends its resets by itself is no different: the held
// refusal is a failure out of its allowance as one asked is, and autoReset
// looks at its reset on it, so the reset is spent without asking ChatGPT
// for the refusal again (TestCodexHeldAccountSpendsItsResetFirst). Left
// unheld, a used-up account holding no reset, or waiting for its week's
// renewal, was asked on every request and refused each time
// (JasonLeeForOnly on Discord).
func vendorTimed(r Rest) bool {
	if r.there || r.Status != http.StatusTooManyRequests || r.By != "retry-after" && r.By != "resets" {
		return false
	}
	return r.Why == failRate || r.Why == failQuota || r.Why == failCredit
}

// quotaStatus is a status a vendor says a key is out of its allowance with.
func quotaStatus(status int) bool {
	return status == http.StatusTooManyRequests || status == http.StatusPaymentRequired
}

// soonestBack is when the first of cs is back from its rest, or asked
// again before it is (Rest.asksAt); false when one of them isn't resting.
func soonestBack(cs []candidate) (time.Time, bool) {
	var back time.Time
	now := time.Now()
	for _, c := range cs {
		r, ok := c.resting()
		if !ok {
			return time.Time{}, false
		}
		if at := r.asksAt(now); back.IsZero() || at.Before(back) {
			back = at
		}
	}
	return back, !back.IsZero()
}

// spentAfter says whether every candidate in cs rests with its allowance
// run out: none of them is likely to answer.
func spentAfter(cs []candidate) bool {
	for _, c := range cs {
		r, ok := restOf(c.restKey())
		if !ok && c.restID() != c.restKey() {
			r, ok = restOf(c.restID())
		}
		if !ok || r.Why != failQuota && r.Why != failCredit {
			return false
		}
	}
	return len(cs) > 0
}

// spentModel says whether every account or key routing would try for
// p's model is out of its allowance as last known: held at its usage cap,
// resting after the vendor said it is out of quota or credit (the
// account's, or its model's own pool), or with a window that counts the
// model used up. back is when the first of them is, zero when none says.
// A model magpie picks for a call of its own (AutoVision, autoSearcher)
// is one routing would still try: a turn's own model goes to the one
// candidate it has all the same, but the describer or searcher picked in
// its place can be another (#1801). Unknown allowance, or a rest for a
// rate limit or an error, is not spent.
func spentModel(p provider.Provider, model string, from provider.Protocol, now time.Time) (back time.Time, spent bool) {
	out, aside, _, barred := perKeyBarred(&p, model, from)
	soonest := func(t time.Time) {
		if !t.IsZero() && (back.IsZero() || t.Before(back)) {
			back = t
		}
	}
	for _, c := range barred {
		if c.capped != nil {
			soonest(c.capped.back)
		}
	}
	for _, c := range append(out, aside...) {
		if r, ok := c.resting(); ok && (r.Why == failQuota || r.Why == failCredit) {
			soonest(r.Until)
			continue
		}
		if t := c.full(now); !t.IsZero() {
			soonest(t)
			continue
		}
		return time.Time{}, false
	}
	return back, true
}

var restingUntil = struct {
	sync.Mutex
	m    map[string]time.Time
	note map[string]Rest // why each rests
	// lifted is when each rest was lifted before its time — by hand
	// (Unrest), or its windows renewed — by the key it rested by: the
	// kept routes still say it rested, and the Routing page reads this
	// (TraceState.Lifted) to stop showing a rest lifted since it was
	// found, from whichever page lifted it (zoecats on Discord: Try now
	// in the provider's editor left Routing at 429 until a restart)
	lifted map[string]time.Time
	// renewAsked is, by the key it rests by, the end of a rest the vendor
	// timed that a reading's renewal had asked again once
	// (askOnRenewalLocked): not asked so again till another time is named
	renewAsked map[string]time.Time
	// askedResting is when each candidate was last asked while it rested,
	// by the key it rests by: the one probeOne kept, or one handed a
	// request (briefLeftOf). One asked so lately isn't handed another
	// (handOnEvery)
	askedResting map[string]time.Time
	// slowAsks is, by restID, each model resting after slow starts
	// (failSlow) that a request is asking now (takeSlowAsk)
	slowAsks map[string]bool
	// backAsks are the asks of what rested after a refusal, its rest over
	// and nothing answered since, by the rest's key (back_ask.go)
	backAsks map[string]*backAsk
}{m: map[string]time.Time{}, note: map[string]Rest{}, lifted: map[string]time.Time{}}

// handOnEvery is how often at most a member resting for a while magpie
// guessed is handed a request another failed (briefLeftOf), counting the
// requests that asked it as the one back soonest (#1799). A group that is
// down whole is asked one member a request, as before, and each other
// member once in handOnEvery, not once a request.
var handOnEvery = 30 * time.Second

// noteAskedResting notes that c is asked now while it rests.
func noteAskedResting(c *candidate) {
	if _, ok := c.resting(); !ok {
		return
	}
	now := time.Now()
	restingUntil.Lock()
	defer restingUntil.Unlock()
	if restingUntil.askedResting == nil {
		restingUntil.askedResting = map[string]time.Time{}
	}
	for k, at := range restingUntil.askedResting {
		if now.Sub(at) >= handOnEvery {
			delete(restingUntil.askedResting, k)
		}
	}
	restingUntil.askedResting[c.restKey()] = now
}

// askedLately tells whether c was asked while it rested in the last
// handOnEvery.
func askedLately(c *candidate) bool {
	restingUntil.Lock()
	defer restingUntil.Unlock()
	at, ok := restingUntil.askedResting[c.restKey()]
	return ok && time.Since(at) < handOnEvery
}

// takeSlowAsk holds, for the request about to ask c, c's one ask while
// c's model rested after slow starts (restSlow) and hasn't answered
// since: during its rest and once that is over, until it answers. Every
// group the model is in shares its rest, so they share the ask too: while
// one request finds out whether it is back, another with a candidate left
// after c goes on to it, rather than wait out its own first-token time on
// the same model (lumokato on Discord: a model shared by several groups,
// asked by each group's requests at once as its rest ended, 63 slow starts
// in an afternoon). ok is false when another request holds it; held is
// the key to give back (letSlowAsk), "" for nothing held. The last
// candidate, a lone one too, is asked whether or not it gets the ask: it
// is waited for, not cut at the first-token time.
func takeSlowAsk(c *candidate) (held string, ok bool) {
	id := c.restID()
	restingUntil.Lock()
	defer restingUntil.Unlock()
	if restingUntil.note[id].Why != failSlow {
		return "", true
	}
	if restingUntil.slowAsks[id] {
		return "", false
	}
	if restingUntil.slowAsks == nil {
		restingUntil.slowAsks = map[string]bool{}
	}
	restingUntil.slowAsks[id] = true
	return id, true
}

// slowAskedSaid is why a request went on past a model takeSlowAsk held
// for another.
const slowAskedSaid = "slow to start lately, and another request is asking whether it is back"

// letSlowAsk gives back the ask takeSlowAsk held.
func letSlowAsk(id string) {
	restingUntil.Lock()
	delete(restingUntil.slowAsks, id)
	restingUntil.Unlock()
}

// nextBrief takes from left the first not asked lately while it rested,
// noting it asked, and returns the rest after it. c is nil for none.
// A member resting after an outage or a slow answer of its own is taken
// only when the one that failed now failed for a moment too (brief: busy,
// overloaded, a 5xx, no connection, slow): a group whose members are down
// isn't asked each of them for one member's spent credit or refused key
// (#1799). One resting for a rate limit is taken for any failure of the
// member's own: its rest says only it was asked too often.
func nextBrief(left []candidate, brief bool) (c *candidate, rest []candidate) {
	for i := range left {
		m := &left[i]
		if r, _ := m.resting(); (brief || r.Why == failRate) && !askedLately(m) {
			noteAskedResting(m)
			return m, slices.Delete(slices.Clone(left), i, i+1)
		}
	}
	return nil, nil
}

// liftedLocked notes that the rest by key was lifted now, with
// restingUntil held. A lift older than any rest can be is let go.
func liftedLocked(key string, now time.Time) {
	for k, at := range restingUntil.lifted {
		if now.Sub(at) > longestMonthly {
			delete(restingUntil.lifted, k)
		}
	}
	restingUntil.lifted[key] = now
	// the limit it was shown for is over too (limit_notice.go): written
	// by saveDropped once the lock is let go
	if dropNotice(key) {
		noticesDropped.Store(true)
	}
}

// liftedRests is when each rest lifted before its time was lifted, by
// the key it rested by.
func liftedRests() map[string]time.Time {
	restingUntil.Lock()
	defer restingUntil.Unlock()
	if len(restingUntil.lifted) == 0 {
		return nil
	}
	out := make(map[string]time.Time, len(restingUntil.lifted))
	for k, at := range restingUntil.lifted {
		out[k] = at
	}
	return out
}

func (s *Server) resting(id string) bool {
	_, ok := restOf(id)
	return ok
}

// restOf is why a candidate is resting, while it is.
func restOf(id string) (Rest, bool) {
	restingUntil.Lock()
	defer restingUntil.Unlock()
	until := restingUntil.m[id]
	if !time.Now().Before(until) {
		return Rest{}, false
	}
	r := restingUntil.note[id]
	r.Until = until
	return r, true
}

// quotaWords are how vendors say "out of quota" or "slow down" when their
// status code doesn't: some answer 400 or 403 with it. AStudio's spent
// points (pointsSpent) too. provider.QuotaWords owns them: a model test
// doesn't read a refusal that says them as the key's lack of the model.
var quotaWords = provider.QuotaWords

// quotaSaid is whether an error's words, with no status to go by, say
// out of quota or slow down: quotaWords, unless they say the conversation
// is too long for the model, whose "context_length_exceeded" or "exceeds
// the maximum" holds quotaWords' "exceeded" (#1944).
func quotaSaid(msg string) bool {
	return quotaWords.MatchString(msg) && !tooLong(http.StatusBadRequest, msg) && !strings.Contains(msg, claudeTUIErrLead)
}

// unservedWords are how a vendor says the model isn't one it serves this
// key, or this way — words another provider, or key, may not answer with.
// provider.ModelUnserved owns them: a plugin's 401 that says them doesn't
// mark the account's sign-in either.
var unservedWords = provider.ModelUnserved

// modelRefused says the vendor turned the request away over its model
// alone — not one this key's plan, or this key, may use: SenseNova's 403
// "model is not available in the current token plan" for
// deepseek-v4.1-flash, while the same key serves deepseek-v4-flash
// (#1235). The key or account isn't at fault, so only its model rests,
// and its other models are asked as before. A refusal that also says
// quota, credit or a rate limit is about the account, and rests it.
func modelRefused(status int, body []byte) bool {
	if status >= 500 {
		// a relay pooling accounts says why each refused it in the last
		// one's words (poolLastError): when those are the model's, the
		// model is what the relay can't serve, not the key
		if m := poolLastError.FindSubmatch(wordsOf(body)); m != nil {
			return modelRefused(http.StatusNotFound, m[1])
		}
		return false
	}
	if modelRetired(status, body) {
		return true
	}
	switch status {
	case 400, 403, 404, 422:
	default:
		return false
	}
	// the words are matched decoded, too (#1669)
	body = wordsOf(body)
	return unservedWords.Match(body) && !quotaWords.Match(body) && !refusedWords.Match(body) && !zdrRefused(status, body) && !retentionRefused(status, body)
}

// poolLastError is a relay that pools accounts (CLIProxyAPI) answering,
// once every account it has for the model refused, its 503
// "auth_unavailable: no auth available (providers=codex, model=gpt-6-sol;
// last upstream error: model_not_found: The 'gpt-6-sol' model is not
// supported when using Codex with a ChatGPT account.)" (Jray05343207 on
// X): its accounts are ChatGPT plans that lack the model, which the relay
// lists all the same. Read as the 503 it came with, it rested the whole
// key as an outage, with every model on it, and another provider of the
// model was never asked for it. The words after "last upstream error:"
// are the refusal itself.
var poolLastError = lazyre.New(`(?i)no auth available \(providers=[^;)"]*; last upstream error: ([^"\n]+)`)

// codeAssistModelMissing says a Google account's Code Assist — the
// Antigravity or Gemini CLI built-in's — answered 404 NOT_FOUND
// ("Requested entity was not found."). Its endpoint is the same for every
// model, so what isn't there is the model: one fetchAvailableModels lists
// that the account's plan doesn't serve (Packing1 on Discord: Argon on
// Google AI Pro). Only that model rests, on that account; its others are
// asked as before.
func codeAssistModelMissing(p provider.Provider, status int, body []byte) bool {
	if status != http.StatusNotFound || p.Account == nil || p.IsPlugin() {
		return false
	}
	if p.Account.Agent != "antigravity" && p.Account.Agent != "gemini" {
		return false
	}
	return bodyHas(body, "NOT_FOUND") || bodyHas(bytes.ToLower(body), "not found")
}

// retiredWords are how a vendor says the model is retired, though its
// list may still name it: OpenCode Zen's 410 {"type":"error","error":
// {"type":"ModelDeprecated","message":"Model exo-free has been
// deprecated."}} (MOMO on Discord), OpenAI's "The model … has been
// deprecated".
var retiredWords = lazyre.New(`(?i)"ModelDeprecated"|model_deprecated|model.{0,80}(has been|was|is now|is) (deprecated|retired|discontinued|decommissioned|sunset)`)

// modelRetired says the vendor turned the request away because the model
// is retired there: it leaves that provider's place in the lists
// (provider.Retire), only it rests, and another provider of it, or the
// group's next member, is asked. Not when it also says quota or credit.
func modelRetired(status int, body []byte) bool {
	switch status {
	case 400, 404, 410, 422:
	case 401:
		// OpenCode Zen's word for a model it serves no more, said with
		// its sign-in status: the key is good (a bad one is AuthError)
		return zenModelGone.Match(body)
	default:
		return false
	}
	// the safety filter turning the request away (#3274) is about the
	// request, whatever its message says of the model
	if _, refused := policyRefusal(body); refused {
		return false
	}
	// the words are matched decoded, too (#1669)
	body = wordsOf(body)
	if quotaWords.Match(body) {
		return false
	}
	// OpenCode Go's 400 for a model its plan doesn't include ("Model
	// hy4-flash-free isn't included in OpenCode Go", plugins#1818) is
	// about the model alone, as its 410 for one deprecated is
	return retiredWords.Match(body) || provider.OpenCodeNotIncluded(string(body))
}

// retiredCode is a vendor's code for it, said of the model asked for.
var retiredCode = lazyre.New(`(?i)"ModelDeprecated"|model_deprecated`)

// retiredItself is modelRetired for a speech model, which has no other to
// rest beside it: the refusal is of model by name, or by a code that is
// about the one asked. A 404 that says neither may be a wrong address, or
// a key with no access to the model (OpenAI's "does not exist or you do not
// have access to it").
func retiredItself(status int, body []byte, model string) bool {
	if !modelRetired(status, body) {
		return false
	}
	said := wordsOf(body)
	return retiredCode.Match(said) || bytes.Contains(bytes.ToLower(said), bytes.ToLower([]byte(model)))
}

// zenModelGone is OpenCode Zen's 401 for a model it no longer serves,
// as it answered glm-5-free and kimi-k2.5-free on 2026-10-10 once they
// left its free list: {"type":"error","error":{"type":"ModelError",
// "message":"Model glm-5-free is not supported"}}. Read in the vendor's
// body, or in the message magpie put it into ("OpenCode Zen Free: Model
// glm-5-free is not supported"). Not its "is not supported for format
// anthropic", a model served on another API (wrongEndpoint), and not its
// AuthError "Invalid API key." for a key it doesn't take.
var zenModelGone = lazyre.New(`(^|[\s:"])Model [^"\s]+ is not supported("|\s*$)`)

// refusedWords are how a vendor says it won't take requests from this
// client at all — WorkBuddy's "Illegal API invocation from an unapproved
// channel" to a chat opening with another agent's own system prompt — a
// refusal of the provider, not of the request, another member may serve.
// The AutoClaw plugin's 406 says it in its own words: "AutoClaw refuses
// chats whose system prompt carries another agent's identity line …, so an
// unknown one needs another provider in this group". Read as anything
// else, the group stopped at AutoClaw, and its six other members, which
// take the same prompt, were never asked (plugins#1094: ZCode's subagent
// line).
var refusedWords = lazyre.New(`(?i)unapproved channel|illegal api invocation|system prompt carries another agent's identity line`)

// imageSizeLimitWords are a member's per-image or image-payload size cap,
// not a request-shape, image-format or model-context refusal.
var imageSizeLimitWords = lazyre.New(`(?i)\b(?:images?|pictures?|photos?)\b[^.!?\r\n]{0,40}\b(?:larger than|too large|exceed(?:s|ed)?|over)\b[^.!?\r\n]{0,30}\b\d+(?:\.\d+)?\s*(?:bytes?|b|[kmgt]i?b|kilobytes?|megabytes?|gigabytes?)\b|\b(?:maximum|max)\b[^.!?\r\n]{0,30}\b(?:images?|pictures?|photos?)\b[^.!?\r\n]{0,25}\b(?:size|payload)\b|\b(?:images?|pictures?|photos?)\b[^.!?\r\n]{0,25}\b(?:size|payload|file size)\b[^.!?\r\n]{0,35}\b(?:limit|max(?:imum)?)\b|\b(?:images?|pictures?|photos?)\b[^.!?\r\n]{0,25}\b(?:size|payload)\b[^.!?\r\n]{0,25}\b(?:exceed(?:s|ed)?|over)\b[^.!?\r\n]{0,25}\b\d+(?:\.\d+)?\s*(?:bytes?|b|[kmgt]i?b|kilobytes?|megabytes?|gigabytes?)\b`)

// imageSizeLimitRefused identifies only an upstream image-size limit that a
// sibling provider may accept. Context overflows keep their existing path.
func imageSizeLimitRefused(status int, body []byte) bool {
	if status != http.StatusBadRequest && status != http.StatusRequestEntityTooLarge || tooLong(status, string(wordsOf(body))) {
		return false
	}
	return imageSizeLimitWords.MatchString(provider.VendorWords(body))
}

// imageCountLimitWords are a member's per-request image-count cap (e.g.
// FreePi's "at most 16 new images and 64 in total per request", #10284),
// not a generic invalid-request, image-format, or context-overflow refusal.
var imageCountLimitWords = lazyre.New(`(?i)\btoo many\s+(?:new\s+|total\s+)?(?:images?|pictures?|photos?)\b|\b(?:at most|up to|no more than|more than|over|exceed(?:s|ed)?|max(?:imum)?(?:\s+of)?)\s+\d+\s+(?:[a-z]+\s+){0,3}(?:images?|pictures?|photos?)\b|\b(?:maximum|max)\s+(?:number of\s+)?(?:images?|pictures?|photos?)\s+(?:per\s+(?:request|message|turn|prompt)|count|limit|is|allowed|supported)\b|\b(?:images?|pictures?|photos?)\b[^.!?\r\n]{0,30}\b(?:count|number)\b[^.!?\r\n]{0,25}\b(?:limit|max(?:imum)?|exceed(?:s|ed)?|over)\b|\b(?:images?|pictures?|photos?)\b[^.!?\r\n]{0,30}\b(?:exceed(?:s|ed)?|over)\b[^.!?\r\n]{0,25}\b(?:maximum|max)\b[^.!?\r\n]{0,20}\b(?:count|number|limit)\b|\b(?:number|count)\s+of\s+(?:images?|pictures?|photos?)\b[^.!?\r\n]{0,30}\b(?:exceed(?:s|ed)?|over|limit|max(?:imum)?|too (?:high|large|many))\b|图片(?:数量|个数|张数)[^。！？.!?\r\n]{0,20}(?:超过|超出|过多|最多|上限|限制)|最多[^。！？.!?\r\n]{0,12}\d+\s*张?图片`)

// imageCountLimitRefused identifies an upstream per-request image-count cap
// that a sibling provider with a higher cap may accept (#10284).
func imageCountLimitRefused(status int, body []byte) bool {
	if status != http.StatusBadRequest && status != http.StatusRequestEntityTooLarge && status != http.StatusUnprocessableEntity || tooLong(status, string(wordsOf(body))) {
		return false
	}
	return imageCountLimitWords.MatchString(provider.VendorWords(body))
}

// imageLimitRefused reports a member-specific image-size or image-count cap.
func imageLimitRefused(status int, body []byte) bool {
	return imageSizeLimitRefused(status, body) || imageCountLimitRefused(status, body)
}

// scopeRefused says a key was refused for this request's endpoint only:
// OpenAI's restricted key answers 401 "You have insufficient permissions
// for this operation. Missing scopes: api.model.images.request" where it
// lacks that endpoint's scope, and serves the endpoints it has. Rested
// for it, every request on the key sat out, up to a day after a few
// (longestKeyAuth), and anyone with a gateway key could set the owner's
// key aside so by asking an endpoint it can't serve, again and again.
func scopeRefused(status int, body []byte) bool {
	if status != http.StatusUnauthorized && status != http.StatusForbidden {
		return false
	}
	return scopeWords.MatchString(provider.VendorWords(body))
}

var scopeWords = lazyre.New(`(?i)\bmissing scopes?\s*:`)

// promptRefused says a vendor answered with that refusal: the agent's
// prompt, not the account, is at fault. The prompt a relay echoes in its
// error is no such answer (provider.Unechoed, #10873).
func promptRefused(status int, body []byte) bool {
	return status >= 400 && refusedWords.Match(provider.Unechoed(body))
}

// shapeWords are how a vendor says it can't read the request's shape — an
// item, field or parameter it doesn't know, which another vendor's API may
// take: xAI's 422 "Failed to deserialize the JSON body …: unknown item type"
// (#350), OpenAI's "Unknown parameter", and a limit of its own on a tool's
// JSON schema: OpenCode Go's 400 "JSON schema exceeds the maximum nesting
// depth of 10 levels" on muse-spark-1.3-contributor for Claude Code's MCP
// tools (#1870), which another member's model may take as they are; and a
// Huawei CodeArts's HTTP 200 "The request param is invalid" over a
// parameter it can't take, InferHub.001001005.400 (a `stop` array, #6342),
// which the plugin now sends as a string; and a custom tool turned away (customToolRefusal, DeepSeek's "Unsupported
// custom tool: 'exec'", #2656) where no translation took it in. A
// request missing what every API requires ("field required") or too long
// for the model isn't one. Google's refusal of a function declaration's
// schema, which points at it (GenerateContentRequest.tools[0].
// function_declarations[17].parameters.properties[batch].items: missing
// field, plugins#375), is the same kind as OpenCode Go's: its subset of
// JSON Schema is its own, and another vendor's model took the reporter's
// same tools. A relay passing Google's own Gemini on says the same in the
// words Google gave it, camel-case and with no path: "Unable to submit
// request because `tool` functionDeclaration `parameters.response` schema
// specified other fields alongside any_of. When using any_of, it must be
// the only field set." (#5374, worksyang) — a description beside an
// anyOf, which Google's Schema takes alone, the reporter's same tools
// another member took. And pydantic's word for an item whose type its
// tagged union has no member for, a DeepSeek channel's 422 "Input tag
// 'reasoning' found using 'type' does not match any of the expected tags:
// 'message', 'tool_result'" (yyhhyyyyyy on X): the same kind as xAI's
// unknown item type, which DeepSeek's own API, another member, takes.
// So is OpenRouter's "Invalid Anthropic Messages API request", its own
// request schema's word, with what it found in metadata.raw (cxzlw on
// Discord): a group of it, then another vendor, stopped there.
var shapeWords = lazyre.New(`(?i)failed to deserialize|unknown (item |content |input )?(type|variant|field|parameter)|does not match any of the expected tags|unknown_parameter|unrecognized (request argument|field|parameter)|extra (inputs|fields) are not permitted|additional properties are not allowed|schema exceeds the maximum (nesting )?depth|schema[^"]{0,60}\bnesting depth\b|function_declarations\[\d+\]\.parameters\b|schema specified other fields alongside any_?of|InferHub\.001001005\.400|invalid anthropic messages api request`)

// unsaidWords are Command Code's Provider API turning a request away with
// nothing but a trace id: {"message":"invalid request error trace_id:
// <hex>","type":"invalid_request_error"}, a 400 (a 422 before), no code,
// no param (#2313, lqisgod). What it turns away is the request's size:
// the reporter's A/B on one agent conversation (~748K tokens of history
// and tools) answered 200 with max_completion_tokens 64000 and this 400
// with 384000, the model's own listed max output, so the history and the
// output asked for together are over a limit below the 1M context it
// lists; its tracker has more of the kind (CommandCodeAI/command-code#960,
// #976). The key and the account are fine, and another member, whose
// model has room for it, may well take the same request: it is asked,
// once, as for shapeWords, and Command Code doesn't rest. Its overflow
// that says so names the model's context length before the trace id, and
// isn't one. The message may come after a provider's name ("Command Code:
// "), as magpie tells it on.
var unsaidWords = lazyre.New(`(?i)(^|"|\\"|: )invalid request error trace_id: [0-9a-f]{16,}(\\?"|\s*$)`)

// shapeRefused says a request failed over its shape alone: the next
// member is asked, and this one doesn't rest, as nothing is wrong with it.
// An upstream's word that the request is served on another API than the
// one asked (wrongEndpoint) is one too, once it reaches the group: the
// member has tried every API it has a URL for (forwardTranslated), and
// another member, on another API or another vendor, may serve it (#2670:
// a relay with a Chat URL alone, refusing tools with reasoning there).
// A relay's own word that the provider behind it turned the request away
// (upstreamFailedWords: "sub2api: Upstream request failed", type
// upstream_error) is the relay's failure, not this seat's and not the
// request's — the words the Codex compaction already reads (#866, #1511) —
// and another member may answer (#4632: the group's second member never
// ran, and every turn died on the first seat).
// GLM's word for a picture it can't read (zhipuImageRefusal, #4732) is
// one: another vendor takes the webp as it is.
// A model's demand for an earlier turn's reasoning the history doesn't
// have (reasoningBackRefused: Beam's "Missing required parameter:
// 'messages[1].reasoning_content'", EDwinpzy) is one too: the client's
// request is whole, and a group of Beam then another model stopped at
// Beam before.
// Google's word for a thought signature it didn't give (signatureRefused:
// "Corrupted thought signature.", one Vertex AI gave replayed to AI Studio,
// mimi001234) is one: the member that gave it may take it.
// One that also says the account is out of quota or credit (quotaWords,
// creditWords: "请充值") is that, and rests it (#4095).
func shapeRefused(status int, body []byte) bool {
	// the words are matched decoded, too (#1669)
	body = wordsOf(body)
	return (status == 400 || status == 422) && (shapeWords.Match(body) || unsaidWords.Match(body) || customToolRefusal.Match(body) || zhipuImageRefusal.Match(body) || wrongEndpoint(status, body) || upstreamFailedWords.Match(body) || reasoningBackRefused(body) || signatureRefused.Match(body) || provider.StreamRequired(body)) &&
		!quotaWords.Match(body) && !creditWords.Match(body) && !unservedWords.Match(body) && !refusedWords.Match(body)
}

// shapeToldHeader carries, from forward through keepRetry to the routing
// loop, that a plugin said its error was over something it alone can't
// send on (provider.ShapeRefusedHeader): the next member is asked, as for
// shapeRefused, and the plugin doesn't rest.
const shapeToldHeader = "X-Magpie-Shape-Told"

// notePluginShape takes provider.ShapeRefusedHeader off a reply, and
// keeps it as shapeToldHeader only when p is a plugin and the reply a 400
// or 422: a vendor, a relay or another magpie saying so is not taken at
// its word, and neither is a note of magpie's own it sent.
func notePluginShape(p provider.Provider, res *http.Response) {
	if res == nil || res.Header == nil {
		return
	}
	said := strings.TrimSpace(res.Header.Get(provider.ShapeRefusedHeader)) == "1"
	res.Header.Del(provider.ShapeRefusedHeader)
	res.Header.Del(shapeToldHeader)
	if said && p.IsPlugin() && (res.StatusCode == http.StatusBadRequest || res.StatusCode == http.StatusUnprocessableEntity) {
		res.Header.Set(shapeToldHeader, "1")
	}
}

// pluginShapeRefused says a try's error was a plugin's word that another
// member may take the request (notePluginShape).
func pluginShapeRefused(status int, header http.Header) bool {
	return (status == http.StatusBadRequest || status == http.StatusUnprocessableEntity) && header.Get(shapeToldHeader) != ""
}

// regionWords are how a vendor says it doesn't serve where the request
// comes from: Google's 400 FAILED_PRECONDITION "User location is not
// supported for the API use." (Gemini, Antigravity, Code Assist; #1621),
// and OpenAI's "unsupported_country_region_territory", which a relay may
// pass on as a 400. It is about the address the request leaves from, not
// the request, the model or the account: another member, going another
// way, may answer, and none rests for it (restAfterMarked, #5182). Google
// decides it per connection, so the connection it came on is not used
// again (regionFresh).
// A request's own field named location ("location field is not
// supported") isn't one.
var regionWords = lazyre.New(`(?i)\buser location is not supported for the api use\b|unsupported_country_region_territory|country, region,? or territory not supported`)

// regionRefused says the vendor refused the request for where it came
// from, with regionWords.
func regionRefused(status int, body []byte) bool {
	return status >= 400 && regionWords.Match(body)
}

// googleRegionWords is Google's wording of the refusal (Gemini, Code
// Assist, Antigravity), which names the vendor in regionNote.
var googleRegionWords = lazyre.New(`(?i)\buser location is not supported for the api use\b`)

// regionNote is what the agent is told beside a refusal of where the
// request came from (regionRefused), or "" for any other reply: the
// vendor's restriction is on the model asked, from where the request
// leaves, so its other models may answer on the same account
// (taoxiaoxin, #5182: Antigravity's gemini-3.8-flash refused, its Claude
// models answered), and no account rests for it.
func regionNote(model string, status int, body []byte) string {
	words := wordsOf(body)
	if !regionRefused(status, words) {
		return ""
	}
	who := "the vendor"
	if googleRegionWords.Match(words) {
		who = "Google"
	}
	return fmt.Sprintf("%s doesn't serve %s to requests from the region this one left from: a regional restriction on the model, not on the account, so no account rests for it and the provider's other models may still answer. Use another provider for %s, or give it a proxy in a region %s serves: the model alone (right-click it in the provider's editor, Proxy) or the whole provider (its Proxy setting)", who, model, model, who)
}

// explained is p's words for a failed reply b, as the agent is told them
// (Provider.Explain), with regionNote for a refusal of where it came from.
func explained(p provider.Provider, model string, res *http.Response, b []byte) string {
	msg := p.Explain(providerError(p, res.Status, b), res.StatusCode, b)
	if note := regionNote(model, res.StatusCode, b); note != "" {
		msg += " — " + note
	}
	return msg
}

// protectionWords are how the ChatGPT backend answers a long Codex
// conversation it won't take as it is: 502 "response protection is
// unavailable" (vs on Discord, 0.1.1108). It comes back the same for the
// same history on every account and model the backend serves, and the
// history as plain text is answered, so it is about the request, not the
// account: asked again there, it only drains the accounts' allowances.
var protectionWords = lazyre.New(`(?i)response protection is unavailable`)

// protectionRefused says the vendor turned the request's content away
// with protectionWords: the account is not at fault, and none of its
// provider's other accounts or models is asked the same.
func protectionRefused(status int, body []byte) bool {
	return status >= 400 && protectionWords.Match(body)
}

// zdrCoded is Command Code's error code for a model no Zero Data
// Retention upstream serves, as the error's code or type, asked with
// x-cmd-zdr: 1 (its plugin's switch, magpie-community/plugins#246): the
// Provider API's 422 {"error":{"message":"This model has no
// zero-data-retention upstream. Remove the x-cmd-zdr header or choose a
// different model.","type":"invalid_request_error","code":
// "cmd_zdr_no_providers"}}, and the 400 the plugin makes of Go's error
// line, {"error":{…,"type":"cmd_zdr_no_providers","code":400}}. Matched
// where the error names its code, not in its words: "…a different
// model.","type":"invalid_request_error" reads as a model unserved
// (unservedWords) otherwise.
var zdrCoded = lazyre.New(`\\?"(type|code)\\?"\s*:\s*\\?"cmd_zdr_no_providers\\?"`)

// zdrRefused says Command Code turned the request away for its Zero Data
// Retention setting: a choice the user made for every request to the
// provider, not the model or the account failing. Nothing rests for it,
// so the model answers again as soon as the switch is off; the same
// model at the same provider, sent the same header, isn't asked again;
// another member may be.
func zdrRefused(status int, body []byte) bool {
	return (status == 400 || status == 422) && zdrCoded.Match(body)
}

// retentionWords are Bedrock's 400 ValidationException for a model whose
// maker requires human review (provider.NeedsAWSReview), asked from an
// account whose data retention mode allows none: "data retention mode
// 'default' is not available for this model". Bedrock Mantle's words for
// the same are "This model is not available under data retention mode
// 'default'."
var retentionWords = lazyre.New(`(?i)data retention mode \S{1,40} is not available for this model|model is not available under data retention mode '`)

// retentionRefused says Bedrock turned the request away for the account's
// data retention mode, set in AWS for each Region (aws_review, or the
// legacy provider_data_share, serves these models). The key and its other
// models are as good as they were and this one answers as soon as the
// mode is set, so nothing rests; the agent has AWS's words, and in a
// group the next member is asked.
func retentionRefused(status int, body []byte) bool {
	return status == http.StatusBadRequest && retentionWords.Match(wordsOf(body))
}

// zdrHeader carries, from keepRetry to the routing loop and restAfter,
// that a vendor's error was zdrRefused: the error the agent gets keeps
// Command Code's words but, in Anthropic's shape or for the 400 whose
// code is a number, not its code.
const zdrHeader = "X-Magpie-ZDR-Refused"

// notMates is, of the candidates left, those not c's model at c's
// provider: its other accounts are sent the same Zero Data Retention
// header, and refuse the same.
func notMates(left []candidate, c *candidate) []candidate {
	var out []candidate
	for _, x := range left {
		if x.p.ID != c.p.ID || x.model != c.model {
			out = append(out, x)
		}
	}
	return out
}

// elsewhere is, of the candidates left, those not at c's provider, whose
// every account and model the same request reaches the same backend
// through.
func elsewhere(left []candidate, c *candidate) []candidate {
	var out []candidate
	for _, x := range left {
		if x.p.ID != c.p.ID {
			out = append(out, x)
		}
	}
	return out
}

// riskRefused says c's vendor refused it for the account's safety — its
// risk control restricted or blocked the account (failRestricted:
// WorkBuddy's 11140, ZCode's 3012, or any plugin's refusal ending in
// provider.WBRestrictedHint or provider.ZCodeRestrictedHint) — rather
// than for quota or a passing fault. A vendor's risk control reads the
// request as well as the account, so the same request sent on to another
// of its accounts trips it there too. Another computer's magpie that
// says so (remoteModelRest) speaks for one account of its own, and its
// other models may be other vendors: it walls off nothing here. Nor does
// Google's suspension of an account for its terms (googleSuspended): it
// says the service was disabled in this account before the request came,
// a ruling on the account, not on what was sent, so the provider's other
// accounts are asked (bestony on Discord). Nor does Anthropic's disabling
// of a Claude account or organization (claudeAccountOff): the same. Nor
// GitHub's turning a Copilot account away under its terms
// (provider.CopilotToSHint): it refuses the account's GitHub token before
// the request is sent, so nothing of the request was read. Nor OpenAI's
// ruling that a ChatGPT API account isn't eligible to share its plan
// (siwcNotEligible): the account's, not the request's. Nor a vendor's
// own word that it suspended the account (provider.SuspendedBy), or xAI's
// denying it its chat endpoint (provider.XAIDenied), which name the
// account alone. Nor one that says the account is not active
// (accountInactive, #10532): the others may be.
func riskRefused(c *candidate, status int, header http.Header, body []byte) bool {
	if failureOf(c, status, body) != failRestricted || remoteModelRest(c, failRestricted, header) {
		return false
	}
	status = carriedStatus(status, body)
	return !googleSuspended(c.p, status, body) && !claudeAccountOff(c.p, status, body) && !bodyHas(wordsOf(body), provider.CopilotToSHint) && !siwcNotEligible(c.p, status, body) &&
		!c.p.TurnedAway(status, body) && !accountInactive(status, body)
}

// elsewhereWeighed is elsewhere on a list of candidates beside their
// weights (roomy's left out as too small), the two kept paired: weights
// that don't pair with the list are kept as they are.
func elsewhereWeighed(left []candidate, w []Weighed, c *candidate) ([]candidate, []Weighed) {
	paired := len(w) == len(left)
	var out []candidate
	var outW []Weighed
	for k, x := range left {
		if x.p.ID == c.p.ID {
			continue
		}
		out = append(out, x)
		if paired {
			outW = append(outW, w[k])
		}
	}
	if !paired {
		outW = w
	}
	return out, outW
}

// retryable says whether another provider may do better with a request
// that failed this way: the vendor was busy, out of quota or failing, or
// this key or provider can't serve it — not the request itself at fault.
func retryable(status int, body []byte) bool {
	if bodyArrivalTimeout(status, body) || sessionIDRequired(status, body) || keyRefused(status, body) {
		return true
	}
	raw := body
	// the words are matched decoded, too (#1669)
	body = wordsOf(body)
	switch {
	case overflowed(status, body):
		// a conversation too long for the model is as long on every
		// account of it: the agent is told, and compacts
		return false
	case status == http.StatusBadRequest && bodyHas(body, claudeTUIErrLead):
		// a tuiRefusal (400) is the same on every account: words quoted
		// from Claude Code's TUI screen (such as "5-hour usage limit")
		// must not make the fallback ask the next account
		return false
	case status == 401, status == 402, status == 403, status == 404, status == 408, status == 429, status >= 500:
		return true
	case status == http.StatusUnavailableForLegalReasons:
		// a 451, whatever its body says: the vendor won't serve this
		// request's content, or not from here (legalRefused). Another
		// member, another vendor or account, may (Winnie7572 on X: a
		// group ended at its first member's 451, five ready ones unasked)
		return true
	case modelRetired(status, body):
		// another provider of the model may still serve it
		return true
	case status >= 400 && provider.EdgeBlocked(body):
		// the vendor's firewall blocked this address (Alibaba Cloud's 405
		// in front of zcode.z.ai): another provider goes another way
		return true
	case restrictedSaid(status, body):
		// magpie's own restricted-account hint (ZCode's 405 code 3012,
		// WorkBuddy's 11140) on any 4xx: the account is restricted, so
		// another provider in the group can still serve the request
		// (#7774); riskRefused keeps sibling accounts of the same
		// provider out
		return true
	case imageLimitRefused(status, body):
		// An upstream image-size or image-count cap is specific to this
		// member (#7870, #10284): a sibling may accept the same images
		// without resting this one.
		return true
	case status >= 400 && status < 500 && failure(status, raw) == failCredit:
		// out of credit, as failure reads it, whatever the status: another
		// account may have a balance. SuperMagic's 400 "您的可用积分已不足…
		// 通过「充值」通道补充积分" read as credit, but no word of
		// quotaWords' is in it, so a group never asked the account with
		// 6,467 points and the empty one was never rested (#4095,
		// mycf_711)
		return true
	case status >= 400 && status < 500 && claudeOffWords.Match(body):
		// the account turned off (its organization disabled, on hold):
		// nothing about the request, which another member may serve. A
		// 400, it ended the group at the disabled account (Ramon317317)
		return true
	case status >= 400 && status < 500 && refusedWords.Match(body):
		// the vendor turning the agent's prompt away, at whatever 4xx it
		// picks: the AutoClaw plugin's 406 (plugins#1094) as much as
		// WorkBuddy's 400. Another member may take the same prompt
		return true
	case status == 400, status == 422:
		return quotaWords.Match(body) || unservedWords.Match(body) || refusedWords.Match(body) || shapeWords.Match(body) || unsaidWords.Match(body) || regionWords.Match(body) || zhipuImageRefusal.Match(body) || wrongEndpoint(status, body) ||
			// a relay's own word that the provider behind it turned the
			// request away (#4632): another member may answer
			upstreamFailedWords.Match(body) ||
			// a model's demand for an earlier turn's reasoning (EDwinpzy):
			// another member's model may not make it
			reasoningBackRefused(body) ||
			// the account's data retention mode at Bedrock: another
			// member's model may need no such mode, or its account has it
			retentionRefused(status, body) ||
			// a stream-only member refusing a non-streaming request when it
			// could not be upgraded in place (e.g. StreamOff / PassesErrors /
			// sealed, #10957): another member in the group may serve it whole
			provider.StreamRequired(body)
	}
	return false
}

// legalRefused says a failure is HTTP 451, Unavailable For Legal Reasons,
// with no word of the region it came from (regionRefused reads those):
// the vendor turning the request's content away. It names no account
// fault, and no vendor's body is needed for it: StepFun's
// censorship_blocked (#5089) is one, and a 451 that says nothing at all
// is another, which ended a group at its first member with the same
// account answering the request a word changed (Winnie7572 on X). It is
// a refusal of the request: the group's next member is asked, and nobody
// rests (holdWriter.settle, restAfter).
func legalRefused(status int, body []byte) bool {
	return status == http.StatusUnavailableForLegalReasons && !regionRefused(status, wordsOf(body))
}

// conversationHeld says a 451 is a plugin's own, not its vendor's: the
// conversation is sent to no account of the provider for some minutes
// (failHeld). It goes the way a vendor's 451 does (legalRefused): the
// group's next member is asked and nobody rests. Only what is said of it
// differs, for no safety filter refused anything.
func conversationHeld(status int, body []byte) bool {
	if status != http.StatusUnavailableForLegalReasons {
		return false
	}
	var e struct {
		Error json.RawMessage `json:"error"`
	}
	return json.Unmarshal(body, &e) == nil && errorCode(e.Error) == failHeld
}

// heldNote starts the note of a conversation its plugin holds back.
const heldNote = "held back by its plugin: "

// legalNote is a 451's refusal note: its reason, and the vendor's words,
// or the status's own when it said none.
func legalNote(body []byte) string {
	said := strings.TrimSpace(provider.APIError(body, http.StatusText(http.StatusUnavailableForLegalReasons)))
	if len(said) > 1000 {
		said = said[:1000] + "…"
	}
	if conversationHeld(http.StatusUnavailableForLegalReasons, body) {
		return heldNote + said
	}
	return refusedNote("451") + " — " + said
}

// lateRests says whether a reply that broke off after it began, with this
// error, was the vendor failing (#733): unreachable, overloaded, out of
// quota. A conversation grown too long for the model, or a request the
// vendor turned away as it reads, would fail the same at the next asked:
// nobody rests for it. Nor does an account rest when a model generated
// empty output (#1221), nor for any error in magpie's own words, a LAN
// peer's loop guard among them (magpieSaid).
func lateRests(msg string) bool {
	return !tooLong(http.StatusBadRequest, msg) && !refusedWords.MatchString(msg) && !protectionWords.MatchString(msg) && !magpieSaid(msg)
}

// unsaidMargin is how far past a model's window a request's estimate
// must go to be taken as too long for it: estimate counts a token as four
// bytes, which most text runs under (Devin counted 173,954 tokens of one
// estimated at 151,851), so one past it by a fifth hardly fits.
const unsaidMargin = 1.2

// lengthMargin is how far into a model's window a request must be for a
// refusal that speaks of length, without naming what is long, to be taken
// as too long for it (#4420, MYCF711): a group member answered 400
// "内容太长了，请精简输入或开启新对话" at ~730K on a model it declares at
// 1M, its own ceiling lower than the window it declares, so the request
// never came near unsaidMargin. What the vendor's message says decides:
// length words (lengthWords) and nothing of a limit of another kind; the
// request's size only rules out the other things such words are said of,
// a field or a picture, which a request under half the window more likely
// is. tooLongRe's wordings are the fallback that holds at any size.
const lengthMargin = 0.5

// lengthWords say the request is too long, or to make it shorter or start
// over, without naming what overflowed.
var lengthWords = lazyre.New(`(?i)太长|过长|超长|精简|缩短|删减|(开启|新建|开始|重新开启)(一个)?新的?(对话|会话|聊天)|too (long|large|big)|shorten|reduce (the )?(length|size)|start a new (conversation|chat|session)`)

// partWords name a part of the request whose length isn't the
// conversation's: a picture, a file, the reply, a field, a name.
var partWords = lazyre.New(`(?i)图片|图像|文件|附件|输出|回复|名称|字段|参数|标题|image|picture|file|attachment|output|max_tokens|max_completion|completion|title|description`)

// saysLength says a request error's message speaks of the request's length
// and of nothing else: not a pace, a quota, a part of the request.
func saysLength(status int, body []byte) bool {
	if status != 400 && status != 422 {
		return false
	}
	said := vendorMessage(body)
	return lengthWords.MatchString(said) && !partWords.MatchString(said) && !paceWords.MatchString(said)
}

// copilotGeminiMargin is how far into a Gemini model's window a request
// must be for Copilot's bare 400 "invalid request body" to be taken as too
// long for it: past the whole window, by magpie's own estimate. Copilot
// answers a Gemini conversation past the model's input limit with that and
// nothing more: a pi session on gemini-4-neon (983,040 tokens) was refused
// at an estimate of 842,667 and 849,622, every turn, while the same
// conversation cut to 798,942 was answered; Copilot counts about 1.2 of
// the estimate. But the same words answer a request Copilot can't read
// at any size: a tool schema Copilot's Gemini can't take
// (copilotGeminiToolsFit), a picture cut off before its end
// (yuushabu_buyinn on X: a Claude Code conversation at ~94K, told it was
// too long at 0.8 of the window, compacted, and its compaction, holding
// the same picture, was refused the same way). Told as too long, such a
// refusal has the agent compact for nothing; told as the vendor said it,
// an overflow under the window costs the agent one error it can compact
// past itself. So the words are the vendor's below the window, and too
// long only once the estimate alone, which counts less than Copilot does,
// is past it.
const copilotGeminiMargin = 1.0

// copilotGeminiBare says a failure is Copilot's bare 400 "invalid request
// body" for one of its Gemini models (copilotGeminiMargin), as Copilot
// wrote it or with the provider's name before it, as the gateway hands it
// on ("Copilot: invalid request body").
func copilotGeminiBare(p provider.Provider, model string, status int, body []byte) bool {
	if status != 400 || p.Account == nil || p.Account.Agent != "copilot" || !geminiNamed(model) {
		return false
	}
	said := strings.ToLower(strings.TrimSpace(vendorMessage(body)))
	if head, ok := strings.CutSuffix(said, ": invalid request body"); ok {
		return !strings.Contains(head, ":")
	}
	return said == "invalid request body"
}

// tooLongUnsaid says a failure that doesn't say why was the request being too
// long for the model, as a few vendors put it (unsaidOverflows): Devin's
// 502 "capacity issues", WorkBuddy's 400 "Invalid request parameters",
// Qoder's 400 "Error in upstream response" — each for a conversation well
// past the model's window, and answered at a size it holds (b3ab3e42e) —
// and Factory's 413 "Request Entity Too Large" for one whose text alone is
// past it (#711). Retried, or asked of another account of the model, it
// fails the same, and the agent, told it as a vendor's error, never
// compacts. The message it is told instead says the prompt is too long.
// Not for a rate limit, an account's trouble, a model it doesn't serve, a
// region it doesn't serve, or one already saying it overflowed.
//
// Every other provider's failure reaches the agent as the vendor said it,
// its status, code and body, however long the request: a custom
// Responses relay's plain 502, and the 400 or 413 any relay, OpenAI or
// Anthropic may give for something else entirely, aren't magpie's to
// read as an overflow (#5486, NEKO-CwC: ne9ko9's relay had a 502 at 385K
// told to Codex as more than gpt-6-astra's 272K, and Codex ended the
// turn). One exception is a request error whose own words say the
// request is too long (saysLength), from any vendor: the vendor named
// the cause, and lengthMargin of the window rules out the other things
// such words are said of. The other is Copilot's bare 400 "invalid
// request body" for a Gemini model, past copilotGeminiMargin of its
// window (copilotGeminiBare). Nor is a failure that is no answer at all
// (transportFailed): a dial or read that timed out, a connection reset, a
// stream cut short, each in magpie's own words. held is the most the
// model was seen to answer for this provider (Server.heldOf), and the
// window is never less than it, nor than the most the provider's list
// says the model may be asked for (windowMost).
func tooLongUnsaid(p provider.Provider, model string, tokens, held, status int, body []byte) (string, bool) {
	return tooLongUnsaidOf(p, model, func() int { return tokens }, held, status, body)
}

// tooLongUnsaidOf is tooLongUnsaid with the request's size counted only
// once the answer could be about length: serve's failed tries, a 429 or a
// 5xx most of them, then never read the whole request again. A count
// below zero is a request that can't be read, never too long.
func tooLongUnsaidOf(p provider.Provider, model string, tokens func() int, held, status int, body []byte) (string, bool) {
	unsaid := unsaidOverflows(p, status)
	if !unsaid && status != 400 && status != 422 {
		return "", false
	}
	raw := body
	// the words are matched decoded, too (#1669)
	body = wordsOf(body)
	if transportFailed(raw) || transportFailed(body) {
		return "", false
	}
	length := saysLength(status, raw)
	bare := copilotGeminiBare(p, model, status, raw)
	if !unsaid && !length && !bare {
		return "", false
	}
	if overflowed(status, body) || failure(status, body) != failOther || quotaWords.Match(body) ||
		unservedWords.Match(body) || refusedWords.Match(body) || provider.EdgeBlocked(body) || regionRefused(status, body) || zdrRefused(status, body) || retentionRefused(status, body) {
		return "", false
	}
	window := windowOf(p, model)
	if window <= 0 {
		return "", false
	}
	window = max(window, windowMost(p, model), held)
	margin := unsaidMargin
	switch {
	case length:
		margin = lengthMargin
	case bare && !unsaid:
		margin = copilotGeminiMargin
	}
	est := tokens()
	if est < 0 || float64(est) < float64(window)*margin {
		return "", false
	}
	msg := fmt.Sprintf("prompt is too long: about %d tokens, more than %s's context window of %d", est, model, window)
	if float64(est) < float64(window) {
		msg = fmt.Sprintf("prompt is too long: about %d tokens, more than %s takes here, though its context window is %d", est, model, window)
	}
	said := strings.TrimSpace(vendorMessage(body))
	if len(said) > 200 {
		said = said[:200] + "…"
	}
	// the vendor's words, unless they'd read as a limit of another kind
	if full := fmt.Sprintf("%s (%s answered %d: %s)", msg, p.Name, status, said); said != "" && tooLong(400, full) {
		return full, true
	}
	return fmt.Sprintf("%s (%s answered %d)", msg, p.Name, status), true
}

// unsaidStatus are the statuses a vendor was seen to answer a request
// past its model's window with, saying nothing of length, by the id of
// the plugin that serves it now (each is retired as a built-in, so only
// its plugin serves it): Devin's 502 "We are currently experiencing
// capacity issues" for about 300K tokens on swe-1.7-lightning (202,752),
// Qoder's 400 "Error in upstream response" for 1.8M on qmodel (1M) and
// WorkBuddy's 400 "Invalid request parameters" on glm-5.1, each answered
// at a size it holds (b3ab3e42e, v0.1.735), and Factory's 413 for a
// request whose text alone is past the window (#711, v0.1.808). Keyed by
// the plugin, never by the provider's id, which a user's own provider
// may share.
var unsaidStatus = map[string][]int{
	"devin":        {500, 502, 503, 504},
	"qoder":        {400, 413, 422},
	"qoder-cn":     {400, 413, 422},
	"workbuddy":    {400, 413, 422},
	"workbuddy-ai": {400, 413, 422},
	"factory":      {413},
}

// unsaidOverflows says p's vendor answers a request past its model's
// window with status, saying nothing of length (unsaidStatus).
func unsaidOverflows(p provider.Provider, status int) bool {
	return slices.Contains(unsaidStatus[p.PluginProvider()], status)
}

// transportWords are a failure that never reached a vendor's answer, as Go,
// Bun or Windows say it, or magpie's own words for a reply that broke off:
// a request that met one may well fit, and is asked again. Bun 1.4.4 says
// EPROTO for a TLS stream mangled under it, which 1.4.3 said as ECONNRESET
// (recordWords).
var transportWords = lazyre.New(`(?i)dial (tcp|udp)|connectex|wsarecv|wsasend|i/o timeout|TLS handshake timeout|context deadline exceeded|Client\.Timeout|timeout awaiting response headers|connection (was )?(reset|refused|aborted|closed)|forcibly closed|broken pipe|unexpected EOF|no such host|network is unreachable|no route to host|server closed idle connection|Unable to connect|ConnectionRefused|ConnectionClosed|FailedToOpenSocket|ETIMEDOUT|ECONNRESET|ECONNREFUSED|ECONNABORTED|ENOTFOUND|EAI_AGAIN|ENETUNREACH|EHOSTUNREACH|EPIPE|EPROTO`)

// transportFailed says an error body is a transport failure rather than a
// vendor's answer (transportWords), or one magpie made of a reply that
// broke off or said nothing.
func transportFailed(body []byte) bool {
	return transportWords.Match(body) || bytes.Contains(body, []byte(errEndedShort.Error())) ||
		bodyHas(body, didNotStream) || bodyHas(body, tooLongToHold) || magpieSaid(string(body))
}

// noteHeld keeps n as the most prompt tokens the provider's model has
// answered, when it is more than the most kept: a model that answered a
// prompt of n holds one of n, whatever its window is said to be (ne9ko9
// on Discord: gpt-6-astra, said at 272K, answered 454K and 474K).
func (s *Server) noteHeld(id, model string, n int) {
	if n <= 0 {
		return
	}
	key := id + "\x00" + model
	for {
		cur, ok := s.held.Load(key)
		if !ok {
			if _, loaded := s.held.LoadOrStore(key, n); !loaded {
				return
			}
			continue
		}
		if cur.(int) >= n || s.held.CompareAndSwap(key, cur, n) {
			return
		}
	}
}

// heldOf is the most prompt tokens the provider's model has answered since
// magpie started (noteHeld), 0 when none.
func (s *Server) heldOf(id, model string) int {
	if v, ok := s.held.Load(id + "\x00" + model); ok {
		return v.(int)
	}
	return 0
}

// windowMost is the most the provider's list says its model may be asked
// for (Entry.MaxContext), 0 when it says none: a Codex entry's
// max_context_window of 872K above a 272K context_window, which Codex is
// handed and may work a conversation up to.
func windowMost(p provider.Provider, model string) int {
	cat := provider.Served()
	for i := range cat {
		e := &cat[i]
		if e.Group == "" && e.Provider.ID == p.ID && (e.Model == model || e.ID == model) {
			return e.MaxContext
		}
	}
	return 0
}

// windowOf is the tokens a provider's model takes, where known: the
// user's for the model, else its catalog entry's (Provider.WindowOf, where
// the one set for all the provider's models is no larger than the model's
// own, #2112), else the one set for all of them.
func windowOf(p provider.Provider, model string) int {
	return windowIn(provider.Served, p, model)
}

// windowIn is windowOf with the catalog read from served, for a caller
// that weighs several models to read it once.
func windowIn(served func() []provider.Entry, p provider.Provider, model string) int {
	if n := p.Contexts[model]; n > 0 {
		return n
	}
	cat := served()
	for i := range cat {
		e := &cat[i]
		if e.Group == "" && e.Provider.ID == p.ID && (e.Model == model || e.ID == model) && e.Context > 0 {
			return e.Context
		}
	}
	return settings.Ref().CappedOwn(p.ContextOf(model))
}

// roomIn is the most tokens a provider's model takes before it refuses a
// request as too long, which roomy and holds weigh a request by:
// windowIn's, and for a ChatGPT account the max_context_window its list
// gives above that (Entry.MaxContext), unless the user set a window for
// the model themselves. Codex holds a conversation to context_window
// (gpt-6.2-sol's 500K) unless its model_context_window is raised, up to
// max_context_window (872K; codex-rs models-manager's
// with_config_overrides), and the backend takes a request that long
// (kdajenks on X: a Pro and a Plus account were passed over for a
// request past 500K, "longer than its 500K window", which either takes).
// Every other provider's is windowIn's: a Copilot model's MaxContext is
// a long tier priced above its window.
func roomIn(served func() []provider.Entry, p provider.Provider, model string) int {
	w := windowIn(served, p, model)
	if p.Account == nil || p.Account.Agent != "codex" || p.Contexts[model] > 0 {
		return w
	}
	cat := served()
	for i := range cat {
		e := &cat[i]
		if e.Group == "" && e.Provider.ID == p.ID && (e.Model == model || e.ID == model) {
			if e.WindowSet {
				return w
			}
			return max(w, e.MaxContext)
		}
	}
	return w
}

const (
	// lastRetries is how many times the last one left is tried again after
	// a failure that passes — a busy vendor, a dropped connection.
	lastRetries = 2
	// overloadAsks: one request asks a model on one account its vendor
	// said is overloaded (vendorOverloaded) at most this many times, the
	// second once its rest is over (restOverload, noteBusy); then the
	// next account is asked, or the agent is told
	overloadAsks = 2
	// rateRetries is as many for a rate limit, which takes longer to
	// clear than a busy moment: pauses of 1, 2 and 4s, or what Retry-After
	// says, under half a minute in all
	rateRetries = 3
)

// longestPause is the longest the vendor's Retry-After is waited for by
// the same-one retries; longer, and a plain provider or a group waits it
// out within its patience (replan), else the agent gets the error.
var longestPause = 8 * time.Second

// retryPause is the first pause before the last one left is tried again;
// each pause after is twice the one before.
var retryPause = time.Second

// bodyArrivalTimeout is Command Code's upload timeout, whose request can
// be sent again after a pause (#9146).
func bodyArrivalTimeout(status int, body []byte) bool {
	if status != http.StatusBadRequest {
		return false
	}
	var e struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	return json.Unmarshal(body, &e) == nil && e.Error.Code == "invalid_request" &&
		e.Error.Message == "The request body did not arrive in time."
}

// sessionIDRequired is Command Code's 400 when a request reaches its
// Provider API without a session id header (#10934): another provider in
// the group may answer, while retrying the same one cannot fix it and
// neither the key nor the account is at fault.
func sessionIDRequired(status int, body []byte) bool {
	if status != http.StatusBadRequest {
		return false
	}
	code := strings.TrimSpace(topGet(body, "error.code").String())
	if strings.EqualFold(code, "session_id_required") {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(topGet(body, "error.type").String()), "session_id_required")
}

// passing says whether a failure is one that may be gone a moment later,
// and how long to wait before trying the same one again, the again'th time.
// An upstream that answered a stream request with a whole reply
// (didNotStream) isn't one: it fails the same every time it is asked.
func passing(status int, header http.Header, body []byte, again int) (time.Duration, bool) {
	if askedInFull(header) {
		return 0, false
	}
	wait := retryPause << again
	// a wait the body carries too (withCarriedWait): an overloaded
	// ChatGPT seat that says "371s" isn't asked again in a second (#9332)
	if d := retryAfter(withCarriedWait(header, body), time.Now()); d > 0 {
		wait = d
	}
	switch {
	case wait > longestPause:
		return 0, false
	case bodyArrivalTimeout(status, body):
		return wait, again < lastRetries
	case busyStatus(status):
		if _, refused := policyRefusal(body); refused {
			// a safety/safeguards refusal carried as a 502 (Claude Code's
			// api_error_status 0 or an older remote magpie, #10216) is about
			// the request's content, never a passing fault to retry in place
			return 0, false
		}
		if historyRefused(status, body) {
			// a signed turn the vendor won't take is refused the same on
			// every ask (#9566)
			return 0, false
		}
		if restrictedSaid(status, body) {
			// an account its vendor restricted is out till the vendor
			// lifts it: GitHub's refusal of a Copilot account under its
			// terms comes as the sign-in's 502, and was asked again as a
			// busy one, 15 trades a request from an account GitHub had
			// just turned away for its use (yidasanqian on X)
			return 0, false
		}
		if bodyHas(body, tooLongToHold) {
			// a reply given up on for its length is as long the next time:
			// each ask read, and may have paid for, all of it again. A
			// group's next member still is asked
			return 0, false
		}
		if bodyHas(body, didNotStream) || bodyHas(body, cutVoidWords) {
			// a void cut at its length fails the same every ask: the
			// budget went to reasoning, and mostly would again — the same
			// one asked again would burn it twice over before the error
			// (#2972). A group's next member still is.
			return 0, false
		}
		if bodyHas(body, emptyReply) {
			// a model that answered nothing was asked again in place
			// already (emptyRetries); asking the whole request again as
			// often as a vendor's outage multiplied the two, nine asks of a
			// minute each for one turn (fwxkogaia on X: 170 to 230s
			// before the 502). Once more, for a try that was not.
			return wait, again < 1
		}
		return wait, again < lastRetries
	case status == 429 || concurrentLimit(status, body):
		// a relay's 429 often says nothing of when (#503: "负载已饱和，请稍
		// 后再试"), and a concurrency limit (such as Kimi Code's 403
		// "You've reached your concurrent request limit") clears as soon as
		// an in-flight request finishes; a plan used up or no money left
		// won't clear in seconds, nor an account's token wall (walled);
		// billing advice beside a limit per minute is not money spent
		// (moneySaid, #7274)
		return wait, again < rateRetries && failure(status, body) == failRate && !moneySaid(body) && !walled(body)
	case regionRefused(status, wordsOf(body)):
		// refused at the edge the connection reached, which a new
		// connection a moment later may not be (#5182: answered 12s on);
		// the try goes out on a new one (regionFresh)
		return wait, again < lastRetries
	}
	return 0, false
}

// wallCodes are the error codes a vendor gives a 429 for an account's
// own token throughput used up, a bucket that refills slowly over minutes
// (plugins#512, cycocyco): SenseTime Raccoon's user_model_rate_limited,
// "您的模型请求频率超限，请稍后重试", with no Retry-After. It reads as a
// rate limit and rests as one, a minute and longer each time it comes
// back (rateRest), but no moment clears it: the same-one retries and a
// patience's rounds sent the whole request again eight times in 38s, each
// one drawing on the bucket it waited for. The next account is asked, or
// the agent has the error at once.
var wallCodes = map[string]bool{"user_model_rate_limited": true}

// zcodeRateWall is ZCode's account-wide 429, the same bucket as
// wallCodes' (#5406, erlinerd): rested and retried, the 429 came back, and
// two further accounts sat there while magpie kept asking (yetone on two
// Discord reports, v0.1.3216). It is matched by the ZCode plugin's own
// naming of the refusal, the vendor's three-part label `[1302][<its
// words>][<its request id>]`, its words whole — the shape the two log
// lines of #5406 show — never by the bare code: Zhipu's own API answers
// 1302 for a concurrency or minute limit ("并发数过高", "您的账户已达到速率限制"
// with no label), which a moment does clear, and a GLM key asked again
// in place stays so. The words and the id together are the label's own,
// not words anywhere in the body a prompt may quote.
var zcodeRateWall = lazyre.New(`\[1302\]\[您的账户已达到速率限制[^\]]*\]\[[0-9a-fA-F]{16,}\]`)

// walled says whether body is a refusal whose error.code is one of
// wallCodes: the code where the vendor puts it, not the words anywhere in
// the body (a prompt or a message quoting it).
func walled(body []byte) bool {
	var e struct {
		Error struct {
			Code json.RawMessage `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &e); err != nil {
		return false
	}
	var code string
	if json.Unmarshal(e.Error.Code, &code) == nil && wallCodes[code] {
		return true
	}
	return zcodeRateWall.Match(wordsOf(body))
}

// withRoom is, of the candidates left, those another member than c's may
// answer a request of about tokens that c's model found too long: not an
// account of c's model at c's provider, which holds it no better, nor one
// whose window it is known to be past.
func withRoom(left []candidate, c *candidate, tokens int) []candidate {
	var out []candidate
	for _, x := range left {
		if x.p.ID == c.p.ID && x.model == c.model {
			continue
		}
		if !holds(&x, tokens) {
			continue
		}
		out = append(out, x)
	}
	return out
}

// holds is whether c's model may hold a request of about tokens: its
// window isn't known, or the most it takes (roomIn) is larger.
func holds(c *candidate, tokens int) bool {
	w := roomIn(lazy.Value(provider.Served), c.p, c.model)
	return w <= 0 || tokens < w
}

// roomy leaves out, before any is asked, the candidates whose model is
// known to take less than the request (dgqyushen on Discord: OpenCode
// Zen's free DeepSeek V4.1 Flash, 200K, first in a group with a 1M
// subscription of it second). Asked, such a member only refuses it, a
// request spent against its limits, and a refusal that doesn't say why,
// for a request short of tooLongUnsaid's margin past the window, reached
// the agent as the vendor's error while the next member had room. The
// request's size is estimate's, which mostly counts low (four bytes a
// token), so a member is passed over only when the request is past its
// window by that count; one nearer may still be refused and falls over
// (withRoom). A model whose window isn't known is kept, a
// request that doesn't parse leaves every one, and so does one no
// candidate holds: the first is asked, and the agent told it overflowed,
// to compact.
//
// Those left out are handed back (small, their rows in smallW when the
// order has one each, with Window set to the window: the trace lists
// them as left out, so the Routing page keeps their rows and says why,
// #3749), kept for the last resort: when every candidate
// with room is out of its allowance, a fallback too small is asked all
// the same (Kai on Discord: both Claude accounts at their limit until
// the next day, the Claude provider's Fallback a Codex model of 272K
// under a longer conversation, left out without a word, and Claude Code
// handed the 429). Its overflow tells the agent to compact, after which
// the fallback holds it; the 429 told it only to wait for hours.
func roomy(cs []candidate, pl planned, from provider.Protocol, body []byte) (out []candidate, _ planned, small []candidate, smallW []Weighed) {
	if len(cs) < 2 {
		return cs, pl, nil, nil
	}
	served := lazy.Value(provider.Served) // the catalog, read once
	least, windows := 0, map[string]int{}
	key := func(c *candidate) string { return c.p.ID + "\x00" + c.model }
	for i := range cs {
		c := &cs[i]
		if _, ok := windows[key(c)]; ok {
			continue
		}
		w := roomIn(served, c.p, c.model)
		windows[key(c)] = w
		if w > 0 && (least == 0 || w < least) {
			least = w
		}
	}
	// one model has nothing to choose between, and a body shorter than
	// the least window can't estimate past it: neither is parsed
	if len(windows) < 2 || least == 0 || len(body)/4 < least {
		return cs, pl, nil, nil
	}
	f := parsedOf(from, body, false, true)
	if !f.ok {
		return cs, pl, nil, nil
	}
	tokens := f.tokens
	var order []Weighed
	parallel := len(pl.order) == len(cs)
	for i := range cs {
		if w := windows[key(&cs[i])]; w > 0 && tokens >= w {
			small = append(small, cs[i:i+1]...)
			if parallel {
				smallW = append(smallW, pl.order[i:i+1]...)
				smallW[len(smallW)-1].Window = w
			}
			continue
		}
		out = append(out, cs[i:i+1]...)
		if parallel {
			order = append(order, pl.order[i:i+1]...)
		}
	}
	if len(out) == 0 || len(out) == len(cs) {
		return cs, pl, nil, nil
	}
	if parallel {
		pl.order = order
	}
	return out, pl, small, smallW
}

// matesFirst puts first, of the candidates left, the other keys or
// accounts of the member c is of — its model, at its effort — that aren't
// resting: what one account's safety filter refused, another may answer
// (one verified for the vendor's trusted access), the same model before
// the group's next (#248). A conversation kept on the account that
// answered it last has that one alone first, and its member's other
// accounts where the member is in the group: after Sonnet, first in it,
// when Codex's gpt-6.1-sol refused.
func matesFirst(left []candidate, c *candidate) {
	mate := func(x *candidate) bool {
		if x.p.ID != c.p.ID || x.model != c.model || x.effort != c.effort || x.who() == c.who() {
			return false
		}
		_, resting := restOf(x.restKey())
		return !resting
	}
	var mates, others []candidate
	for _, x := range left {
		if mate(&x) {
			mates = append(mates, x)
		} else {
			others = append(others, x)
		}
	}
	copy(left, append(mates, others...))
}

// retellMost is the size, in tokens, of a refused conversation past which
// another Claude subscription account isn't told it again: each is a new
// Claude Code that writes the whole of it to that account's cache.
const retellMost = 100_000

// claudeAccount is whether c is a Claude subscription account, served
// through Claude Code (serveClaudeSubscription).
func (c *candidate) claudeAccount() bool {
	return c.p.Account != nil && c.p.Account.Agent == "claude"
}

// tooBigToRetell is whether a conversation is too big to be told again to
// another Claude subscription account after one refused it (retellMost),
// and its size in tokens as estimate counts it.
func tooBigToRetell(from provider.Protocol, body []byte) (int, bool) {
	req, err := parse(from, body)
	if err != nil {
		return 0, false
	}
	n := estimate(req)
	return n, n >= retellMost
}

// otherThanClaudeAccounts is left without its Claude subscription accounts.
func otherThanClaudeAccounts(left []candidate) []candidate {
	var kept []candidate
	for _, x := range left {
		if !x.claudeAccount() {
			kept = append(kept, x)
		}
	}
	return kept
}

// otherThanAnthropic is left without any candidate targeting Anthropic/Claude
// or the same provider that just returned a safeguards/AUP refusal: local
// Claude subscriptions, direct api.anthropic.com providers, and any provider
// (remote magpie, Devin, Kiro, relay) serving a Claude model (#10216).
func otherThanAnthropic(left []candidate, refused *candidate, wires map[string]string) []candidate {
	var kept []candidate
	for _, x := range left {
		if isAnthropicCandidate(&x, refused, wires) {
			continue
		}
		kept = append(kept, x)
	}
	return kept
}

func isAnthropicCandidate(x, refused *candidate, wires map[string]string) bool {
	if x.p.ID == refused.p.ID || x.claudeAccount() || x.p.VendorHost() == "api.anthropic.com" {
		return true
	}
	if anthropicModel.MatchString(x.model) {
		return true
	}
	if up := provider.UpstreamNameIn(wires, x.p.ID, x.model); up != "" && anthropicModel.MatchString(up) {
		return true
	}
	return false
}

// otherThanGemini is left without any candidate asking a Gemini model: Google
// refused what the request itself says or shows (googleInputRefused), and
// every Gemini model's Google refuses the same request the same, whichever
// account, plugin or relay carries it (#12080). A Claude or GPT model that
// the provider which refused also serves, as Antigravity does, is another
// vendor's and stays.
func otherThanGemini(left []candidate, wires map[string]string) []candidate {
	var kept []candidate
	for _, x := range left {
		if !isGeminiCandidate(&x, wires) {
			kept = append(kept, x)
		}
	}
	return kept
}

func isGeminiCandidate(x *candidate, wires map[string]string) bool {
	if up := provider.UpstreamNameIn(wires, x.p.ID, x.model); up != "" {
		return geminiAfterThinking(up)
	}
	return geminiAfterThinking(x.model)
}

// matesLast puts last, of the candidates left, the other keys or accounts
// of the member c is of: what turns one of them away is in the request, so
// it turns them all away the same, and the group is better spent on a
// member that answers (#666). Antigravity refuses Claude Code's and its
// Agent SDK's system prompt whichever account is asked.
func matesLast(left []candidate, c *candidate) {
	mate := func(x *candidate) bool {
		if x.p.ID != c.p.ID || x.model != c.model || x.effort != c.effort || x.who() == c.who() {
			return false
		}
		_, resting := restOf(x.restKey())
		return !resting
	}
	var mates, others []candidate
	for _, x := range left {
		if mate(&x) {
			mates = append(mates, x)
		} else {
			others = append(others, x)
		}
	}
	copy(left, append(others, mates...))
}

// holdWriter keeps an error reply back while another provider may still
// answer: headers and body wait until release, or are dropped for the next
// try. Anything else goes straight through — but for a stream, only once
// its first content comes: an error before that is a failure another may
// answer, as an error status is. So is a safety refusal with nothing said
// before it (#248), and a reply that isn't streamed is held whole to read
// for one.
type holdWriter struct {
	// keepAfter is how long its stream waits before its agent is kept
	// alive (heldAfter)
	keepAfter time.Duration
	w         http.ResponseWriter
	hold      bool
	header    http.Header
	status    int
	passing   bool
	held      bytes.Buffer

	stream     bool      // a stream held until its first content
	since      time.Time // when it began
	scanned    int       // how much of held has been read as events
	unended    int       // how much after it no event ends in (eventUnended)
	failure    int       // the status the stream's error stands for
	failMsg    string
	sharedPool bool // an OpenRouter upstream pool rejected this attempt
	noRetry    bool // the vendor declined another try for this request

	// the user's retry rules for p (retryRules), read once
	rules     retryRules
	rulesOnce sync.Once

	// turnedAway: the account is asked with the system prompt Antigravity
	// answers with a 429 whatever quota it has left — Claude Code's, its
	// Agent SDK's — so the account isn't at fault and doesn't rest (#666)
	turnedAway bool
	// turnedAwayHint says why, for that system prompt (antigravityHint)
	turnedAwayHint string

	// refused: the vendor's safety filter ended the reply before any of it
	// was said — Anthropic's stop_reason "refusal", OpenAI's content_filter
	// — which another account or model may answer (#248)
	refused bool
	// refusedAfter: the same filter ended a reply that had already begun,
	// which the scan of a held stream never sees, as the reply goes
	// through as it comes. A refusal isn't a failure of the account, so
	// nobody rests for it, whatever its timing (#248)
	refusedAfter bool
	// errored: the stream's own error went by in the reply (toldError)
	errored bool
	// calls: a tool call of some kind has gone by in the reply, so a
	// refusal after it is not handed over (handsOff): the call the agent
	// has would sit beside the next member's, broken or doubled
	calls bool
	// after is what came of the reply once it began, for a refusal in it
	// to be read event by event; the first afterLooked bytes of it are
	// known to end no event (eventUnended)
	after       []byte
	afterLooked int
	whole       bool // a reply that isn't streamed, held whole until release
	// wholeUnsure: held whole only as the agent has a stream's headers,
	// under a type that says neither JSON nor a stream: the reply's first
	// bytes say whether it streams after all (Write)
	wholeUnsure bool

	// buffered: the vendor said it holds the reply back for safety checks,
	// which may end in a refusal: held longer (holdBuffered)
	buffered bool
	// thinking: the reply has reasoned but said nothing yet, which a
	// refusal may still end: held longer (holdThinking)
	thinking bool
	// thinkingShown: the model's vendor never refuses after reasoning
	// (refusesAfterThinking), or the member has gone on from its thinking
	// to an answer enough times running (holdsThinking), so its reasoning
	// goes through as it comes
	thinkingShown bool
	// thoughtThrough: the try went through on its reasoning alone
	// (thinkingShown) while the request could still have asked again, so
	// an empty reply is asked again in place as often (emptyRetries)
	thoughtThrough bool

	ended bool // the stream's last event was written: the reply is whole
	// tail is the end of the last write, tail[:tailN], for a marker split
	// across two; none yet (0) is the stream's start, which starts a line
	tail  [holdTail]byte
	tailN int
	// ctx is the agent's request: a stream's last event written once it
	// has gone reached nobody, and doesn't make the reply whole (#751)
	ctx context.Context

	// alive is the request's, shared by its tries: a stream held for its
	// reasoning keeps the agent from its idle timeout with SSE comments
	// meanwhile (#751)
	alive *keptAlive
	// notes are the headers magpie says of the try (noteMember), set
	// under mu: all keepAlive sends of the try's before it has its status,
	// as until then the try is still writing header, with no lock
	notes http.Header

	first firstToken // when its first content and text came (#196)

	// stop ends the try's request to the vendor: a stream whose error
	// came before any content has failed, and one that kept its
	// connection open after it — a 429 said as an event — kept the agent
	// waiting with nothing sent, the next account never asked
	stop func()

	// streams: the agent asked for a stream, which watch keeps alive
	// while the vendor says nothing (#947)
	streams bool
	// heard is when the vendor last gave the try something to write, and
	// wrote when the agent was last written to; atLine says that was a
	// whole line, after which an SSE comment may go
	heard, wrote time.Time
	atLine       bool

	// mu keeps a try's writes apart from watch, which ends a try that is
	// slow to start and keeps a quiet one's agent alive from its own
	// goroutine
	mu sync.Mutex
	// firstWait is how long a try may take to its first content before
	// the next member is asked (Group.FirstToken), 0 for as long as it
	// takes; slow says it took longer, and was let go with nothing sent
	firstWait time.Duration
	slow      bool
	// sending is how long the try's bodies have been going up, up to now
	// (netTrace.sending), which firstWait doesn't count: the vendor can't
	// begin its answer before it has the question. firstBy is when the try
	// is let go all the same, the end of the group's walk; zero for never
	sending func() time.Duration
	firstBy time.Time
	// stuck says the vendor said nothing for translatedQuietLongest
	// while the agent was kept alive (keepQuiet), and the try was let go:
	// the agent is told so as an error, never left with silence
	stuck string
	// name is the provider's, for what stuck tells the agent
	name string
	// p is the try's provider, for a failure only its vendor's words
	// make one another member may answer (wbModelState, #8096)
	p provider.Provider
	// modelState says the vendor's own body, before magpie told it in
	// the agent's shape, was WorkBuddy's 400 11133 (wbModelState): the
	// told body no longer has the code (writeVendorErrorFrom)
	modelState bool
	// sessionRequired says the vendor's own 400 body, before magpie told it
	// in the agent's shape, was session_id_required (#10934)
	sessionRequired bool
	// xai is xAI's refusal of what was asked (xaiRefusal), read from its own
	// body before magpie told it in the agent's shape, which may keep no
	// code (writeVendorErrorFrom)
	xai xaiSaid
	// given says the held error is magpie's own answer for a conversation
	// xAI refused before (xaiHeldError), the agent's as it is
	given bool
	// echoFrom is the body errBody last read, echoCut it unechoed
	echoFrom, echoCut []byte
	// arrivalError keeps an upload timeout's original code and message for
	// retry classification before writeVendorErrorFrom adds context
	arrivalError []byte
	// budgeted says firstWait was cut to what was left of the walk's
	// total time (groupBudget), so its running out is the budget's end,
	// not this member being slow (#5113)
	budgeted bool

	// loop reads a streamed reply for a loop it won't leave (#1359), nil
	// when Settings' NoLoopGuard is on or the agent asked for no stream;
	// looped is what the agent was told once one was found, the reply
	// ended there
	loop   *loopGuard
	looped string
	// the user's conversation language, kept across a reasoning re-ask,
	// read only once a loop is found
	loopLang *convLang
	// reask, when the try's reply can be asked again in place
	// (streamTranslated), is told of a loop first, and says whether the
	// reply is asked again instead of ended: the guard then reads the
	// next try's afresh
	reask func(loopTrip) bool
	// reasked is how many times reask asked the reply again in place,
	// tries of the request its route doesn't list (#2436)
	reasked int
	// reloop: a reply passed through, whose reasoning loops before it
	// said anything, may be let go for the request to ask it again
	// (loopReasks, #2436); relooped says it was
	reloop, relooped bool
	// voided: cut at the limit its request named with nothing said, and
	// let go to be asked again with more room (letGoVoid)
	voided bool

	// wantWhole: a reply wanted only whole, a compaction's summary (#2274): its
	// stream is held to its end, never let through at its first content,
	// so an error or a cut anywhere in it is a failure the next candidate
	// answers, and its account rests for, as one before any content is.
	// Let through at its first content, Antigravity's "the reply ended
	// before it was complete" and its 429 halfway went to the summary
	// as the only answer, the next account never asked
	wantWhole bool
	// tooLong: a stream held past wholeMost. Nothing of it is kept, and it
	// has failed
	tooLong bool
	// review: held whole for the group's reviewer (review.go) only while
	// it is an answer: the first tool call lets it go as it comes, as a
	// reply not held whole would, and a Responses reply cut short goes
	// to the agent as it would have
	review bool
	// reviewCalls: held whole for the reviewer's stall check (review.go,
	// reviewStall) tool calls and all, the step read before it goes
	reviewCalls bool

	// upstreamKeys are the headers of the vendor's reply heardUpstream put
	// in header (#4145)
	upstreamKeys []string
	// there: what a Remote magpie's reply said of its own routing
	// (setThere), for the try's Try.Remote; under mu
	there RemoteRoute
	// tierStamp, on a try for another magpie, says on the reply's header
	// the tier the request went out at (stampTier), once it has a status
	tierStamp func(http.Header)

	// emptyFails: a routing group's member stands behind the try, and a
	// reply of it that ends having said nothing — reasoning at most, no
	// text and no call — fails it, for that member to answer instead
	// (emptyEnded, #6712, #7446); spoke says the held
	// reply has said something, read whole (wantWhole) past its first
	// content; compacted says that was Codex's history compacted
	// (eventCompacted), which an event of no output and no tokens after it
	// doesn't undo (emptyCompleted)
	emptyFails, spoke, compacted bool

	// canned reads the held reply's text for a filter's canned line
	// said as all of it (cannedRefusals, #10389)
	canned cannedRead

	// over, when another candidate stands behind the try, reads what
	// passes before its answer begins for a refusal to hand to the next
	// one in the same stream (refusalHandover); handedOver says it was
	over       *refusalHandover
	handedOver bool

	// kept is what to do once the reply is the agent's for good
	// (onceKept)
	kept []func()

	// last is what to do once the vendor can't be asked again (onceLast),
	// and asked that it was done: no try can follow the one under way
	last  []func()
	asked bool

	// retold is how the vendor's error the try wrote is told to the
	// agent (retell): the held bytes keep magpie's reading of it, which
	// the rest, the rate hold and the retired model are read from
	retold []retelling
}

// under is the writer beneath, for what is to be found there (namesUntold).
// It is no Unwrap: what is held here is not to be written past.
func (h *holdWriter) under() http.ResponseWriter { return h.w }

// onceKept has f called once the reply is the agent's for good: some of it
// has gone through, and none of it is still read for a refusal to hand to
// the next candidate. What the try was asked with isn't read again from
// there on. f runs at the next piece the try writes, by whoever writes it.
func (h *holdWriter) onceKept(f func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.kept = append(h.kept, f)
}

// onceLast has f called once nothing can ask a vendor again for this reply:
// it is the agent's for good (onceKept), and no second try's stream can
// follow what it has (lastAsked). What the request holds to be asked with
// has no reader from there on. f runs after onceKept's, as they do.
func (h *holdWriter) onceLast(f func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.last = append(h.last, f)
}

// tryOver is the try's end: what onceKept and onceLast were still to call goes
// uncalled, for a reply through in one write never got to either, and both
// hold the request's body, as the loop guard's language does. h is reached
// for longer than its try, through the context of the vendor's request
// (withReplySink): the runtime keeps a stopped timer, a deadline's under it
// included, until its time or a sweep (#12182).
func (h *holdWriter) tryOver() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.kept, h.last, h.loopLang = nil, nil, nil
}

// lastAsked is whether the try under way is the request's last: a Chat
// stream can be followed by another try's until it says a word (mayReloop,
// letGoVoid), any other can't once some of it went through.
func (h *holdWriter) lastAsked() bool {
	return h.alive == nil || h.alive.proto != provider.Chat || h.loop != nil && h.loop.spoke
}

// onLoop sets what is told of a loop before it ends the reply (reask),
// nil for nobody.
func (h *holdWriter) onLoop(f func(loopTrip) bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.reask = f
}

// errSlowStart is what a try's writes get once it was let go for taking
// longer than its group waits for a first token.
var errSlowStart = errors.New("let go: no first token in time")

// errLooped is what a try's writes get once its reply was ended for
// looping (cutLoop).
var errLooped = errors.New("ended: the reply was stuck in a loop")

func newHoldWriter(w http.ResponseWriter, hold bool) *holdWriter {
	return &holdWriter{w: w, hold: hold, header: http.Header{}, first: firstToken{start: time.Now()}, keepAfter: heldAfterSet()}
}

func (h *holdWriter) Header() http.Header { return h.header }

// note sets a header magpie says of the try, which keepAlive may send
// from watch's goroutine before the try has its status.
func (h *holdWriter) note(k, v string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.header.Set(k, v)
	if h.notes == nil {
		h.notes = http.Header{}
	}
	h.notes.Set(k, v)
}

// unnote takes back a header note set, for a value no longer known.
func (h *holdWriter) unnote(k string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.header.Del(k)
	h.notes.Del(k)
}

func (h *holdWriter) WriteHeader(code int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.writeHeader(code)
}

func (h *holdWriter) writeHeader(code int) {
	if h.status != 0 || h.slow {
		return
	}
	h.status = code
	if h.tierStamp != nil {
		h.tierStamp(h.header)
	}
	if h.hold && code >= 400 {
		return
	}
	if h.hold && strings.HasPrefix(h.header.Get("Content-Type"), "text/event-stream") {
		h.stream, h.since = true, time.Now()
		return
	}
	if h.hold && strings.HasPrefix(h.header.Get("Content-Type"), "application/json") {
		// read whole for a refusal once the try is over (settle)
		h.whole = true
		return
	}
	if h.hold && h.alive != nil && h.alive.sent {
		// any other reply, once the agent has a stream's headers: held
		// whole for release to send as that stream, unless it begins as
		// one
		h.whole, h.wholeUnsure = true, true
		return
	}
	h.pass()
}

func (h *holdWriter) pass() {
	if h.alive != nil && h.alive.sent {
		// the agent has the stream's headers already, from keepAlive
		h.passing = true
		return
	}
	dst := h.w.Header()
	for k, v := range h.header {
		if k != resetsHeader && k != refusedHeader && k != zdrHeader && k != shapeToldHeader && k != answeredThereHeader && k != keyLimitThereHeader && k != namedStatusHeader && k != askedTwiceHeader { // magpie's own notes, for restAfter and settle
			dst[k] = v
		}
	}
	h.w.WriteHeader(h.status)
	h.passing, h.wrote, h.atLine = true, time.Now(), true
}

func (h *holdWriter) Write(b []byte) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.slow {
		return 0, errSlowStart
	}
	if h.tooLong {
		return 0, errWholeTooLong
	}
	if h.looped != "" || h.relooped || h.voided || h.stuck != "" {
		return 0, errLooped
	}
	if h.handedOver {
		return 0, errHandedOver
	}
	if (h.kept != nil || h.last != nil) && h.passing && (h.over == nil || h.over.spoke) {
		for _, f := range h.kept {
			f()
		}
		h.kept = nil
		if h.last != nil && h.lastAsked() {
			for _, f := range h.last {
				f()
			}
			h.last, h.asked = nil, true
		}
	}
	if h.status == 0 {
		h.writeHeader(http.StatusOK)
	}
	// what goes by as it comes is mostly words, read once for all below
	var word streamWord
	if h.passing && len(h.retold) == 0 {
		word = streamWordOf(b)
	}
	if h.loop != nil && !h.whole && h.status < 400 {
		var t loopTrip
		var ok bool
		if word.b != nil {
			t, ok = h.loop.feedWord(word)
		} else {
			t, ok = h.loop.feed(b)
		}
		if ok {
			switch {
			case h.reask != nil && h.reask(t):
				h.reasked++
				h.loop = &loopGuard{}
			case h.reask == nil && h.mayReloop(t):
				return h.letGoLoop(b)
			default:
				return h.cutLoop(b, t)
			}
		}
	}
	if word.b != nil {
		h.seeWord(word)
		h.first.seeWord(word)
	} else {
		h.see(b)
		h.first.see(b)
	}
	h.heard = time.Now()
	if h.wholeUnsure {
		head := append(h.held.Bytes()[:h.held.Len():h.held.Len()], b...)
		if sse, sure := sseStart(head); sure {
			h.wholeUnsure = false
			if sse {
				// a stream under a type that doesn't say so: held as a
				// stream from here, its events read as they come, so an
				// error before anything is said still goes to the next
				// candidate. It went through at once before, and a 200
				// that only framed a reply and then failed reached the
				// agent (#1418)
				h.whole, h.stream, h.since = false, true, time.Now()
			}
		}
	}
	if h.overActive() {
		// nothing said yet: a refusal is handed to the next candidate
		h.passOver(b)
		if h.handedOver {
			return 0, errHandedOver
		}
		return len(b), nil
	}
	if word.b != nil {
		h.refusalAfterWord(word)
	} else if h.first.first != 0 || h.passing {
		h.refusalAfter(b)
	}
	if h.passing {
		h.sent(b)
		var n int
		var err error
		if ww, ok := h.w.(wordWriter); ok && word.b != nil {
			n, err = ww.writeWord(word)
		} else {
			n, err = h.w.Write(retell(h.retold, b))
		}
		if err != nil {
			return n, err
		}
		return len(b), nil
	}
	if h.stream && int64(h.held.Len()+len(b)) > wholeMost {
		// a stream that never stops, held for its end or for its first
		// words: given up on where a reply held whole is, and what was
		// held let go
		h.tooLong, h.held, h.scanned, h.unended = true, bytes.Buffer{}, 0, 0
		if h.failure == 0 {
			h.failure, h.failMsg = http.StatusBadGateway, errWholeTooLong.Error()
		}
		return 0, errWholeTooLong
	}
	n, err := h.held.Write(b)
	if h.stream && h.failure == 0 {
		h.scan()
	}
	if h.handedOver {
		return 0, errHandedOver
	}
	return n, err
}

// cutLoop ends a reply found stuck in a loop (loopGuard): what came of it
// goes to the agent as it would have, the held part of it too, and then
// the stream's error in the agent's protocol, which Codex asks again on
// and other agents show; the vendor's request is let go, and the try's
// writes after it fail. The stream is no longer held for another to
// answer: its loop was said as it came, unless the model's reasoning is
// held for a refusal, and then it goes now.
func (h *holdWriter) cutLoop(b []byte, t loopTrip) (int, error) {
	msg := t.message(h.loopLang.get())
	if h.passing {
		h.sent(b)
		h.w.Write(b)
	} else {
		h.held.Write(b)
		h.flow()
	}
	proto := provider.Chat
	if h.alive != nil {
		proto = h.alive.proto
	}
	// what is appended begins after a blank line, as in passthrough: the
	// reply's last write may have stopped mid-line, and an event joined
	// onto it is one the client can't parse (TestLoopCutMidLine)
	if h.atLine {
		io.WriteString(h.w, "\n")
	} else {
		io.WriteString(h.w, "\n\n")
	}
	// no model: the reply went ahead under its own id and model, and an
	// error that starts a message of its own after it is #3792
	streamError(h.w, proto, "", http.StatusBadGateway, msg)
	h.looped, h.ended = msg, true
	h.flush()
	if h.stop != nil {
		h.stop()
	}
	return 0, errLooped
}

// mayReloop says whether a reply passed through, found stuck in a loop
// (t), is let go for the request to ask it again (letGoLoop) rather than
// ended: its reasoning looped before it said a text or a call, the
// request has an ask left (reloop), and the next try's stream can follow
// what the agent has. Nothing of it sent, any can; sent, only a Chat
// stream, whose chunks are deltas the agent adds up: a second stream's
// follow the first's as they would its own. An Anthropic or Responses
// stream begun can't be followed by another's message_start or
// response.created, so it ends with the loop's error, as before.
func (h *holdWriter) mayReloop(t loopTrip) bool {
	if !h.reloop || !t.reasoning || h.loop.spoke || h.alive == nil || h.ctx != nil && h.ctx.Err() != nil {
		return false
	}
	return !h.passing || h.alive.proto == provider.Chat
}

// letGoLoop lets a reply go whose reasoning looped before it said a word
// (mayReloop), for the request to ask it again: the vendor's request is
// let go, and the try's writes after it fail. Held, none of it reaches
// the agent; passing, its events go up to the end of the one the loop was
// found in, for the next try's stream to begin on a whole event.
func (h *holdWriter) letGoLoop(b []byte) (int, error) {
	if h.passing {
		b = b[:max(len(b)-len(h.loop.pending), 0)]
		h.sent(b)
		h.w.Write(b)
		h.flush()
		// the next try's stream follows this one: its 200 and headers
		// are not sent again
		h.alive.sent = true
	} else {
		h.held.Reset()
		h.echoFrom = nil
	}
	h.relooped = true
	if h.stop != nil {
		h.stop()
	}
	return 0, errLooped
}

// sseStart reports whether a body that begins with head is server-sent
// events, by the field its first line begins with, and whether head is
// enough to tell.
func sseStart(head []byte) (sse, sure bool) {
	head = bytes.TrimLeft(head, " \t\r\n")
	if len(head) == 0 {
		return false, false
	}
	for _, field := range []string{"data:", "event:", "id:", "retry:", ":"} {
		if bytes.HasPrefix(head, []byte(field)) {
			return true, true
		}
		if len(head) < len(field) && strings.HasPrefix(field, string(head)) {
			return false, false
		}
	}
	return false, true
}

// streamEnds are how each protocol's stream says it is over, in every
// spelling a relay sends: SSE makes the space after "data:" and "event:"
// optional, and JSON the one after a colon (data:[DONE] from a relay was
// logged 499 when the agent hung up on it, #1978). A JSON marker can only
// appear outside a quoted string, as text that says so is escaped; an SSE
// one starts a line, which text inside the JSON can't.
var streamEnds = [][]byte{
	[]byte(`"type":"response.completed"`), []byte(`"type": "response.completed"`), // Responses
	[]byte(`"type":"response.incomplete"`), []byte(`"type": "response.incomplete"`),
	[]byte(`"type":"message_stop"`), []byte(`"type": "message_stop"`), // Anthropic
	[]byte("\nevent: message_stop"), []byte("\nevent:message_stop"),
	[]byte("\ndata: [DONE]"), []byte("\ndata:[DONE]"), // Chat Completions
}

// holdTail is how much of a stream's last write see reads the next after:
// longer than any of streamEnds.
const holdTail = 32

// see notes a stream's last event going by. An agent may hang up as soon as
// it has that — Codex does — and a reply it had whole is not canceled.
func (h *holdWriter) see(b []byte) {
	if h.ended || h.ctx != nil && h.ctx.Err() != nil {
		return
	}
	// tail and write are read joined; an event's write fits on the stack
	var stack [1024]byte
	buf := stack[:0]
	if h.tailN == 0 {
		buf = append(buf, '\n') // the stream starts a line
	}
	buf = append(buf, h.tail[:h.tailN]...)
	if len(buf)+len(b) <= len(stack) {
		buf = append(buf, b...)
		if streamEnded(buf) {
			h.ended = true
			return
		}
		h.tailN = copy(h.tail[:], buf[len(buf)-min(len(buf), holdTail):])
		return
	}
	// a longer write is read where it is, and joined to the tail only as
	// far as an end begun in the tail reaches: it was copied whole with
	// the tail into a buffer of its size
	if streamEnded(append(buf, b[:holdTail]...)) || streamEnded(b) {
		h.ended = true
		return
	}
	h.tailN = copy(h.tail[:], b[len(b)-holdTail:])
}

// streamEnded is whether b holds one of streamEnds. Each of them starts
// at a quote or a line's start, so b is read once from each quote and
// from each newline, not searched ten times: "type" is in every event,
// and each search for a quoted marker stopped at every quote (~5% of a
// Chat stream's CPU, BenchmarkScratchLongStream).
func streamEnded(b []byte) bool {
	for i := 0; ; i++ {
		j := bytes.IndexByte(b[i:], '"')
		if j < 0 {
			break
		}
		i += j
		v, ok := bytes.CutPrefix(b[i:], []byte(`"type":`))
		if !ok {
			continue
		}
		v, _ = bytes.CutPrefix(v, []byte(" "))
		if bytes.HasPrefix(v, []byte(`"response.completed"`)) || bytes.HasPrefix(v, []byte(`"response.incomplete"`)) ||
			bytes.HasPrefix(v, []byte(`"message_stop"`)) {
			return true
		}
	}
	for i := 0; ; i++ {
		j := bytes.IndexByte(b[i:], '\n')
		if j < 0 {
			return false
		}
		i += j
		if v, ok := bytes.CutPrefix(b[i:], []byte("\nevent:")); ok {
			v, _ = bytes.CutPrefix(v, []byte(" "))
			if bytes.HasPrefix(v, []byte("message_stop")) {
				return true
			}
		} else if v, ok := bytes.CutPrefix(b[i:], []byte("\ndata:")); ok {
			v, _ = bytes.CutPrefix(v, []byte(" "))
			if bytes.HasPrefix(v, []byte("[DONE]")) {
				return true
			}
		}
	}
}

// holdLongest is the longest a stream is held waiting for its first
// content, and holdMost the most of it.
const (
	holdLongest = 15 * time.Second
	holdMost    = 1 << 20
)

// holdBuffered is how long a stream is held once the ChatGPT backend has
// said it holds the reply back for extra safety checks (response.metadata,
// safety_buffering): gpt-6.x at xhigh said nothing for 35s and then failed
// with bio_policy, which went to Codex as its "This content can't be
// shown" once 15s had let the stream through (#248). Codex waits 300s for
// a stream's next event.
const holdBuffered = 4 * time.Minute

// holdThinking is how long a stream is held while all it has is reasoning,
// shown to nobody yet: Claude refused Claude Code after 10–25s of thinking,
// which had let the stream through, so Claude Code got the refusal ("…'s
// safeguards stopped the response above") and the next account was never
// asked (#248). A reply that goes on to say something is let through, its
// reasoning with it, as soon as it does.
const holdThinking = 4 * time.Minute

// holdLead is how long a stream with nothing but the frames that come
// before a reply is held, when its agent is kept alive meanwhile
// (keptQuiet): as long as one that only reasons, under the 300s Codex
// waits for its next event. With nothing to keep the agent alive (a
// Gemini stream), it is let through at holdLongest as before.
const holdLead = holdThinking

// keptQuiet says whether the agent of a held stream is kept alive with
// SSE comments while it is held (keepQuiet, keepAlive): it asked for a
// stream, in a protocol that takes a comment.
func (h *holdWriter) keptQuiet() bool {
	return h.streams && h.alive != nil && h.alive.proto != provider.Gemini
}

// refusesAfterThinking tells whether a model's vendor may end a reply that
// has only reasoned with its safety filter's refusal: Claude's stop_reason
// refusal, OpenAI's content_filter or bio_policy, Gemini's SAFETY (#248),
// and DeepSeek's content_filter: deepseek-v4.1-flash on WorkBuddy reasoned
// for 5s and then ended content_filter with nothing said (the plugin takes
// out the filter's canned line), and with its reasoning let through the
// group's next member was never asked and DeepSeek Harness failed "The
// model refused to complete the request" (itspig, plugins #540).
// Anybody else's reasoning — GLM's, Kimi's… — is shown as it comes: held,
// GLM on a ZCode account through a group showed Claude Code its thinking
// only once the text began, all at once (悠悠哥 on Discord).
func refusesAfterThinking(model string) bool {
	if modelFamily(model) != "" {
		return true
	}
	return geminiAfterThinking(model) || deepseekAfterThinking(model)
}

// geminiAfterThinking tells whether the model is Gemini's. Like DeepSeek
// (#4512), a native Gemini /v1beta stream cannot hand over a refusal after
// its thinking in the same stream (handsOver), so once a Gemini member has
// gone on from its thinking to an answer thoughtCleanMost times running, its
// reasoning streams through as it comes (#9579).
func geminiAfterThinking(model string) bool {
	m := strings.ToLower(model)
	if i := strings.LastIndex(m, "/"); i >= 0 {
		m = m[i+1:]
	}
	return strings.HasPrefix(m, "gemini")
}

// deepseekAfterThinking tells whether the model is DeepSeek's, a vendor
// whose reasoning the refusal hold lets go once the member has gone on from
// its thinking to an answer enough times running (holdsThinking) whether or
// not a refusal after it can be handed over (#4512).
func deepseekAfterThinking(model string) bool {
	m := strings.ToLower(model)
	if i := strings.LastIndex(m, "/"); i >= 0 {
		m = m[i+1:]
	}
	return strings.HasPrefix(m, "deepseek")
}

// thoughtCleanMost is how many thinking replies in a row that went on to
// an answer trust a member with its reasoning as it comes
// (holdsThinking): DeepSeek's filter refuses after thinking hardly ever (#4512:
// one content_filter in 33,245 group requests over 7 days), and held,
// every one of those requests kept the agent waiting its whole thinking
// out. A refusal of its own takes the trust back (thoughtRefused).
const thoughtCleanMost = 3

// holdsThinking tells whether the try's reasoning is held back for a
// refusal after it while another candidate could answer. DeepSeek's and
// Gemini's (#9579) are held until the member's thinking has gone on to an
// answer thoughtCleanMost times running; past that they go through as they
// come, GLM's way. Claude's and GPT's are trusted the same way only where a
// refusal after them is handed to the next candidate in the same stream
// (handsOver, refusalHandover), and are held whatever the member answered
// lately where it isn't (#248): told to the agent, such a refusal would
// end the turn with nothing said (#4166).
func (s *Server) holdsThinking(c *candidate, handsOver bool) bool {
	if !refusesAfterThinking(c.model) {
		return false
	}
	if !deepseekAfterThinking(c.model) && !geminiAfterThinking(c.model) && !handsOver {
		return true
	}
	s.thoughtMu.Lock()
	defer s.thoughtMu.Unlock()
	return s.thoughtClean[c.p.ID+"/"+c.model] < thoughtCleanMost
}

// thoughtAnswered counts a thinking reply that went on to an answer, for
// holdsThinking's trust to run out on.
func (s *Server) thoughtAnswered(c *candidate) {
	if !refusesAfterThinking(c.model) {
		return
	}
	s.thoughtMu.Lock()
	defer s.thoughtMu.Unlock()
	if s.thoughtClean == nil {
		s.thoughtClean = make(map[string]int)
	}
	s.thoughtClean[c.p.ID+"/"+c.model]++
}

// thoughtRefused takes the trust back: the member's filter refused a
// reply after (or beside) its thinking (plugins #540), so its reasoning
// is held again for the next requests, until it has answered
// thoughtCleanMost times running.
func (s *Server) thoughtRefused(c *candidate) {
	if !refusesAfterThinking(c.model) {
		return
	}
	s.thoughtMu.Lock()
	defer s.thoughtMu.Unlock()
	if s.thoughtClean == nil {
		s.thoughtClean = make(map[string]int)
	}
	s.thoughtClean[c.p.ID+"/"+c.model] = 0
}

// scan reads the held stream's events so far: an error before any content
// fails it; content, or waiting too long for it, lets it through.
func (h *holdWriter) scan() {
	for {
		rest := h.held.Bytes()[h.scanned:]
		end := eventEndFrom(rest, h.unended)
		if end < 0 {
			h.unended = eventUnended(rest)
			break
		}
		h.scanned, h.unended = h.scanned+end, 0
		if h.review && !h.reviewCalls && callBegins(rest[:end]) {
			// a tool call, which streamEvent can take for the reply's
			// lead: no answer to review, and the rest goes as it comes
			h.review, h.wantWhole = false, false
			h.spoke = true
			h.flow()
			return
		}
		kind, status, msg := streamEvent(rest[:end])
		switch kind {
		case eventLead:
			continue
		case eventBlank, eventCompacted:
			h.spoke = true
			h.compacted = h.compacted || kind == eventCompacted
			continue
		case eventBuffering:
			h.buffered = true
			continue
		case eventThinking:
			if h.thinkingShown && !h.wantWhole {
				h.thoughtThrough = h.hold
				h.flow()
				return
			}
			h.thinking = true
			continue
		case eventError, eventRefusalError:
			if h.compacted && msg == emptyCompleted {
				break // it completed with the compacted history in it
			}
			h.failure, h.failMsg = status, msg
			h.refused = kind == eventRefusalError
			if h.stop != nil {
				h.stop()
			}
			return
		case eventRefusal:
			// A refusal's stop marker can still have usage and the
			// protocol's terminator after it; an error above cannot.
			h.failure, h.failMsg, h.refused = status, msg, true
			return
		case eventEmptyEnd:
			if h.emptyFails && !h.spoke {
				// nothing said, reasoning at most (#7446), and the reply
				// over: its usage and terminator may follow, which nobody
				// gets
				h.failure, h.failMsg = http.StatusBadGateway, emptyEnded
				if h.stop != nil {
					h.stop()
				}
				return
			}
		}
		if !h.wantWhole {
			// a word-list filter's canned line, said as the whole reply
			// (cannedRefusals, #10389): held while the text so far
			// begins one, and refused when the reply ends on it, as the
			// filter's own finish code is — for an agent on any protocol,
			// where #5075's handover after the line went out reaches
			// only one reading Chat chunks
			switch h.canned.read(rest[:end]) {
			case cannedSoFar:
				h.spoke = true
				continue
			case cannedWhole:
				h.failure, h.failMsg, h.refused = refusedStatus, cannedNote(h.canned.said()), true
				if h.stop != nil {
					h.stop()
				}
				return
			}
		}
		h.spoke = true
		if h.wantWhole {
			if why, ok := endedIncomplete(rest[:end]); ok && !h.review {
				h.failure, h.failMsg = http.StatusBadGateway, why
				return
			}
			continue // content, held with the rest (whole)
		}
		h.flow()
		return
	}
	if h.wantWhole {
		return
	}
	if h.alive.tooQuiet(0) {
		// Codex has gone as long as it waits for an event: what is held
		// goes now, or it hangs up (agentQuietMost)
		h.flow()
		return
	}
	longest := holdLongest
	if h.buffered {
		longest = holdBuffered
	}
	if h.thinking {
		longest = max(longest, holdThinking)
	}
	if h.keptQuiet() {
		// a stream of nothing but its frames — response.created, pings,
		// an empty message begun — while its agent is kept alive with
		// comments: let through at 15s, the 200 the agent then had made
		// the vendor's server_is_overloaded 21s later the agent's error,
		// with the group's next member never asked (#1418)
		longest = max(longest, holdLead)
	}
	// a group that asks the next member when one is slow to start holds
	// the stream until then, for nothing of it to have reached the agent
	waiting := h.firstWait > 0 && h.first.first == 0
	if waiting {
		longest = max(longest, h.firstWait+time.Second)
	}
	if h.held.Len() > holdMost || time.Since(h.since) > longest {
		h.flow()
		return
	}
	if (h.thinking || h.buffered || waiting || h.keptQuiet()) && (time.Since(h.since) >= h.heldAfter() || h.alive != nil && h.alive.sent) {
		h.keepAlive()
	}
}

// keepHeldAfter is how long a held stream waits before its agent is first
// kept alive (keepAlive): the stream's 200, then a comment every
// keepHeldEvery. A refusal after it still goes to another account, whose
// stream follows the comments in the same response. It was holdLongest,
// 15s, and a proxy between the agent and magpie that hangs up on a
// request with nothing back for about 10s ended every turn whose vendor
// took longer to its first event: Codex on Windows sends its requests for
// 127.0.0.1 through the system proxy a Clash-style app sets, "127.*" in
// its bypass list notwithstanding (codexProxyFor), and they ended 499
// (mrten_95615 on Discord). A failure before it is still a status, its
// Retry-After with it.
var keepHeldAfter = 3 * time.Second

// heldNever is the user's KeepHeldAfter of -1: never sent early.
const heldNever = 100 * 365 * 24 * time.Hour

// heldAfterSet is keepHeldAfter, or the user's KeepHeldAfter in seconds
// (#1421, LoneFireBlossom: an agent that reads a status, not a stream's
// error, to fail over or retry itself), read once a try.
func heldAfterSet() time.Duration {
	n := settings.Ref().KeepHeldAfter
	switch {
	case n == nil || *n == 0:
		return keepHeldAfter
	case *n < 0:
		return heldNever
	}
	return time.Duration(min(*n, 3600)) * time.Second
}

// heldAfter is how long h's stream waits before its agent is kept alive:
// heldAfterSet as h was made.
func (h *holdWriter) heldAfter() time.Duration {
	if h.keepAfter > 0 {
		return h.keepAfter
	}
	return keepHeldAfter
}

// keepHeldEvery is the longest a held stream's agent goes without a
// comment once it has its 200, under keepaliveEvery: the same proxy waits
// for bytes, not for events.
var keepHeldEvery = 5 * time.Second

// keptAlive is what a request's held streams have sent its agent ahead of
// a reply: the stream's headers and SSE comments, nothing of the reply.
type keptAlive struct {
	retryingThere bool   // in a patience pause for another magpie (#12065)
	pauseRoute    string // the route is known even when the final member isn't
	proto         provider.Protocol
	// model is the one the agent asked for, which an error sent in the
	// stream names (streamError, #3728)
	model string
	sent  bool      // the stream's 200 and headers went out
	at    time.Time // the last comment
	// told is when the agent was last sent anything of a reply, else when
	// it asked; streams, whether it asked for a stream
	told    time.Time
	streams bool
	// codex, whether Codex sent the request (fromCodex)
	codex bool
	// whole, a reply wanted only whole (wantsWhole): a compaction's summary
	// ask, written into codexCompact's recorder, which Codex never reads.
	// It is never sent a 200 or a comment: once one went, a refusal after
	// it came as the stream's error, not its status, and a summary over
	// the vendor's byte cap whose fitting tries took past keepHeldAfter (a
	// 40 MB upload asked four times) failed 502 instead of being made
	// without a model (#4862)
	whole bool
	// clientEnd is when the client said it stops waiting (clientEnd),
	// zero when it said nothing
	clientEnd time.Time
	// Only opted-in Claude cache reporting can defer initial keepalives.
	// Selection releases it before process startup; expiry keeps the stream alive.
	cacheReportUntil time.Time
}

// agentQuietMost is the longest a streaming Responses agent goes with no
// event while its tries are held, one after another, and the pauses
// between them. Codex counts only events toward its stream idle timeout,
// 300s by default, not the SSE comments keepAlive sends: codex-cli 0.162
// on a server sending nothing but ": keepalive" every 2s, with
// stream_idle_timeout_ms 6000, failed "stream disconnected before
// completion: idle timeout waiting for SSE" and reconnected (fadenoob on
// Discord). Each try was held for up to holdThinking or holdLead by
// itself, so a second held try, or a group's pause (#1418), went past it.
var agentQuietMost = 4 * time.Minute

// compactsInStream says a refusal of a request too large to be taken —
// past the vendor's byte cap (413) or the model's window (tooLong) — goes
// to the agent in its stream though none was sent yet: Codex compacts on
// response.failed context_length_exceeded alone. Told by status, it takes
// a 413 for an unexpected status and a 400 context_length_exceeded for an
// invalid request, and either ends the turn with nothing compacted, a
// compaction refused the same way failing outright (codex-rs codex-api
// api_bridge.rs). Another client keeps the status, and so does magpie's
// own summary ask (whole), whose 413 codexCompact reads as its cue to ask
// the conversation as text and then compact without a model.
func (a *keptAlive) compactsInStream(status int, msg string) bool {
	return a.codex && !a.whole && a.streams && a.proto == provider.Responses && (status == http.StatusRequestEntityTooLarge || tooLong(status, msg))
}

// tooQuiet says whether a Responses agent that has had no event of its
// reply would go agentQuietMost without one after d more.
func (a *keptAlive) tooQuiet(d time.Duration) bool {
	return a != nil && a.streams && a.proto == provider.Responses && !a.told.IsZero() && time.Since(a.told)+d >= agentQuietMost
}

// clientRoom is how long a client that said how long it waits is left,
// after a pause, for the try the pause is for to answer and the reply or
// its error to reach it.
const clientRoom = 10 * time.Second

// clientEnd is when a request's client stops waiting, from the seconds
// it named in provider.WaitHeader (a model test asking a remote magpie),
// counted from start; zero when it named none, or nothing readable.
func clientEnd(h http.Header, start time.Time) time.Time {
	n, err := strconv.Atoi(strings.TrimSpace(h.Get(provider.WaitHeader)))
	if err != nil || n <= 0 {
		return time.Time{}
	}
	return start.Add(time.Duration(min(n, 3600)) * time.Second)
}

// outlives says whether a pause of d, with clientRoom after it, would end
// past the time the client said it waits: its pause isn't taken, and the
// client has the error while it still waits for one (plugins#827: a
// remote magpie's model test waited 20s while the server kept its 502
// through the provider's patience, 45s and more, and the test said only
// that no answer came).
func (a *keptAlive) outlives(d time.Duration) bool {
	return a != nil && !a.clientEnd.IsZero() && time.Now().Add(d+clientRoom).After(a.clientEnd)
}

// keepAlive tells the agent of a stream held past keepHeldAfter for its
// reasoning that it goes on, every keepHeldEvery: held for up to
// holdThinking (4 minutes), the agent heard nothing at all, and Alma's
// idle timeout for a reasoning model, 240s, ended the turn first (#751). A
// comment is no event in any protocol, so another account may still answer
// after it, its stream going on in the same response (pass).
func (h *holdWriter) keepAlive() {
	a := h.alive
	// a Gemini stream has none, as geminiEncoder.keepalive: agy fails on
	// the comment ("invalid stream chunk: : keepalive", #934)
	if a == nil || a.whole || a.proto == provider.Gemini || time.Since(a.at) < min(keepaliveEvery, keepHeldEvery) {
		return
	}
	if !a.sent {
		if !a.cacheReportUntil.IsZero() {
			if time.Now().Before(a.cacheReportUntil) {
				return
			}
			a.cacheReportUntil = time.Time{}
			h.header.Del("X-Magpie-Cache-Marks-Dropped")
			h.notes.Del("X-Magpie-Cache-Marks-Dropped")
			log.Printf("claude: cache-mark report timed out before run selection; streaming without the dropped-mark header")
		}
		// the try's header is whole once it has its status (WriteHeader,
		// under mu); before, the vendor's are still being copied into it
		// from the try's goroutine, and only magpie's notes are read
		src := h.header
		if h.status == 0 {
			src = h.notes
		}
		dst := h.w.Header()
		for k, v := range src {
			if k != resetsHeader && k != refusedHeader && k != zdrHeader && k != shapeToldHeader && k != answeredThereHeader && k != keyLimitThereHeader && k != namedStatusHeader && k != askedTwiceHeader && k != "Content-Length" {
				dst[k] = slices.Clone(v)
			}
		}
		dst.Set("Content-Type", "text/event-stream; charset=utf-8")
		h.w.WriteHeader(http.StatusOK)
		a.sent = true
	}
	// no blank line after it, as sseWriter.comment
	_, _ = io.WriteString(h.w, ": keepalive\n")
	a.at = time.Now()
	h.wrote, h.atLine = a.at, true
	if f, ok := h.w.(http.Flusher); ok {
		f.Flush()
	}
}

// sent notes b going to the agent.
func (h *holdWriter) sent(b []byte) {
	if len(b) > 0 {
		h.wrote, h.atLine = time.Now(), b[len(b)-1] == '\n'
		if h.alive != nil {
			h.alive.told = h.wrote
		}
	}
}

// refusalAfter reads the events of a reply that has begun, for the safety
// filter's refusal in one of them. The reply goes through as it comes, so
// the scan that reads a stream held for its first content never sees an
// event that comes after it, and the filter refusing a turn it had begun
// is no failure of the account, as one it refuses before any of it is said
// is not (#248). A refusal that is the vendor's own finish code — Chat
// Completions' content_filter, Anthropic's stop_reason refusal — on a
// client reading Chat chunks hands the try over (#5075, handOffAfter):
// the line the vendor put out first stays, as the reasoning of a
// handed-over try does. What is read is kept only as far as the event it
// is in is whole, as a write may end in the middle of one.
func (h *holdWriter) refusalAfter(b []byte) {
	// Every write is read, not only one that looks like a refusal: an
	// event's name may come in one write and its data in the next (#2400).
	// Only an unfinished event's bytes are kept.
	if !h.calls {
		h.calls = mayCall(b)
	}
	buf, own, from := b, len(h.after) > 0, 0
	if own {
		h.after = append(h.after, b...)
		buf, from = h.after, h.afterLooked
	}
	at := len(buf) - len(b) // where this write's bytes begin in buf
	gone := 0               // how much of buf whole events have taken
	for {
		end := eventEndFrom(buf[gone:], from)
		from = 0
		if end < 0 {
			break
		}
		ev := buf[gone : gone+end]
		gone += end
		if mayRefuse(ev) {
			if kind, status, msg := streamEvent(ev); kind == eventRefusal || kind == eventRefusalError {
				h.refusedAfter = true
				// an error event mid-reply is a stream's accident, kept as
				// it came (#733); the finish code is the vendor's word that
				// the turn it had begun was never answered (#5075)
				if kind == eventRefusal && h.handsOff() {
					// what of this write went by before the code — the
					// reply's last words — goes out with the rest; the
					// code, and what came with it, does not
					if start := gone - len(ev); start > at {
						pre := buf[at:start]
						h.sent(pre)
						h.w.Write(pre)
					}
					h.handOffAfter(status, msg)
					return
				}
				if kind == eventRefusalError {
					h.toldError()
				}
			} else if kind == eventError {
				h.toldError()
			}
		}
	}
	buf = buf[gone:]
	h.afterLooked = eventUnended(buf)
	switch {
	case len(buf) == 0 || len(buf) > holdMost:
		h.after = nil
	case own:
		h.after = buf // the rest of its own bytes
	default:
		h.after = append([]byte(nil), buf...)
	}
}

// toldError notes the stream's own error going by. It ends the reply as
// its last event does (see): an agent hangs up on reading one — pi-ai, so
// DeepSeek Harness and OpenClaw, throws there — and the call was booked as
// the agent's cancel, the vendor's error nowhere (cxzlw on Discord:
// OpenRouter's DeepSeek, its rows all 499). An agent gone before it was
// told nothing, nor is one whose try is still held: that one is told once
// the stream is let through (flow), and never when the try fails.
func (h *holdWriter) toldError() {
	h.errored = true
	if h.passing && (h.ctx == nil || h.ctx.Err() == nil) {
		h.ended = true
	}
}

// mayCall says whether a write of the reply carries a tool call of some
// kind: Chat's delta.tool_calls or its legacy function_call, Anthropic's
// tool_use, Responses' function_call. A word of it in plain text counts
// too — the cost of missing one, a call the agent would run beside the
// next member's, is the greater.
func mayCall(b []byte) bool {
	return bodyHas(b, `"tool_calls"`) ||
		bodyHas(b, `"tool_use"`) ||
		bodyHas(b, `"function_call"`)
}

// mayRefuse is whether an event may be the safety filter's refusal, by the
// words its shapes carry, before it is read as JSON at all: every event of
// a reply that has begun goes through this.
func mayRefuse(ev []byte) bool {
	for _, w := range refusalSays {
		if bodyHasBytes(ev, w) {
			return true
		}
	}
	return false
}

// refusalSays are the words the events a vendor's filter refuses a reply
// with carry: an error's code, or its event's name (event: error, with
// only a message for data), a stop reason's, a finish reason's, a Gemini
// block reason's.
var refusalSays = [][]byte{
	[]byte(`error`), []byte(`failed`), []byte(`refusal`), []byte(`filter`),
	[]byte(`incomplete`), []byte(`finishReason`), []byte(`blockReason`),
	[]byte(`"sensitive"`), // Zhipu's finish_reason
}

// flow lets a held stream through, and what follows it.
func (h *holdWriter) flow() {
	if h.handedOver {
		return
	}
	h.pass()
	if h.overActive() {
		held := bytes.Clone(h.held.Bytes())
		h.held.Reset()
		h.echoFrom = nil
		h.passOver(held)
		return
	}
	if h.errored {
		h.toldError() // the error came in the write its first content did
	}
	h.sent(h.held.Bytes())
	h.w.Write(h.held.Bytes())
	h.held.Reset()
	h.echoFrom = nil
	h.flush()
}

func (h *holdWriter) Flush() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.flush()
}

func (h *holdWriter) flush() {
	if f, ok := h.w.(http.Flusher); ok && h.passing {
		f.Flush()
	}
}

// code is the status a try failed with: the reply's, or its stream's
// error's.
func (h *holdWriter) code() int {
	if h.failure != 0 {
		return h.failure
	}
	return h.status
}

// errBody is what the vendor said of the failure, as the classifiers read
// it: without the request a relay echoes in it (provider.Unechoed), worked out once
// for each body held, and only for a failed reply, so a passing one is
// never scanned.
func (h *holdWriter) errBody() []byte {
	raw := h.errRaw()
	if h.code() < 400 || len(raw) == 0 {
		return raw
	}
	if len(h.echoFrom) == len(raw) && &h.echoFrom[0] == &raw[0] {
		return h.echoCut
	}
	h.echoFrom, h.echoCut = raw, provider.Unechoed(raw)
	return h.echoCut
}

// errRaw is what the vendor said of the failure, whole: what the call's
// record keeps and the agent is shown.
func (h *holdWriter) errRaw() []byte {
	if h.failure != 0 {
		return []byte(h.failMsg)
	}
	if len(h.arrivalError) > 0 {
		return h.arrivalError
	}
	return h.held.Bytes()
}

// settle reads a reply held, once the try is over, for a refusal with
// nothing said: a reply held whole, or an error status that is one.
func (h *holdWriter) settle() {
	if h.given {
		return // magpie's own answer for a conversation xAI refused before
	}
	defer h.settleLegal()
	defer h.settleXAI()
	if h.passing || h.failure != 0 {
		return
	}
	if h.status >= 400 {
		// an error status saying the safety filter refused it: OpenAI's
		// 400 bio_policy, which Codex was handed with the next account
		// never asked (#248)
		if msg := h.header.Get(refusedHeader); msg != "" {
			h.failure, h.failMsg, h.refused = refusedStatus, msg, true
		} else if msg, ok := policyRefusal(h.held.Bytes()); ok {
			h.failure, h.failMsg, h.refused = refusedStatus, msg, true
		}
		return
	}
	if h.wantWhole && h.stream && h.status < 400 && !h.ended && (h.ctx == nil || h.ctx.Err() == nil) {
		// a reply wanted whole that stopped before its last event, with
		// no error said (#2274)
		h.failure, h.failMsg = http.StatusBadGateway, errEndedShort.Error()
		return
	}
	if !h.whole {
		return
	}
	msg, refused, empty := readWhole(h.held.Bytes())
	if refused {
		h.failure, h.failMsg, h.refused = refusedStatus, msg, true
		return
	}
	if empty && h.emptyFails && h.status < 400 {
		// a reply given whole that said nothing, reasoning at most
		// (emptyEnded), read in the same parse as for a refusal
		h.failure, h.failMsg = http.StatusBadGateway, emptyEnded
		return
	}
	if h.status < 400 {
		// a 200 that is only an error fails as that error's own status
		// would (errorReply): asked again, or of the next, not handed on
		// as an answer
		if status, msg, ok := errorReply(h.held.Bytes()); ok {
			h.failure, h.failMsg = status, msg
			return
		}
	}
	if h.alive != nil && h.alive.sent && h.status < 400 && wholeEvents(h.alive.proto, h.held.Bytes()) == nil {
		// a 200 that is no reply of the protocol's, once the agent has a
		// stream's headers: it can't go as that stream, so it failed, as
		// a translated reply that didn't stream does, for the next to
		// answer
		h.failure, h.failMsg = http.StatusBadGateway, didNotStream+": "+provider.APIError(h.held.Bytes(), "unexpected reply")
	}
}

// settleLegal reads a try that failed with a 451 (legalRefused) as the
// vendor refusing the request: its error status, a 200 carrying such an
// error, or a stream's error event naming it, before any of it went to
// the agent or once it was handed over. The refusal goes to the group's
// next member, as policyRefusal's do (#248), and its account doesn't
// rest: Winnie7572 on X had a group end at its first member's bare 451,
// tries=1, while five members stood ready.
func (h *holdWriter) settleLegal() {
	if h.passing || h.refused || h.code() != http.StatusUnavailableForLegalReasons {
		return
	}
	if body := h.errBody(); legalRefused(h.code(), body) {
		h.failure, h.failMsg, h.refused = refusedStatus, legalNote(body), true
	}
}

// failed reports a held error another provider could answer instead:
// not one at a status the user has go to the agent at once (PassCodes),
// and one at a status they listed to retry (RetryCodes) that is no
// refusal of the request or the account (userMayRetry, #10287).
func (h *holdWriter) failed() bool {
	if h.passing || h.given {
		return false
	}
	if code := h.code(); code >= 400 && h.retryRules().passes(code) {
		return false
	}
	if h.refused {
		return true
	}
	return h.code() >= 400 && (retryableOn(h.p, h.code(), h.errBody()) || h.modelState || wbModelState(h.p, h.code(), h.errBody()) || h.sessionRequired || h.listedOnly())
}

// listedOnly says a held error is asked again only at the user's word:
// its status is one they listed to retry, magpie's own would hand it to
// the agent, and it is no refusal a second ask can't change. Nobody
// rests for it: it says nothing of the account.
func (h *holdWriter) listedOnly() bool {
	code, body := h.code(), h.errBody()
	return code >= 400 && h.retryRules().listed(code) && !retryable(code, body) && userMayRetry(code, body)
}

// retryRules are h's provider's (rulesOf), read once a try.
func (h *holdWriter) retryRules() retryRules {
	h.rulesOnce.Do(func() { h.rules = rulesOf(h.p) })
	return h.rules
}

// mayAskAgain tells whether a failure now is still held, for the request
// to ask again or of another: nothing of the try has reached the agent.
func (h *holdWriter) mayAskAgain() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.hold && !h.passing
}

// thoughtOnly tells whether the try went through on its reasoning while
// it was still held for the request to ask again (thoughtThrough).
func (h *holdWriter) thoughtOnly() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.thoughtThrough
}

// sawThinking tells whether the try reasoned at all, held or as it came.
func (h *holdWriter) sawThinking() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.thinking || h.thoughtThrough
}

// handBack sends a refusal held with nothing said as the vendor's own
// reply, a 200 that ends with its stop reason, and says whether it could:
// not a refusal said as an error status or event, which is no reply.
func (h *holdWriter) handBack() bool {
	if !h.refused || h.passing || h.status == 0 || h.status >= 400 || h.held.Len() == 0 {
		return false
	}
	h.failure, h.failMsg = 0, ""
	h.release()
	return true
}

// refusalAsksAgain says whether a request refused n times by the vendor's
// safety filter is asked of the next account or member left: as many
// times as Settings' RefusalRetries says, every one left when it is unset
// (#248).
func refusalAsksAgain(n int) bool {
	retries := settings.Ref().RefusalRetries
	return retries == nil || *retries < 0 || n <= *retries
}

// release sends a held reply after all: nobody else is left to try.
func (h *holdWriter) release() {
	h.releaseWithQuotaReset(time.Time{})
}

func (h *holdWriter) releaseWithQuotaReset(back time.Time) {
	if h.passing || h.status == 0 {
		return
	}
	if h.alive != nil && h.alive.sent && !h.stream {
		h.passing = true
		switch {
		case h.failure != 0:
			// a 200 that is no reply of the protocol's (settle)
			who := cmp.Or(h.header.Get(providerHeader), "the provider")
			streamError(h.w, h.alive.proto, h.alive.model, h.failure, who+" "+h.failMsg)
		case h.status >= 400:
			// an error status, once the agent has a stream: told as its error
			streamError(h.w, h.alive.proto, h.alive.model, h.status, retellText(h.retold, provider.APIError(h.held.Bytes(), http.StatusText(h.status))))
		default:
			// a reply given whole by a vendor that ignored stream:true,
			// after the agent was kept alive: sent as the stream it asked
			// for, not as an error "OK" with the reply in it
			wholeAsStream(h.w, h.alive.proto, h.held.Bytes())
		}
		return
	}
	b := retell(h.retold, h.held.Bytes())
	if h.status == http.StatusTooManyRequests && !back.IsZero() {
		if hinted := withQuotaResetHint(b, back); !bytes.Equal(hinted, b) {
			h.header.Del("Content-Length")
			b = hinted
		}
	}
	h.pass()
	h.w.Write(b)
	h.flush()
}

// watchEvery is how often watch looks at a try.
var watchEvery = time.Second

// keepQueued keeps the agent of a stream alive while its try waits for a
// slot of its key's or account's (MaxConcurrency) or for room in its
// minute (MaxRPM), before anything is sent to the vendor: past
// keepHeldAfter it is sent the stream's 200 and SSE comments
// (keepAlive), every keepHeldEvery for as long as the wait lasts, as a
// try's held stream is. A wait of up to 2 minutes for the minute, or
// QueueWait's for a slot, sent the agent nothing at all, which an agent's
// or a proxy's timeout for its headers ended first (coeo91 on Discord:
// WorkBuddy, Trae and Qoder said the request timed out). Once they are
// sent the try is held (hold), so that a failure, or the queue turning it
// away, reaches the agent as the stream's error (failTo), and another
// candidate may still answer in the same stream. A wait shorter than
// keepHeldAfter sends nothing, its 429 still a status with its
// Retry-After. The returned func ends it, and returns once it has.
func (h *holdWriter) keepQueued() func() {
	if !h.streams || h.alive == nil || h.alive.proto == provider.Gemini {
		return func() {}
	}
	began := time.Now()
	look := func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if (time.Since(began) >= h.heldAfter() || h.alive.sent) && (h.ctx == nil || h.ctx.Err() == nil) {
			h.keepAlive()
			if h.alive.sent {
				h.hold = true
			}
		}
	}
	return onceIn(watchEvery, func(done <-chan struct{}) {
		tick := time.NewTicker(watchEvery)
		defer tick.Stop()
		for {
			look()
			select {
			case <-done:
				return
			case <-tick.C:
			}
		}
	})
}

// onceIn runs f in a goroutine of its own once wait has passed, and the
// returned func ends it: f is told by done, and has returned, or never
// began, once that func has. Most tries are over before their first look
// is due (watch, keepQueued): begun at once, each made two goroutines and
// four handoffs between threads for a reply of a few milliseconds that
// neither had anything to do for.
func onceIn(wait time.Duration, f func(done <-chan struct{})) (end func()) {
	done, over := make(chan struct{}), make(chan struct{})
	t := time.AfterFunc(wait, func() {
		defer close(over)
		defer contained("a look at a reply on its way")
		f(done)
	})
	return func() {
		close(done)
		if !t.Stop() { // begun: Stop says true only to one that never will be
			<-over
		}
	}
}

// firstLeft is how much of firstWait is left, began the try's start and
// base what sending said then: the time its body takes to go up is added
// (cxzlw on Discord: dozens of long conversations at once, let go before
// the vendor had them whole, then sent again to the next), so one
// still on its way is waited for, and one that stopped moving is let go
// firstWait after. budget says what is left is the group's walk's.
func (h *holdWriter) firstLeft(began time.Time, base time.Duration) (left time.Duration, budget bool) {
	left = h.firstWait - time.Since(began)
	if h.sending != nil && !h.budgeted {
		left += h.sending() - base
	}
	if !h.firstBy.IsZero() {
		if by := time.Until(h.firstBy); by < left {
			return by, true
		}
	}
	return left, false
}

// watch lets the try go — stop, with slow said — once firstWait passes
// (firstLeft) with no first content and nothing of it sent to the agent: the stream
// held, or no reply begun at all. And it keeps the agent of a stream alive
// while the vendor says nothing (keepQuiet), a vendor that says nothing
// running no scan of its own: watch runs it (onClock), for a held
// stream's limits to pass on time. The returned func ends the watch, and
// returns once it has.
func (h *holdWriter) watch() func() {
	first := h.firstWait > 0 && h.stop != nil
	if !first && !h.streams {
		return func() {}
	}
	start := time.Now()
	var sent time.Duration
	wait := watchEvery
	if first {
		if h.sending != nil {
			sent = h.sending()
		}
		wait = min(wait, h.firstWait)
	}
	h.mu.Lock()
	if h.heard.IsZero() {
		h.heard = start // the request to the vendor, nothing heard yet
	}
	h.mu.Unlock()
	return onceIn(wait, func(done <-chan struct{}) {
		var deadline <-chan time.Time
		var timer *time.Timer
		if first {
			timer = time.NewTimer(h.firstWait - time.Since(start))
			defer timer.Stop()
			deadline = timer.C
		}
		tick := time.NewTicker(watchEvery)
		defer tick.Stop()
		// look is what is done each watchEvery, false once there is no more
		// to look for
		look := func() bool {
			h.mu.Lock()
			defer h.mu.Unlock()
			if first && h.started() {
				first = false
			}
			if !first && !h.streams {
				return false
			}
			// an agent already kept alive (keepQueued, an earlier try)
			// goes on hearing one every keepaliveEvery: waiting
			// keepHeldAfter again left it up to twice that with none
			if time.Since(start) >= h.heldAfter() || h.alive != nil && h.alive.sent {
				h.keepQuiet()
			}
			h.onClock()
			return true
		}
		if wait == watchEvery && !look() {
			return
		}
		for {
			select {
			case <-done:
				return
			case <-tick.C:
				if !look() {
					return
				}
			case <-deadline:
				if !first {
					deadline = nil
					continue
				}
				left, budget := h.firstLeft(start, sent)
				if left > 0 {
					timer.Reset(left)
					continue
				}
				deadline = nil
				h.mu.Lock()
				if !h.started() {
					h.slow = true
					h.budgeted = h.budgeted || budget
				}
				h.mu.Unlock()
				if h.slow {
					h.stop()
					return
				}
				first = false
			}
		}
	})
}

// onClock reads a held stream's limits (scan: holdThinking, holdBuffered,
// holdLead, holdLongest, holdMost, agentQuietMost) on watch's tick, not
// only on the vendor's next write. A Gemini model that thought and then
// went quiet was held past holdThinking with nothing sent, as a Gemini
// stream takes no keepalive, until the agent's own idle timeout ended the
// request (499) and it asked again (#8358, MiniMax Code on a group of
// gemini-4-carbon). Only what is held already is let through, as the next
// write would have let it through: a stream with nothing held yet is left
// for its first event to decide, an error in it still going to the next
// candidate; one that ended, failed, was let go or handed over is the
// gateway's to settle.
func (h *holdWriter) onClock() {
	if !h.stream || h.passing || h.whole || h.held.Len() == 0 || h.failure != 0 || h.ended || h.handedOver || h.slow || h.stuck != "" || h.looped != "" || h.relooped || h.voided || h.ctx != nil && h.ctx.Err() != nil {
		return
	}
	h.scan()
}

// keepQuiet keeps the agent of a stream alive with SSE comments while the
// vendor says nothing, every keepaliveEvery for up to translatedQuietLongest
// since it last did, as a translated reply's client is kept
// (keepThroughSilence), and then ends the try with an error the agent is
// told (endStuck). It stopped at keepaliveLongest (5 minutes) and left the
// agent with nothing: a Claude relay that took longer than that before its
// headers, or quiet mid-reply, had pi's 300s idle timeout end the request
// with no word of why (Wing8Aqua on X). A vendor that sent its 200 and response.created, then
// nothing while it reasoned, had the stream held with none of it sent,
// and Cloudflare in front of a remote magpie ended the request at 125s
// (524) with the agent sent nothing at all; one quiet mid-reply was reset
// by it as well (#947). Held, the agent is sent the stream's headers and
// comments only (keepAlive), none of the try, which another account may
// still answer instead; passed, a comment goes between two lines of it.
func (h *holdWriter) keepQuiet() {
	if h.slow || h.relooped || h.voided || h.ended || h.stuck != "" || h.alive == nil || h.alive.proto == provider.Gemini || h.ctx != nil && h.ctx.Err() != nil {
		return
	}
	if !h.heard.IsZero() && time.Since(h.heard) >= translatedQuietLongest {
		h.endStuck(time.Since(h.heard))
		return
	}
	if !h.passing && h.stream && h.failure == 0 && !h.whole && !h.wantWhole && h.held.Len() > 0 && h.alive.tooQuiet(0) {
		// a stream held while its vendor is quiet: Codex would hang up
		// before the next event let it through (agentQuietMost)
		h.flow()
		return
	}
	if !h.passing {
		// only a stream, no reply yet to an agent that asked for one, or
		// one yet to say whether it streams (wholeUnsure), none of it sent;
		// an error held is told as the stream's own once the 200 is out
		if h.hold && h.failure == 0 && (!h.whole || h.wholeUnsure) && h.status < 400 && (h.stream || h.status == 0 || h.wholeUnsure) {
			h.keepAlive()
		}
		return
	}
	if !h.atLine || time.Since(h.wrote) < keepaliveEvery || !strings.HasPrefix(h.w.Header().Get("Content-Type"), "text/event-stream") {
		return
	}
	// no blank line after it, as sseWriter.comment
	_, _ = io.WriteString(h.w, ": keepalive\n")
	h.wrote = time.Now()
	if f, ok := h.w.(http.Flusher); ok {
		f.Flush()
	}
}

// endStuck lets a try go whose vendor said nothing for quiet
// (translatedQuietLongest), its agent kept alive all that time. Passing,
// the agent's stream ends with the error as its own event, after a blank
// line, as cutLoop ends one; held, the gateway tells it (stuck, failTo),
// and nobody else is asked: the agent has waited that long already.
func (h *holdWriter) endStuck(quiet time.Duration) {
	name := h.name
	if name == "" {
		name = "the provider"
	}
	d := quiet.Round(time.Second)
	if d == 0 {
		d = quiet.Round(time.Millisecond)
	}
	h.stuck = fmt.Sprintf("%s sent nothing for %s; the request was ended", name, d)
	if h.passing && strings.HasPrefix(h.w.Header().Get("Content-Type"), "text/event-stream") {
		proto := h.alive.proto
		if h.atLine {
			io.WriteString(h.w, "\n")
		} else {
			io.WriteString(h.w, "\n\n")
		}
		streamError(h.w, proto, "", http.StatusGatewayTimeout, h.stuck)
		h.ended = true
		h.flush()
	}
	if h.stop != nil {
		h.stop()
	}
}

// started says whether the try has begun its reply, or ended, as far as
// watch need know: its first content, anything sent on to the agent,
// a failure, or a reply that isn't streamed.
func (h *holdWriter) started() bool {
	return h.first.first != 0 || h.passing || h.ended || h.failure != 0 || h.whole || h.status >= 400
}

// endedIncomplete says a Responses event ends its reply cut short —
// response.incomplete, or a completed one whose status says so — and why:
// for a reply wanted whole (wantWhole), no answer (#2274). A filter's
// reason is a refusal, read before this (streamEvent).
func endedIncomplete(ev []byte) (string, bool) {
	if !bodyHas(ev, "incomplete") {
		return "", false
	}
	var data []byte
	for _, ln := range bytes.Split(ev, []byte("\n")) {
		if ln = bytes.TrimRight(ln, "\r"); bytes.HasPrefix(ln, []byte("data:")) {
			data = append(data, bytes.TrimSpace(ln[5:])...)
		}
	}
	var v struct {
		Type     string `json:"type"`
		Response struct {
			Status            string `json:"status"`
			IncompleteDetails *struct {
				Reason string `json:"reason"`
			} `json:"incomplete_details"`
		} `json:"response"`
	}
	if json.Unmarshal(data, &v) != nil {
		return "", false
	}
	if v.Type != "response.incomplete" && (v.Type != "response.completed" || v.Response.Status != "incomplete") {
		return "", false
	}
	why := "unknown"
	if d := v.Response.IncompleteDetails; d != nil && d.Reason != "" {
		why = d.Reason
	}
	return incompleteReply + " (" + why + ")", true
}

// incompleteReply opens what a reply wanted whole that ended incomplete
// failed with (endedIncomplete).
const incompleteReply = "the reply ended incomplete"

// eventEnd is where the first whole event in b ends, or -1.
func eventEnd(b []byte) int { return eventEndFrom(b, 0) }

// eventEndFrom is eventEnd with b's first from bytes known to end no event
// (eventUnended).
func eventEndFrom(b []byte, from int) int {
	for i := from; i < len(b); i++ {
		n := bytes.IndexByte(b[i:], '\n')
		if n < 0 {
			return -1
		}
		i += n
		switch rest := b[i+1:]; {
		case len(rest) > 0 && rest[0] == '\n':
			return i + 2
		case len(rest) > 1 && rest[0] == '\r' && rest[1] == '\n':
			return i + 3
		}
	}
	return -1
}

// eventUnended is how much of b, which holds no whole event, needn't be
// looked through again once more comes after it: all but its last two
// bytes, which may be a blank line begun.
func eventUnended(b []byte) int { return max(0, len(b)-2) }

const (
	eventContent = iota
	eventLead    // what comes before a reply's content: a start, a ping
	eventError
	eventRefusal      // the reply's end, by the vendor's safety filter
	eventRefusalError // the filter's error event: canceled like eventError
	eventBuffering    // a lead saying the reply is held back for safety checks
	eventThinking     // reasoning, before anything is said: a refusal may yet end it
	// eventEmptyEnd is a reply's end as it ends a whole turn — a stop,
	// not a cut at its length nor a filter's — in an event that says
	// nothing itself, reasoning at most. The hold reads one only before
	// anything was said (scan): such a reply answered nothing (#6712,
	// #7446, emptyEnded)
	eventEmptyEnd
	// eventBlank is text that says nothing: a lone space or newline, as a
	// relay's reply can begin with before it fails in its stream
	// (aixjjxjfjffj on X). Held as a reply's frames are, so an error after
	// it still fails the try and the next one is asked; it has said
	// something all the same, so a reply that ends after it is no empty
	// one (scan)
	eventBlank
	// eventCompacted is Codex's history compacted (streamPart.compacted),
	// whole: the answer to a turn that asked only for that, with no text
	// beside it. Held as eventBlank is — an error after it still fails the
	// try — and the reply that ends after it has answered (#11821)
	eventCompacted
)

// emptyEnded is what a try whose reply ended with nothing in it — no
// text and no call, reasoning at most — fails with while a routing group's
// next member stands behind it (holdWriter.emptyFails, #6712): the
// empty reply's error, which the group answers with its next member and
// rests nobody for (#1221). aistudio2api, behind the magpie-gemini-web
// plugin, ended a 200 stream with only its role chunk and finish_reason
// "stop" when Google's every regeneration came back malformed, and the
// try stood as answered, the agent's turn ending with no reply and the
// group's agy-cli and google never asked. Reasoning is not an answer
// either (#7446): catpaw's longcat-2.5 ended turn after turn with
// reasoning that said a tool call was next, then "stop" with no call, and
// the agent stalled on it. The last member's goes as it came: a reply
// meant to be empty ends there, asked of each member once.
const emptyEnded = emptyReply + ": it ended with nothing in it"

// endsEmptyChat, endsEmptyAnthropic and endsEmptyGemini tell whether a
// stop reason ends a turn a reply had nothing in (eventEmptyEnd): not one
// cut at its length (answersNothing) nor one a filter or an error ended,
// which say why themselves.
func endsEmptyChat(fin string) bool {
	_, filtered := filterReasons[fin]
	return fin != "" && fin != "length" && fin != "error" && !filtered
}

func endsEmptyAnthropic(stop string) bool {
	switch stop {
	case "end_turn", "stop_sequence", "tool_use":
		return true
	}
	return false
}

func endsEmptyGemini(fin string) bool {
	return fin == "STOP"
}

// refusedStatus is what a refusal with nothing said is answered as: a
// request the agent is told not to send again as it is, rather than a
// reply that looks whole but empty, which Codex asks for again and again,
// each time paying for the prompt (#248).
const refusedStatus = http.StatusBadRequest

// filterReasons are how a vendor says its safety filter stopped the reply:
// Anthropic's stop_reason, OpenAI's finish_reason and incomplete reason,
// an OpenAI or Azure error's code, Factory's error code, and Gemini's
// finishReason and blockReason.
var filterReasons = map[string]string{
	"refusal":                  "refusal",
	"safeguards":               "safeguards",
	"content_filter":           "content_filter",
	"content-filter":           "content_filter",
	"content_policy_violation": "content_filter",
	// OpenAI's images API's code when its moderation refuses a prompt or
	// an image: "Your request was rejected by the safety system" (#11111)
	"moderation_blocked": "moderation_blocked",
	// Factory's usage policy check, a 403 whose code droid 0.245.0 tells
	// apart from an account's 403 the same way (the Factory plugin keeps
	// the code on the error it hands magpie): handed on as its 403, the
	// agent took it for a failed sign-in (sweanng on Discord, ZCode:
	// "Provider authentication failed", reason=auth_failed status=403)
	"content_policy_rejected": "content_policy_rejected",
	// InternLM's content safety filter code and error type:
	// {"type":"content_check_error","code":"content_check_rejected"}
	"content_check_rejected": "content_filter",
	"content_check_error":    "content_filter",
	// StepFun's error type, its filter refusing with an HTTP 451 (#5089):
	// read from the error object, the refusal is the request's, and the
	// group's next member is asked rather than the 451 handed on
	"censorship_blocked": "censorship_blocked",
	// Zhipu's finish_reason when its filter stops GLM's reply, and
	// DashScope's error code when Alibaba's stops Qwen's: both after the
	// reasoning went to the agent, which had it end there (yhwangl on X)
	"sensitive":              "sensitive",
	"data_inspection_failed": "data_inspection_failed",
	"DataInspectionFailed":   "data_inspection_failed",
	"SAFETY":                 "safety",
	"PROHIBITED_CONTENT":     "safety",
	"BLOCKLIST":              "safety",
	"SPII":                   "safety",
	"IMAGE_SAFETY":           "safety",
}

// finishFailed is what a 200 stream the vendor ends with finish_reason
// "error" (#2471) says of itself, in the failure the hold keeps: the turn
// failed, as the word says, and the group's next member answers it, while
// taken for content it reached the agent and the try stood as a success.
const finishFailed = `the reply ended with finish_reason "error"`

// emptyCompleted is what a 200 Responses stream the vendor ends with a
// response.completed that named its output empty and its usage zero
// (#2471, MurmuredVelpro) says of itself, in the failure the hold keeps:
// the turn was answered with nothing, as a translated reply that said
// nothing and counted nothing is (repliesCounted, #2086), and the
// group's next member answers it, while taken for a reply's end it
// reached the agent as a completed turn and the try stood as a success.
// One that counted a token stays a reply, as Claude's own empty end_turn
// does; one that names neither field is taken as it came, a relay's
// completed carrying neither — the fields said are what is read.
const emptyCompleted = `the reply completed with nothing in it and counted no tokens`

// outputEmpty tells whether a Responses reply named its output as carrying
// nothing: an empty list, or null — the field said, not left out.
func outputEmpty(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	return string(raw) == "null" || string(raw) == "[]"
}

// outputSays tells whether a response's output has text or a call in it:
// an upstream may give an item in its last event alone, and that reply is
// no empty one (giveListed).
func outputSays(raw json.RawMessage) bool {
	var items []streamPart
	if json.Unmarshal(raw, &items) != nil {
		return false
	}
	return slices.ContainsFunc(items, streamPart.answers)
}

// refusedNote is what a refusal is noted as: the vendor's own reason.
func refusedNote(reason string) string {
	return "safety filter: " + reason
}

// refusedDetail is a refusal's note with what Anthropic's classifier said
// of it in stop_details, when it said anything (#1768: which of cyber,
// bio, frontier_llm… it was, for a user to tell one refusal from
// another): its category as given, unknown ones too, and its
// explanation, the vendor's own words, kept to a line. None is made up
// when it gave none.
func refusedDetail(reason string, details json.RawMessage) string {
	var d struct {
		Category    *string `json:"category"`
		Explanation *string `json:"explanation"`
	}
	note := refusedNote(reason)
	if len(details) == 0 || json.Unmarshal(details, &d) != nil {
		return note
	}
	var said []string
	if d.Category != nil && strings.TrimSpace(*d.Category) != "" {
		said = append(said, "category "+strings.TrimSpace(*d.Category))
	}
	if d.Explanation != nil && strings.TrimSpace(*d.Explanation) != "" {
		e := strings.Join(strings.Fields(*d.Explanation), " ")
		if r := []rune(e); len(r) > 200 {
			e = string(r[:200]) + "…"
		}
		said = append(said, e)
	}
	if len(said) == 0 {
		return note
	}
	return note + " (" + strings.Join(said, ": ") + ")"
}

// streamPart is what one event of a reply carries of its content, in any
// protocol, to tell a reply begun from its empty frame (#248).
type streamPart struct {
	Type  string `json:"type"`
	Text  string `json:"text"`
	Think string `json:"thinking"`
	// a compaction item's history, sealed
	Sealed json.RawMessage `json:"encrypted_content"`
	// a Responses item's
	Content []struct {
		Text    string `json:"text"`
		Refusal string `json:"refusal"`
	} `json:"content"`
	Summary []struct {
		Text string `json:"text"`
	} `json:"summary"`
}

// thought tells whether a part is reasoning, said or not yet: a thinking
// block, a reasoning item or its summary. It says nothing to the reader.
func (p streamPart) thought() bool {
	switch p.Type {
	case "thinking", "redacted_thinking", "summary_text", "reasoning_text", "reasoning":
		return true
	}
	return false
}

// answers tells whether a whole reply's item or block answers the turn:
// text or a call, or Codex's history compacted. Reasoning answers nothing
// (#7446).
func (p streamPart) answers() bool { return p.said() && !p.thought() || p.compacted() }

// compacted tells whether p is Codex's history compacted by the vendor: a
// compaction item with what it sealed. A Responses reply to a turn that
// asks for that holds nothing else, and was taken for an empty one
// (#11821, hechieh151889 on X). One without its seal gives nothing to go
// on from.
func (p streamPart) compacted() bool {
	if !slices.Contains(sealedCompactionKinds, p.Type) {
		return false
	}
	var seal string
	return json.Unmarshal(p.Sealed, &seal) == nil && seal != ""
}

// said tells whether a part says anything an agent would show or act on:
// text, reasoning, a call. Of what isn't known, a call or a tool's part
// (web_search_call, mcp_tool_use, server_tool_use, ...) says something;
// anything else only frames the reply until something does (#1418).
func (p streamPart) said() bool {
	switch p.Type {
	case "text", "output_text", "summary_text", "reasoning_text":
		return p.Text != ""
	case "thinking":
		return p.Think != ""
	case "redacted_thinking":
		return false
	case "message":
		for _, c := range p.Content {
			if c.Text != "" || c.Refusal != "" {
				return true
			}
		}
		return false
	case "reasoning":
		for _, c := range p.Summary {
			if c.Text != "" {
				return true
			}
		}
		for _, c := range p.Content {
			if c.Text != "" {
				return true
			}
		}
		return false
	}
	return strings.Contains(p.Type, "call") || strings.Contains(p.Type, "tool") || strings.HasPrefix(p.Type, "mcp_")
}

// blankText is text that is there and says nothing: spaces, newlines.
func blankText(s string) bool { return s != "" && strings.TrimSpace(s) == "" }

// blank tells whether a part's text, all it says, is blank (blankText): a
// text block or output_text part, or a message item of nothing else.
func (p streamPart) blank() bool {
	switch p.Type {
	case "text", "output_text":
		return blankText(p.Text)
	case "message":
		some := false
		for _, c := range p.Content {
			if c.Refusal != "" || c.Text != "" && !blankText(c.Text) {
				return false
			}
			some = some || c.Text != ""
		}
		return some
	}
	return false
}

// streamEvent says what one server-sent event of a reply is, in any of the
// protocols an agent speaks: the start of a reply, its content, or an
// error — with the status that error stands for.
func streamEvent(ev []byte) (kind, status int, msg string) {
	var name string
	var data []byte
	for _, ln := range bytes.Split(ev, []byte("\n")) {
		ln = bytes.TrimRight(ln, "\r")
		switch {
		case bytes.HasPrefix(ln, []byte("event:")):
			name = strings.TrimSpace(string(ln[6:]))
		case bytes.HasPrefix(ln, []byte("data:")):
			data = append(data, bytes.TrimSpace(ln[5:])...)
		}
	}
	if name == "" && len(data) == 0 {
		return eventLead, 0, "" // a comment, a keep-alive
	}
	return eventOf(name, data)
}

// eventOf is streamEvent of an event already read: its name, "" for
// none, and its data.
func eventOf(name string, data []byte) (kind, status int, msg string) {
	var v struct {
		Type     string          `json:"type"`
		Error    json.RawMessage `json:"error"`
		Message  json.RawMessage `json:"message"` // a Responses error's; an Anthropic start's is the message
		Code     json.RawMessage `json:"code"`    // a Responses error event's own
		Headers  json.RawMessage `json:"headers"` // an error event's, its wait among them (withCarriedWait)
		Response struct {
			Error             json.RawMessage `json:"error"`
			Status            string          `json:"status"`
			IncompleteDetails *struct {
				Reason string `json:"reason"`
			} `json:"incomplete_details"`
			Output json.RawMessage `json:"output"`
			Usage  *rUsage         `json:"usage"`
		} `json:"response"`
		Choices *[]struct {
			Delta        map[string]any `json:"delta"`
			FinishReason *string        `json:"finish_reason"`
		} `json:"choices"`
		// Anthropic's: a text delta's, or message_delta's stop_reason;
		// Responses': a string of text
		Delta        json.RawMessage `json:"delta"`
		ContentBlock streamPart      `json:"content_block"`
		Item         streamPart      `json:"item"`
		Part         streamPart      `json:"part"`
		Text         *string         `json:"text"`
		Candidates   *[]struct {
			Content struct {
				Parts []json.RawMessage `json:"parts"`
			} `json:"content"`
			FinishReason string `json:"finishReason"`
		} `json:"candidates"`
		PromptFeedback struct {
			BlockReason string `json:"blockReason"`
		} `json:"promptFeedback"`
	}
	if json.Unmarshal(data, &v) != nil {
		return eventContent, 0, "" // [DONE], or what isn't ours to read
	}
	typ := v.Type
	if typ == "" {
		typ = name
	}
	errOf := func(raw json.RawMessage) (int, int, string) {
		msg := string(withEventHeaders(raw, v.Headers))
		var m string
		if json.Unmarshal(v.Message, &m) == nil && m != "" {
			msg += " " + m
		}
		if c := ""; !carries(raw) && json.Unmarshal(v.Code, &c) == nil && c != "" {
			// Responses' own error event says its code beside its
			// message, {"type":"error","code":"server_is_overloaded",…}:
			// read with only the message, an overload whose words don't
			// say so failed as a 502 (#9421)
			msg = c + " " + msg
		}
		if said := namedStatusOf(raw); said != 0 {
			// the error names its own status, and it is the one it fails
			// as (#4855), not the one its words guess
			return eventError, said, msg
		}
		return eventError, streamStatus(msg), msg
	}
	refusal := func(reason string) (int, int, string) {
		return eventRefusal, refusedStatus, refusedNote(reason)
	}
	switch {
	case typ == "error" || typ == "response.failed":
		raw := v.Error
		if len(v.Response.Error) > 0 && string(v.Response.Error) != "null" {
			raw = v.Response.Error
		}
		raw = withErrorType(raw, data)
		if len(raw) == 0 || string(raw) == "null" {
			// Responses' own error event: its code and message on it
			if note, ok := policyRefusal(data); ok {
				return eventRefusalError, refusedStatus, note
			}
		}
		if note, ok := policyRefusal(raw); ok {
			return eventRefusalError, refusedStatus, note
		}
		return errOf(raw)
	case len(v.Error) > 0 && string(v.Error) != "null":
		if note, ok := policyRefusal(v.Error); ok {
			return eventRefusalError, refusedStatus, note
		}
		return errOf(v.Error)
	// reasoning, before a word of the reply: held with it, and longer, for
	// a refusal after it to go to another as one with nothing said (#248)
	case typ == "content_block_start" && v.ContentBlock.thought(),
		typ == "content_block_delta" && anthropicDeltaThinks(v.Delta),
		(typ == "response.output_item.added" || typ == "response.output_item.done") && v.Item.thought(),
		(typ == "response.reasoning_summary_part.added" || typ == "response.reasoning_summary_part.done") && v.Part.thought(),
		typ == "response.reasoning_summary_text.delta", typ == "response.reasoning_text.delta",
		typ == "response.reasoning_summary_text.done", typ == "response.reasoning_text.done",
		typ == "response.reasoning.delta", typ == "response.reasoning.done",
		typ == "response.reasoning_summary.delta", typ == "response.reasoning_summary.done":
		return eventThinking, 0, ""
	// Codex's history compacted, the whole of it: an added one is a frame
	case typ == "response.output_item.done" && v.Item.compacted():
		return eventCompacted, 0, ""
	// what only frames a reply, before anything is said in it — held with
	// its start, so a refusal after it can still go to another
	case typ == "content_block_start" && !v.ContentBlock.said(),
		typ == "content_block_stop",
		typ == "content_block_delta" && !anthropicDeltaSays(v.Delta),
		typ == "response.output_item.added" && !v.Item.said(),
		typ == "response.output_item.done" && !v.Item.said(),
		typ == "response.content_part.added" && !v.Part.said(),
		typ == "response.content_part.done" && !v.Part.said(),
		typ == "response.reasoning_summary_part.added" && !v.Part.said(),
		typ == "response.reasoning_summary_part.done" && !v.Part.said(),
		(typ == "response.output_text.delta" || typ == "response.reasoning_summary_text.delta" || typ == "response.reasoning_text.delta" || typ == "response.reasoning.delta" || typ == "response.reasoning_summary.delta") && string(v.Delta) == `""`,
		(typ == "response.output_text.done" || typ == "response.reasoning_summary_text.done" || typ == "response.reasoning_text.done" || typ == "response.reasoning.done" || typ == "response.reasoning_summary.done") && v.Text != nil && *v.Text == "":
		return eventLead, 0, ""
	// text that says nothing, before anything else was said: held as the
	// frames are, for an error after it to fail the try (eventBlank)
	case typ == "content_block_start" && v.ContentBlock.blank(),
		typ == "content_block_delta" && anthropicDeltaBlank(v.Delta),
		(typ == "response.output_item.added" || typ == "response.output_item.done") && v.Item.blank(),
		(typ == "response.content_part.added" || typ == "response.content_part.done") && v.Part.blank(),
		typ == "response.output_text.delta" && blankJSON(v.Delta),
		typ == "response.output_text.done" && v.Text != nil && blankText(*v.Text):
		return eventBlank, 0, ""
	case typ == "message_delta":
		var d struct {
			StopReason  string          `json:"stop_reason"`
			StopDetails json.RawMessage `json:"stop_details"`
		}
		if json.Unmarshal(v.Delta, &d) == nil && d.StopReason == "refusal" {
			return eventRefusal, refusedStatus, refusedDetail(d.StopReason, d.StopDetails)
		}
		if endsEmptyAnthropic(d.StopReason) {
			return eventEmptyEnd, 0, ""
		}
	case typ == "response.incomplete" || typ == "response.completed" && v.Response.Status == "incomplete":
		if d := v.Response.IncompleteDetails; d != nil {
			if r, ok := filterReasons[d.Reason]; ok {
				return refusal(r)
			}
		}
	case typ == "response.completed" && v.Response.Status != "incomplete" &&
		outputEmpty(v.Response.Output) && v.Response.Usage != nil && uncounted(v.Response.Usage.usage()):
		// completed, and the reply named its output empty and its usage
		// zero (#2471, MurmuredVelpro): no reply at all, as a translated
		// one that said nothing and counted nothing is (repliesCounted,
		// #2086). An event this reaches is one nothing was said before —
		// the hold lets the first content through and reads no event
		// beside it — so nothing of the try has reached the agent, and
		// the failure is still held for the group's next candidate
		return eventError, streamStatus(emptyCompleted), emptyCompleted
	case typ == "response.completed" && v.Response.Status == "completed" && !outputSays(v.Response.Output):
		// a reply's end; read before anything was said, it said nothing
		return eventEmptyEnd, 0, ""
	case typ == "" && v.Candidates != nil:
		// a Gemini chunk
		if r, ok := filterReasons[v.PromptFeedback.BlockReason]; ok {
			return refusal(r)
		}
		thinks, blank := false, false
		for _, c := range *v.Candidates {
			for _, p := range c.Content.Parts {
				var part struct {
					Text    string `json:"text"`
					Thought bool   `json:"thought"`
				}
				if json.Unmarshal(p, &part) == nil && part.Thought && part.Text != "" {
					thinks = true // its reasoning, said to nobody yet
					continue
				}
				if json.Unmarshal(p, &part) == nil && blankText(part.Text) {
					blank = true
					continue
				}
				if json.Unmarshal(p, &part) != nil || part.Text != "" || !bodyHas(p, `"text"`) {
					return eventContent, 0, "" // text, or a call
				}
			}
			if blank && c.FinishReason != "" {
				return eventContent, 0, "" // the reply's end, as it was
			}
			if r, ok := filterReasons[c.FinishReason]; ok {
				return refusal(r)
			}
			if endsEmptyGemini(c.FinishReason) {
				// thought text with it is no answer (#7446)
				return eventEmptyEnd, 0, ""
			}
			if c.FinishReason != "" {
				return eventContent, 0, ""
			}
		}
		if blank {
			return eventBlank, 0, ""
		}
		if thinks {
			return eventThinking, 0, ""
		}
		return eventLead, 0, ""
	case typ == "" && len(v.PromptFeedback.BlockReason) > 0:
		if r, ok := filterReasons[v.PromptFeedback.BlockReason]; ok {
			return refusal(r)
		}
	case typ == "ping", typ == "message_start", typ == "response.created", typ == "response.in_progress", typ == "response.queued":
		return eventLead, 0, ""
	case typ == "response.metadata":
		// the ChatGPT backend's word on the turn, ahead of the reply: its
		// safety buffering, moderation, a verification it recommends.
		// Taken for content, it let the stream through, and the
		// response.failed bio_policy after it went to Codex (#248)
		if bodyHas(data, `"safety_buffering"`) {
			return eventBuffering, 0, ""
		}
		return eventLead, 0, ""
	case strings.HasPrefix(typ, "codex."):
		// the ChatGPT backend's word on the account (codex.rate_limits),
		// ahead of the reply: taken for content, it let the stream
		// through, and a refusal after it (response.failed) went to the
		// agent rather than tried again
		return eventLead, 0, ""
	case typ == "" && v.Choices != nil:
		// a Chat chunk: the first says only who speaks
		thinks, blank := false, false
		for _, c := range *v.Choices {
			for k, x := range c.Delta {
				if k == "role" || x == nil || x == "" {
					continue
				}
				if t, ok := x.(string); ok && k == "content" && blankText(t) {
					blank = true
					continue
				}
				if k != "reasoning_content" && k != "reasoning" {
					return eventContent, 0, ""
				}
				thinks = true
			}
			if thinks && c.FinishReason == nil {
				continue
			}
			if c.FinishReason != nil {
				if blank && *c.FinishReason != "error" {
					return eventContent, 0, "" // the reply's end, as it was
				}
				if r, ok := filterReasons[*c.FinishReason]; ok {
					return refusal(r)
				}
				if *c.FinishReason == "error" {
					// WorkBuddy's and a DeepSeek harness's word for a turn
					// it failed, not finished (#2471): the failure an error
					// event is, held for the group's next candidate, where
					// taken for content it went to the agent and the try
					// stood as a success
					return eventError, streamStatus(finishFailed), finishFailed
				}
				if endsEmptyChat(*c.FinishReason) {
					// reasoning with it is no answer (#7446)
					return eventEmptyEnd, 0, ""
				}
				return eventContent, 0, ""
			}
		}
		if blank {
			return eventBlank, 0, ""
		}
		if thinks {
			return eventThinking, 0, ""
		}
		return eventLead, 0, ""
	}
	if replyEvent(typ) {
		return eventContent, 0, ""
	}
	// what isn't known to carry a reply only frames it: it lets the
	// stream through no more than a ping does. Taken for content, a 200
	// that sent only such frames went through, and the overloaded error
	// after them reached Codex with five candidates never asked
	// (Aliceonly on #1418). A stream that ends well is released whole
	return eventLead, 0, ""
}

// replyEvent tells whether an event, past the cases streamEvent tells
// apart, is one of a protocol's events that carry a reply or end it:
// Anthropic's blocks and stop, Responses' text, refusal, items, parts,
// calls and audio, and its end.
func replyEvent(typ string) bool {
	switch typ {
	case "content_block_start", "content_block_delta", "message_delta", "message_stop",
		"response.completed", "response.incomplete", "response.done":
		return true
	}
	rest, ok := strings.CutPrefix(typ, "response.")
	if !ok {
		return false
	}
	for _, p := range []string{"output_text.", "refusal.", "output_item.", "content_part.", "audio", "output_audio"} {
		if strings.HasPrefix(rest, p) {
			return true
		}
	}
	// a call's arguments or a hosted tool's progress: function_call_
	// arguments, custom_tool_call_input, web_search_call, mcp_call, ...
	return strings.Contains(rest, "_call") || strings.HasPrefix(rest, "mcp_")
}

// anthropicDeltaThinks tells whether an Anthropic content_block_delta is
// reasoning with something in it.
func anthropicDeltaThinks(raw json.RawMessage) bool {
	var d struct {
		Type     string `json:"type"`
		Thinking string `json:"thinking"`
	}
	return json.Unmarshal(raw, &d) == nil && d.Type == "thinking_delta" && d.Thinking != ""
}

// anthropicDeltaSays tells whether an Anthropic content_block_delta says
// anything: text or reasoning, or a call's input. A signature doesn't.
func anthropicDeltaSays(raw json.RawMessage) bool {
	var d struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		Thinking string `json:"thinking"`
	}
	if json.Unmarshal(raw, &d) != nil {
		return true
	}
	switch d.Type {
	case "text_delta":
		return d.Text != ""
	case "thinking_delta":
		return d.Thinking != ""
	case "signature_delta":
		return false
	}
	return true
}

// anthropicDeltaBlank tells whether an Anthropic content_block_delta is
// text that says nothing (blankText).
func anthropicDeltaBlank(raw json.RawMessage) bool {
	var d struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	return json.Unmarshal(raw, &d) == nil && d.Type == "text_delta" && blankText(d.Text)
}

// blankJSON tells whether raw is a JSON string of blank text (blankText).
func blankJSON(raw json.RawMessage) bool {
	var t string
	return json.Unmarshal(raw, &t) == nil && blankText(t)
}

// errorCode is an error's code, or its type when it has none.
func errorCode(raw json.RawMessage) string {
	var e struct {
		Code any    `json:"code"`
		Type string `json:"type"`
	}
	if json.Unmarshal(raw, &e) != nil {
		return ""
	}
	if c, ok := e.Code.(string); ok && c != "" {
		return c
	}
	if c := errorCodeText(e.Code); len(c) > 3 {
		// a vendor's own number, no HTTP status: SenseTime's 100041
		// (#7050), which its type alone (invalid_request_error) doesn't
		// tell from any other 400
		return c
	}
	return e.Type
}

// errorCodeText is an error's code as text: a string as it is, a whole number
// in decimal (SenseTime's "code":100041), "" for anything else.
func errorCodeText(code any) string {
	switch c := code.(type) {
	case string:
		return c
	case float64:
		if c == math.Trunc(c) && math.Abs(c) < 1e15 {
			return strconv.FormatInt(int64(c), 10)
		}
	}
	return ""
}

// policyCode is an error code that names the vendor's usage policy:
// OpenAI's bio_policy ("This content was flagged for possible biological
// risk"), cyber_policy and the like (#248).
var policyCode = lazyre.New(`^[a-z]+_policy$`)

// sensitiveCode is how Volcengine Ark's errors say its filter refused the
// input or the reply: InputTextSensitiveContentDetected,
// OutputTextSensitiveContentDetected, SensitiveContentDetected and the
// image and video kinds of them.
var sensitiveCode = lazyre.New(`SensitiveContentDetected$`)

// flaggedWords are how OpenAI's invalid_prompt says the prompt was held to
// its usage policy, rather than malformed.
var flaggedWords = lazyre.New(`(?i)flagged|usage polic`)

// moderationWords are how a vendor's own error message says its content
// moderation turned the request's prompt or images away, where its code
// says nothing of it or the code is gone (a drawing's error keeps the
// message alone): a relay's 400 "image content moderation rejected (policy
// violation 1/15)" (#11111, tianxia3111), OpenAI's moderation_blocked
// "Your request was rejected by the safety system" and DALL·E's
// content_policy_violation "Your request was rejected as a result of our
// safety system", Azure's "Your task failed as a result of our safety
// system", DashScope's DataInspectionFailed "Input data may contain
// inappropriate content" and Ark's "the input text may contain sensitive
// information" where a path kept no code, and a Chinese relay's
// 内容审核未通过 / 图片审核不通过. Only words
// that name the moderation refusing or the content as against a policy:
// a 400 for a malformed request ("Invalid size", OpenAI's own `moderation`
// parameter given a bad value) names neither, and still stops.
var moderationWords = lazyre.New(`(?i)\bcontent[ _-]?moderation\b|\bmoderation[ _-]?(?:blocked|rejected|refused|failed|flagged)\b|\b(?:rejected|blocked|refused|flagged|filtered|failed) (?:by|as a result of|due to) (?:the |our )?(?:safety|moderation|content) (?:system|filters?|polic(?:y|ies))\b|\bcontent[ _-]?policy[ _-]?violation\b|\bmay contain (?:inappropriate content|sensitive information)\b|内容审核|审核(?:未|不)通过|(?:涉嫌|包含|含有)(?:违规|敏感)内容`)

// moderationAccountWords name an account or key beside moderation words:
// a vendor suspending the account over what it moderated, or a review of
// who holds it (实名认证审核未通过), speaks of the account, which
// moderationSaid leaves to the account's own reading.
var moderationAccountWords = lazyre.New(`(?i)\baccount\b|\borganization\b|\bapi[ _-]?key\b|账号|账户|实名|认证`)

// quotedWords are what a message quotes: a field's value, a stop
// sequence, the request's own text, in double quotes, curly quotes,
// backticks, or single quotes opened after no letter (so OpenAI's "safety
// system" keeps its apostrophes).
var quotedWords = lazyre.New("\"[^\"]*\"|“[^”]*”|`[^`]*`|(?:^|[^\\pL])'[^']*'")

// moderationSaid says an error's message is the vendor's content
// moderation refusing the request's content (moderationWords), and not an
// account's ruling (moderationAccountWords). What the message quotes is
// left out: a 400 saying a stop sequence "image content moderation
// rejected" is invalid is about the field. The content is the request's,
// not the account's: another member, another vendor, may take it, and
// nobody rests for it.
func moderationSaid(msg string) bool {
	msg = quotedWords.ReplaceAllString(msg, " ")
	return moderationWords.MatchString(msg) && !moderationAccountWords.MatchString(msg)
}

// anthropicSafeguardsWords are Anthropic's safeguards/AUP refusal messages
// (Claude Code's "API Error: Opus 5.5's safeguards flagged this message
// (https://www.anthropic.com/legal/aup)...", Anthropic's AUP URL in an
// error message, or a relay's "This request was refused by Anthropic's...").
// Matched only inside a parsed error object's own message, never in echoed
// prompts or replies (#10216, oranguice).
var (
	safeguardsFlaggedWords = lazyre.New(`(?i)\bsafeguards flagged this message\b`)
	anthropicAUPWords      = lazyre.New(`(?i)anthropic\.com/legal/aup\b`)
	anthropicRefusedWords  = lazyre.New(`(?i)\b(?:this )?request was refused by anthropic(?:'s)?\b`)
	// Anthropic API's 400 invalid_request_error for content filtering,
	// optionally prefixed with a provider's name ("Claude: Output blocked...").
	anthropicContentFilterWords = lazyre.New(`(?i)^(?:[^:\n]{1,60}:\s*)?output blocked by content filtering policy\.?$`)
)

// anthropicSafeguardsText reports whether an error's own message is
// Anthropic's safeguards/AUP refusal.
func anthropicSafeguardsText(msg string) bool {
	return safeguardsFlaggedWords.MatchString(msg) ||
		anthropicAUPWords.MatchString(msg) ||
		anthropicRefusedWords.MatchString(msg)
}

// safeguardsAUPRefusal reports whether a policyRefusal note is Anthropic's
// safeguards/AUP refusal, which skips all remaining Anthropic/Claude
// candidates rather than spreading flags across clean Claude accounts (#10216).
func safeguardsAUPRefusal(note string) bool {
	return strings.HasPrefix(note, "safety filter: safeguards")
}

// googleInputWords are how Google says it refused what the request holds,
// not a reply it was writing: "The model could not generate output because
// the input image violates Google's Generative AI Prohibited Use policy",
// the policy's name a Markdown link when Antigravity says it. A reply its
// filter stopped (finishReason SAFETY) says nothing of an input, and asked
// again it may well be let through.
var googleInputWords = lazyre.New(`(?i)\bthe input [a-z]+ violates? Google's \[?Generative AI Prohibited Use policy`)

// googleInputRefused reports whether a policyRefusal note is Google refusing
// the request's own content, which skips every Gemini candidate left: a
// picture it refused was asked of all twelve accounts of a group, one after
// the other, for 158 to 226 seconds (#12080).
func googleInputRefused(note string) bool {
	return strings.HasPrefix(note, "safety filter: ") && googleInputWords.MatchString(note)
}

// magpieRefusedLine is the line another magpie ends its error with when
// its member's safety filter refused the request and nobody there
// answered it (refusalTold, refusedError): "magpie: <model> refused this
// request (safety filter: <code>) via <provider>", in a 400 with no code
// of its own. Its code is the submatch.
var magpieRefusedLine = lazyre.New(`(?:^|\n)magpie: [^\n]* refused this request \(safety filter: ([^)\s]+)\) via `)

// policyRefusal tells whether an error — an error object, a body holding
// one, or a stream's error event — is the vendor's safety filter refusing
// the request: Azure's content_filter, OpenAI's content_policy_violation,
// bio_policy and invalid_prompt flagged as against its usage policy. It is
// not the request at fault, as another 400 is: another account or model
// may answer it (#248). It reads what the vendor said, not the request
// a relay echoes in its error (provider.Unechoed, #10873).
func policyRefusal(raw []byte) (string, bool) {
	raw = provider.Unechoed(raw)
	if said, ok := nimScreened(raw); ok {
		return refusedNote("content_safety") + " — " + said, true
	}
	var e struct {
		Code    any    `json:"code"`
		Type    string `json:"type"`
		Message string `json:"message"`
		Error   *struct {
			Code    any    `json:"code"`
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &e) != nil {
		return "", false
	}
	code, typ, msg := e.Code, e.Type, e.Message
	if e.Error != nil {
		code, typ, msg = e.Error.Code, e.Error.Type, e.Error.Message
	}
	c, _ := code.(string)
	if c == "" {
		c = typ
	}
	// OpenRouter's canonical type says a refusal its type and code don't:
	// invalid_request_error on Messages, the number 403 on Chat
	c = cmp.Or(typedRefusal(raw), c)
	note := func(reason string) (string, bool) {
		if msg = strings.TrimSpace(msg); msg != "" {
			// long enough for the vendor's own advice after its words:
			// Factory's "start a new session…" and OpenAI's Daybreak
			// link were cut off at 300
			if len(msg) > 1000 {
				msg = msg[:1000] + "…"
			}
			return refusedNote(reason) + " — " + msg, true
		}
		return refusedNote(reason), true
	}
	if anthropicSafeguardsText(msg) {
		msg, _, _ = strings.Cut(msg, magpieSays)
		return note("safeguards")
	}
	switch r, ok := filterReasons[c]; {
	case ok:
		return note(r)
	case policyCode.MatchString(c), sensitiveCode.MatchString(c):
		return note(c)
	case c == "1301" && strings.Contains(msg, "敏感"):
		// Zhipu's: "系统检测到输入或生成内容可能包含不安全或敏感内容"
		return note("sensitive")
	case c == "invalid_prompt" && flaggedWords.MatchString(msg):
		return note(c)
	case c == "invalid_prompt" && filterReasons[typ] != "":
		// as magpie's own Responses stream says a refusal (codexKnows)
		return note(filterReasons[typ])
	case strings.TrimSpace(msg) == highRiskRefusal:
		return note("high risk")
	case errorCodeText(code) == senseTimeRefusedCode && senseTimeRefusedWords.MatchString(msg):
		return note(senseTimeRefusedCode)
	case anthropicContentFilterWords.MatchString(strings.TrimSpace(msg)):
		return note("content_filter")
	case moderationSaid(msg):
		// the vendor's moderation in its own message, with no code of it
		// (#11111): a chat's group asks the next member, as for a code
		return note("moderation")
	}
	if m := magpieRefusedLine.FindStringSubmatch(msg); m != nil {
		// another magpie's refusal (a remote magpie a provider points
		// at): its member's filter refused, which is about the content,
		// not this account, as every refusal is (Winnie7572 on X: the
		// group ended at it). Its member's words go on, without its line.
		msg, _, _ = strings.Cut(msg, magpieSays)
		return note(m[1])
	}
	if m := xaiConvLine.FindStringSubmatch(msg); m != nil {
		// xAI refused the conversation at another magpie, for its content
		// or for all it said for either: the same, whichever account of
		// xAI's it has there
		msg, _, _ = strings.Cut(msg, magpieSays)
		return xaiSaid{content: m[1] != "", code: m[2], words: strings.TrimSpace(msg)}.note(), true
	}
	return "", false
}

// nimScreenedWords are NVIDIA NIM's whole message when its content safety
// screening turns the request's input away, with HTTP 422: "input
// rejected by content safety screening" (till on Discord, a speed group's
// thinkingmachines/finkling-2-small member). The input is refused, not the
// key: another member's model may answer it.
var nimScreenedWords = lazyre.New(`(?i)^input rejected by content safety screening\.?$`)

// nimScreened is NVIDIA NIM's screening refusal (nimScreenedWords) and its
// words, read from the error's own message only: NVIDIA's problem+json
// detail ({"type":"about:blank","title":…,"status":422,"detail":…}, as its
// gateway answers), FastAPI's detail, an OpenAI error object's message or
// a bare error string. Only that message, whole: a 422 with other words,
// or a body that quotes them elsewhere (an input echo, an answer), is not
// one.
func nimScreened(raw []byte) (string, bool) {
	if !jsonread.ValidBytes(raw) {
		return "", false
	}
	v := gjson.ParseBytes(raw)
	if !v.IsObject() {
		return "", false
	}
	for _, k := range []string{"detail", "message", "error.message", "error"} {
		m := v.Get(k)
		if m.Type != gjson.String {
			continue
		}
		if said := strings.TrimSpace(m.String()); nimScreenedWords.MatchString(said) {
			return said, true
		}
	}
	return "", false
}

// senseTimeRefusedCode is the code SenseTime's content safety check
// refuses a request's input or reply with, in an HTTP 400, at Raccoon
// (商汤小浣熊) and SenseNova: {"error":{"code":100041,"message":
// "Inappropriate input/output rejected for security reasons","param":null,
// "type":"invalid_request_error"}} (#7050, Morphone0429; QingLong-C again
// on 0.1.4656 through ZCode). The same request sent again was answered:
// it is the request's content, not the account, so the group's next
// member is asked and nobody rests. Read only from the error object's own
// code, a number there, and only with senseTimeRefusedWords in its own
// message: another vendor's 100041, or a 400 that quotes the words, is
// not one.
const senseTimeRefusedCode = "100041"

// senseTimeRefusedWords are SenseTime's words beside senseTimeRefusedCode,
// in the message as the vendor said it or as magpie keeps it, the
// provider's name before it ("商汤小浣熊: Inappropriate input/output …").
var senseTimeRefusedWords = lazyre.New(`(?i)\binappropriate input/output\b`)

// highRiskRefusal is an error's whole message that is a refusal with no
// code beside it (#2400, Jichao: what the agent showed, the vendor not
// known). It says the request was turned away, not the account, so it goes
// to the next candidate as other refusals do and rests nobody. Only an
// error's own message is matched, and only whole: an answer quoting it is
// an answer.
const highRiskRefusal = "The request was rejected because it was considered high risk"

// filterRefused is a stream's error event (its data) as an Event carries
// it when it is the vendor's safety filter refusing the request: its code
// (refusedCode), status refusedStatus, and an error of the request's own
// (Said) with that code. A client answered whole is then told it as a 400
// refusal, which the hold reads as one (policyRefusal) and asks the next
// account, resting nobody; without the status it was answered 502
// api_error, asked again on every account, and each one rested (#3274: a
// Codex account's response.failed cyber_policy, its error with no type).
// A code policyRefusal doesn't know as a refusal goes as content_filter,
// for the hold to know it still. Not a refusal, it is "", 0 and nil.
func filterRefused(data string) (string, int, json.RawMessage) {
	code := refusedCode(data)
	if code == "" {
		return "", 0, nil
	}
	said := code
	c, _ := json.Marshal(map[string]string{"code": code})
	if _, ok := policyRefusal(c); !ok {
		said = "content_filter"
	}
	b, _ := json.Marshal(map[string]any{"error": map[string]string{"type": "invalid_request_error", "code": said}})
	return code, refusedStatus, b
}

// refusedCode is the code of a stream's error event (its data) when it is
// the vendor's safety filter refusing, for a translation of it to keep:
// said in another protocol as only its message, ChatGPT's bio_policy read
// to Claude Code as any failure, and the account was set aside for it
// rather than the next asked as after a refusal (#248).
func refusedCode(data string) string {
	var v struct {
		Error    json.RawMessage `json:"error"`
		Response struct {
			Error json.RawMessage `json:"error"`
		} `json:"response"`
	}
	if json.Unmarshal([]byte(data), &v) != nil {
		return ""
	}
	for _, raw := range []json.RawMessage{v.Response.Error, v.Error, json.RawMessage(data)} {
		if len(raw) == 0 || string(raw) == "null" {
			continue
		}
		raw = withErrorType(raw, []byte(data))
		if _, ok := policyRefusal(raw); ok {
			if name := typedRefusal(raw); name != "" {
				return name
			}
			if c := errorCode(raw); c != "" && c != "error" {
				return c
			}
			return "content_filter"
		}
	}
	return ""
}

// refusedReply tells whether a whole reply, not streamed, is the vendor's
// safety filter refusing with nothing said: Anthropic's stop_reason
// "refusal", Chat's finish_reason "content_filter", Responses' incomplete
// for content_filter, Gemini's SAFETY — with no text or call in it.
func refusedReply(b []byte) (string, bool) {
	msg, refused, _ := readWhole(b)
	return msg, refused
}

// readWhole reads a whole reply, not streamed, once: whether it is a
// refusal with nothing said (refusedReply), and whether it is a turn
// ended with nothing in it — no text and no call, reasoning at most — as
// a stream's eventEmptyEnd is (#6712, #7446).
func readWhole(b []byte) (msg string, refused, empty bool) {
	var v struct {
		// Anthropic's
		StopReason  string          `json:"stop_reason"`
		StopDetails json.RawMessage `json:"stop_details"`
		Content     []streamPart    `json:"content"`
		// Chat's
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content          any    `json:"content"`
				ToolCalls        []any  `json:"tool_calls"`
				ReasoningContent string `json:"reasoning_content"`
				Reasoning        string `json:"reasoning"`
				ReasoningText    string `json:"reasoning_text"`
			} `json:"message"`
		} `json:"choices"`
		// Responses'
		Status            string `json:"status"`
		IncompleteDetails *struct {
			Reason string `json:"reason"`
		} `json:"incomplete_details"`
		Output []streamPart `json:"output"`
		// Gemini's
		Candidates []struct {
			Content struct {
				Parts []json.RawMessage `json:"parts"`
			} `json:"content"`
			FinishReason string `json:"finishReason"`
		} `json:"candidates"`
		PromptFeedback struct {
			BlockReason string `json:"blockReason"`
		} `json:"promptFeedback"`
	}
	if json.Unmarshal(b, &v) != nil {
		return "", false, false
	}
	none := func(ps []streamPart) bool {
		return !slices.ContainsFunc(ps, streamPart.said)
	}
	// answersNone: nothing said but reasoning, which answers nothing
	// (#7446); a refusal's "nothing said" above still counts it
	answersNone := func(ps []streamPart) bool {
		return !slices.ContainsFunc(ps, streamPart.answers)
	}
	if r, ok := filterReasons[v.StopReason]; ok && r == "refusal" && none(v.Content) {
		return refusedDetail(r, v.StopDetails), true, false
	}
	for _, c := range v.Choices {
		if r, ok := filterReasons[c.FinishReason]; ok && (c.Message.Content == nil || c.Message.Content == "") && len(c.Message.ToolCalls) == 0 {
			return refusedNote(r), true, false
		}
	}
	if d := v.IncompleteDetails; v.Status == "incomplete" && d != nil && none(v.Output) {
		if r, ok := filterReasons[d.Reason]; ok {
			return refusedNote(r), true, false
		}
	}
	if r, ok := filterReasons[v.PromptFeedback.BlockReason]; ok {
		return refusedNote(r), true, false
	}
	for _, c := range v.Candidates {
		if r, ok := filterReasons[c.FinishReason]; ok && len(c.Content.Parts) == 0 {
			return refusedNote(r), true, false
		}
	}
	if line, ok := wholeCanned(b); ok {
		// a word-list filter's canned line, the whole of the reply
		// (cannedRefusals, #10389), as the stream's is read (scan)
		return cannedNote(line), true, false
	}
	switch {
	case endsEmptyAnthropic(v.StopReason):
		empty = answersNone(v.Content)
	case len(v.Choices) > 0:
		empty = true
		for _, c := range v.Choices {
			m := c.Message
			if !endsEmptyChat(c.FinishReason) || m.Content != nil && m.Content != "" || len(m.ToolCalls) > 0 {
				empty = false
			}
		}
	case v.Status == "completed" && v.Output != nil:
		empty = answersNone(v.Output)
	case len(v.Candidates) > 0:
		empty = true
		for _, c := range v.Candidates {
			if !endsEmptyGemini(c.FinishReason) || slices.ContainsFunc(c.Content.Parts, geminiPartAnswers) {
				empty = false
			}
		}
	}
	return "", false, empty
}

// geminiPartAnswers tells whether a Gemini part answers anything: text
// that isn't thought, or anything that isn't text (a call, an image).
// Thought text answers nothing (#7446).
func geminiPartAnswers(p json.RawMessage) bool {
	var part struct {
		Text    string `json:"text"`
		Thought bool   `json:"thought"`
	}
	return json.Unmarshal(p, &part) != nil || part.Text != "" && !part.Thought || !bodyHas(p, `"text"`)
}

// errorReply says whether a reply that came whole under a success status
// is only an error: OpenAI's or Gemini's {"error":{…}}, Anthropic's
// {"type":"error","error":{…}}, a Responses object whose error is set —
// with no reply beside it. msg is what it says (provider.APIError), and
// status what it stands for (streamStatus), as the same error said in a
// stream is read: a relay that answers OpenAI's TPM limit as a 200 fails
// as its 429 would, asked again in a moment, not as a reply that went
// through (monater on Discord).
func errorReply(body []byte) (status int, msg string, ok bool) {
	b := bytes.TrimSpace(body)
	if len(b) == 0 || b[0] != '{' {
		return 0, "", false
	}
	var v struct {
		Error      json.RawMessage `json:"error"`
		Choices    []any           `json:"choices"`
		Content    []any           `json:"content"`
		Candidates []any           `json:"candidates"`
		Output     []any           `json:"output"`
		Status     string          `json:"status"`
	}
	if json.Unmarshal(b, &v) != nil || !carries(v.Error) || len(v.Choices)+len(v.Content)+len(v.Candidates) > 0 ||
		len(v.Output) > 0 && v.Status != "failed" {
		return 0, "", false
	}
	var e struct {
		Message any `json:"message"`
		Type    any `json:"type"`
		Code    any `json:"code"`
		Status  any `json:"status"`
	}
	var said string
	if json.Unmarshal(v.Error, &said) == nil {
		if strings.TrimSpace(said) == "" {
			return 0, "", false
		}
	} else if json.Unmarshal(v.Error, &e) != nil || e.Message == nil && e.Type == nil && e.Code == nil && e.Status == nil {
		return 0, "", false
	}
	if said := namedStatusOf(withErrorType(v.Error, b)); said != 0 {
		// the error names its own status (#4855)
		return said, provider.APIError(b, "the upstream reported an error"), true
	}
	return streamStatus(string(wordsOf(b))), provider.APIError(b, "the upstream reported an error"), true
}

// namedStatus is the status an error carried under a 200 names for
// itself (#4855): its error object's own (namedStatusOf), or, as words
// alone (a reply's error text), the status they name (textStatus). 0
// when it names none.
func namedStatus(body []byte) int {
	var v struct {
		Error json.RawMessage `json:"error"`
	}
	if b := bytes.TrimSpace(body); len(b) > 0 && b[0] == '{' {
		if json.Unmarshal(b, &v) == nil && carries(v.Error) {
			return namedStatusOf(withErrorType(v.Error, b))
		}
		return 0
	}
	return textStatus(string(body))
}

// namedEventStatus is the status a well-formed stream error event names
// for itself (namedStatusOf), its response's error's first, else its own
// error's; 0 when it names none. Only carriedError read it, for an error
// in a shape its protocol's decoder can't read: an Anthropic event's
// {"type":"error","error":{"type":"permission_error","status":403,…}},
// as the agy-cli plugin ends a stream for an account Google suspended,
// was read by its words as a 502, so the account was not set aside as
// suspended and the request was sent to it again and again (plugins#1563:
// tries=10 in a minute, each a new agy session at Google).
func namedEventStatus(data string) int {
	var v struct {
		Error    json.RawMessage `json:"error"`
		Response struct {
			Error json.RawMessage `json:"error"`
		} `json:"response"`
	}
	if json.Unmarshal([]byte(data), &v) != nil {
		return 0
	}
	d := []byte(data)
	return cmp.Or(namedStatusOf(withErrorType(v.Response.Error, d)), namedStatusOf(withErrorType(v.Error, d)))
}

// namedStatusOf is the status an error object names for itself (#4855):
// a plugin that ends an OpenAI-compatible stream after its 200 can only
// say what went wrong in the frame, and the status it names there is the
// routing signal. A number 400–599 on a member of its own, status first,
// then code as Gemini's relays carry it (a string code is not a status);
// else the one its canonical type stands for (typedStatus); else the
// status its message names in words (textStatus). 0 when it
// names none, when its words say the request is too long (its overflow is
// read from the words, wherever it is said), and for magpie's own words,
// which a magpie relayed to says too (magpieSaid).
func namedStatusOf(errRaw []byte) int {
	if !carries(errRaw) {
		return 0
	}
	var e struct {
		Code    json.RawMessage `json:"code"`
		Status  json.RawMessage `json:"status"`
		Message json.RawMessage `json:"message"`
	}
	var msg string
	if json.Unmarshal(errRaw, &msg) != nil {
		if json.Unmarshal(errRaw, &e) != nil {
			return 0
		}
		json.Unmarshal(e.Message, &msg)
	}
	if magpieSaid(msg) || tooLong(http.StatusBadRequest, msg) {
		return 0
	}
	num := func(raw json.RawMessage) int {
		// a string code ("429", Zhipu's "1113") is the vendor's own
		// code, not a status: json.Number would take a quoted number
		var n json.Number
		if len(raw) == 0 || raw[0] < '0' || raw[0] > '9' || json.Unmarshal(raw, &n) != nil {
			return 0
		}
		if i, err := n.Int64(); err == nil && i >= 400 && i < 600 {
			return int(i)
		}
		return 0
	}
	for _, raw := range []json.RawMessage{e.Status, e.Code} {
		if n := num(raw); n != 0 {
			return n
		}
	}
	return cmp.Or(typedStatus(errRaw), textStatus(msg))
}

// typedStatus is the status an error's canonical type stands for
// (provider.TypedError), 0 when it names none, or names an overflow, which
// is read from the words wherever it is said, its type's among them.
func typedStatus(raw []byte) int {
	name, status := provider.TypedError(raw)
	if name == "context_length_exceeded" {
		return 0
	}
	return status
}

// typedRefusal is an error's canonical type when it says a content policy
// refused the request, "" otherwise.
func typedRefusal(raw []byte) string {
	switch name, _ := provider.TypedError(raw); name {
	case "content_policy_violation", "refusal":
		return name
	}
	return ""
}

// withErrorType is an error object with the canonical type that what it
// came in, a body or a stream's event, names beside it, as a Responses
// object does. errRaw as it is when it names its own, or none is named.
func withErrorType(errRaw json.RawMessage, from []byte) json.RawMessage {
	if len(errRaw) == 0 || errRaw[0] != '{' {
		return errRaw
	}
	name, _ := provider.TypedError(from)
	if name == "" {
		return errRaw
	}
	if own, _ := provider.TypedError(errRaw); own != "" {
		return errRaw
	}
	var e map[string]json.RawMessage
	if json.Unmarshal(errRaw, &e) != nil {
		return errRaw
	}
	e["error_type"], _ = json.Marshal(name)
	b, err := json.Marshal(e)
	if err != nil {
		return errRaw
	}
	return b
}

// httpSaid is a status an error's words name as one, "(HTTP 503)" or
// "（HTTP 503）": a plugin that can't fail its 200 any more puts its
// upstream's status in its message (mycf_711's wps-lingxi rows,
// "灵犀上游返回 AIError：AI服务异常（上游暂时不可用，可重试）（HTTP 503）").
var httpSaid = lazyre.New(`[(（]\s*HTTP\s*(429|5\d\d)\s*[)）]`)

// textStatus is the status an error's words name (httpSaid), 0 when they
// name none, or say the request is too long, or are magpie's own. Only a
// rate limit or a server's failure is read so: a 4xx a message quotes may
// be about anything it fetched, not the request.
func textStatus(msg string) int {
	if magpieSaid(msg) || tooLong(http.StatusBadRequest, msg) {
		return 0
	}
	m := httpSaid.FindStringSubmatch(msg)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

// magpieSaid says an error is in magpie's own words, not an upstream's:
// its loop guard ending a reply, an empty reply, a reasoning loop asked
// again. Said by a magpie this one relays to (a LAN peer) too, they are
// no failure of the account that answered (#4855).
func magpieSaid(msg string) bool {
	return loopGuardMessage(msg) || strings.Contains(msg, emptyReply) || strings.Contains(msg, reloopedError)
}

// withEventHeaders is an error event's error with the headers the event
// says beside it, {"type":"error","error":{…},"headers":{"retry-after":…}}
// as Codex reads them (codex-rs sse/responses.rs, parse_error_event), for
// the wait among them to be read from the failure's body
// (withCarriedWait). raw as it is when it has headers of its own, isn't
// an object, or the event says none.
func withEventHeaders(raw, headers json.RawMessage) json.RawMessage {
	h := bytes.TrimSpace(headers)
	r := bytes.TrimSpace(raw)
	if len(h) == 0 || h[0] != '{' || len(r) < 2 || r[0] != '{' || r[len(r)-1] != '}' || gjson.GetBytes(r, "headers").Exists() {
		return raw
	}
	inner := bytes.TrimSpace(r[1 : len(r)-1])
	out := append([]byte(`{"headers":`), h...)
	if len(inner) > 0 {
		out = append(append(out, ','), inner...)
	}
	return append(out, '}')
}

// streamStatus is the status an error in a stream stands for, as a vendor
// would have answered it before streaming.
func streamStatus(msg string) int {
	l := strings.ToLower(msg)
	switch {
	case strings.Contains(msg, claudeTUIErrLead):
		// magpie's own TUI refusal/startup error relayed in a stream is
		// never an upstream quota, credit, or rate-limit refusal even
		// when the quoted screen mentions a usage limit
		return http.StatusBadGateway
	case tooLong(http.StatusBadRequest, msg):
		// before the quota words: the ChatGPT backend's response.failed
		// for a Codex conversation past the model's window says
		// "context_length_exceeded", whose "exceeded" read as a rate
		// limit, and the same request was sent again and again (#1944)
		return 400
	case originGuess.MatchString(msg):
		// a CDN's page for the server behind it failing (Cloudflare's
		// "This typically indicates the origin is overloaded or
		// misconfigured", #10287): its bad gateway, not a vendor
		// overloaded, nor its "invalid … response" a request at fault
		return http.StatusBadGateway
	case strings.Contains(l, "overloaded"):
		return 529
	case demanded(wordsOf([]byte(msg))):
		// the vendor too busy for anyone just now ("We're experiencing
		// high demand right now … or upgrade to a monthly subscription"),
		// as overloaded, never a 402 (煮酒 on Discord, 12-07)
		return 529
	case creditWords.Match(wordsOf([]byte(msg))) && !strings.Contains(l, "rate"):
		// the words without a plugin's own (pluginGloss): AutoClaw's
		// "credits route" is how the plugin checked the sign-in
		return 402
	case strings.Contains(l, "rate_limit"), strings.Contains(l, "rate limit"), strings.Contains(l, "too many"), quotaSaid(msg):
		return 429
	case unservedWords.MatchString(msg):
		return 400
	case strings.Contains(l, "invalid"), strings.Contains(l, "context_length"), strings.Contains(l, "too long"):
		return 400
	}
	return 502
}

// pinTo is cands narrowed to the account a request names in AccountHeader
// (its user, or its id in the routing trace), and pl with them. Nothing
// else is tried in its place: a caller that names one account asks about
// that one. The error says why none is left: no such account, one that
// doesn't list the model, or one resting. A name that isn't ASCII comes
// percent-encoded (pinnedName), and matches as written or decoded.
//
// One the user turned off is found too, when no account routing plans is
// named (pinOff): it is sent the request alone, as Test on account…
// sends one a test (tmr11235 on X: a plugin testing an account before it
// is turned on). offOK is false for a caller held to limits (keyHolds,
// accountHolds), which is told no rather than reaching it.
//
// sc is what the caller may be told and use (pinScopeOf): an account it
// may not be told of is said as the request named it, and left out of the
// list of those there are; one it may not use is answered as no such
// account, so naming one finds out nothing of it. nil is everything.
func pinTo(raw string, cands []candidate, pl planned, from provider.Protocol, offOK bool, sc *pinScope) ([]candidate, planned, int, string) {
	want := pinnedName(raw)
	told, uses := sc.told, sc.uses
	name := func(w Weighed) string {
		if told(w) {
			return w.shown()
		}
		return strconv.Quote(want)
	}
	// notFound is the answer for no such account, naming those the caller
	// may be told of: also the one for an account it may not be told of,
	// so a held key learns nothing of one by naming it
	notFound := func() string {
		// each as the header takes it, with the name the user gave it beside
		var have, said []string
		for _, w := range append(slices.Clone(pl.order), pl.left...) {
			if (w.Kind == "account" || w.Kind == "key") && w.Who != "" && told(w) && !slices.Contains(have, w.Who) {
				have = append(have, w.Who)
				s := w.Who
				if n := w.shown(); n != w.Who {
					s += " (" + n + ")"
				}
				said = append(said, s)
			}
		}
		msg := fmt.Sprintf("%s: no account %q serves this model", AccountHeader, want)
		if len(said) > 0 {
			msg += "; its accounts are " + strings.Join(said, ", ")
		}
		return msg
	}
	// by its stable id too, as AccountsPath lists it: "<provider>/<id>",
	// or the id alone; a key so, whatever it is named
	targets := pinTargets(want, append(slices.Clone(pl.order), pl.left...))
	match := func(w *Weighed, c *candidate) bool {
		return strings.EqualFold(want, w.Who) || want == w.ID || strings.EqualFold(raw, w.Who) || raw == w.ID || pinnedBy(targets, *w, c)
	}
	var out []candidate
	var order []Weighed
	var rests []string
	for i := range min(len(cands), len(pl.order)) {
		c, w := &cands[i], &pl.order[i]
		if !match(w, c) {
			continue
		}
		r, ok := restOf(c.restKey())
		if !ok && c.restID() != c.restKey() {
			r, ok = restOf(c.restID())
		}
		if ok {
			if told(*w) {
				rests = append(rests, fmt.Sprintf("%s rests until %s (%s)", c.label(), r.Until.Format(time.RFC3339), r.Why))
			} else {
				rests = append(rests, fmt.Sprintf("%q rests until %s", want, r.Until.Format(time.RFC3339)))
			}
			continue
		}
		out, order = append(out, cands[i:i+1]...), append(order, pl.order[i:i+1]...)
	}
	if len(out) > 0 {
		return out, planned{order: order}, 0, ""
	}
	if len(rests) > 0 {
		return nil, pl, http.StatusTooManyRequests, AccountHeader + ": " + strings.Join(rests, "; ") + "; no other account is tried in its place"
	}
	// an account or key the user's own list in magpie leaves the model
	// out of (provider.AccountServes) is told so, and where to change it:
	// the plan's wording sent a user to the vendor's plan for a list
	// magpie kept (#8603)
	localList := func(w Weighed) string {
		return fmt.Sprintf("%s: %s's own list of models in magpie leaves out %s. Add it in Providers → the account's Models, or with magpie provider account-models %s", AccountHeader, name(w), w.Model, w.Provider)
	}
	for _, w := range pl.left {
		if !match(&w, nil) {
			continue
		}
		switch {
		case !uses(w):
			return nil, pl, http.StatusNotFound, notFound()
		case w.Held:
			return nil, pl, http.StatusForbidden, fmt.Sprintf("%s: the gateway key may not use %s's account", AccountHeader, name(w))
		case w.Capped > 0 && told(w):
			msg, _ := cappedError(w.Model, toldTo(sc != nil && sc.keyed, []Weighed{w}), time.Now())
			return nil, pl, http.StatusTooManyRequests, AccountHeader + ": " + msg + "; no other account is tried in its place"
		case w.Capped > 0:
			return nil, pl, http.StatusTooManyRequests, fmt.Sprintf("%s: %s is past the cap magpie sets on it; no other account is tried in its place", AccountHeader, name(w))
		case w.Barred:
			return nil, pl, http.StatusBadRequest, localList(w)
		default:
			return nil, pl, http.StatusBadRequest, fmt.Sprintf("%s: %s's plan doesn't list %s", AccountHeader, name(w), w.Model)
		}
	}
	if c, w, found := pinOff(raw, want, targets, cands, pl, from); found {
		switch {
		case !uses(w):
			return nil, pl, http.StatusNotFound, notFound()
		case !offOK:
			return nil, pl, http.StatusForbidden, fmt.Sprintf("%s: %s is turned off in magpie, and a gateway key held to limits doesn't send to an account that is off", AccountHeader, name(w))
		case w.Unlisted:
			return nil, pl, http.StatusBadRequest, localList(w)
		}
		w.Unlisted = false
		return []candidate{c}, planned{order: []Weighed{w}}, 0, ""
	}
	return nil, pl, http.StatusNotFound, notFound()
}

// pinnedName is the account AccountHeader names, raw as the request sent
// it. A header value is ASCII on the wire, and fetch refuses to send one
// that isn't, so a user named in other letters (北冥, plugins#615) is sent
// percent-encoded (encodeURIComponent): it is read back decoded. A value
// that isn't a valid encoding of UTF-8 is the name as written.
func pinnedName(raw string) string {
	if !strings.Contains(raw, "%") {
		return raw
	}
	if d, err := url.PathUnescape(raw); err == nil && utf8.ValidString(d) {
		return strings.TrimSpace(d)
	}
	return raw
}

// unservedTry says c's try failed as the vendor refusing the model as one
// it doesn't serve the account or key (modelRefused, codeAssistModelMissing):
// what restAfterMarked rests for that model alone.
func unservedTry(c *candidate, status int, body []byte) bool {
	return failure(status, body) == failOther && (modelRefused(status, body) || codeAssistModelMissing(c.p, status, body))
}

// unlistedNext takes out of a plan's unlisted accounts (planned.unlisted,
// their rows in ws) those of key, "<provider>/<model>", not resting for the
// model: the next ones asked once the accounts whose own list has the model
// refused it as one they don't serve. The rest are returned too, for
// none to be asked twice.
func unlistedNext(cs []candidate, ws []Weighed, key string) (next []candidate, nextW []Weighed, restCs []candidate, restWs []Weighed) {
	for i, c := range cs {
		_, resting := c.resting()
		if c.p.ID+"/"+c.model != key || resting {
			restCs = append(restCs, c)
			if i < len(ws) {
				restWs = append(restWs, ws[i])
			}
			continue
		}
		next = append(next, c)
		if i < len(ws) {
			w := ws[i]
			w.Unlisted = false // asked, after those that list the model
			nextW = append(nextW, w)
		}
	}
	return next, nextW, restCs, restWs
}

// askUnlisted moves the rows of the unlisted accounts asked next (ws) from
// a route's left to its order, after the row of c, the one that refused
// the model: the Routing page has them asked, not "unlisted, skipped".
func askUnlisted(order, left []Weighed, c *candidate, ws []Weighed) ([]Weighed, []Weighed) {
	asked := make(map[string]bool, len(ws))
	for _, w := range ws {
		asked[w.ID+"/"+w.Model] = true
	}
	left = slices.DeleteFunc(slices.Clone(left), func(w Weighed) bool { return w.Unlisted && asked[w.ID+"/"+w.Model] })
	at := slices.IndexFunc(order, func(w Weighed) bool { return w.ID == c.rest && w.Model == c.model })
	if at < 0 {
		return append(slices.Clip(order), ws...), left
	}
	return slices.Concat(order[:at+1], ws, order[at+1:]), left
}
