package gateway

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/memdistill"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// agentHeld holds each request of an agent set to use one account or key
// of some providers (provider.AgentAccounts, nb5p on Discord: Claude Code
// on one key of a relay, Codex on another, for the relay's dashboard to
// show each one's use) to those, by the rule a routing group's accounts
// hold it (access.Identity.HeldToAgent). Every route that picks an
// account asks the one identity — chat, responses, messages,
// count_tokens, the fallbacks — so each holds it alike: a provider set
// for the agent is served by that account or key alone, and while it
// rests or is off the request goes on to the model's fallbacks, never to
// the provider's other keys; every other provider serves as before. The
// models the agent sees are its usual ones. The native route takes the
// account itself (nativeAgentAccount).
//
// It is also where a request's masking is settled (agentRedacted): the
// key's own and its agent's, before the native route goes its way, so
// every route reads the one Identity.Redact.
func agentHeld(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = agentRedacted(r)
		if strings.HasPrefix(r.URL.Path, NativePath) {
			next.ServeHTTP(w, r)
			return
		}
		// who the request is before its agent's hold or a group's, for
		// magpie's own asks made while serving it (ownHeld)
		ctx := context.WithValue(r.Context(), beforeAgentKey{}, access.Caller(r.Context()))
		agent := heldAs(r)
		set := agentAccounts(agent)
		if len(set) == 0 {
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}
		who := access.Caller(ctx).HeldToAgent(agent, set)
		next.ServeHTTP(w, r.WithContext(access.WithIdentity(ctx, who)))
	})
}

// agentRedacted is r with its masking settled from its key's and its
// agent's own (access.RedactFor has the order; rgb_cn on X: one agent
// masked, another not), r itself when that changes nothing. The agent is
// the one usage counts r as (callerOf), by the id its lists are kept by,
// so a Claude Code config folder and a WSL distro's agent are masked as
// the agent's page sets. magpie's own asks made while serving r (search,
// image descriptions, a routing group's classifier and decision models)
// keep r's context, so they are masked as r is.
func agentRedacted(r *http.Request) *http.Request {
	who := access.Caller(r.Context())
	if who.Redact == access.RedactOn {
		return r // nothing masks more
	}
	c := callerOf(r)
	mode := access.AgentRedact(c.agent)
	if mode == "" {
		return r
	}
	own := (who.KeyID == "" || who.Default) && c.via == "" && ownComputer(r)
	v := access.RedactFor(who.Redact, mode, own)
	if v == who.Redact {
		return r
	}
	who.Redact = v
	return r.WithContext(access.WithIdentity(r.Context(), who))
}

// OwnAgent is the agent magpie's own requests are held as (nb5p on
// Discord: Claude Code and Codex each on a relay key of their own, and
// magpie's own requests, tidying memory among them, on a third): the
// editor's Accounts by agent sets it as "Magpie's own requests", and
// every one of them is held to its accounts by the one rule an agent's
// are (HeldToAgent). They are
//   - Memory reading and tidying conversations (memdistill.Agent's
//     token, through the Handler: holdAgent),
//   - the classifier and decision models a routing group asks (askWaited
//     for those asked at their own API, askChat through serve),
//   - web search, by a model (searchWith) and by a plan's own search
//     service (ownAccountOn: Kimi Code's, ChatGPT's, WorkBuddy's; GLM's
//     keys, glmSearch), the conversation's own provider's too,
//   - image descriptions for a model that can't see (vision),
//   - a request a magpie makes of its own, as "magpie" (usage.AgentOf),
//     the Library market's description translations among them
//     (translateAbout in internal/gui).
//
// Not theirs: the advisor (the agent named its model, and it is asked as
// the agent), Codex's own titles, summaries and compaction, an image an
// agent's tool draws, a Settings check (it checks the route an agent's call
// takes), and a page's or a tool's own agent (artifacts, billion-context).
const OwnAgent = "magpie"

// TranslateAgent and GroupDraftAgent are the User-Agents of two of
// magpie's own asks sent as OwnAgent, so a row says what it was for
// (callKind: usage.KindTranslate, usage.KindGroupDraft). Mikael on
// Discord saw six requests from "magpie" in ten seconds and couldn't
// tell that the Plugins page's descriptions were being translated.
// magpiesOwn keeps either from reaching a vendor.
const (
	TranslateAgent  = "magpie-translate/1"
	GroupDraftAgent = "magpie-group-draft/1"
)

// holdAgent is the agent whose accounts hold a request of agent: magpie's
// own requests are held as OwnAgent, whichever name they are counted by.
func holdAgent(agent string) string {
	if agent == memdistill.Agent {
		return OwnAgent
	}
	return agent
}

// heldAs is the agent whose accounts hold r (holdAgent): Claude Code's
// in a config folder of its own is held as the folder's row
// (claudeFolderOf), which Accounts by agent sets apart (agentAccounts).
func heldAs(r *http.Request) string {
	agent := holdAgent(callerOf(r).agent)
	if agent == "claude" {
		if f := claudeFolderOf(r); f != "" {
			return f
		}
	}
	return agent
}

