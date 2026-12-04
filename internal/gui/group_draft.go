package gui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// draftAsk is how a group draft asks its model: through the gateway this
// magpie serves, as magpie's own work (routed, masked and counted). A
// test sets it to a fake.
var draftAsk = func(ctx context.Context, model, system, user string) (string, error) {
	return completeAs(served.Load(), gateway.OwnAgent, ctx, model, "", system, user)
}

// draftModel is the model a group is drafted with: the one magpie's own
// work is done with (translateAuto: memory's pick, else Image
// recognition's, else the automatic one).
var draftModel = translateAuto

// errDraftNoModel is the error of a draft with no model to ask.
var errDraftNoModel = errors.New("no model can draft a group: switch on a provider with a model that sees, or pick one in Settings › Models")

// draftReply is a draft as the GUI shows it, with the model that made it.
type draftReply struct {
	provider.Draft
	Model string `json:"model"`
}

// draftStep is how far a draft under way has got, as its page polls it
// while it waits: the model asked, and which ask this is (past 1, the
// answer before was refused and the model is asked again).
type draftStep struct {
	Model string `json:"model"`
	Try   int    `json:"try"`
}

// draftJobs holds each draft under way by the job id its page gave it,
// until its request ends.
var draftJobs sync.Map // string → draftStep

// groupDraftRoute drafts a routing group from what the user says they
// want (provider.DraftGroup). Nothing is saved: the GUI shows the draft,
// and the user's Create saves it through groups/save. A draft given a
// job reports its steps at GET groups/draft?job= while it runs.
func groupDraftRoute(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/groups/draft", func(rw http.ResponseWriter, r *http.Request) {
		var ask struct {
			provider.DraftAsk
			Job string `json:"job"`
		}
		if err := json.NewDecoder(r.Body).Decode(&ask); err != nil {
			fail(rw, err)
			return
		}
		model, err := draftModel()
		if err == nil && model == "" {
			err = errDraftNoModel
		}
		if err != nil {
			fail(rw, err)
			return
		}
		for _, a := range agent.All() {
			ask.Agents = append(ask.Agents, [2]string{a.ID, a.Name})
		}
		if job := ask.Job; job != "" {
			draftJobs.Store(job, draftStep{Model: model})
			defer draftJobs.Delete(job)
			ask.Step = func(try int) { draftJobs.Store(job, draftStep{Model: model, Try: try}) }
		}
		d, err := provider.DraftGroup(r.Context(), ask.DraftAsk, func(ctx context.Context, system, user string) (string, error) {
			return draftAsk(ctx, model, system, user)
		})
		if err != nil {
			fail(rw, err)
			return
		}
		writeJSON(rw, draftReply{Draft: d, Model: model})
	})
	mux.HandleFunc("GET /api/groups/draft", func(rw http.ResponseWriter, r *http.Request) {
		st, ok := draftJobs.Load(r.URL.Query().Get("job"))
		if !ok {
			rw.WriteHeader(http.StatusNoContent)
			return
		}
		writeJSON(rw, st)
	})
}
