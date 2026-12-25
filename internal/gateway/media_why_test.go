package gateway

import (
	"context"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// The Routing page says why the first went first from the route's order,
// and an image, video, embedding, rerank or audio request's held only the
// ones tried: answered at once, a group of several had "one key on —
// nothing to choose between" (#11426). It holds every member, account and
// key that was on, as a chat's does, with what the routing weighed.
func TestMediaRouteHoldsEveryOneThatWasOn(t *testing.T) {
	for _, m := range append([]string{"chat"}, mediaKindModels...) {
		for _, routing := range []string{provider.Ordered, provider.LeastUsed, provider.Fastest, provider.Rotate} {
			for _, keys := range []bool{false, true} {
				name, at := m+"/group/"+routing, "group/g"
				if keys {
					name, at = m+"/keys/"+routing, "x/"+m
				}
				t.Run(name, func(t *testing.T) {
					s, asked := mediaVendors(t, keys)
					if keys {
						p, err := provider.Find("x")
						if err != nil {
							t.Fatal(err)
						}
						p.Routing = routing
						if err := provider.Save(*p); err != nil {
							t.Fatal(err)
						}
					} else if err := provider.SaveGroup(provider.Group{ID: "g", Name: "g", Members: []string{"x/" + m, "y/" + m}, Routing: routing}); err != nil {
						t.Fatal(err)
					}
					askMedia(t, s, m, at)
					if got := asked(); len(got) != 1 {
						t.Fatalf("asked %q, want one", got)
					}
					routes := s.Trace(context.Background(), 0, 0).Routes
					if len(routes) != 1 {
						t.Fatalf("%d routes, want the one", len(routes))
					}
					tr := routes[0]
					if len(tr.Tries) != 1 || len(tr.Order) != 2 {
						t.Fatalf("%d tries and %d in the order, want 1 and the 2 that were on: %+v", len(tr.Tries), len(tr.Order), tr.Order)
					}
					if tr.Order[0].ID != tr.Tries[0].ID || tr.Order[0].Model != m || tr.Order[1].ID == tr.Order[0].ID {
						t.Errorf("tried %s first, the order %s, %s", tr.Tries[0].ID, tr.Order[0].ID, tr.Order[1].ID)
					}
					// a chat is weighed by its tokens and speed, these by
					// their requests, and nothing times them
					media := m != "chat"
					if tr.Media != media {
						t.Errorf("media %v, want %v", tr.Media, media)
					}
					for _, w := range tr.Order {
						if counted := w.Calls != nil; counted != (media && routing == provider.LeastUsed) {
							t.Errorf("%s: requests counted %v", w.ID, counted)
						}
					}
				})
			}
		}
	}
}
