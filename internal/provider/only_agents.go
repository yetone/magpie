package provider

import (
	"fmt"
	"slices"
	"strings"
)

// A provider can be kept to some agents (CyberCaius on Discord: only
// Claude Code may use their own subscription, no other agent).
// Provider.OnlyAgents names them, by the ids AgentAccounts names agents by
// (usage.AgentOf's); with none named every agent uses the provider, as
// before. To any other agent, and to a caller magpie can't tell the agent
// of, the provider is as if it weren't there: its models are left out of
// the agent's lists (KeptFrom), a request that names one is refused or
// goes on to the model's fallbacks, and a routing group passes its members
// over (the gateway's barredHold).
//
// Who is asking is what the agent says of itself, the key magpie wrote in
// its settings or its User-Agent, so this keeps a subscription from being
// used by the wrong agent, not from someone set on using it: a gateway key
// held to some accounts does that.

// agentKind is agent as OnlyAgents names it: a profile, a config folder
// and a WSL distro's agent as its agent (omp#work as omp, claude#work as
// claude), the id its lists are kept by (agent.Agent.ListsFor).
func agentKind(agent string) string {
	id, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(agent)), "@wsl:")
	id, _, _ = strings.Cut(id, "#")
	return id
}

// normalOnlyAgents is agents as they are kept: in lower case, sorted, each
// once, none empty.
func normalOnlyAgents(agents []string) []string {
	var out []string
	for _, a := range agents {
		if a = agentKind(a); a != "" {
			out = append(out, a)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// ServesAgent is whether agent may use p (OnlyAgents), "" an agent magpie
// can't tell.
func (p *Provider) ServesAgent(agent string) bool { return servesAgent(p.OnlyAgents, agent) }

// servesAgent is ServesAgent of a provider kept to onlyAgents.
func servesAgent(onlyAgents []string, agent string) bool {
	only := normalOnlyAgents(onlyAgents)
	return len(only) == 0 || slices.Contains(only, agentKind(agent))
}

// KeptToSome is whether only some agents may use p (OnlyAgents). What
// magpie picks by itself for every agent goes to such a provider last.
func (p *Provider) KeptToSome() bool { return len(normalOnlyAgents(p.OnlyAgents)) > 0 }

// BarredFor is the ids of the providers agent may not use (ServesAgent),
// nil for none. It is read from the parsed file: the gateway asks for every
// request, where building every provider would read each sign-in.
func BarredFor(agent string) []string {
	var out []string
	for _, p := range storedProviders() {
		if len(p.OnlyAgents) > 0 && !servesAgent(p.OnlyAgents, agent) && !slices.Contains(out, p.ID) {
			out = append(out, p.ID)
		}
	}
	return out
}

// SetOnlyAgents keeps provider id to agents, none for every agent. The
// models each agent is shown change with it: Save has the agents' own files
// written again (catalog.Touched).
func SetOnlyAgents(id string, agents []string) error {
	p, err := Find(id)
	if err != nil {
		return err
	}
	only := normalOnlyAgents(agents)
	if len(agents) > 0 && len(only) == 0 {
		return fmt.Errorf("which agents?")
	}
	if slices.Equal(normalOnlyAgents(p.OnlyAgents), only) {
		return nil
	}
	p.OnlyAgents = only
	return Save(*p)
}

// KeptFrom says whether agent may not use an entry of the catalog: its
// provider is kept to other agents, or it is a routing group every member
// of which is. nil when no provider is kept from agent.
func KeptFrom(agent string) func(Entry) bool {
	barred := BarredFor(agent)
	if len(barred) == 0 {
		return nil
	}
	find := KeptGroupFinder()
	return func(e Entry) bool {
		if e.Group == "" {
			return slices.Contains(barred, e.Provider.ID)
		}
		_, ms, ok := find(GroupPrefix + e.Group)
		return ok && groupKeptFrom(barred, ms)
	}
}

// groupKeptFrom is whether every member of a group is on a provider among
// barred: a group with none of its models found is not.
func groupKeptFrom(barred []string, ms []Member) bool {
	return len(ms) > 0 && !slices.ContainsFunc(ms, func(m Member) bool { return !slices.Contains(barred, m.Provider.ID) })
}
