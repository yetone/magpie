package gateway

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/gwmw"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// tellCaller tells a plugin's fetch the agent its request came from, as
// the gateway records it (callerFrom): the agent's id and name, and the
// computers a request another magpie passed on came through (@febsincos on
// X: a plugin on the receiving magpie couldn't tell which agent asked).
// The same for a request from an agent here and one passed on: the agent,
// never the magpie that passed it on. An agent that doesn't connect to
// magpie directly on this computer (agentElsewhere) is said to be
// elsewhere, whether or not the gateway knows which agent it is. Headers
// the caller sent of these names are dropped first. The plugin host takes
// them off whatever the plugin sends on (host.js), so no vendor is told.
func tellCaller(ctx context.Context, h http.Header) {
	h.Del(provider.CallerAgentHeader)
	h.Del(provider.CallerNameHeader)
	h.Del(provider.CallerViaHeader)
	h.Del(provider.CallerElsewhereHeader)
	if askerElsewhere(ctx) {
		h.Set(provider.CallerElsewhereHeader, "1")
	}
	c := pluginCaller(ctx)
	if c == nil {
		return
	}
	h.Set(provider.CallerAgentHeader, url.PathEscape(c.Agent))
	h.Set(provider.CallerNameHeader, url.PathEscape(c.Name))
	if len(c.Via) > 0 {
		via := make([]string, len(c.Via))
		for i, v := range c.Via {
			via[i] = url.PathEscape(v)
		}
		h.Set(provider.CallerViaHeader, strings.Join(via, ","))
	}
}

func init() { provider.AskerElsewhere = askerElsewhere }

// askerElsewhere is whether the agent whose request ctx carries doesn't
// connect to magpie directly on this computer (agentElsewhere, as
// withCaller read it), or magpie asks for such an agent (forElsewhere).
// False for magpie's own work, which carries none.
func askerElsewhere(ctx context.Context) bool {
	if c, _ := ctx.Value(callerCtx{}).(caller); c.elsewhere {
		return true
	}
	return ctx.Value(elsewhereCtx{}) != nil
}

type elsewhereCtx struct{}

// forElsewhere is ctx for a call of magpie's own that who's agent is
// behind, a routing group's classifier's: made in a context of its own, it
// carries no caller, and what it tells is the agent's message.
func forElsewhere(ctx context.Context, who access.Identity) context.Context {
	if !who.Elsewhere() {
		return ctx
	}
	return context.WithValue(ctx, elsewhereCtx{}, true)
}

// pluginCaller is the agent a request came from as a plugin is told it: the
// one value behind a fetch's x-magpie-caller-* headers (chat.headers'
// input.caller), the JS middleware's ctx.caller and the async request
// hooks' ctx.caller (@febsincos on X: refuse an agent before a provider is
// picked). nil when the gateway knows no agent.
func pluginCaller(ctx context.Context) *gwmw.Caller {
	c, ok := ctx.Value(callerCtx{}).(caller)
	if !ok || c.agent == "" {
		return nil
	}
	via := slices.Clone(c.chain)
	if len(via) == 0 && c.via != "" {
		via = []string{c.via}
	}
	if via == nil {
		via = []string{}
	}
	return &gwmw.Caller{Agent: c.agent, Name: usage.AgentName(c.agent), Via: via}
}
