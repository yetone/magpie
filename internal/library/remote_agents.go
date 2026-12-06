package library

import (
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
)

// An agent on another computer can use this magpie's MCP router at its own
// address, gateway.HubMCPPath<agent>, as a local one is given it: bitxeno303
// on X ran magpie in Docker and DeepSeek Harness on their own computer,
// and /mcp/magpie/hub/dsh served nothing, since nothing could be ticked
// for an agent the container doesn't have. An agent magpie knows by its id,
// connecting from another computer (gateway.hubMeet: not loopback, not a
// web page) to an address that is not an agent's on this one, is recorded
// as a remote agent (Library.RemoteAgents). The first time, if no server
// is ticked for it yet, it is given every server on (not Hidden) that goes
// through the router: what any other app is given at gateway.HubMCPAll.
// From then the Library lists it with the agents that take MCP servers
// (AgentView.Remote), and its chips on each server say what it has. magpie
// writes nothing for it: it reads the router's address from its own
// config on its own computer.
//
// Each connection is remembered (Library.RemoteSeen; 五斤二十一 on
// Discord: a client that once tried every agent's address left a chip of
// each on every server for good). One that hasn't connected for remoteFor
// is no longer listed, and is taken out, with its ticks, at the next
// connection's write; the user can take one out at once (ForgetRemote).
// Either way it is met anew when it connects again.

// hereFor is how long an id Met passed by (an agent found on this
// computer, or no agent magpie knows) is passed by again before Met looks
// again: Targets reads every agent's folders, and agent.All every agent.
const hereFor = 10 * time.Minute

var (
	hereMu   sync.Mutex
	hereSeen = map[string]time.Time{}
)

func (theHub) Met(agentID string) { metRemote(agentID) }

// remoteFor is how long a remote agent that hasn't connected stays
// listed: past a holiday, and every agent run weekly or monthly stays,
// while a client that only tried an address once is gone within a month.
const remoteFor = 30 * 24 * time.Hour

// remoteTouch is how old a remote agent's stamp grows before a connection
// writes it again: an agent connects at each initialize and tools/list,
// and library.json is the hub's Version, whose change tells every client
// of the hub's event stream to list its tools again.
const remoteTouch = 24 * time.Hour

// remoteNow is the clock RemoteSeen is read and written by (tests).
var remoteNow = time.Now

// metRemote records id as a remote agent (Library.RemoteAgents), giving it
// the router's servers the first time, unless it isn't an agent magpie
// knows or is one on this computer. One recorded already has its stamp
// written again once it is remoteTouch old (one recorded before stamps
// were, at once, with the others).
func metRemote(id string) {
	// an agent in a WSL distro (codex@wsl:Ubuntu) and a profile
	// (hermes#coder) are this computer's own
	if id == "" || strings.ContainsAny(id, "@#/") {
		return
	}
	// as saved, not as load stamps a remote agent recorded before
	// RemoteSeen was
	mu.Lock()
	l, err := readSaved()
	mu.Unlock()
	if err != nil || !l.MCPHub {
		return
	}
	if slices.Contains(l.RemoteAgents, id) {
		if at, ok := l.remoteSeenAt(id); ok && remoteNow().Sub(at) < remoteTouch {
			return
		}
		touchRemote(id)
		return
	}
	if passedBy(id) {
		return
	}
	if knownAgent(id) == nil || targetByID(id) != nil {
		hereMu.Lock()
		hereSeen[id] = time.Now()
		hereMu.Unlock()
		return
	}
	if _, err := change(func(l *Library) error {
		l.seeRemote(id, remoteNow())
		return nil
	}); err != nil {
		log.Printf("library: recording %s, connected to the MCP router from another computer: %v", id, err)
	}
}

// touchRemote writes that id, a remote agent already, connected now. It
// writes nothing into the agents: the ticks seeRemote can change are a
// remote agent's, for which magpie writes nothing.
func touchRemote(id string) {
	mu.Lock()
	defer mu.Unlock()
	l, err := load()
	if err != nil {
		return
	}
	l.seeRemote(id, remoteNow())
	if err := l.save(); err != nil {
		log.Printf("library: noting %s, connected to the MCP router from another computer: %v", id, err)
	}
}

// seeRemote records that id connected at now: those not seen for
// remoteFor are taken out first, id too, so one back after that is met
// anew.
func (l *Library) seeRemote(id string, now time.Time) {
	for _, x := range slices.Clone(l.RemoteAgents) {
		if l.stale(x, now) {
			l.forgetRemote(x)
		}
	}
	l.meetRemote(id)
	if l.RemoteSeen == nil {
		l.RemoteSeen = map[string]string{}
	}
	l.RemoteSeen[id] = now.UTC().Format(time.RFC3339)
}

