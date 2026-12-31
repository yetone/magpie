package gateway

// The routing behind a Remote magpie (enocxzlw on X): the Routing page of
// the magpie an agent asked showed a try that another magpie answered as
// one opaque step, though that magpie had routed it over its own
// providers, accounts and groups, tried members and fallen over from some.
//
// That magpie's reply already names the member that answered
// (X-Magpie-Model, noteMember), and now its own route's id too
// (routeHeader). The magpie that
// asked keeps both on the try (Try.Remote), with the fingerprint of the
// gateway key it asked with, and its Routing page asks that magpie for the
// route by id with the same key, when the reader opens it
// (GET /v1/magpie/route?id=, routeByID). That magpie answers as it answers
// a session's route: to this computer, or to a key of the gateway it
// shares, and a key held to a budget, models or accounts only of its own
// requests, with no account named (heldKey).

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// routeHeader is the id of the route a reply's request is in: what another
// magpie asks GET /v1/magpie/route?id= for, and what an agent on this
// computer looks its request up by, once the reply is over: what it cost is
// known only then, and is in GET /v1/magpie/usage/requests?route=
// (FremontDango on Discord asked which member of a group answered and what
// it cost). A caller the gateway is shared with isn't told (routingUntold).
const routeHeader = "X-Magpie-Route"

// RemoteRoute is what a Remote magpie's reply said of its own routing.
type RemoteRoute struct {
	// Model: the member that answered there, as its provider/model
	// (X-Magpie-Model), or the last it tried when none could
	Model string `json:"model,omitempty"`
	// Route: the id of the request's route there (routeHeader); 0 from a
	// magpie that doesn't tell it
	Route int64 `json:"route,omitempty"`
	// Key: the fingerprint of the gateway key it was asked with
	// (provider.KeyID), the key the route is asked for with
	Key string `json:"key,omitempty"`
}

// noteRemoteStreamError runs only for a failure read from the remote
// stream. A locally generated error for an empty or broken stream looks
// the same to holdWriter.scan, but the remote never gave its verdict.
// said is the event's own words, its code among them.
func noteRemoteStreamError(w http.ResponseWriter, p provider.Provider, header http.Header, said string) {
	if !p.IsRemoteMagpie() || remoteTellsNext(said) {
		return
	}
	if header.Get(providerHeader) == "" && !strings.EqualFold(strings.TrimSpace(header.Get("X-Should-Retry")), "false") {
		return
	}
	if h := holdOf(w); h != nil {
		h.noRetry = true
	}
}

// remoteTellsNext reports a remote's stream error that is xAI's bare
// permission-denied, with no line of a magpie's on what it means. The
// remote holds the conversation from then on (xaiHeldError): asked again,
// it says so itself and why, and xAI isn't sent the request.
func remoteTellsNext(said string) bool {
	return xaiNoPermission.MatchString(said) && !xaiConvLine.MatchString(said)
}

type thereSinkKey struct{}

// thereSink takes what the replies of a try's Remote magpie say of its
// routing: the provider the try is of, and what takes it.
type thereSink struct {
	id  string
	put func(RemoteRoute)
}

// withThereSink is ctx whose requests to the Remote magpie id say what
// its replies name of its routing to put (heardThere).
func withThereSink(ctx context.Context, id string, put func(RemoteRoute)) context.Context {
	return context.WithValue(ctx, thereSinkKey{}, thereSink{id: id, put: put})
}

// heardThere tells the try of ctx the member and route a reply from p, a
// Remote magpie, names. A vendor's X-Magpie- headers are never read.
func heardThere(ctx context.Context, p provider.Provider, h http.Header) {
	if !p.IsRemoteMagpie() || h == nil {
		return
	}
	s, ok := ctx.Value(thereSinkKey{}).(thereSink)
	if !ok || s.id != p.ID {
		return
	}
	var got RemoteRoute
	if m := strings.TrimSpace(h.Get(modelHeader)); len(m) <= 512 {
		got.Model = m
	}
	if id, err := strconv.ParseInt(strings.TrimSpace(h.Get(routeHeader)), 10, 64); err == nil && id > 0 {
		got.Route = id
	}
	if got.Model != "" || got.Route != 0 {
		s.put(got)
	}
}

// setThere keeps what a Remote magpie's reply said of its routing, in
// place of an earlier reply of the same try's; once the try has its
// status it is what it is, as heardUpstream keeps the headers.
func (h *holdWriter) setThere(r RemoteRoute) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.status != 0 {
		return
	}
	h.there = r
}

// remoteOf is the try's Try.Remote: what p's reply said of its routing,
// with the key it was asked with; nil when it said nothing.
func (h *holdWriter) remoteOf(p provider.Provider) *RemoteRoute {
	h.mu.Lock()
	r := h.there
	h.mu.Unlock()
	if r.Model == "" && r.Route == 0 {
		return nil
	}
	if r.Route != 0 && p.Key != "" {
		r.Key = provider.KeyID(p.Key)
	}
	return &r
}
