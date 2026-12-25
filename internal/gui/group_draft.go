package gui

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"

	"github.com/yetone/magpie/internal/agent"
	"github.com/yetone/magpie/internal/catalog"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

// draftAsk is how a group draft asks its model: through the gateway this
// magpie serves, as magpie's own work (routed, masked and counted). A
// test sets it to a fake.
var draftAsk = func(ctx context.Context, model, system, user string) (string, error) {
	return completeAs(served.Load(), gateway.OwnAgent, gateway.GroupDraftAgent, ctx, model, settings.Shared().GroupDraftEffort, system, user)
}

// draftEfforts are the reasoning levels of the model that drafts groups
// now, and the one it is asked at when one is picked (GroupDraftEffort
// fitted to them), for its pickers to offer: s's pick when magpie finds
// it, else auto, Automatic's.
func draftEfforts(s settings.Settings, auto string) ([]string, string) {
	m := auto
	if s.GroupDraft != "" && pickFound(s.GroupDraft) {
		m = s.GroupDraft
	}
	if m == "" {
		return nil, ""
	}
	return gateway.ModelEfforts(m), gateway.SideEffort(m, s.GroupDraftEffort)
}

// draftModel is the model a group is drafted with: the one the user
// picked for it (settings.GroupDraft, YALLFM on X), else draftAuto's. A
// pick magpie can't find any more is passed over for draftAuto's, and
// the draft says so (draftReply.Missing); the pick itself stays saved.
var draftModel = func() (string, error) {
	if v := settings.Shared().GroupDraft; v != "" && pickFound(v) {
		return v, nil
	}
	return draftAuto()
}

// draftAuto is the model a group is drafted with when none is picked for
// it, which Automatic names: the one magpie's own work is done with
// (translateAuto: memory's pick, else Image recognition's, else the
// automatic one).
var draftAuto = translateAuto

// errDraftNoModel is the error of a draft with no model to ask.
var errDraftNoModel = errors.New("no model can draft a group: switch on a provider with a model that sees, or pick one in Settings › Models › Advanced")

// draftReply is a draft as the GUI shows it, with the model that made
// it, and what its picker shows: the model picked for drafting
// (settings.GroupDraft, "" for Automatic), the one Automatic is, and
// whether the pick is one magpie can't find any more.
type draftReply struct {
	provider.Draft
	Model   string `json:"model"`
	Picked  string `json:"picked,omitempty"`
	Auto    string `json:"auto,omitempty"`
	Missing bool   `json:"missing,omitempty"`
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
		picked := settings.Shared().GroupDraft
		auto, _ := draftAuto() // only named in the picker
		writeJSON(rw, draftReply{Draft: d, Model: model, Picked: picked, Auto: auto, Missing: translateMissing(picked) != ""})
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

// groupReplayRoute runs a group, drafted or saved, over the user's recent
// requests as the routing history kept them (gateway.Replay): where each
// would go first, by which rule, and which no rule sends. Nothing is
// asked of any model, the group's classifier included, and nothing is
// saved. A Smart edit names the group it changes (of): its own requests
// are replayed when it had any.
func groupReplayRoute(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/groups/replay", func(rw http.ResponseWriter, r *http.Request) {
		var ask struct {
			Group provider.Group `json:"group"`
			Of    string         `json:"of"`
		}
		if err := json.NewDecoder(r.Body).Decode(&ask); err != nil {
			fail(rw, err)
			return
		}
		g, err := provider.CheckGroup(ask.Group)
		if err != nil {
			fail(rw, err)
			return
		}
		g = provider.AsRead(g) // its pattern's models among its members
		routes, scope := gateway.RecentRequests(ask.Of)
		out := gateway.Replay(g, provider.MembersOf(g), routes)
		out.Scope = scope
		writeJSON(rw, out)
	})
}

