package artifact

import (
	"encoding/json"
	"testing"
)

// A path two templates fit is the one written out furthest, every time: a
// map's order never picks the endpoint.
func TestMatchEndpointPathPicksWrittenOut(t *testing.T) {
	op := map[string]json.RawMessage{"get": json.RawMessage(`{}`)}
	paths := map[string]map[string]json.RawMessage{
		"/items/{id}": op, "/items/mine": op, "/{kind}/mine": op, "/{a}/{b}": op,
		"/post/{id}": {"post": json.RawMessage(`{}`)},
	}
	for path, want := range map[string]string{
		"/items/mine": "/items/mine", "/items/mine/": "/items/mine", "/items/7": "/items/{id}",
		"/x/mine": "/{kind}/mine", "/x/y": "/{a}/{b}", "/post/1": "/{a}/{b}",
	} {
		for range 30 {
			if got, _, ok := matchEndpoint(paths, "get", path); !ok || got != want {
				t.Fatalf("%s is %q (%v), want %s", path, got, ok, want)
			}
		}
	}
	for range 30 {
		if ps, ok := MatchEndpointPath(paths, "GET", "/items/mine"); !ok || len(ps) != 0 {
			t.Fatalf("/items/mine has parameters %v (%v), want none", ps, ok)
		}
	}
	for _, path := range []string{"/items/", "/items/7/x", "/", ""} {
		if got, _, ok := matchEndpoint(paths, "GET", path); ok {
			t.Errorf("%q is %s, want none", path, got)
		}
	}
}
