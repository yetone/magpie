package gui

import (
	"net/http"
	"time"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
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
	// Reported is the id of the reported computer (Devices) this caller
	// is one of that computer's: its Via and key are that computer's,
	// and no other reported computer's
	Reported string `json:"reported,omitempty"`
}

// reportedDevice is a computer whose magpie reports its agents here
// (#8318, phase 2: gateway.ReportedDevices), with each agent's name and
// icon as magpie knows it.
type reportedDevice struct {
	gateway.ReportedDevice
	Agents []reportedAgent `json:"agents"`
}

type reportedAgent struct {
	provider.ReportedAgent
	Name string `json:"name"`
	Icon string `json:"icon,omitempty"`
}

type remoteAgentsReply struct {
	Agents []remoteAgent `json:"agents"`
	// Unknown is why the list couldn't be read; the list says nothing then
	Unknown string `json:"unknown,omitempty"`
	// Devices are the computers that report their agents here, under a
	// gateway key that is still on; DevicesUnknown why they couldn't be
	// read
	Devices        []reportedDevice `json:"devices"`
	DevicesUnknown string           `json:"devicesUnknown,omitempty"`
}

func remoteAgents(now time.Time) remoteAgentsReply {
	devices, devicesUnknown := reportedDevices(now)
	list, ok := usage.RemoteCallers(now.AddDate(0, 0, -remoteDays))
	if !ok {
		return remoteAgentsReply{Agents: []remoteAgent{}, Unknown: "Couldn't read the usage log", Devices: devices, DevicesUnknown: devicesUnknown}
	}
	// a caller another magpie passed on is that computer's reported
	// one, when one computer alone reported under its name and key
	type nameKey struct{ device, key string }
	reportedAs := map[nameKey][]string{}
	for _, d := range devices {
		k := nameKey{d.Device, d.KeyID}
		reportedAs[k] = append(reportedAs[k], d.ID)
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
		if ids := reportedAs[nameKey{c.Via, c.KeyID}]; c.Via != "" && len(ids) == 1 {
			ra.Reported = ids[0]
		}
		ra.ReadOnly = !usage.IsAgent(c.Agent)
		ra.Name = usage.ShownAgent(c.Agent)
		if a, err := agent.Find(c.Agent); err == nil && !ra.ReadOnly {
			ra.Name, ra.Icon = a.Name, a.Icon
		}
		out = append(out, ra)
	}
	return remoteAgentsReply{Agents: out, Devices: devices, DevicesUnknown: devicesUnknown}
}

// reportedDevices are the computers reporting their agents here, under a
// key that still lets them in (one removed or turned off takes its
// computers off the page), with the key's name as it is now; why they
// couldn't be read when they couldn't.
func reportedDevices(now time.Time) ([]reportedDevice, string) {
	list, err := gateway.ReportedDevices(now)
	if err != nil {
		return []reportedDevice{}, "Couldn't read what other computers reported"
	}
	names := map[string]string{}
	if keys, err := access.List(); err == nil {
		for _, k := range keys {
			names[k.ID] = k.Name
		}
	}
	on := map[string]bool{}
	out := []reportedDevice{}
	for _, d := range list {
		ok, seen := on[d.KeyID]
		if !seen {
			ok = access.On(d.KeyID)
			on[d.KeyID] = ok
		}
		if !ok {
			continue
		}
		if n := names[d.KeyID]; n != "" {
			d.KeyName = n
		}
		rd := reportedDevice{ReportedDevice: d, Agents: make([]reportedAgent, 0, len(d.Agents))}
		for _, a := range d.Agents {
			ra := reportedAgent{ReportedAgent: a, Name: usage.ShownAgent(a.Agent)}
			if x, err := agent.Find(a.Agent); err == nil {
				ra.Name, ra.Icon = x.Name, x.Icon
			}
			rd.Agents = append(rd.Agents, ra)
		}
		out = append(out, rd)
	}
	return out, ""
}

func remoteAgentsAPI(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/agents/remote", func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Cache-Control", "no-store")
		writeJSON(rw, remoteAgents(time.Now()))
	})
}