// stampRemote gives a remote agent with no stamp, or one that can't be
// read, the time it is loaded at: recorded before RemoteSeen was, it is
// taken as seen when magpie was updated, which the next write keeps. So it
// is neither dropped at once nor kept for good. A stamp of an id no longer
// recorded is let go.
func (l *Library) stampRemote() {
	for id := range l.RemoteSeen {
		if !slices.Contains(l.RemoteAgents, id) {
			delete(l.RemoteSeen, id)
		}
	}
	for _, id := range l.RemoteAgents {
		if _, ok := l.remoteSeenAt(id); !ok {
			if l.RemoteSeen == nil {
				l.RemoteSeen = map[string]string{}
			}
			l.RemoteSeen[id] = remoteNow().UTC().Format(time.RFC3339)
		}
	}
}

// remoteSeenAt is when id last connected, as RemoteSeen says; false when it
// says nothing that can be read.
func (l *Library) remoteSeenAt(id string) (time.Time, bool) {
	at, err := time.Parse(time.RFC3339, l.RemoteSeen[id])
	return at, err == nil
}

// stale is whether id hasn't connected for remoteFor by now. One with no
// stamp that can be read isn't: unknown is never gone.
func (l *Library) stale(id string, now time.Time) bool {
	at, ok := l.remoteSeenAt(id)
	return ok && now.Sub(at) >= remoteFor
}

// remotes are l's remote agents but those not seen for remoteFor.
func (l *Library) remotes() []string {
	now := remoteNow()
	return slices.DeleteFunc(slices.Clone(l.RemoteAgents), func(id string) bool { return l.stale(id, now) })
}

// forgetRemote takes id out of l's remote agents, and its ticks off the
// servers: unless it is an agent on this computer since, whose ticks they
// are now.
func (l *Library) forgetRemote(id string) {
	l.RemoteAgents = slices.DeleteFunc(l.RemoteAgents, func(x string) bool { return x == id })
	delete(l.RemoteSeen, id)
	if targetByID(id) != nil {
		return
	}
	for _, s := range l.MCP {
		s.Agents = set(s.Agents, id, false)
	}
}

// ForgetRemote takes a remote agent off the Library's lists now (the
// page's Remove in MCP servers by agent), its servers with it. It comes
// back, as new, the next time it connects.
func ForgetRemote(id string) (*Result, error) {
	if err := checkAgent(id); err != nil {
		return nil, err
	}
	return changeMCP(func(l *Library) error {
		if !slices.Contains(l.RemoteAgents, id) {
			return fmt.Errorf("%s isn't an agent on another computer here", id)
		}
		l.forgetRemote(id)
		return nil
	})
}

// meetRemote records id as a remote agent in l, and gives it the router's
// servers when no server is ticked for it yet.
func (l *Library) meetRemote(id string) {
	if slices.Contains(l.RemoteAgents, id) {
		return
	}
	l.RemoteAgents = slices.Sorted(slices.Values(append(l.RemoteAgents, id)))
	if slices.ContainsFunc(l.MCP, func(s *Server) bool { return slices.Contains(s.Agents, id) }) {
		return // ticked for it already: the user's, or a sync's
	}
	for _, s := range l.MCP {
		if !s.Hidden && inHub(s, id) {
			s.Agents = slices.Sorted(slices.Values(append(s.Agents, id)))
		}
	}
}

// knownAgent is the agent, or app, whose id is id exactly: never one by an
// alias or a prefix, as Find would take.
func knownAgent(id string) *agent.Agent {
	for _, a := range append(agent.All(), apps()...) {
		if a.ID == id && a.WSL == "" {
			return a
		}
	}
	return nil
}

// passedBy is whether Met passed id by less than hereFor ago.
func passedBy(id string) bool {
	hereMu.Lock()
	defer hereMu.Unlock()
	at, ok := hereSeen[id]
	return ok && time.Since(at) < hereFor
}

// remoteViews are l's remote agents as the page lists them, but those it
// lists already (an agent installed here since, or gone with what magpie
// gave it): each takes any server through the router.
func (l *Library) remoteViews(listed []AgentView) []AgentView {
	var out []AgentView
	for _, id := range l.remotes() {
		if slices.ContainsFunc(listed, func(v AgentView) bool { return v.ID == id }) {
			continue
		}
		a := knownAgent(id)
		if a == nil {
			continue
		}
		v := AgentView{ID: id, Name: a.Name, Icon: a.Icon, MCP: gateway.HubMCPPath + id, Remote: true}
		if l.MCPHub && slices.ContainsFunc(l.MCP, func(s *Server) bool { return slices.Contains(s.Agents, id) && inHub(s, id) }) {
			v.Hub = "on"
		}
		out = append(out, v)
	}
	return out
}

// isRemote is whether id is a remote agent here (Takes, reachNow).
func isRemote(id string) bool {
	mu.Lock()
	l, err := load()
	mu.Unlock()
	return err == nil && slices.Contains(l.remotes(), id)
}
