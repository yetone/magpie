package agent

import "strings"

// An agent that runs others on their own settings (Agent.Runs: Orca runs
// the user's Codex and Claude Code) is on magpie exactly when they are:
// switching Codex on or off switches Orca with it, and Orca's own switch
// connects or disconnects them. Nothing of Orca's own can be set apart
// (its settings are a SQLite store magpie doesn't write), so what moved
// with the agent switched is said, never left to look like a bug
// (eerttreeeert on X).

var (
	noticeRunnerOn  = newNotice("{app} runs {agent} on {agent}'s own settings, so {app} is on magpie too.")
	noticeRunnerOff = newNotice("{app} runs {agent} on {agent}'s own settings, so {app} is off magpie too.")
	noticeRanOff    = newNotice("{app} runs {agent} on {agent}'s own settings, so turning {app} off took {agent} off magpie too.")
)

// FollowsError is the Disconnect, or the pick of its default, refused of
// an agent that runs others on their own settings (Runs) when magpie
// connected none of them along with it (OffTakes is empty): it is on
// magpie exactly while they are, and they are the user's own, connected on
// their own rows. Taking them off with it would undo what the user set
// (eerttreeeert on X: "关 orca 的时候为什么要把 codex 也关了"), and taking
// nothing off would leave it on, so neither is done and it says how. Nothing
// was changed.
type FollowsError struct {
	App    string
	Agents []string
}

// FollowsSaid is a FollowsError's English, an i18n.js key: its {app} and
// {agent} (one it runs) or {agents} (several) filled in.
func FollowsSaid(n int) string {
	if n == 1 {
		return "{app} runs {agent} on {agent}'s own settings, so it is on magpie exactly while {agent} is. To take {app} off magpie, disconnect {agent}. Nothing was changed"
	}
	return "{app} runs {agents} on their own settings, so it is on magpie only while each of them is. To take {app} off magpie, disconnect one of them. Nothing was changed"
}

func (e *FollowsError) Error() string {
	agents := strings.Join(e.Agents, ", ")
	if n := len(e.Agents); n > 1 {
		agents = strings.Join(e.Agents[:n-1], ", ") + " and " + e.Agents[n-1]
	}
	agent := ""
	if len(e.Agents) > 0 {
		agent = e.Agents[0]
	}
	return notice(FollowsSaid(len(e.Agents))).say("app", e.App, "agents", agents, "agent", agent)
}

// follows is a's FollowsError when its Disconnect would take off nothing
// magpie connected along with it, while it is on magpie; else nil.
func follows(a *Agent) error {
	if a.Runs == nil || a.OffTakes == nil || len(a.OffTakes()) > 0 || !a.Wired() {
		return nil
	}
	return &FollowsError{App: a.Name, Agents: agentNames(a.Runs())}
}

func agentNames(as []*Agent) []string {
	var out []string
	for _, a := range as {
		out = append(out, a.Name)
	}
	return out
}

// RanBy is, by id, the agents run by others among all (a list of All()
// the caller has built), each with those detected here that run it: read
// once for a page that asks Along of every agent.
func RanBy(all []*Agent) map[string][]*Agent {
	out := map[string][]*Agent{}
	for _, b := range all {
		if b.Runs == nil || !b.Detected() {
			continue
		}
		for _, e := range b.Runs() {
			if e.ID != b.ID {
				out[e.ID] = append(out[e.ID], b)
			}
		}
	}
	return out
}

// Along is what a's Disconnect takes off magpie with it: the agents it
// runs that magpie connected along with it (OffTakes; with none, its
// Disconnect is refused, FollowsError), or those running a (ranBy, from
// RanBy) that are on magpie now, which are on only while a is. For its
// Disconnect's ask to say so first.
func Along(a *Agent, ranBy map[string][]*Agent) []*Agent {
	if a.OffTakes != nil {
		return a.OffTakes()
	}
	var out []*Agent
	for _, b := range ranBy[a.ID] {
		if b.Wired() {
			out = append(out, b)
		}
	}
	return out
}

// Linked is, taken before a change to a, every agent switching a can
// switch too, with whether it is on magpie: those a runs and those
// running it. LinkedSaid reads it again after.
type Linked struct {
	agent *Agent
	runs  []*Agent // a runs these
	by    []*Agent // these run a
	on    map[string]bool
}

// LinkedOf is a's Linked now, among the agents on this machine.
func LinkedOf(a *Agent) Linked { return linkedIn(a, local()) }

func linkedIn(a *Agent, all []*Agent) Linked {
	l := Linked{agent: a, on: map[string]bool{}}
	if a.Runs != nil {
		l.runs = a.Runs()
	}
	l.by = RanBy(all)[a.ID]
	for _, b := range append(append([]*Agent{}, l.runs...), l.by...) {
		l.on[b.ID] = b.Wired()
	}
	return l
}

// Said is what changed since LinkedOf in the agents linked to a, one
// sentence each: a runner switched with it either way, and an agent it
// runs taken off with it. One it runs put on with it is a's own notice
// to say (noticeOrcaJoined). "" when none moved.
func (l Linked) Said() string {
	var out []string
	for _, b := range l.by {
		was, now := l.on[b.ID], b.Wired()
		switch {
		case !was && now:
			out = append(out, noticeRunnerOn.say("app", b.Name, "agent", l.agent.Name))
		case was && !now:
			out = append(out, noticeRunnerOff.say("app", b.Name, "agent", l.agent.Name))
		}
	}
	for _, e := range l.runs {
		if l.on[e.ID] && !e.Wired() {
			out = append(out, noticeRanOff.say("app", l.agent.Name, "agent", e.Name))
		}
	}
	return strings.Join(out, " ")
}
