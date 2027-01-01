package gateway

import (
	"net/http"
	"time"

	"github.com/yetone/magpie/internal/provider"
)

// turnedAwayRoute puts on the Routing page a request serve answered
// itself before it was routed, call saying why: it had a usage row and
// no route, and the Routing page showed nothing of it (canlee886 on X:
// a Codex compaction held at the usage cap the user set answered "You've
// hit your usage limit", and Routing had no request). So does one whose
// images weren't described before it was routed: its describers' rows
// stood in for it while it waited (noteRoute), and without this it had
// none of its own once it ended (Pkh on Discord: only "Image
// description" rows, the request they were for gone). One magpie
// answered for, held too long (giveUp), has its own already.
func (s *Server) turnedAwayRoute(r *http.Request, call *Call, start time.Time) {
	if call.Route != 0 {
		return
	}
	if f := inflightOf(r.Context()); f != nil {
		f.mu.Lock()
		answered := f.unrouted != nil && f.unrouted.ended
		f.mu.Unlock()
		if answered {
			return
		}
	}
	rt := s.trace.beginFor(r, Route{Time: start, Agent: call.Agent, Session: sessionOf(r.Header), Kind: call.Kind, For: call.For, Model: call.Model, Provider: "magpie"})
	ms := time.Since(start).Milliseconds()
	s.trace.update(rt, func(t *Route) {
		t.Done, t.Status, t.Error, t.Millis, t.CapHeld = true, call.Status, call.Error, ms, call.CapHeld
		t.Masking = maskingMs(r.Context(), 0)
	})
	call.Route = rt.ID
}

// codexUnmasked is serve's turnedAway for a turn on Codex's own sign-in
// that masking failed for, or that its agent gave up while it was masked:
// it goes nowhere, and had no route and no usage row to say so. Its body
// isn't masked, so no log has it.
func (s *Server) codexUnmasked(r *http.Request, base string, on *provider.Provider, model string, start time.Time, err error) {
	served, _ := codexServed(base, r.Header, on)
	call := Call{Time: start, From: provider.Responses, To: provider.Responses, Model: model, Provider: served,
		Agent: callerOf(r).agent, Kind: callKind(r.Header), Status: maskStatus(err), Error: err.Error(), headers: headerLogOf(r.Context())}
	if r.Context().Err() != nil {
		call.Status, call.Error = canceled(r.Context())
	}
	s.turnedAwayRoute(r, &call, start)
	call.Millis = time.Since(start).Milliseconds()
	call.refused = true
	s.record(call)
	logTurnedAway(r, &call, start, provider.Responses)
}
