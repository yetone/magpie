package gateway

import (
	"cmp"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// isMemoryKind: a call Codex makes to write or consolidate its memories,
// however it names one (usage.PurposeOf's memory_consolidation).
func isMemoryKind(kind string) bool {
	return usage.PurposeOf(kind) == "kind:memory_consolidation"
}

// codexTurnKey is whose turns codexTurns holds: the agent recorded and the
// gateway key it came with, so a Codex on another computer (its own key,
// #742's Codex-BWG and Codex-R4S) is told apart from this one's.
func codexTurnKey(r *http.Request, who string) string {
	return who + "\x00" + access.Caller(r.Context()).KeyID
}

// rememberCodexTurn keeps the model a turn of Codex's own conversation
// was asked on, one magpie serves, for its memory calls.
func (s *Server) rememberCodexTurn(r *http.Request, who, agent, kind, asked string) {
	if agent != "codex" || kind != "" {
		return
	}
	s.codexTurns.Store(codexTurnKey(r, who), asked)
	// codexBackend already saw the bare name. The codex/ added to route
	// it through the accounts or their fallbacks isn't a model the user
	// picked for the conversation's side turns (#11670).
	if picked, _ := r.Context().Value(pickedKey{}).(bool); picked || handedOnOf(r) != nil {
		return
	}
	// and by its conversation, for a memory call that raced it
	// (codexMemoryStandIn)
	s.codexLeads.saw(r, kind, asked)
}

// isReviewCall: Codex's auto-review of an approval (the guardian), which
// it asks for on codex-auto-review, the reviewer model of OpenAI's, when
// its list has that or names it as a model's auto_review_model_override.
func isReviewCall(kind, asked string) bool {
	return kind == "guardian" || asked == "codex-auto-review"
}

// freeOnChatGPT says whether a call on model by a ChatGPT account on plan
// is free (provider.ChatGPTReviewFree, which the Usage page's prices
// follow too).
func freeOnChatGPT(model, plan string) bool { return provider.ChatGPTReviewFree(model, plan) }

// codexMemoryStandIn is the model a Codex memory call goes to when magpie
// knows none by the name it came with (#742): Codex writes and
// consolidates its memories on models of its own (memories.extract_model
// and consolidation_model; by default gpt-6-luna and gpt-6.1-terra from
// Codex 0.167.0, gpt-5.6-luna and gpt-5.6-terra before) by
// their bare names, whatever it is set to, so with magpie as its provider
// every one was turned away as an unknown model before it was routed. It
// goes to the model that Codex's own turns go to — the last one it had
// answered here, else the last in the ledger (a week back) from the same
// agent with the same key — so it is routed, and in the views, as the
// memory call it is. Its auto-review (isReviewCall) goes there too when
// Codex's config names no model magpie serves (StandIn): Codex reviews on
// the conversation's model when it has no reviewer, and a Codex whose
// config magpie doesn't read as its own — on magpie through another
// provider table or a profile, under a CODEX_HOME of its own, or on
// another computer — was answered 404 "magpie knows no model
// \"codex-auto-review\"" (Adam on Discord). "" for any other call, a model
// magpie serves, or a Codex that has had no turn answered here.
//
// Codex starts its memories with each turn of a conversation, so a memory
// call can come before the turn it was started with, the first after the
// model was switched: it is read after that turn, as the app's titles are
// (codexLeads.sideOf, beside), not on the model switched away from
// (cybercaius on Discord).
//
// why is the move's reason for the trace: movedCodexFollow for a bare
// default magpie serves that went on the conversation's model instead,
// movedCodexTurn for a model magpie doesn't serve.
//
// came is the name as the call sent it, asked where serve has it going by
// now: a bare name magpie serves is already a group it found or Codex's own
// subscription there (ownFirst, keyGroupFor), which is not the user naming
// that provider.
func (s *Server) codexMemoryStandIn(r *http.Request, who, agent, kind, came, asked string, body []byte) (to, why string) {
	if agent != "codex" || !isMemoryKind(kind) && !isReviewCall(kind, asked) {
		return "", ""
	}
	if _, _, ok := provider.Resolve(asked); ok {
		// A memory call on one of Codex's own bare defaults that a
		// provider of magpie's happens to serve under the same name:
		// the name is Codex's own, not a pick of that provider's model,
		// and the account it resolves to may refuse the model outright
		// (400, three tries, the memory lost, #4765). With Codex's
		// config naming no model for its memories, the call follows the
		// conversation's, as it does on the ChatGPT backend's path
		// (codexFollowTo). "" keeps it where the name resolves: any
		// other call, the config's own pick, a call whose config magpie
		// can't read, or no conversation of magpie's to follow.
		//
		// A "provider/model" id is never one of Codex's defaults, which
		// are bare: it is the user's pick in memories.extract_model or
		// consolidation_model, and goes as it came, whatever the config
		// here says — a Remote magpie can't read the Codex config on the
		// computer the call came from, and a Codex on a profile or a
		// CODEX_HOME of its own has its config elsewhere too (#5413).
		// It is read from the name as it came: read from asked, a bare
		// gpt-6.1-terra already put on the group magpie found for it, or
		// on Codex's own subscription, passed for such a pick, and the
		// memories of a conversation on the subscription went to a relay,
		// or a relay conversation's to the subscription (JJasonsun,
		// #11625, #11624).
		if !isMemoryKind(kind) || namedByUser(came, asked) || CodexSideSet == nil || CodexSideSet("memories") {
			return "", ""
		}
		to := s.servedSession(r, s.codexMemoryLead(r, came, body))
		if to == "" || to == asked {
			return "", ""
		}
		return s.codexMemoryOn(r, to, came, movedCodexFollow)
	}
	// a memory call stays on the model asked for when the conversation's
	// provider serves it too (codexMemoryOn)
	turn := func(m string) (string, string) {
		if isMemoryKind(kind) {
			return s.codexMemoryOn(r, m, asked, movedCodexTurn)
		}
		return m, movedCodexTurn
	}
	if isMemoryKind(kind) {
		if m := s.codexLeads.sideOf(r, body, true); m != "" && m != asked {
			if _, _, ok := provider.Resolve(m); ok {
				return turn(m)
			}
		}
	}
	key := codexTurnKey(r, who)
	if m, ok := s.codexTurns.Load(key); ok {
		if m, _ := m.(string); m != "" && m != asked {
			if _, _, ok := provider.Resolve(m); ok {
				return turn(m)
			}
		}
	}
	keyID := access.Caller(r.Context()).KeyID
	var last usage.Record
	usage.Visit(time.Now().Add(-7*24*time.Hour), func(rec usage.Record) {
		if rec.Agent != who || rec.CallerKeyID != keyID || rec.Kind != "" || rec.Rejected || rec.IsReported() || !rec.Answered() || rec.Requested == "" {
			return
		}
		if rec.Time.After(last.Time) {
			last = rec
		}
	})
	m := last.Requested
	if id, ok := provider.GroupFor(m); ok {
		m = id
	}
	if m == "" || m == asked {
		return "", ""
	}
	if _, _, ok := provider.Resolve(m); !ok {
		return "", ""
	}
	return turn(m)
}

// codexMemoryLead is the model the conversation of a memory call that came
// asking for a bare name is on (codexLeads.sideOf, beside), and before any
// turn has come through a gateway just started, the one Codex's config is
// set to with magpie as its provider (StandIn, whose agent.codexStandIn
// reads it; CodexSideModel, which servedSession falls back on, is for a
// Codex signed in to ChatGPT and has none then). Codex consolidates its
// memories as it starts, so that call may be the first one: with the config
// on codex/gpt-6.3-astra its bare gpt-6.1-terra went to a group of relays,
// and with it on a group of relays its gpt-6-luna to the subscription
// (JJasonSun, #11624). Only for a Codex on this computer: another's config
// isn't the one read here.
func (s *Server) codexMemoryLead(r *http.Request, came string, body []byte) string {
	lead := s.codexLeads.sideOf(r, body, true)
	if lead == "" && StandIn != nil && local(r) {
		lead = StandIn("codex", came)
	}
	return lead
}

// namedByUser says a model a call came asking for, going on asked now, is
// the user's own pick: a provider or a group by its id, or a group of the
// user's by its bare name. A bare name that is a group magpie found is not.
func namedByUser(came, asked string) bool {
	if strings.Contains(came, "/") {
		return true
	}
	g, _, ok := provider.FindGroup(asked)
	return ok && !foundGroup(g)
}

// codexMemoryOn is where a Codex memory call that asked for one of
// Codex's own models by its bare name goes, its conversation on to, a
// model of magpie's: the model asked for from to's provider when that
// provider serves it too, with no move to say (why ""), else to, said by
// why. Ben_hard on Discord: the conversation on GPT-6.3 Astra of a
// ChatGPT account, which serves gpt-6-luna as well, each memory extraction
// (gpt-6-luna at low effort, up to ~181K tokens uncached) went on Astra
// instead, over $0.5 a call. The move is for a provider that can't serve
// Codex's own model (#742, #4765); one that can is asked for it. A
// provider/model id asked for, a provider without it, or that model
// switched off or held from the caller's key, and the call goes on to.
//
// A conversation on a group has the providers of the group's members, in
// their order: the first that serves the model asked for, one out of its
// limit after the others. Only the first member was looked at before, so a
// group whose first provider lacks Codex's small model had every memory
// call on the conversation's own.
//
// With no provider of the conversation's serving it, the stand-in the user
// set for Codex's small model comes before to (codexSmallFor), said by
// movedCodexSmall.
func (s *Server) codexMemoryOn(r *http.Request, to, asked, why string) (string, string) {
	if asked == "" || strings.Contains(asked, "/") {
		return to, why
	}
	out := ""
	for _, p := range lanesOf(to) {
		if p.ID == "" || !provider.ServesModel(p, asked) {
			continue
		}
		on := s.servedSession(r, p.ID+"/"+asked)
		if on == "" {
			continue
		}
		if !s.compactOut(p, asked, provider.Responses) {
			return on, ""
		}
		out = cmp.Or(out, on)
	}
	if out != "" {
		return out, ""
	}
	if m := codexSmallFor(r, to, asked); m != "" {
		return m, movedCodexSmall
	}
	return to, why
}

// codexSmallFor is the stand-in the user set for Codex's small model
// (provider.CodexSmallModel), for a side call whose conversation, on to,
// has no provider that serves asked; "" with none set, or one that can't
// be used, which the log says. JJasonsun, #11705: a relay with only the big
// model had every memory extraction on it, 180K tokens uncached.
func codexSmallFor(r *http.Request, to, asked string) string {
	m := provider.CodexSmallModel()
	if m == "" || m == to {
		return ""
	}
	if w := compactRefused(r, m); w != "" {
		log.Printf("gateway: Codex's %s isn't put on %s, the stand-in for its small model: %s", asked, m, w)
		return ""
	}
	return m
}

// lanesOf are the providers a conversation on to is served by: a group's
// members' in their order, each once, else to's own.
func lanesOf(to string) []provider.Provider {
	if _, ms, ok := provider.FindGroup(to); ok && len(ms) > 0 {
		var ps []provider.Provider
		seen := map[string]bool{}
		for _, m := range ms {
			if !seen[m.Provider.ID] {
				seen[m.Provider.ID] = true
				ps = append(ps, m.Provider)
			}
		}
		return ps
	}
	if p, _, ok := provider.Resolve(to); ok {
		return []provider.Provider{p}
	}
	return nil
}
