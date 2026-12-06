package gateway

import (
	"net/http"
	"strings"
	"sync"
	"time"
)

// T3 Code runs Claude Code for magpie's Claude instance with the model
// picked for the thread (`claude --model <id>`), and with Claude Code's own
// settings beside it: ~/.claude/settings.json's env, which magpie writes
// to follow the model Claude Code itself is on (its haiku, sonnet and opus
// tiers, ANTHROPIC_SMALL_FAST_MODEL) and the model set for Claude Code's
// subagents. So the side calls of a T3 thread pinned to one model — the
// haiku tier's small calls, the auto mode classifier, a subagent, an
// Explore or Plan that magpie put on Claude Code's subagent model
// (claudeSubagentPick), one of Anthropic's ids moved to Claude Code's tier
// (claudeTierStandIn) — went to whatever providers Claude Code itself was
// set to (target_current_ on X: "I picked one DeepSeek Flash provider in T3
// Code, and it went on to pick other providers on its own").
//
// The instance's flag settings now name T3ThreadModel for each of those
// (agent.t3ClaudeArgs), and the instance's key is TokenFor(T3Key), which
// tells its requests apart from Claude Code's own while they are still
// counted as Claude Code's (agentOf). A call that asks for T3ThreadModel
// goes on the model its thread's own turns went on (t3Leads); a request
// of the instance's is never put on one of Claude Code's own settings.

// T3Key is the agent id of the key magpie gives the Claude Code T3 Code
// runs as magpie's instance: TokenFor(T3Key).
const T3Key = "t3code"

// T3ThreadModel is the model magpie's Claude instance in T3 Code names
// for Claude Code's tiers, its small fast model and its auto mode
// classifier: the thread's own model, whatever it is (t3Leads).
const T3ThreadModel = "t3-thread"

// movedT3Thread is the Why of a T3 Code side call put on its thread's
// model.
const movedT3Thread = "t3-thread"

// t3ClaudeCode is whether r is from the Claude Code T3 Code runs as magpie's
// instance: Claude Code's User-Agent, with the key magpie gives that
// instance (T3Key).
func t3ClaudeCode(r *http.Request) bool {
	if r == nil || !fromClaudeCode(r.Header) {
		return false
	}
	id, ok := strings.CutPrefix(callerKey(r), Token+"-")
	return ok && id == T3Key
}

// t3LeadsCap bounds how many Claude Code sessions t3Leads keeps.
const t3LeadsCap = 512

// t3Leads is the model each Claude Code session T3 Code runs last asked
// for on a turn of its own, by Claude Code's session id
// (x-claude-code-session-id, one per thread's process, its subagents'
// requests too), and the one any of them last did.
type t3Leads struct {
	mu      sync.Mutex
	session map[string]t3Lead
	last    t3Lead
}

type t3Lead struct {
	model string
	at    time.Time
}

// saw notes model, asked by T3 Code's Claude Code: a turn of the thread's
// own, neither a subagent's (x-claude-code-agent-id) nor a call for
// T3ThreadModel.
func (l *t3Leads) saw(r *http.Request, model string) {
	if model == "" || model == T3ThreadModel {
		return
	}
	if sub, _ := subagentOf(r.Header); sub != "" {
		return
	}
	now := t3Lead{model: model, at: time.Now()}
	session := sessionOf(r.Header)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.last = now
	if session == "" {
		return
	}
	if l.session == nil {
		l.session = map[string]t3Lead{}
	}
	if _, ok := l.session[session]; !ok && len(l.session) >= t3LeadsCap {
		oldest, at := "", time.Time{}
		for id, v := range l.session {
			if oldest == "" || v.at.Before(at) {
				oldest, at = id, v.at
			}
		}
		delete(l.session, oldest)
	}
	l.session[session] = now
}

// of is the model a call of r's session goes on: its thread's own, else,
// for a session with no turn through magpie yet (a check Claude Code makes
// as it starts), the one T3 Code's last turn was on. "" when no turn of
// T3 Code's has come since magpie started.
func (l *t3Leads) of(r *http.Request) string {
	session := sessionOf(r.Header)
	l.mu.Lock()
	defer l.mu.Unlock()
	if v, ok := l.session[session]; ok && session != "" {
		return v.model
	}
	return l.last.model
}

// t3ThreadTo is the model a request of T3 Code's Claude Code that asked
// for T3ThreadModel goes on (t3Leads.of). "" for any other request, and
// for one no turn is known for, which goes on as Claude Code's would
// (standIn).
func (s *Server) t3ThreadTo(r *http.Request, asked string) string {
	if asked != T3ThreadModel || !t3ClaudeCode(r) {
		return ""
	}
	return s.t3Leads.of(r)
}
