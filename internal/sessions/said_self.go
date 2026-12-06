package sessions

import "strings"

// A search an agent runs from inside a session finds that session too:
// what it was just told is in it, so `magpie sessions search` gave the
// agent its own conversation back as an earlier one (plugins#1878,
// mtul0729). The agents below tell a command they run which session ran
// it, and the search leaves that one session out.

// Caller is a session that ran the search: its agent and the id the agent
// gave its command.
type Caller struct {
	Agent string
	ID    string
}

// callerVars are the variables an agent puts in the environment of a
// command it runs, each read from the agent's own source, and the agents
// whose session ids they hold, as Session.ID has them.
var callerVars = []struct {
	name   string
	agents []string
}{
	// Claude Code: the session's uuid, its transcript's name
	{"CLAUDE_CODE_SESSION_ID", []string{"claude"}},
	// Codex: the thread (create_env in shell_environment.rs) and its root
	// thread (inject_session_env in exec_env.rs), a rollout's uuid each
	{"CODEX_THREAD_ID", []string{"codex"}},
	{"CODEX_SESSION_ID", []string{"codex"}},
	// OpenCode's bash tool: the ses_… id
	{"OPENCODE_SESSION_ID", []string{"opencode"}},
	// Pi's bash tool (exposeSessionEnvironment, on by default) and omp's
	// sessionShellEnv: the id in <time>_<id>.jsonl
	{"PI_SESSION_ID", []string{"pi", "omp"}},
	// Cursor's CLI: the chat's id, its folder under chats/<hash>/
	{"CURSOR_CONVERSATION_ID", []string{"cursor"}},
	// Antigravity's CLI (agy): the conversation's id
	{"ANTIGRAVITY_CONVERSATION_ID", []string{"agy"}},
	// Hermes (agent_init.py): the session's id in its store
	{"HERMES_SESSION_ID", []string{"hermes"}},
}

// CallersOf are the sessions the environment getenv reads names as the
// one running this command: none outside an agent, or in an agent that
// doesn't say.
func CallersOf(getenv func(string) string) []Caller {
	var out []Caller
	for _, v := range callerVars {
		id := strings.TrimSpace(getenv(v.name))
		if id == "" {
			continue
		}
		for _, a := range v.agents {
			out = append(out, Caller{Agent: a, ID: id})
		}
	}
	return out
}

// is: s is the caller's session, by its exact id. Hermes's ids begin
// with their store's (hermesID), which its own id doesn't.
func (c Caller) is(s Session) bool {
	if s.Agent != c.Agent {
		return false
	}
	if s.Agent == "hermes" {
		_, sid, ok := strings.Cut(s.ID, "-")
		return ok && sid == c.ID
	}
	return s.ID == c.ID
}

func calledFrom(s Session, by []Caller) bool {
	for _, c := range by {
		if c.is(s) {
			return true
		}
	}
	return false
}
