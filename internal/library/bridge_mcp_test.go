package library

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/provider"
)

// fakeRemotes has the Remote magpies in providers.json be hs, or
// providers.json unreadable with err.
type fakeRemotes struct {
	hs  []provider.RemoteHub
	err error
}

func fakeRemoteHubs(t *testing.T, hs ...provider.RemoteHub) *fakeRemotes {
	t.Helper()
	f := &fakeRemotes{hs: hs}
	old := remoteHubs
	t.Cleanup(func() { remoteHubs = old })
	remoteHubs = func() ([]provider.RemoteHub, error) { return slices.Clone(f.hs), f.err }
	return f
}

func loaded(t *testing.T) *Library {
	t.Helper()
	l, err := load()
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// A Remote magpie that says it serves its MCP router (treeman_26897 on
// Discord) is a Library server of its own: named for the provider, at its
// router with its key, kept to this computer, on for the agents given the
// hub's entry, its tools in their hub. It is asked as a router asks
// another's, and isn't given to another magpie's router. The provider's
// key changed, the server's is; edited in the Library's editor as it was,
// it stays the provider's; edited to another address, the user's own.
func TestRemoteMagpieRouterIsAServer(t *testing.T) {
	hubSandbox(t)
	var seen http.Header
	srv := httptest.NewServer(mcpHandler(t, false, &seen))
	t.Cleanup(srv.Close)
	f := fakeRemoteHubs(t, provider.RemoteHub{ID: "home", Name: "Home magpie", Root: srv.URL + "/", Key: "k1"})
	fake := fakeStdio(t, "ok", nil)
	fake.Agents = []string{"claude"}
	ok(t)(SaveServer("", *fake))
	ok(t)(SetMCPHub(true))

	if provider.RemoteHubAsk("home") {
		t.Fatal("a Remote magpie whose switch is off is asked")
	}
	ok(t)(SetRemoteMCP("home", true))
	if !provider.RemoteHubAsk("home") {
		t.Fatal("a Remote magpie switched on, not offered yet, isn't asked")
	}
	provider.RemoteHubFound("home")
	l := loaded(t)
	s := l.server("home-magpie")
	if s == nil {
		t.Fatalf("no server for the Remote magpie: %+v", l.MCP)
	}
	if s.Bridge != "home" || !s.Local || s.Transport != "http" || s.URL != srv.URL+gateway.HubMCPAll ||
		s.Headers["Authorization"] != "Bearer k1" || !slices.Equal(s.Agents, []string{"claude"}) {
		t.Fatalf("the Remote magpie's server: %+v", s)
	}
	if provider.RemoteHubAsk("home") {
		t.Error("a Remote magpie offered once is asked again")
	}

	ctx := context.Background()
	hub := theHub{}
	if got := hubNames(hub.Tools(ctx, "claude")); !slices.Contains(got, "home-magpie/a") {
		t.Fatalf("claude's hub tools %v, want home-magpie's", got)
	}
	if seen.Get(gateway.RouterHeader) == "" || seen.Get("Authorization") != "Bearer k1" {
		t.Errorf("the router asked with %v, want its key and %s", seen, gateway.RouterHeader)
	}
	if ss := hub.Servers("claude"); !slices.ContainsFunc(ss, func(s gateway.HubServer) bool { return s.Name == "home-magpie" && s.Bridge }) {
		t.Errorf("the gateway isn't told home-magpie is a Remote magpie's router: %+v", ss)
	}
	// another magpie's router isn't given it
	rctx := gateway.WithRouter(ctx)
	if got := hubNames(hub.Tools(rctx, "claude")); slices.Contains(got, "home-magpie/a") || !slices.Contains(got, "fake/a") {
		t.Fatalf("a router's tools %v, want fake's alone", got)
	}
	if _, err := hub.Call(rctx, "claude", "home-magpie", "a", json.RawMessage(`{}`)); err == nil {
		t.Error("home-magpie's tool ran for a router")
	}
	if res, err := hub.Call(ctx, "claude", "home-magpie", "a", json.RawMessage(`{}`)); err != nil || !strings.HasPrefix(hubText(t, res), "remote ") {
		t.Fatalf("home-magpie's a: %s %v", res, err)
	}

	// the provider's key changed
	f.hs[0].Key = "k2"
	ok(t)(Sync())
	if s := loaded(t).server("home-magpie"); s.Headers["Authorization"] != "Bearer k2" {
		t.Fatalf("the key changed, the server's headers: %v", s.Headers)
	}
	// edited as it was, by an editor that sends neither Bridge nor Local
	ed := *loaded(t).server("home-magpie")
	ed.Bridge, ed.Local, ed.Agents = "", false, []string{"claude", "codex"}
	ok(t)(SaveServer("home-magpie", ed))
	if s := loaded(t).server("home-magpie"); s.Bridge != "home" || !s.Local {
		t.Fatalf("edited as it was, no longer the Remote magpie's: %+v", s)
	}
	// edited to another address: the user's own, not changed again
	ed.URL = srv.URL + "/mine"
	ok(t)(SaveServer("home-magpie", ed))
	f.hs[0].Key = "k3"
	ok(t)(Sync())
	if s := loaded(t).server("home-magpie"); s.Bridge != "" || !s.Local || s.URL != srv.URL+"/mine" || s.Headers["Authorization"] != "Bearer k2" {
		t.Fatalf("edited to another address: %+v", s)
	}
}

// The server is offered once each time its switch is turned on: removed
// by the user, it isn't added again until the switch is turned on again
// (removing it turned the switch off); the provider removed and added
// again, its switch is off. Switched off for an agent, it stays off. One the user has at that magpie's router already
// is the one. The provider removed takes its server with it; one turned
// off keeps it (RemoteHubs still lists it); providers.json unreadable
// takes nothing out. A name a server has already, or the hub's own entry's,
// isn't given it.
func TestRemoteMagpieRouterOfferedOnce(t *testing.T) {
	hubSandbox(t)
	home := provider.RemoteHub{ID: "home", Name: "Home", Root: "http://192.168.1.9:3425", Key: "k"}
	f := fakeRemoteHubs(t, home)
	has := func(name string) bool { t.Helper(); return loaded(t).server(name) != nil }

	// the user's own at that magpie's router: none beside it
	ok(t)(SaveServer("", Server{Name: "office", Transport: "http", URL: "http://192.168.1.9:3425" + gateway.HubMCPPath + "claude"}))
	ok(t)(SetRemoteMCP("home", true))
	provider.RemoteHubFound("home")
	if l := loaded(t); len(l.MCP) != 1 || !slices.Contains(l.BridgesOffered, "home") {
		t.Fatalf("beside the user's own: %+v, offered %v", l.MCP, l.BridgesOffered)
	}
	ok(t)(RemoveServer("office"))
	provider.RemoteHubFound("home")
	if has("home") {
		t.Fatal("offered once already, added after the user's own was removed")
	}

	// the provider removed and added again: offered again
	f.hs = nil
	ok(t)(Sync())
	if slices.Contains(loaded(t).BridgesOffered, "home") {
		t.Fatal("the provider removed, still offered")
	}
	f.hs = []provider.RemoteHub{home}
	provider.RemoteHubFound("home")
	if has("home") || RemoteMCPOn()["home"] {
		t.Fatal("the provider added again, its switch on")
	}
	ok(t)(SetRemoteMCP("home", true))
	provider.RemoteHubFound("home")
	if !has("home") {
		t.Fatal("the provider added again and switched on, no server")
	}
	if a := loaded(t).server("home").Agents; len(a) != 0 {
		t.Errorf("with the hub off, on for %v, want none", a)
	}
	// switched on, then off, for claude: off it stays
	ok(t)(ServerAgents("home", []string{"claude"}))
	ok(t)(ServerAgents("home", nil))
	ok(t)(Sync())
	provider.RemoteHubFound("home")
	if a := loaded(t).server("home").Agents; len(a) != 0 {
		t.Errorf("switched off, on for %v", a)
	}
	// removed by the user: not back
	ok(t)(RemoveServer("home"))
	ok(t)(Sync())
	provider.RemoteHubFound("home")
	if has("home") {
		t.Fatal("a server the user removed came back")
	}
	if RemoteMCPOn()["home"] || provider.RemoteHubAsk("home") {
		t.Fatal("its server removed in the Library, the switch is still on")
	}

	// providers.json unreadable takes nothing out
	f.hs = nil
	ok(t)(Sync())
	f.hs = []provider.RemoteHub{home}
	ok(t)(SetRemoteMCP("home", true))
	provider.RemoteHubFound("home")
	f.err = errors.New("unreadable")
	f.hs = nil
	ok(t)(Sync())
	if !has("home") || !slices.Contains(loaded(t).BridgesOffered, "home") {
		t.Fatal("providers.json unreadable took the server out")
	}
	f.err = nil
	ok(t)(Sync())
	if has("home") {
		t.Fatal("the provider removed kept its server")
	}
	if l := loaded(t); len(l.BridgesOn) != 0 {
		t.Fatalf("the provider removed kept its switch: %v", l.BridgesOn)
	}

	// a provider being tried in the editor, not saved: nothing
	provider.RemoteHubFound("nope")
	if l := loaded(t); len(l.MCP) != 0 || len(l.BridgesOffered) != 0 {
		t.Fatalf("a provider not saved: %+v, offered %v", l.MCP, l.BridgesOffered)
	}

	// names: the hub's own entry's isn't given, nor one a server has
	ok(t)(SaveServer("", Server{Name: "magpie-remote", Transport: "http", URL: "https://example.com/mcp"}))
	f.hs = []provider.RemoteHub{{ID: "m", Name: "magpie", Root: "http://10.0.0.2:3425", Key: "k"}, {ID: "x", Name: "!!", Root: "http://10.0.0.3:3425", Key: "k"}}
	ok(t)(SetRemoteMCP("m", true))
	ok(t)(SetRemoteMCP("x", true))
	provider.RemoteHubFound("m")
	provider.RemoteHubFound("x")
	l := loaded(t)
	if s := l.server("magpie-remote-2"); s == nil || s.Bridge != "m" {
		t.Errorf("a Remote magpie called magpie: %+v", l.MCP)
	}
	if s := l.server("x"); s == nil || s.Bridge != "x" {
		t.Errorf("a Remote magpie whose name gives no name: %+v", l.MCP)
	}
}

// Adding a Remote magpie's router to the Library is the user's call
// (treeman_26897): with the switch off it isn't asked nor given a server;
// turned on, it is; turned off, its server is taken out, and on again it
// is offered again. A server added before the switch was there (no
// BridgesOn) is kept, the switch shown on, and the provider's key still
// reaches it.
func TestRemoteMagpieMCPIsOptIn(t *testing.T) {
	hubSandbox(t)
	f := fakeRemoteHubs(t, provider.RemoteHub{ID: "home", Name: "Home", Root: "http://192.168.1.9:3425", Key: "k"})
	has := func() bool { t.Helper(); return loaded(t).server("home") != nil }

	if provider.RemoteHubAsk("home") || RemoteMCPOn()["home"] {
		t.Fatal("switched off, asked")
	}
	provider.RemoteHubFound("home")
	if has() {
		t.Fatal("switched off, given a server")
	}
	ok(t)(SetRemoteMCP("home", true))
	if !RemoteMCPOn()["home"] {
		t.Fatal("switched on, read as off")
	}
	provider.RemoteHubFound("home")
	if !has() {
		t.Fatal("switched on, no server")
	}
	ok(t)(SetRemoteMCP("home", false))
	if has() || RemoteMCPOn()["home"] || provider.RemoteHubAsk("home") {
		t.Fatal("switched off, its server kept")
	}
	ok(t)(SetRemoteMCP("home", true))
	provider.RemoteHubFound("home")
	if !has() {
		t.Fatal("switched on again, not offered again")
	}

	// one added before the switch: a server with its Bridge, no BridgesOn
	ok(t)(change(func(l *Library) error { l.BridgesOn = nil; return nil }))
	if !has() || !RemoteMCPOn()["home"] {
		t.Fatalf("a server from before the switch: kept %v, switch on %v", has(), RemoteMCPOn()["home"])
	}
	f.hs[0].Key = "k2"
	ok(t)(Sync())
	if s := loaded(t).server("home"); s == nil || s.Headers["Authorization"] != "Bearer k2" {
		t.Fatalf("a server from before the switch, the key changed: %+v", s)
	}
	ok(t)(SetRemoteMCP("home", false))
	if has() {
		t.Fatal("a server from before the switch, switched off, kept")
	}
}

// A Remote magpie renamed, its name and id (treeman_26897: its server
// went), keeps its server, under the id it has now, with its switch and
// its offer; and renamed again, still.
func TestRemoteMagpieMCPFollowsRename(t *testing.T) {
	hubSandbox(t)
	f := fakeRemoteHubs(t, provider.RemoteHub{ID: "remote-magpie", Name: "Remote magpie", Root: "http://192.168.1.9:3425", Key: "k"})
	ok(t)(SetRemoteMCP("remote-magpie", true))
	provider.RemoteHubFound("remote-magpie")
	if s := loaded(t).server("remote-magpie"); s == nil || s.Bridge != "remote-magpie" {
		t.Fatalf("no server: %+v", loaded(t).MCP)
	}
	for _, to := range []provider.RemoteHub{
		{ID: "home", Name: "Home", Root: "http://192.168.1.9:3425", Key: "k", Was: []string{"remote-magpie"}},
		{ID: "lab", Name: "Lab", Root: "http://192.168.1.9:3425", Key: "k", Was: []string{"remote-magpie", "home"}},
	} {
		f.hs = []provider.RemoteHub{to}
		if on := RemoteMCPOn(); !on[to.ID] {
			t.Fatalf("renamed %s, read before a sync: switch %v", to.ID, on)
		}
		ok(t)(Sync())
		l := loaded(t)
		s := l.server("remote-magpie")
		if s == nil || s.Bridge != to.ID {
			t.Fatalf("renamed %s, the server: %+v", to.ID, l.MCP)
		}
		if !slices.Equal(l.BridgesOn, []string{to.ID}) || !slices.Equal(l.BridgesOffered, []string{to.ID}) {
			t.Fatalf("renamed %s: on %v, offered %v", to.ID, l.BridgesOn, l.BridgesOffered)
		}
		if provider.RemoteHubAsk(to.ID) {
			t.Errorf("renamed %s, offered again", to.ID)
		}
	}
	// an id it had that another provider has now is that one's
	f.hs = append(f.hs, provider.RemoteHub{ID: "home", Name: "Home", Root: "http://10.0.0.7:3425", Key: "k"})
	ok(t)(Sync())
	if l := loaded(t); len(l.MCP) != 1 || l.MCP[0].Bridge != "lab" || slices.Contains(l.BridgesOn, "home") {
		t.Fatalf("an id taken by another: %+v, on %v", l.MCP, l.BridgesOn)
	}
	// switched off under its id now
	ok(t)(SetRemoteMCP("lab", false))
	if l := loaded(t); len(l.MCP) != 0 {
		t.Fatalf("switched off after the rename: %+v", l.MCP)
	}
}

// A server carried in from another computer is never that computer's
// Remote magpie's here.
func TestCarriedServerIsNoBridge(t *testing.T) {
	l := &Library{}
	l.putServers([]*Server{{Name: "home", Transport: "http", URL: "http://10.0.0.2:3425" + gateway.HubMCPAll, Bridge: "home"}})
	if l.MCP[0].Bridge != "" {
		t.Fatalf("carried in as a Remote magpie's: %+v", l.MCP[0])
	}
}

// remoteHub is a Remote magpie's router that lists tools, each named as
// its router names them (<server>__<tool>), and says which it ran.
func remoteHub(tools ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			w.WriteHeader(204)
			return
		}
		var m struct {
			ID     *int   `json:"id"`
			Method string `json:"method"`
			Params struct {
				Name string `json:"name"`
			} `json:"params"`
		}
		json.NewDecoder(r.Body).Decode(&m)
		var reply any
		switch m.Method {
		case "initialize":
			w.Header().Set("Mcp-Session-Id", "s-1")
			reply = map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}}
		case "tools/list":
			var ts []map[string]string
			for _, n := range tools {
				ts = append(ts, map[string]string{"name": n, "description": "The hub's " + n})
			}
			reply = map[string]any{"tools": ts}
		case "tools/call":
			reply = map[string]any{"content": []map[string]string{{"type": "text", "text": "remote " + m.Params.Name}}}
		default:
			w.WriteHeader(202)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": *m.ID, "result": reply})
	}
}

