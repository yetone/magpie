package provider

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"
)

// RemoteAgentReportPath is where a magpie tells a Remote magpie of its own
// which agents are connected on this computer and the models they are set
// to (#8318, phase 2; AGI_on_the_way on X, wangtx-wtx: one gateway serving
// 20 agents on 6 servers, with nowhere to see which server's agent is set
// to what). It is asked from this computer outward, with the gateway key
// the Remote magpie was added with, so the server needs no port of its
// own open; the remote's Agents page lists what it was told. Nothing is
// ever asked back or changed here.
const RemoteAgentReportPath = "/v1/magpie/agents/report"

// RemoteAgentReportWait is how long a remote magpie has to take a report.
const RemoteAgentReportWait = 8 * time.Second

const errRemoteNoAgentReport = "remote magpie doesn't list this computer's agents; update magpie on that computer"

// AgentReport is what a magpie tells of this computer's agents. ID is a
// secret kept on this computer alone (agent.reportSecret): the remote
// keeps a report under its hash and the key it came with, so another
// computer, with the same key too, can't write over this one's.
type AgentReport struct {
	ID string `json:"id"`
	// Off: forget this computer (its switch was turned off); nothing
	// else is read
	Off bool `json:"off,omitempty"`
	// Device is the computer's name as its calls name it (Via), User the
	// account magpie runs as there, OS its system, Version magpie's
	Device  string          `json:"device,omitempty"`
	User    string          `json:"user,omitempty"`
	OS      string          `json:"os,omitempty"`
	Version string          `json:"version,omitempty"`
	Agents  []ReportedAgent `json:"agents"`
}

// ReportedAgent is one agent connected there: its id and the model it is
// set to, as the remote names it (Remote: one of the remote's own, the
// part after this computer's id for it) or as that computer does, and its
// effort when it has one.
type ReportedAgent struct {
	Agent  string `json:"agent"`
	Model  string `json:"model,omitempty"`
	Remote bool   `json:"remote,omitempty"`
	Effort string `json:"effort,omitempty"`
}

// ErrNoRemoteMagpie: the id is no Remote magpie that is on with a key (it
// was turned off, or removed, with its switch still on): nothing is sent.
var ErrNoRemoteMagpie = errors.New("no Remote magpie that is on with a key")

// SendAgentReport tells the Remote magpie id this computer's agents.
func SendAgentReport(ctx context.Context, id string, r AgentReport) error {
	for _, p := range pickedMagpies() {
		if p.ID != id {
			continue
		}
		b, err := json.Marshal(r)
		if err != nil {
			return err
		}
		_, _, err = remoteSend(ctx, p, http.MethodPost, RemoteAgentReportPath, b, RemoteAgentReportWait, 64<<10, errRemoteNoAgentReport, "")
		return err
	}
	return ErrNoRemoteMagpie
}
