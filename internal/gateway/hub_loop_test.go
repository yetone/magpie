package gateway

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/catalog"
)

// A request of a router that has come through this one (RouterHeader
// names its catalog.Self()), or through more routers than hubHopsMax, is
// given no server and no tool, and is told why: the Library isn't asked,
// so a server at this magpie's own router (JiasongShao on X) can't have
// the router list itself without end. One that came through other routers
// only, or an older magpie's "1", is given the servers as before.
func TestHubLoopGivesNothing(t *testing.T) {
	fresh(t)
	f := &bridgeHub{fakeHub: &fakeHub{on: true,
		tools:   map[string][]HubTool{"": {{Server: "fs", Tool: "read", Spec: hubSpec("read")}}},
		servers: map[string][]HubServer{"": {{Name: "fs", Known: true}}},
	}}
	old := MCPHub
	MCPHub = f
	t.Cleanup(func() { MCPHub = old })
	h := lanGuard(New().Handler())
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	names := func(m mcpReply) []string {
		var out []string
		for _, x := range m.Result.Tools {
			out = append(out, x.Name)
		}
		return out
	}
	self := catalog.Self()
	many := strings.Repeat("x,", hubHopsMax) + "y"
	for _, c := range []struct {
		what, via string
		loop      bool
	}{
		{"an older magpie's router", "1", false},
		{"other routers", "a, b", false},
		{"this router", self, true},
		{"this router, through another", "a," + self + ",b", true},
		{"more routers than it takes", many, true},
	} {
		before := len(f.fromRouter)
		got := names(readMCP(t, hubPostAt(h, HubMCPAll, here, list, RouterHeader, c.via)))
		asked := len(f.fromRouter) > before
		if c.loop && (len(got) != 0 || asked) {
			t.Errorf("%s: tools %v, the library asked %v; want none, not asked", c.what, got, asked)
		}
		if !c.loop && !slices.Contains(got, "fs__read") {
			t.Errorf("%s: tools %v, want fs's", c.what, got)
		}
	}
	call := `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"fs__read","arguments":{}}}`
	if m := readMCP(t, hubPostAt(h, HubMCPAll, here, call, RouterHeader, self)); !m.Result.IsError || len(m.Result.Content) == 0 || !strings.Contains(m.Result.Content[0].Text, "itself") {
		t.Errorf("a call through itself: %+v, want it said the router reached itself", m)
	}
	if ran := f.ran(); len(ran) != 0 {
		t.Errorf("ran %v for a router that came through itself", ran)
	}
	init := `{"jsonrpc":"2.0","id":3,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`
	if m := readMCP(t, hubPostAt(h, HubMCPAll+"/agy", here, init, RouterHeader, self)); m.Error != nil || m.Result.ServerInfo.Name != "magpie" {
		t.Errorf("initialize through itself: %+v", m)
	}
}

// RouterVia is the routers a request came through, then this one: what a
// router sends on, so the next one, this one again among them, sees it.
func TestRouterViaAddsItself(t *testing.T) {
	self := catalog.Self()
	if got := RouterVia(context.Background()); got != self {
		t.Errorf("RouterVia of an agent's request = %q, want %q", got, self)
	}
	if got := RouterVia(WithRouter(context.Background(), "a", "b")); got != "a,b,"+self {
		t.Errorf("RouterVia through a, b = %q", got)
	}
	long := make([]string, hubHopsMax+5)
	for i := range long {
		long[i] = "x"
	}
	if got := strings.Split(RouterVia(WithRouter(context.Background(), long...)), ","); len(got) != hubHopsMax+1 {
		t.Errorf("RouterVia through %d routers has %d, want it held to %d", len(long), len(got), hubHopsMax+1)
	}
	if !FromRouter(WithRouter(context.Background())) || FromRouter(context.Background()) {
		t.Error("FromRouter")
	}
}