// A hub's servers synced into this Library and the hub's own router added
// for its Remote magpie gave an agent every hub tool twice (starballl on
// X: anysearch's tools as anysearch__search and as
// magpie-44__anysearch__search). The Library's own server stays; the
// router's copy of its tools is left out for every agent given both, and
// comes back only while the Library's own can't list its tools.
func TestRemoteMagpieRouterLeavesOutTheLibrarysOwn(t *testing.T) {
	hubSandbox(t)
	srv := httptest.NewServer(remoteHub("anysearch__a", "anysearch__b", "web-search__find", "exa__a"))
	t.Cleanup(srv.Close)
	fakeRemoteHubs(t, provider.RemoteHub{ID: "m44", Name: "magpie-44", Root: srv.URL + "/", Key: "k"})
	as := fakeStdio(t, "ok", nil)
	as.Name, as.Agents = "anysearch", []string{"claude"}
	ok(t)(SaveServer("", *as))
	web := fakeStdio(t, "ok", nil)
	web.Name, web.Agents = "web-search", []string{"claude"}
	ok(t)(SaveServer("", *web))
	ok(t)(SetMCPHub(true))
	ok(t)(SetRemoteMCP("m44", true))
	provider.RemoteHubFound("m44")
	if s := loaded(t).server("magpie-44"); s == nil || s.Bridge != "m44" {
		t.Fatalf("no server for the Remote magpie: %+v", loaded(t).MCP)
	}
	ctx := context.Background()
	hub := theHub{}
	want := []string{"anysearch/a", "anysearch/b", "anysearch/c", "magpie-44/exa__a", "web-search/a", "web-search/b", "web-search/c"}
	if got := hubNames(hub.Tools(ctx, "claude")); !slices.Equal(got, want) {
		t.Fatalf("claude's tools %v, want %v", got, want)
	}
	// the agent is told of the router with what it adds alone
	for _, s := range hub.Servers("claude") {
		if s.Name != "magpie-44" {
			continue
		}
		var names []string
		for _, tl := range s.Tools {
			names = append(names, tl.Name)
		}
		if !slices.Equal(names, []string{"exa__a"}) {
			t.Errorf("magpie-44 is described with %v, want exa__a alone", names)
		}
	}
	// other apps at the router's address are given every server: the same
	if got := hubNames(hub.Tools(ctx, "")); !slices.Equal(got, want) {
		t.Fatalf("other apps' tools %v, want %v", got, want)
	}
	// an agent given the router alone has every tool through it
	ok(t)(ServerAgents("magpie-44", []string{"claude", "codex"}))
	if got := hubNames(hub.Tools(ctx, "codex")); !slices.Equal(got, []string{"magpie-44/anysearch__a", "magpie-44/anysearch__b", "magpie-44/exa__a", "magpie-44/web-search__find"}) {
		t.Fatalf("codex's tools %v, want the router's all", got)
	}
	// given directly, anysearch is still the agent's own
	ok(t)(ServerHub("anysearch", true))
	if got := hubNames(hub.Tools(ctx, "claude")); !slices.Equal(got, []string{"magpie-44/exa__a", "web-search/a", "web-search/b", "web-search/c"}) {
		t.Fatalf("anysearch direct, claude's tools %v", got)
	}
	ok(t)(ServerHub("anysearch", false))
	// the Library's own can't start here: the hub's runs it
	bad := *loaded(t).server("anysearch")
	bad.Env = map[string]string{fakeMode: "exit"}
	ok(t)(SaveServer("anysearch", bad))
	if got := hubNames(hub.Tools(ctx, "claude")); !slices.Equal(got, []string{"magpie-44/anysearch__a", "magpie-44/anysearch__b", "magpie-44/exa__a", "web-search/a", "web-search/b", "web-search/c"}) {
		t.Fatalf("anysearch failing, claude's tools %v", got)
	}
	if res, err := hub.Call(ctx, "claude", "magpie-44", "anysearch__a", json.RawMessage(`{}`)); err != nil || hubText(t, res) != "remote anysearch__a" {
		t.Fatalf("magpie-44's anysearch__a: %s %v", res, err)
	}
}

