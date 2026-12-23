package gateway

import (
	"cmp"
	"log"
	"net/http"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// movedDshCompact is the reason DSH's compaction went on the model set for
// it (provider.DshCompactModel) rather than the one it asked for.
const movedDshCompact = "dsh-compact"

// movedDshCompactRested is the reason DSH's compaction went on the same
// model from another provider: the one it asked for rests out of its
// limit (dshCompactElsewhere).
const movedDshCompactRested = "dsh-compact-rested"

// movedDshCompactFits is the reason DSH's compaction went on another
// model of DSH's list: its provider is out of its limit and no other
// provider serves that model (dshCompactElsewhere).
const movedDshCompactFits = "dsh-compact-fits"

func isDshAgent(agent string) bool {
	return agent == "dsh" || agent == "ds-bot" || agent == "dsh-desktop"
}

// dshCompactTo is the model a DeepSeek Harness compaction (kind, as
// serve recorded it: DSH's mark, or its compaction ask on a route that
// sends no mark) goes on: the one set for DSH's compactions, "" to leave
// it on asked. A switch away from a model whose provider is out of its
// limit compacts on that model first, and failed there (#5395). The model
// set must be enabled, served by its exact id and allowed to the gateway
// key; when it isn't, the compaction goes on as asked and the log says
// why. The cheap checks come first, so an unset model costs a held
// settings read.
func dshCompactTo(r *http.Request, agent, kind, asked string) string {
	if !isDshAgent(agent) || kind != KindCompact {
		return ""
	}
	to := provider.DshCompactModel()
	if to == "" || to == asked {
		return ""
	}
	if why := compactRefused(r, to); why != "" {
		log.Printf("gateway: DeepSeek Harness's compaction stays on %s, not %s: %s", asked, to, why)
		return ""
	}
	return to
}

// compactRefused says why a compaction can't be put on to, a model or
// routing group: disabled, not served by that exact id, or not the
// gateway key's to use; "" when it can.
func compactRefused(r *http.Request, to string) string {
	if _, off := idOff(to); off {
		return "it is disabled in magpie"
	}
	if w := provider.Unserved(to); w != "" {
		return w
	}
	if who, held := keyHolds(r); held || withGatewayKey(r) {
		g, ms, isGroup := provider.FindGroup(to)
		p, model, ok := provider.Resolve(to)
		if isGroup && !groupGiven(r, who, held, g, ms) || held && !isGroup && (!ok || !modelAllowed(who, p, model)) {
			return "the gateway key may not use it"
		}
	}
	return ""
}

// dshCompactElsewhere is the model a DeepSeek Harness compaction asked on
// asked goes on instead, and why, "" to leave it, when every account of
// asked's provider is out of its limit (compactOut). DSH compacts on the
// session's previous model before a switch to one with a smaller window,
// and fails the switch when that compaction is refused, so the model
// switched to was never asked. First the same model (as magpie's found
// groups merge models, provider.AutoGroupOf) from another provider that
// isn't out, the largest window first (qtwaiter on X: WorkBuddy's
// deepseek-v4.1-flash out of its rate, "Cannot switch to magpie/trae-cn/
// deepseek-v4.1-flash: context compaction failed: 429 ... WorkBuddy").
// Else the first model of DSH's own list, in its order, from another
// provider that isn't out and whose window holds the conversation
// (dshCompactFits; 0xBCD18E on X: Kimi Code out of its usage, a switch to
// another provider's model failed on Kimi's 429, and no other provider
// serves Kimi's model). Without magpie DSH's own DeepSeek routes all have
// 1M windows and never compact on a switch. A routing group's request is
// left: the group already goes past a resting member. The cheap checks
// come first: only a DSH compaction on a provider that is out reads the
// served list.
func (s *Server) dshCompactElsewhere(r *http.Request, agent, kind, asked string, body []byte, from provider.Protocol) (string, string) {
	if !isDshAgent(agent) || kind != KindCompact {
		return "", ""
	}
	if _, _, isGroup := provider.FindGroup(asked); isGroup {
		return "", ""
	}
	p, model, ok := provider.Resolve(asked)
	if !ok || !s.compactOut(p, model, from) {
		return "", ""
	}
	key := provider.AutoGroupOf(p.ID, model)
	best, window := "", -1
	for _, e := range provider.Served() {
		if e.Group != "" || e.Provider.ID == p.ID || e.Context <= window || provider.AutoGroupOf(e.Provider.ID, e.Model) != key {
			continue
		}
		if compactRefused(r, e.ID) != "" || s.compactOut(*e.Provider, e.Model, from) {
			continue
		}
		best, window = e.ID, e.Context
	}
	if best != "" {
		return best, movedDshCompactRested
	}
	if m := s.dshCompactFits(r, agent, p.ID, body, from); m != "" {
		return m, movedDshCompactFits
	}
	log.Printf("gateway: DeepSeek Harness's compaction stays on %s, out of its limit: no other provider serves %s, and no model of its list from another provider holds the conversation", asked, model)
	return "", ""
}

// dshCompactFits is the first model of agent's list (as the agent is
// offered it, in its order) from a provider other than out that can take
// a compaction of body: allowed to the key, not out of its limit itself,
// and with a window known to hold body's tokens with room for the
// summary. A routing group of the list counts by its own window; it goes
// past a resting member by itself. A model Amazon Bedrock may refuse for
// the account's data retention mode, or that was found since the preset was
// written (AWSMayRefuse), is taken only when no other does. "" when none
// does.
func (s *Server) dshCompactFits(r *http.Request, agent, out string, body []byte, from provider.Protocol) string {
	need := tokensOf(string(body))
	need += need/8 + 8192
	shown, _ := provider.CatalogFor(agent)
	last := ""
	for _, e := range provider.PickOrder(agent, shown) {
		if e.Context < need || e.Group == "" && (e.Provider == nil || e.Provider.ID == out) {
			continue
		}
		if compactRefused(r, e.ID) != "" {
			continue
		}
		if e.Group == "" && s.compactOut(*e.Provider, e.Model, from) {
			continue
		}
		if e.Group == "" && e.Provider.AWSMayRefuse(e.Model) {
			last = cmp.Or(last, e.ID)
			continue
		}
		return e.ID
	}
	return last
}

// compactOut says whether every candidate a request for p's model would
// try rests out of its allowance, its credit or its rate, till a time
// not come yet. It is allResting without the early ask a guessed rest
// gets (Rest.asksAt): that ask finds out whether the key is back, which
// a compaction that fails the user's switch is no request to find out
// with.
func (s *Server) compactOut(p provider.Provider, model string, from provider.Protocol) bool {
	if s.allResting(p, model, from) {
		return true
	}
	cs := s.candidates(p, model, from)
	now := time.Now()
	for _, c := range cs {
		rest, ok := restingOf(c)
		if !ok || rest.there || rest.Why != failQuota && rest.Why != failCredit && rest.Why != failRate || !now.Before(rest.Until) {
			return false
		}
	}
	return len(cs) > 0
}

// allResting says whether every candidate a request for p's model would
// try rests out of its limit, so it would be answered with the refusal
// held for it (quotaHeld, timedHeld, unservedHeld) without asking anyone.
func (s *Server) allResting(p provider.Provider, model string, from provider.Protocol) bool {
	cs, pl := s.plan(p, model, from)
	cs, _ = alikeLeft(cs, pl, time.Now()) // as serve asks them
	if _, _, ok := quotaHeld(cs); ok {
		return true
	}
	if _, _, ok := timedHeld(cs); ok {
		return true
	}
	_, _, ok := unservedHeld(cs)
	return ok
}
