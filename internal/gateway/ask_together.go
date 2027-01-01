package gateway

import (
	"slices"
	"sync"

	"github.com/yetone/magpie/internal/provider"
)

// The first time an account's allowance is asked for, the one who asks
// waits up to three seconds for it (provider.Allowances). A plan asks its
// accounts one after another, so right after magpie started a group over
// the accounts of eight providers held its first request for all of the
// waits in turn, half a minute when their vendors were slow (#6227). Those
// a plan is about to ask are asked at once here first: it waits as long as
// the slowest, and then finds each of them read, or asked long enough.

// askTogether asks for the allowances of ms' accounts that would be waited
// for, all at once, when there is more than one to wait for. Only those a
// plan of ms asks: of a model that is on, served by an account that is on.
func askTogether(ms []provider.Member) {
	var agents []string
	last := ""
	for i := range ms {
		p := &ms[i].Provider
		if p.Account == nil {
			continue
		}
		agent := p.Account.UsageAgent()
		if agent == last {
			continue // an account of the one before's
		}
		last = agent
		if slices.Contains(agents, agent) || !provider.FirstAskWaits(agent) {
			continue
		}
		if _, off := provider.ModelDisabled(p, ms[i].Model); off {
			last = ""
			continue
		}
		if on, _, _ := p.AccountsFor(ms[i].Model, nil); len(on) == 0 {
			last = ""
			continue
		}
		agents = append(agents, agent)
	}
	askAgents(agents)
}

// askAgents asks for the allowances of agents at once, and returns when
// each has them or has been waited for. One alone is left to whoever asks
// for it.
func askAgents(agents []string) {
	if len(agents) < 2 {
		return
	}
	var wg sync.WaitGroup
	for _, agent := range agents {
		wg.Go(func() {
			defer contained("asking for an allowance")
			allowances(agent)
		})
	}
	wg.Wait()
}

// chainsAsked are the providers whose fallbacks have been asked together
// once since magpie started (askChain).
var chainsAsked = struct {
	sync.Mutex
	m map[string]bool
}{m: map[string]bool{}}

// askChain is askTogether for a provider and what it falls back to, which
// planFor plans, and asks, one after another. Once since magpie started:
// after that they have been read, and the chain isn't walked twice for
// each request. One that may end at its own accounts (CapStop) is left
// alone, as its fallbacks may not be asked.
func askChain(p *provider.Provider, model string, paused func(provider.Group, []provider.Member) []provider.Member) {
	if p.CapStop || !provider.Waits() {
		return
	}
	chainsAsked.Lock()
	done := chainsAsked.m[p.ID]
	chainsAsked.m[p.ID] = true
	chainsAsked.Unlock()
	if done {
		return
	}
	ms := []provider.Member{{Provider: *p, Model: model}}
	for _, id := range provider.Fallbacks(*p) {
		if g, of, ok := provider.FallbackGroup(id); ok {
			if paused != nil {
				of = paused(g, of)
			}
			ms = append(ms, of...)
		} else if fp, fm, ok := provider.ResolveRoute(id); ok {
			ms = append(ms, provider.Member{Provider: fp, Model: fm})
		}
	}
	askTogether(ms)
}
