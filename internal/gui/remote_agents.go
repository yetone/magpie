package gui

import (
	"net/http"
	"time"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/usage"
)

// Agents on other computers (#8318, phase 1; AGI_on_the_way on X,
// wangtx-wtx and sandro1123: one gateway on a server, ~20 agents on 6
// computers, each with a gateway key, some keys shared). The Agents page
// lists the agents found on this computer only; this lists who called
// this gateway from other computers in the last 30 days, by device, as
// the usage log says (usage.RemoteCallers): each agent, by the gateway's
// judgement of its User-Agent and headers, under each key, with when it
// was last seen and the model its newest answered call went to. A caller
// that is no agent magpie knows (a script, a service) is read-only: it
// has no settings for magpie to show. Nothing is asked of, or written on,
// another computer. It is the window's and the signed-in page's, as all
// of /api is; a gateway key never reaches it.

// remoteDays is how far back a caller is listed.
const remoteDays = 30

// remoteName is gateway.ClientName; a test's own, so none looks a name up.
var remoteName, defaultRemoteName = gateway.ClientName, gateway.ClientName

// remoteAgent is one row of the list.
type remoteAgent struct {
	usage.RemoteCaller
	// Device is what tells the computer apart: the other magpie's name
	// (Via), the client a proxy said it passed on (Fwd), the name a
	// lookup found for the address, else the address
	Device string `json:"device"`
	// Name and Icon are the agent's as magpie knows it; ReadOnly a
	// caller that is no agent
	Name     string `json:"name"`
	Icon     string `json:"icon,omitempty"`
	ReadOnly bool   `json:"readOnly,omitempty"`
}

type remoteAgentsReply struct {
	Agents []remoteAgent `json:"agents"`
	// Unknown is why the list couldn't be read; the list says nothing then
	Unknown string `json:"unknown,omitempty"`
}

func remoteAgents(now time.Time) remoteAgentsReply {
	list, ok := usage.RemoteCallers(now.AddDate(0, 0, -remoteDays))
	if !ok {
		return remoteAgentsReply{Agents: []remoteAgent{}, Unknown: "Couldn't read the usage log"}
	}
	out := make([]remoteAgent, 0, len(list))
	for _, c := range list {
		ra := remoteAgent{RemoteCaller: c, Device: c.Via}
		switch {
		case ra.Device != "":
		case c.Fwd != "":
			// the proxy's word for the client it passed on, never looked up
			ra.Device = c.Fwd
		default:
			name, own := remoteName(c.Addr)
			if own {
				// this computer's own address (its LAN one): its own agents
				continue
			}
			ra.Device = name
			if ra.Device == "" {
				ra.Device = c.Addr
			}
		}
		ra.ReadOnly = !usage.IsAgent(c.Agent)
		ra.Name = usage.AgentName(c.Agent)
		if a, err := agent.Find(c.Agent); err == nil && !ra.ReadOnly {
			ra.Name, ra.Icon = a.Name, a.Icon
		}
		out = append(out, ra)
	}
	return remoteAgentsReply{Agents: out}
}

func remoteAgentsAPI(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/agents/remote", func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Cache-Control", "no-store")
		writeJSON(rw, remoteAgents(time.Now()))
	})
}
