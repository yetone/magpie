package gateway

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/usage"
)

// sideRoute is the Routing page's route of a request the chat path doesn't
// carry: an image, a video's start, an embedding, a rerank or a
// transcription. Each wrote its usage row but began no route, so Usage
// listed it and Routing never did (zzzkl3994 on Discord: a video the
// magpie-image MCP made). One route stands for one request, its tries the
// accounts, keys or group members asked in turn; a video's polls and its
// download are the same generation and add none, as they add no usage row.
// A nil sideRoute does nothing, so a caller with none goes on as before.
type sideRoute struct {
	s     *Server
	r     *http.Request
	tr    *Route
	start time.Time
}

// beginSide begins r's side route: asked is the model as the caller named
// it, prov the provider it resolved to first, group the routing group it
// named (nil for none).
func (s *Server) beginSide(r *http.Request, start time.Time, asked, prov string, group *GroupRef) *sideRoute {
	return s.sideFor(r, Route{Time: start, Model: asked, Provider: prov, Group: group})
}

// beginMedia is beginSide for a request weighed as media are (Route.Media).
func (s *Server) beginMedia(r *http.Request, start time.Time, asked, prov string, group *GroupRef) *sideRoute {
	return s.sideFor(r, Route{Time: start, Model: asked, Provider: prov, Group: group, Media: true})
}

func (s *Server) sideFor(r *http.Request, rt Route) *sideRoute {
	rt.Agent, rt.Session, rt.Order = callerOf(r).agent, sessionOf(r.Header), []Weighed{}
	return &sideRoute{s: s, r: r, tr: s.trace.beginFor(r, rt), start: rt.Time}
}

// id is the route's id, which its usage row names (RouteID); 0 for none.
func (sr *sideRoute) id() int64 {
	if sr == nil {
		return 0
	}
	return sr.tr.ID
}

// masked puts what masking swapped in the request on the route.
func (sr *sideRoute) masked(m *Masked) {
	if sr == nil || m == nil {
		return
	}
	sr.s.trace.update(sr.tr, func(t *Route) { t.Masked = m })
}

// seats puts on the route who was to be asked, first first, as the plan
// weighed them: a chat's route holds every one that was on, and the page
// says from it why the first went first. One there already stays as it is
// (a group's member goes over its own accounts once more).
func (sr *sideRoute) seats(order []Weighed) {
	if sr == nil || len(order) == 0 {
		return
	}
	sr.s.trace.update(sr.tr, func(t *Route) {
		for _, w := range order {
			if !t.seated(w.ID, w.Model) {
				t.Order = append(t.Order, w)
			}
		}
	})
}

// seated is whether id's model is in the route's order.
func (t *Route) seated(id, model string) bool {
	return slices.ContainsFunc(t.Order, func(w Weighed) bool { return w.ID == id && w.Model == model })
}

// seatsOf are the rows of cs, in their order: the plan's, which say what
// it weighed, a bare one for a candidate it had none for. A row of order
// whose candidate was left out since (the calling key's own limits, say)
// isn't among them.
func seatsOf(cs []candidate, order []Weighed) []Weighed {
	out := make([]Weighed, 0, len(cs))
	for _, c := range cs {
		c = c.seated()
		if i := slices.IndexFunc(order, func(w Weighed) bool { return w.ID == c.rest && w.Model == c.model }); i >= 0 {
			out = append(out, order[i])
		} else {
			out = append(out, weighed(c, c.p, weighing{}, false, provider.Chat))
		}
	}
	return out
}

// seated is c named as its row in a route is, when it was made without.
func (c candidate) seated() candidate {
	if c.rest == "" {
		c.rest = candidateOf(c.p, c.model).rest
	}
	return c
}

// try begins a try on c, put in the route's order too when it isn't yet,
// as the page finds a try's seat there; the func it answers ends it.
func (sr *sideRoute) try(c candidate) func(status int, err error) {
	return sr.tryAt(c, time.Now())
}

// tryAt is try for one begun at at, told once it is known who had it
// (a video's start picks its key inside startVideo).
func (sr *sideRoute) tryAt(c candidate, at time.Time) func(status int, err error) {
	if sr == nil {
		return func(int, error) {}
	}
	c = c.seated()
	sr.s.trace.update(sr.tr, func(t *Route) {
		t.Provider = c.p.ID
		if !t.seated(c.rest, c.model) {
			t.Order = append(t.Order, seatsOf([]candidate{c}, nil)...)
		}
		t.Tries = append(t.Tries, Try{ID: c.rest, Model: c.model, Start: at})
	})
	i := -1
	sr.s.trace.update(sr.tr, func(t *Route) { i = len(t.Tries) - 1 })
	return func(status int, err error) {
		ms := time.Since(at).Milliseconds()
		status, err = agentLeft(sr.r, status, err)
		sr.s.trace.update(sr.tr, func(t *Route) {
			if i < 0 || i >= len(t.Tries) {
				return
			}
			try := &t.Tries[i]
			try.Done, try.Status, try.Millis = true, status, ms
			if err != nil {
				try.Error = err.Error()
			}
			// the vendor's moderation refusing the prompt, which the
			// next member is asked (#11111), as a chat's refusal is
			if mediaRefused(status, err) {
				try.Fail = failRefused
			} else if err != nil && usage.CanceledBy(status, err.Error()) {
				try.Fail = failCanceled
			}
		})
	}
}

// end ends the route as the request ended: p and model the ones that had
// it last, u what they counted. A route ends once; a second end is a no-op.
func (sr *sideRoute) end(p provider.Provider, model string, status int, err error, u Usage) {
	if sr == nil {
		return
	}
	ms := time.Since(sr.start).Milliseconds()
	keyID := ""
	if p.Account == nil && p.Key != "" {
		keyID = provider.KeyID(p.Key)
	}
	sr.s.trace.update(sr.tr, func(t *Route) {
		if t.Done {
			return
		}
		if p.ID != "" {
			t.Provider = p.ID
		}
		t.Done, t.Status, t.Millis, t.Tokens, t.Output = true, status, ms, u.Input+u.Output, u.Output
		if err != nil {
			t.Error = err.Error()
		}
		t.Usage = routeUsage(t.Provider, model, keyID, u, "", "")
	})
}

// candidateOf is the candidate p, the key or account a request went out
// on, stands for, named as perKeyBarred names it in rest: the account
// signed in to by the provider's id, another by its user after an "@",
// one of several keys by its key after a "#", else the provider alone.
func candidateOf(p provider.Provider, model string) candidate {
	c := candidate{p: p, model: model, rest: p.ID}
	switch {
	case p.Account != nil:
		if own, err := provider.Find(p.ID); err == nil && own.Account != nil && !strings.EqualFold(own.Account.User, p.Account.User) {
			c.rest = p.ID + "@" + p.Account.User
		}
	case p.Key != "" && len(p.KeysOn()) > 1:
		c.rest = p.ID + "#" + provider.KeyID(p.Key)
	}
	return c
}

type sideRouteKey struct{}

// withSide carries sr to the code that asks each account (drawOnAccounts).
func withSide(ctx context.Context, sr *sideRoute) context.Context {
	if sr == nil {
		return ctx
	}
	return context.WithValue(ctx, sideRouteKey{}, sr)
}

// sideOf is the side route ctx carries, nil for none.
func sideOf(ctx context.Context) *sideRoute {
	sr, _ := ctx.Value(sideRouteKey{}).(*sideRoute)
	return sr
}
