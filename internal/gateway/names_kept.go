package gateway

import (
	"net/http"

	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/usage"
)

// agentMost is the longest name a client is kept under, label's length.
const agentMost = 64

// callErrorMost is how much of a call's error the Recent calls and the
// Routing page keep, in bytes; the usage log keeps errKeep characters.
const callErrorMost = 8 << 10

// agentKept is a as the agent a request is counted as: "other" for a name
// no client has. The name is the caller's own word (a User-Agent's first
// product, a key's magpie-<name>, an MCP client's), and every request
// leaves it in the usage log, on the Routing page and in the counts by
// agent, so one of a megabyte left a megabyte in each.
func agentKept(a string) string {
	if len(a) > agentMost {
		return "other"
	}
	return a
}

// sawAgent notes a request of agent's (usage.Saw), which is kept as long
// as magpie runs: of an agent magpie knows only, the ones it is asked for,
// so a client with a new name each time leaves nothing.
func sawAgent(agent string) {
	if usage.IsAgent(agent) {
		usage.Saw(agent)
	}
}

// sawRequest notes r, a request counted as agent's, and Codex too when the
// Codex binary sent it under the name of the app that runs it (codexRuns:
// Verre's `codex app-server` is "verre/0.180.0 …"). It is Codex's config
// that brought it here, and Codex's own log says it was answered here, so
// unnoted the Codex row said something else had answered it (惜萱 on
// Discord).
func sawRequest(r *http.Request, agent string) {
	sawAgent(agent)
	if agent != "codex" && codexRuns(r) {
		sawAgent("codex")
	}
}

// keepNames holds the names a route keeps of its request, and of the try
// going, to a name's length (budget.Name), and what failed to
// callErrorMost, since a vendor may say the request back: 60 routes are
// kept in memory, and each is written to the history.
func keepNames(r *Route) {
	r.Agent = agentKept(r.Agent)
	r.Model, r.Effort = budget.Name(r.Model), budget.Name(r.Effort)
	r.Error = budget.Cut(r.Error, callErrorMost)
	if n := len(r.Tries); n > 0 {
		t := &r.Tries[n-1]
		t.Model, t.Effort = budget.Name(t.Model), budget.Name(t.Effort)
		t.Error = budget.Cut(t.Error, callErrorMost)
	}
}
