package gui

import (
	"testing"
	"time"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/sessions"
)

// quentin_hsu on X: Routing showed OpenCode's requests under their
// session's title and Dim's under none. Dim sends no session id; the
// gateway keys its requests by the first prompt typed in the session
// (sessions.DimConv), which the session lists among its Convs, and the
// page names the route by it as it does dsh's. Two sessions opened with
// the same words name neither; another agent's route with that key, and
// a route naming its own session, stay as they came.
func TestRoutingDimRoutesNameTheirSession(t *testing.T) {
	sandboxHome(t)
	const chat, resp, twin1, twin2 = "27c0396c-9f5f-478d-a671-d64505b5d3b1", "2a193630-0593-4c37-86ab-812e26f649e3", "dim-twin-1", "dim-twin-2"
	a, b, twin := sessions.DimConv("Please fix the flaky login test"), sessions.DimConv("修一下 \"login\" 测试\nsecond line\ttab"), sessions.DimConv("hi")
	list := []sessions.Session{
		{Agent: "dim", ID: chat, Convs: []string{a}},
		{Agent: "dim", ID: resp, Convs: []string{b}},
		{Agent: "dim", ID: twin1, Convs: []string{twin}},
		{Agent: "dim", ID: twin2, Convs: []string{twin}},
	}
	routeConvs.Lock()
	routeConvs.of, routeConvs.at = routeOwners(list), time.Now()
	routeConvs.Unlock()
	t.Cleanup(func() {
		routeConvs.Lock()
		routeConvs.of, routeConvs.at = nil, time.Time{}
		routeConvs.Unlock()
	})
	defer func(f, k time.Duration) { convsFresh, convsKept = f, k }(convsFresh, convsKept)
	convsFresh, convsKept = time.Hour, time.Hour

	routes := []gateway.Route{
		{ID: 1, Agent: "dim", Conv: a, Done: true},
		{ID: 2, Agent: "dim", Conv: b, Done: true},
		{ID: 3, Agent: "dim", Conv: twin, Done: true},
		{ID: 4, Agent: "opencode", Conv: a, Done: true},
		{ID: 5, Agent: "dim", Conv: a, Session: "own-1", Done: true},
	}
	got := map[int64]string{}
	for _, r := range pricedRoutes(routes) {
		got[r.ID] = r.Session
	}
	want := map[int64]string{1: chat, 2: resp, 3: "", 4: "", 5: "own-1"}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("route %d: session %q, want %q", id, got[id], w)
		}
	}
}