// groupPlanRoute is where a group, drafted or saved, would send requests
// now, under the routing its editor has picked (humorce on Discord): the
// gateway's own plan of it over the state it has now, made dry
// (gateway.PlanGroup) — no request sent, nothing recorded, no pool's turn
// moved. A draft not named yet is planned as "draft": no group of the
// user's has that pool's turns.
func groupPlanRoute(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/groups/plan", func(rw http.ResponseWriter, r *http.Request) {
		var ask struct {
			Group struct {
				provider.Group
				// as groups/save has them
				From        string `json:"from"`
				PinnedSince bool   `json:"pinnedSince"`
			} `json:"group"`
		}
		if err := json.NewDecoder(r.Body).Decode(&ask); err != nil {
			fail(rw, err)
			return
		}
		if strings.TrimSpace(ask.Group.ID) == "" && provider.GroupSlug(ask.Group.Name) == "" {
			ask.Group.ID = "draft"
		}
		g, err := provider.CheckGroup(ask.Group.Group)
		if err != nil {
			fail(rw, err)
			return
		}
		if g.First != "" {
			// a pin the draft's own order lets go once saved
			g.First = provider.FirstSaved(cmp.Or(ask.Group.From, g.ID), g, ask.Group.PinnedSince)
		}
		// with its pattern's models, where the gateway routes them
		writeJSON(rw, gateway.PlanGroup(provider.AsRead(g)))
	})
}

// patternSaid is what the gateway makes of a pattern typed into a group's
// editor: Pattern as typed, Clean as the group keeps it, Refused "id"
// (a model's id, no pattern) or "regexp" (one magpie can't read, Error
// says why), and the models it matches now. Meant, for one that matches
// none, is the pattern its writer most likely meant and MeantModels its
// models (provider.PatternMeant): the editor adds that one in its place,
// and offers it beside a saved one.
type patternSaid struct {
	Pattern     string   `json:"pattern"`
	Clean       string   `json:"clean,omitempty"`
	Refused     string   `json:"refused,omitempty"`
	Error       string   `json:"error,omitempty"`
	Models      []string `json:"models"`
	Meant       string   `json:"meant,omitempty"`
	MeantModels []string `json:"meantModels,omitempty"`
}

// groupPatternsRoute reads patterns typed into a group's editor as the
// gateway reads a saved group's (provider.CleanPattern, PatternModels).
// The editor's own RegExp reads some of Go's syntax otherwise — (?P<n>…),
// a (?i) past the start, [[:alpha:]], \pL, \A…\z — and it kept an id's
// "magpie/", so it showed matching nothing, or refused, a pattern the
// group then saved and routed by.
func groupPatternsRoute(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/groups/patterns", func(rw http.ResponseWriter, r *http.Request) {
		var ask struct {
			Patterns []string `json:"patterns"`
			// Provider, from a provider's editor: its patterns are read
			// over the models of its list the editor holds (Models), as
			// its picks take them (provider.ProviderPatternModels)
			Provider string `json:"provider"`
			Models   []struct {
				ID   string `json:"id"`
				Free bool   `json:"free"`
			} `json:"models"`
		}
		if err := json.NewDecoder(r.Body).Decode(&ask); err != nil {
			fail(rw, err)
			return
		}
		var listed []catalog.Model
		for _, m := range ask.Models {
			listed = append(listed, catalog.Model{ID: m.ID, Free: m.Free})
		}
		out := make([]patternSaid, 0, len(ask.Patterns))
		for _, p := range ask.Patterns {
			s := patternSaid{Pattern: p, Models: []string{}}
			clean, err := provider.CleanPattern(p)
			var id provider.NotPatternError
			switch {
			case errors.As(err, &id):
				s.Refused, s.Error = "id", err.Error()
			case err != nil:
				s.Refused, s.Error = "regexp", err.Error()
			case clean != "":
				s.Clean = clean
				if ask.Provider != "" {
					if m, meant, mm := provider.ProviderPatternModels(ask.Provider, listed, clean); m != nil {
						s.Models = m
					} else {
						s.Meant, s.MeantModels = meant, mm
					}
				} else if m := provider.PatternModels(clean); m != nil {
					s.Models = m
				} else {
					s.Meant, s.MeantModels = provider.PatternMeant(clean)
				}
				if provider.PatternTooSlow(clean) {
					s = patternSaid{Pattern: p, Models: []string{}, Refused: "regexp", Error: "it takes too long to match: magpie gave up on it"}
				}
			}
			out = append(out, s)
		}
		writeJSON(rw, map[string]any{"patterns": out})
	})
}
