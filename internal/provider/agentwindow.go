package provider

import (
	"errors"
	"maps"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/settings"
)

// The window an agent is told for a model, when it is not the model's own
// for every agent (settings.AgentContexts, ul3140773077392 on X): agents
// compact by different rules (dsh at the smaller of 80% of the window and
// window - max tokens - 64K, Codex at its 272K), so one window fits some
// and has others compact too early. An agent's entry comes before the
// provider's and the group's own size, and is a window the user typed
// (Entry.WindowSet): Codex and Claude Code are then told it whole.

// agentKey is the id an agent's windows are kept under.
func agentKey(agent string) string { return strings.ToLower(strings.TrimSpace(agent)) }

// agentWindow is the window agent was given for e, and whether it has one.
// The most specific key wins: the model as the catalog has it, its
// provider's "*", the bare model id, then "*" for all, which only shortens
// a window that is known (as a provider's "*" does). A "*" at or past a
// known window still says the user picked it for that model: it is told
// its own window, typed (WindowSet), so Codex and Claude Code run to it
// rather than to magpie's working window. Claude Desktop's sheet set to 1M
// left a 1M DeepSeek and a 400K GPT compacting at 272K (Discord, 12-03).
func agentWindow(own map[string]int, e Entry) (int, bool) {
	if len(own) == 0 {
		return 0, false
	}
	if n := own[e.ID]; n > 0 {
		return n, true
	}
	if e.Group == "" {
		if n := own[e.Provider.ID+"/*"]; n > 0 {
			return n, true
		}
		if n := own[e.Model]; n > 0 {
			return n, true
		}
	}
	// known as the most the model takes, its list's max_context_window
	// above the window where it says one (MaxContext), as a provider's
	// "*" is (Provider.WindowOf): "*" at 1M told GPT-6.2 Astra 272K
	if n := own["*"]; n > 0 && e.Context > 0 {
		return min(n, max(e.Context, e.MaxContext)), true
	}
	return 0, false
}

// withFullWindows gives the entries agent is told under Full window the
// most their lists say they take (Entry.MaxContext), where that is above
// the window they are listed at and the user set none for them: Codex's
// max_context_window of 872K above GPT-6.2 Astra's 272K, a Copilot
// model's long tier. Full window tells an agent a model's whole window,
// and these were told the window their vendor serves by default, as with
// Full window off (Mahiro on Discord). A window the user typed for the
// model (Entry.WindowSet) stays theirs, and the longest context for every
// model (settings.ContextCap) still holds.
func withFullWindows(s settings.Settings, agent string, es []Entry) []Entry {
	if !s.FullWindowChosen(agentKey(agent)) {
		return es
	}
	cloned := false
	for i := range es {
		e := es[i]
		if e.WindowSet || e.Context <= 0 || e.MaxContext <= e.Context {
			continue
		}
		n := s.Capped(e.MaxContext)
		if n <= e.Context {
			continue
		}
		if !cloned {
			// the list may be the catalog's own, which other agents read
			es, cloned = slices.Clone(es), true
		}
		es[i].Context = n
	}
	return es
}

// WindowTypedFor is WindowTyped for agent: the window the user typed for
// the model anywhere, or one set for this agent alone
// (settings.AgentContexts) that reaches it, as CatalogFor marks it
// (Entry.WindowSet). Claude Code then runs it to that window, as Codex
// does (CompactFor), not to magpie's working window.
func WindowTypedFor(agent, id string) bool {
	if WindowTyped(id) {
		return true
	}
	if len(heldSettings().AgentContexts[agentKey(agent)]) == 0 {
		return false
	}
	id = catalogID(id)
	for _, e := range catalogKept(agent).shown {
		if strings.EqualFold(e.ID, id) {
			return e.WindowSet
		}
	}
	return false
}

// WindowTold is the window agent is told for what it asked for (asked, a
// model or "group/<id>"), on a request p's model answered, whose own window
// is window: how full the Routing page's card says a conversation is (#7893).
// The one agent was set for the group it asked, else the size typed on that
// group; a group with neither is as large as the member that answered. For a
// model it is the one agent was set for it, the most its list says it takes
// under Full window, else its own.
func WindowTold(agent, asked string, p *Provider, model string, window int) int {
	st, entries := heldSettings(), providerEntries()
	own := st.AgentContexts[agentKey(agent)]
	if gid, ok := GroupIDOf(asked); ok {
		if g, ok := routedGroupOf(sharedGroupsIn(entries), gid); ok {
			if n, ok := agentWindow(own, Entry{ID: GroupPrefix + g.ID, Group: g.ID, Context: g.Context}); ok {
				return n
			}
			if g.Context > 0 { // not ContextSmallest
				return g.Context
			}
		}
	}
	e, ok := entryIn(entries, p.ID+"/"+model)
	if !ok {
		e = Entry{ID: p.ID + "/" + model, Provider: p, Model: model}
	}
	e.Context = window
	return withFullWindows(*st, agent, withAgentWindows(*st, agent, []Entry{e}))[0].Context
}

// withAgentWindows gives the entries the windows agent was set.
func withAgentWindows(s settings.Settings, agent string, es []Entry) []Entry {
	own := s.AgentContexts[agentKey(agent)]
	if len(own) == 0 {
		return es
	}
	// copied: the list may be the catalog's own, which other agents read
	es = slices.Clone(es)
	for i := range es {
		if n, ok := agentWindow(own, es[i]); ok {
			es[i].Context, es[i].WindowSet = n, true
		}
	}
	return es
}

// AgentContexts are the windows agent (its list id, Agent.ListsFor) was set.
func AgentContexts(agent string) map[string]int {
	return maps.Clone(settings.Ref().AgentContexts[agentKey(agent)])
}

// SetAgentContexts gives agent the windows in cs, replacing those it had;
// none takes them away, and it is told each model's own again. A key is a
// model as the catalog has it ("provider/model", "group/<id>"), a provider's
// "provider/*", a bare model id or "*". The agents are told when it changes.
func SetAgentContexts(agent string, cs map[string]int) error {
	agent = agentKey(agent)
	if agent == "" {
		return errors.New("no agent")
	}
	clean := map[string]int{}
	for k, n := range cs {
		k = strings.TrimPrefix(strings.TrimSpace(k), "magpie/")
		switch {
		case n < 0:
			return errorf("a context window is a number of tokens, not %d", n)
		case n == 0:
		case k == "":
			return errors.New("a context window needs a model, provider/* or * to hold for")
		default:
			clean[k] = n
		}
	}
	s := settings.Load()
	if maps.Equal(s.AgentContexts[agent], clean) || len(clean) == 0 && len(s.AgentContexts[agent]) == 0 {
		return nil
	}
	s.AgentContexts = maps.Clone(s.AgentContexts)
	if len(clean) == 0 {
		delete(s.AgentContexts, agent)
	} else {
		if s.AgentContexts == nil {
			s.AgentContexts = map[string]map[string]int{}
		}
		s.AgentContexts[agent] = clean
	}
	if err := settings.Save(s); err != nil {
		return err
	}
	catalog.Touched()
	return nil
}

// AgentContextAgents are the agents that have a window of their own, sorted.
func AgentContextAgents() []string {
	return slices.Sorted(maps.Keys(settings.Load().AgentContexts))
}
