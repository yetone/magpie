package gateway

import "github.com/yetone/magpie/internal/provider"

// ThinksByDefault is thinksByDefault for the agents: a small reply limit
// asked of model at p with no reasoning named is raised to leave it room to
// think (withThinkingRoom), so a request for one token isn't answered in one.
func ThinksByDefault(p provider.Provider, model string) bool { return thinksByDefault(p, model) }