// agentAccounts is the accounts and keys agent is set to use
// (provider.AgentAccounts). A Claude Code config folder's row
// (claude#<name>) has its own, and Claude Code's on every provider it
// sets none on: a folder no one set is held as Claude Code is, as it was
// while every folder sent the plain token.
func agentAccounts(agent string) []string {
	own := provider.AgentAccounts(agent)
	if !claudeFolderID(agent) {
		return own
	}
	set := slices.Clone(own)
	for _, a := range provider.AgentAccounts("claude") {
		pid := entryProvider(a)
		if !slices.ContainsFunc(own, func(o string) bool { return entryProvider(o) == pid }) {
			set = append(set, a)
		}
	}
	return set
}

// entryProvider is the provider of an AgentAccounts entry,
// "<provider>/<ref>" (access's cutEntry).
func entryProvider(a string) string {
	if i := strings.LastIndex(a, "/"); i > 0 {
		return a[:i]
	}
	return a
}

// agentShown is agent as a message names it: a Claude Code config
// folder's row as the Agents page does, Claude Code · <name>.
func agentShown(agent string) string {
	if name, ok := strings.CutPrefix(agent, "claude#"); ok && claudeFolderID(agent) {
		return usage.AgentName("claude") + " · " + name
	}
	return usage.AgentName(agent)
}

// beforeAgentKey keeps who a request is before agentHeld held it to its
// agent's accounts.
type beforeAgentKey struct{}

// ownAsked says r is one of magpie's own asks made in process while it
// serves an agent's request, which reach serve past the Handler's chain.
func ownAsked(r *http.Request) bool {
	switch r.UserAgent() {
	case RouterAgent, SearchAgent, VisionAgent:
		return true
	}
	return false
}

// ownCall says r is a request magpie makes of its own rather than an
// agent's: one held as OwnAgent, or one made in process for an agent's
// request, a review and an advisor's too, which goes as that agent. An
// agent's request another magpie passed on is that agent's (ruleAgentOf),
// though a User-Agent of magpie's sent it here. An image read or a search
// made there for an agent's request comes as the agent's, and can't be
// told from it.
func ownCall(r *http.Request) bool {
	return ownReview(r) || holdAgent(ruleAgentOf(r)) == OwnAgent
}

// ownIdentity is who magpie's own ask made for ctx's request is, and
// whether OwnAgent is set to some accounts: the request's identity
// before its agent's hold (a gateway key's accounts and limits still
// hold it), held to OwnAgent's accounts instead. With none set it is the
// request's identity as it is.
func ownIdentity(ctx context.Context) (access.Identity, bool) {
	set := provider.AgentAccounts(OwnAgent)
	if len(set) == 0 {
		return access.Caller(ctx), false
	}
	return beforeAgent(ctx).HeldToAgent(OwnAgent, set), true
}

// beforeAgent is ctx's identity before agentHeld held it to its agent's
// accounts, its identity when it went through no agentHeld.
func beforeAgent(ctx context.Context) access.Identity {
	if who, ok := ctx.Value(beforeAgentKey{}).(access.Identity); ok {
		return who
	}
	return access.Caller(ctx)
}

// ownHeld is r held as OwnAgent when it is one of magpie's own asks
// (ownAsked) and OwnAgent is set to some accounts; r otherwise.
func ownHeld(r *http.Request) *http.Request {
	if !ownAsked(r) {
		return r
	}
	who, ok := ownIdentity(r.Context())
	if !ok {
		return r
	}
	return r.WithContext(access.WithIdentity(r.Context(), who))
}

// ownAccountOn is p on the account or key OwnAgent is set to use on it,
// for magpie's own ask a plan's own service answers with p's key itself
// (a Kimi Code plan's or a ChatGPT account's search): p itself when none
// is set; false when the one set is off, so the ask goes to no other.
func ownAccountOn(p provider.Provider) (provider.Provider, bool) {
	return agentAccountOn(OwnAgent, p)
}

// nativeAgentAccount is p on the account or key r's agent is set to use
// on it (agentHeld), p itself when none is set or p no longer has it.
func nativeAgentAccount(r *http.Request, p provider.Provider) provider.Provider {
	q, _ := agentAccountOn(heldAs(r), p)
	return q
}

// agentAccountOn is p on the account or key agent is set to use on it,
// and true; p itself and true when none is set or p no longer has it;
// p and false when the one set is off.
func agentAccountOn(agent string, p provider.Provider) (provider.Provider, bool) {
	ref := agentRef(agent, p.ID)
	if ref == "" || strings.EqualFold(p.AccountID(), ref) {
		return p, true
	}
	for _, k := range p.KeysOn() {
		if strings.EqualFold(provider.KeyID(k.Key), ref) {
			return p.WithKey(k), true
		}
	}
	for _, a := range p.AccountsOn() {
		if strings.EqualFold(a.Provider.AccountID(), ref) {
			return a.Provider, true
		}
	}
	return p, false
}

// agentRef is the account's or key's id agent is set to use on provider
// pid, "" for none.
func agentRef(agent, pid string) string {
	if agent == "" {
		return ""
	}
	ref := ""
	for _, a := range agentAccounts(agent) {
		if id, ok := strings.CutPrefix(a, pid+"/"); ok {
			ref = id
		}
	}
	return ref
}

// errOwnAccountOff is magpie's own ask of a plan's own service while the
// account or key magpie's own requests are set to use on it is off.
func errOwnAccountOff(p provider.Provider) error {
	return cantServe{fmt.Errorf("%s: the account or key magpie's own requests are set to use is off (the provider's settings in magpie, Advanced, Accounts by agent)", p.Name)}
}