// A Remote magpie's router beside this magpie's own Web Search, with
// nothing here to search (Norcleeh on Discord: the magpie in a container
// searched, the one here didn't): the agent called the web_search here,
// which only says how to set it up, and the router's copy, which
// searches, was left out as its twin. The one here gives way while it is
// dead; web_fetch, which works without a searcher, stays the one here.
// Without the router it stays, saying how; once something here searches,
// it is the one given again; and the user's own off for it holds.
func TestDeadOwnToolGivesWayToARemoteMagpies(t *testing.T) {
	hubSandbox(t)
	srv := httptest.NewServer(remoteHub("magpie-web-search__web_search", "magpie-web-search__web_fetch", "exa__a"))
	t.Cleanup(srv.Close)
	fakeRemoteHubs(t, provider.RemoteHub{ID: "m44", Name: "magpie-44", Root: srv.URL + "/", Key: "k"})
	tools := filepath.Join(t.TempDir(), "tools.json")
	write(t, tools, `{"jsonrpc":"2.0","result":{"tools":[{"name":"web_search","description":"Search the web"},{"name":"web_fetch","description":"Read a page"}]}}`)
	web := fakeStdio(t, "ok", map[string]string{"MAGPIE_FAKE_MCP_TOOLS": tools})
	web.Name, web.Args, web.Agents = searchServerName, []string{"mcp", "search"}, []string{"claude"}
	ok(t)(SaveServer("", *web))
	ok(t)(SetMCPHub(true))
	ok(t)(SetRemoteMCP("m44", true))
	provider.RemoteHubFound("m44")
	if !gateway.OwnToolDead(gateway.SearchMCPPath, "web_search") {
		t.Fatal("something searches in the sandbox")
	}
	ctx, hub := context.Background(), theHub{}
	every := deadEvery
	t.Cleanup(func() { deadEvery = every })
	deadEvery = 0
	v0 := hub.Version()
	want := []string{"magpie-44/exa__a", "magpie-44/magpie-web-search__web_search", "magpie-web-search/web_fetch"}
	if got := hubNames(hub.Tools(ctx, "claude")); !slices.Equal(got, want) {
		t.Fatalf("claude's tools %v, want %v", got, want)
	}
	notes := map[string][]string{}
	for _, s := range hub.Servers("claude") {
		for _, tl := range s.Tools {
			notes[s.Name] = append(notes[s.Name], tl.Name)
		}
	}
	if !slices.Contains(notes["magpie-44"], "magpie-web-search__web_search") || slices.Contains(notes["magpie-44"], "magpie-web-search__web_fetch") || slices.Contains(notes[searchServerName], "web_search") {
		t.Errorf("the agent is told of %v", notes)
	}
	if res, err := hub.Call(ctx, "claude", "magpie-44", "magpie-web-search__web_search", json.RawMessage(`{}`)); err != nil || hubText(t, res) != "remote magpie-web-search__web_search" {
		t.Fatalf("magpie-44's web_search: %s %v", res, err)
	}
	// the page is told, for the router's row to say web_search comes
	// through it (#9478)
	if got := viewDead(t); got != `["web_search"]` {
		t.Errorf("the page's dead tools of %s: %s, want [\"web_search\"]", searchServerName, got)
	}
	// the user's own off for it holds for the router's copy too
	ok(t)(ServerTools(searchServerName, []string{"web_search"}))
	if got := hubNames(hub.Tools(ctx, "claude")); !slices.Equal(got, []string{"magpie-44/exa__a", "magpie-web-search/web_fetch"}) {
		t.Fatalf("web_search off, claude's tools %v", got)
	}
	ok(t)(ServerTools(searchServerName, nil))
	// once something here searches, it is the one here again, and the
	// hub's clients are told
	if err := provider.SetSearchAPI(provider.SearchAPI{Vendor: "tavily", Key: "tvly-here"}); err != nil {
		t.Fatal(err)
	}
	if v := hub.Version(); v == v0 {
		t.Errorf("Version %s didn't change as search came here", v)
	}
	if got := hubNames(hub.Tools(ctx, "claude")); !slices.Equal(got, []string{"magpie-44/exa__a", "magpie-web-search/web_fetch", "magpie-web-search/web_search"}) {
		t.Fatalf("searching here, claude's tools %v", got)
	}
	if got := viewDead(t); got != "" {
		t.Errorf("searching here, the page's dead tools: %s", got)
	}
	if err := provider.RemoveSearchAPI("tavily"); err != nil {
		t.Fatal(err)
	}
	// without the router it stays, saying how to set it up
	ok(t)(SetRemoteMCP("m44", false))
	if got := hubNames(hub.Tools(ctx, "claude")); !slices.Equal(got, []string{"magpie-web-search/web_fetch", "magpie-web-search/web_search"}) {
		t.Fatalf("no router, claude's tools %v", got)
	}
	if got := viewDead(t); got != "" {
		t.Errorf("no router, the page's dead tools: %s", got)
	}
}

// viewDead is the "dead" the page's view gives Magpie Web Search, read
// as the page reads it: "" when it has none.
func viewDead(t *testing.T) string {
	t.Helper()
	v, err := Read(nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(v.Servers)
	if err != nil {
		t.Fatal(err)
	}
	var servers []struct {
		Name string          `json:"name"`
		Dead json.RawMessage `json:"dead"`
	}
	if err := json.Unmarshal(b, &servers); err != nil {
		t.Fatal(err)
	}
	for _, s := range servers {
		if s.Name == searchServerName {
			return string(s.Dead)
		}
	}
	t.Fatalf("no %s in the view", searchServerName)
	return ""
}
