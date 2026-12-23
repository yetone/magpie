package sessions

import (
	"os"
	"path/filepath"

	"github.com/yetone/magpie/internal/appdir"
)

// Raft (the slock app, raft-computer) runs its agents each in a workspace
// of its own, <slock>/agents/<agent id>/. Those it runs on Pi keep their
// sessions there in .pi-sessions/, and those on its built-in runtime (Pi
// too, with its own agent folder) in .builtin-sessions/: Pi's SDK files,
// <time>_<session id>.jsonl, all in one folder (PiDriver's
// buildPiSessionDir, SessionManager.create). They are read as Pi's, as
// agent "raft". The handoff notes in <slock>/runtime-sessions are not
// sessions. Raft's Pi reads the user's own Pi agent folder, so one sent
// through magpie is the gateway's "pi" session of the same id too
// (GatewayKeys).

// SlockDir is Raft's folder: $SLOCK_HOME, else ~/.slock
// (%USERPROFILE%\.slock on Windows).
func SlockDir() string {
	if d := appdir.Getenv("SLOCK_HOME"); d != "" {
		if abs, err := filepath.Abs(expandHome(d)); err == nil {
			return abs
		}
		return expandHome(d)
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".slock")
}

func raftFiles() []file { return raftFilesIn(SlockDir()) }

// raftFilesIn are the Pi sessions of the agents in a Raft folder.
func raftFilesIn(dir string) []file {
	if !Reads("raft") {
		return nil
	}
	var paths []string
	for _, sub := range []string{".pi-sessions", ".builtin-sessions"} {
		more, _ := filepath.Glob(filepath.Join(dir, "agents", "*", sub, "*.jsonl"))
		paths = append(paths, more...)
	}
	return piNamed("raft", paths)
}

// GatewayKeys are the "agent|id" keys a session's gateway record can
// carry: its own; for Raft's, Pi's, as Raft's Pi tells the gateway it is
// Pi; for one Claude Desktop's Code tab ran, Desktop's, as the gateway
// knows its requests by Desktop's user agent; the ids of the copies of its
// conversation (ccCopies); and its subagents' own ids (subIDs), whose calls
// it counts already. MergeExternal keeps the same keys as pairs.
//
// A ZCode request names its session by the id its database gives it with a
// prefix — sess_…, a subagent's sess_subagent_agent_… (zcodeBareID) — so the
// bare id is a key too: without it the same session was a row under its
// folder and again a gateway-only row.
func GatewayKeys(s Session) []string {
	k := make([]string, 0, 3+len(s.Copies)+len(s.Subs))
	EachGatewayKey(&s, func(agent, id string) bool {
		k = append(k, agent+"|"+id)
		return true
	})
	return k
}

// EachGatewayKey calls each with the agent and the id of every key
// GatewayKeys gives, in its order, until each returns false. The Sessions
// page looks each session's keys up on every poll: made as strings, and a
// set of them, they were ~1.5 MB of one over ~6,600 sessions.
func EachGatewayKey(s *Session, each func(agent, id string) bool) {
	if !each(s.Agent, s.ID) || s.Agent == "raft" && !each("pi", s.ID) || s.App != "" && !each(s.App, s.ID) {
		return
	}
	for _, id := range s.Copies {
		if !each(s.Agent, id) {
			return
		}
	}
	for _, id := range s.Subs {
		if !each(s.Agent, id) {
			return
		}
		if bare, ok := bareRequestID(s.Agent, id); ok && !each(s.Agent, bare) {
			return
		}
	}
	if bare, ok := bareRequestID(s.Agent, s.ID); ok {
		each(s.Agent, bare)
	}
}

// requestIDs are the ids a request through the gateway can name the
// session id by, id itself first: ZCode's database gives an id a prefix
// (sess_…, a subagent's sess_subagent_agent_…) its requests leave out
// (zcodeBareID). GatewayKeys and NativeIDs both read it, so the Sessions
// list, its spend and the management page agree on which gateway record
// is a session here (#5754).
func requestIDs(agent, id string) []string {
	if bare, ok := bareRequestID(agent, id); ok {
		return []string{id, bare}
	}
	return []string{id}
}

// bareRequestID is the other id requestIDs gives, when there is one.
func bareRequestID(agent, id string) (string, bool) {
	if agent != "zcode" {
		return "", false
	}
	bare := zcodeBareID(id)
	return bare, bare != id
}
