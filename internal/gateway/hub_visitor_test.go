package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/access"
)

// A caller on another computer, by any gateway key, is never given a
// server that acts as this computer's user (Magpie Browser, magpie's image
// server, another magpie's router), which /mcp/magpie/browser and the key's
// image models refuse it directly; one by a key held to some models,
// accounts or a spend limit isn't given a program run here either. Neither
// is listed, and neither runs when called by name.
func TestHubKeepsThisComputersOwnServersHere(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	t.Setenv("MAGPIE_TRUST_PROXY", "")
	servers := []HubServer{
		{Name: "magpie-browser", HereOnly: true, Program: true},
		{Name: "magpie-image", HereOnly: true, Program: true},
		{Name: "home-magpie", HereOnly: true, Bridge: true},
		{Name: "shell", Program: true},
		{Name: "docs"},
	}
	var tools []HubTool
	for _, s := range servers {
		tools = append(tools, HubTool{Server: s.Name, Tool: "do", Spec: hubSpec("do")})
	}
	f := &fakeHub{on: true, tools: map[string][]HubTool{"": tools}, servers: map[string][]HubServer{"": servers}}
	withHub(t, f)
	h := lanGuard(New().Handler())
	keys, secrets := newCaller(t, "Full", "Narrow")
	if _, err := access.Update("models-key", access.Change{Key: keys[1].ID, Models: []string{"some/model"}}); err != nil {
		t.Fatal(err)
	}
	const there = "192.0.2.7:4000"
	listed := func(addr string, hdr ...string) []string {
		t.Helper()
		m := readMCP(t, hubPostAt(h, HubMCPAll, addr, toolsList, hdr...))
		var out []string
		for _, t := range m.Result.Tools {
			if t.Name != hubCodeTool { // the servers given; run_code is the router's own
				out = append(out, strings.TrimSuffix(t.Name, hubSep+"do"))
			}
		}
		slices.Sort(out)
		return out
	}
	full := []string{"Authorization", "Bearer " + secrets[0]}
	narrow := []string{"Authorization", "Bearer " + secrets[1]}
	if got, want := listed(here), []string{"docs", "home-magpie", "magpie-browser", "magpie-image", "shell"}; !slices.Equal(got, want) {
		t.Errorf("this computer is given %v, want %v", got, want)
	}
	if got, want := listed(there, full...), []string{"docs", "shell"}; !slices.Equal(got, want) {
		t.Errorf("a full key from there is given %v, want %v", got, want)
	}
	if got, want := listed(there, narrow...), []string{"docs"}; !slices.Equal(got, want) {
		t.Errorf("a held key from there is given %v, want %v", got, want)
	}
	if got, want := listed(here, append([]string{"X-Forwarded-For", "203.0.113.9"}, full...)...), []string{"docs", "shell"}; !slices.Equal(got, want) {
		t.Errorf("through a proxy here, a full key is given %v, want %v", got, want)
	}
	for _, c := range []struct {
		name string
		auth []string
	}{
		{"magpie-browser", full}, {"magpie-image", full}, {"home-magpie", full},
		{"magpie-browser", narrow}, {"shell", narrow},
	} {
		m := readMCP(t, hubPostAt(h, HubMCPAll, there, toolsCall(c.name+hubSep+"do", `{"action":"tabs"}`), c.auth...))
		if m.Error == nil && !m.Result.IsError {
			t.Errorf("%s ran for %s from there: %+v", c.name, c.auth[1][:12], m)
		}
	}
	if got := f.ran(); len(got) != 0 {
		t.Fatalf("ran for a caller not given them: %q", got)
	}
	m := readMCP(t, hubPostAt(h, HubMCPAll, there, toolsCall("docs"+hubSep+"do", `{}`), narrow...))
	if m.Error != nil || m.Result.IsError {
		t.Fatalf("docs for the held key: %+v", m)
	}
	m = readMCP(t, hubPostAt(h, HubMCPAll, there, toolsCall("shell"+hubSep+"do", `{}`), full...))
	if m.Error != nil || m.Result.IsError {
		t.Fatalf("shell for the full key: %+v", m)
	}
}

// Magpie Browser is given to a keyed caller from elsewhere too, and its
// call goes under the key's session (browser.go), whatever session the
// caller names; never to one from elsewhere with no key, nor to a page.
func TestHubGivesAKeyItsBrowser(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	t.Setenv("MAGPIE_TRUST_PROXY", "")
	servers := []HubServer{{Name: "magpie-browser", HereOnly: true, Program: true, Keyed: true}}
	f := &fakeHub{on: true, tools: map[string][]HubTool{"": {{Server: "magpie-browser", Tool: "do", Spec: hubSpec("do")}}}, servers: map[string][]HubServer{"": servers}}
	var mu sync.Mutex
	var seen []string
	f.call = func(ctx context.Context, server, tool string) (json.RawMessage, error) {
		mu.Lock()
		seen = append(seen, HubCallerOf(ctx).Session)
		mu.Unlock()
		return json.RawMessage(`{"content":[{"type":"text","text":"ok"}]}`), nil
	}
	withHub(t, f)
	h := lanGuard(New().Handler())
	keys, secrets := newCaller(t, "Host", "Narrow")
	if _, err := access.Update("models-key", access.Change{Key: keys[1].ID, Models: []string{"some/model"}}); err != nil {
		t.Fatal(err)
	}
	const there = "192.0.2.7:4000"
	call := toolsCall("magpie-browser"+hubSep+"do", `{}`)
	for i, auth := range [][]string{{"Authorization", "Bearer " + secrets[0], "Mcp-Session-Id", "abc"}, {"Authorization", "Bearer " + secrets[1]}} {
		m := readMCP(t, hubPostAt(h, HubMCPAll, there, call, auth...))
		if m.Error != nil || m.Result.IsError {
			t.Fatalf("key %d from there: %+v", i, m)
		}
	}
	if w := hubPostAt(h, HubMCPAll, here, call, "Origin", "http://localhost:5173"); w.Code != http.StatusForbidden {
		t.Fatalf("a page here: %d %s", w.Code, w.Body.String())
	}
	m := readMCP(t, hubPostAt(h, HubMCPAll, here, call, "Mcp-Session-Id", "abc"))
	if m.Error != nil || m.Result.IsError {
		t.Fatalf("here: %+v", m)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{"key:" + keys[0].ID + "/hub--abc", "key:" + keys[1].ID + "/", "hub--abc"}
	if !slices.Equal(seen, want) {
		t.Fatalf("sessions %q, want %q", seen, want)
	}
	for _, v := range []HubVisitor{{Away: true}, {Away: true, Held: true}} {
		if v.Gives(servers[0]) {
			t.Errorf("%+v is given Magpie Browser", v)
		}
	}
	if (HubVisitor{Away: true, Key: "k"}).Gives(HubServer{Name: "magpie-image", HereOnly: true}) {
		t.Error("a key from elsewhere is given magpie's image server")
	}
}

// Alma's MCP client is Node's fetch: Sec-Fetch-Mode: cors, no Origin, no
// Sec-Fetch-Site, no browser agent. It is this computer's own agent and is
// given magpie's image server (the Alma report, chang_lochuan on X). A web
// page, whatever Origin a browser can send it with, still isn't, with no
// key.
func TestHubGivesAlmaItsHereOnlyServersNotAPage(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	t.Setenv("MAGPIE_TRUST_PROXY", "")
	servers := []HubServer{{Name: "magpie-image", HereOnly: true, Program: true}, {Name: "magpie-vision"}}
	var tools []HubTool
	for _, s := range servers {
		tools = append(tools, HubTool{Server: s.Name, Tool: "do", Spec: hubSpec("do")})
	}
	f := &fakeHub{on: true, tools: map[string][]HubTool{"alma": tools}, servers: map[string][]HubServer{"alma": servers}}
	withHub(t, f)
	h := lanGuard(New().Handler())
	listed := func(host string, hdr ...string) (int, []string) {
		t.Helper()
		w := hubPostAt(h, HubMCPPath+"alma", here, toolsList, hdr...)
		if host != "" {
			r := httptest.NewRequest(http.MethodPost, HubMCPPath+"alma", strings.NewReader(toolsList))
			r.RemoteAddr, r.Host = here, host
			for i := 0; i+1 < len(hdr); i += 2 {
				r.Header.Set(hdr[i], hdr[i+1])
			}
			w = httptest.NewRecorder()
			h.ServeHTTP(w, r)
		}
		if w.Code != http.StatusOK {
			return w.Code, nil
		}
		var out []string
		for _, x := range readMCP(t, w).Result.Tools {
			if x.Name != hubCodeTool { // the servers given; run_code is the router's own
				out = append(out, strings.TrimSuffix(x.Name, hubSep+"do"))
			}
		}
		slices.Sort(out)
		return w.Code, out
	}
	if code, got := listed("", "Sec-Fetch-Mode", "cors", "User-Agent", "node"); code != 200 || !slices.Equal(got, []string{"magpie-image", "magpie-vision"}) {
		t.Errorf("Alma's fetch is given %d %v", code, got)
	}
	pages := [][]string{
		{"Origin", "null"},
		{"Origin", "null", "Sec-Fetch-Mode", "cors"},
		{"Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "cors"},
		{"Origin", "http://localhost:5173", "Sec-Fetch-Site", "same-site", "Sec-Fetch-Mode", "cors"},
		{"Origin", "http://evil.localhost:3425", "Sec-Fetch-Site", "same-site", "Sec-Fetch-Mode", "cors"},
		{"Origin", "http://tauri.localhost", "Sec-Fetch-Mode", "cors"},
		{"Origin", "app://obsidian.md", "Sec-Fetch-Mode", "cors"},
		{"Origin", "chrome-extension://abcdefghijklmnopabcdefghijklmnop", "Sec-Fetch-Mode", "cors"},
		{"Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "no-cors"},
		{"Sec-Fetch-Site", "none", "Sec-Fetch-Mode", "navigate"},
		{"User-Agent", "Mozilla/5.0 (Macintosh) AppleWebKit/605.1.15 Safari/605.1.15"},
		{"User-Agent", "Mozilla/5.0 (Macintosh) AppleWebKit/605.1.15 Safari/605.1.15", "Sec-Fetch-Mode", "cors"},
	}
	for _, hdr := range pages {
		if _, got := listed("", hdr...); slices.Contains(got, "magpie-image") {
			t.Errorf("a page %v is given %v", hdr, got)
		}
		w := hubPostAt(h, HubMCPPath+"alma", here, toolsCall("magpie-image"+hubSep+"do", `{}`), hdr...)
		if w.Code == http.StatusOK {
			if m := readMCP(t, w); m.Error == nil && !m.Result.IsError {
				t.Errorf("a page %v ran magpie-image", hdr)
			}
		}
	}
	// a page rebound to 127.0.0.1 under its own name, with and without an Origin
	for _, hdr := range [][]string{{"Origin", "http://rebind.example:3425", "Sec-Fetch-Site", "same-origin"}, {"Sec-Fetch-Mode", "cors", "User-Agent", "Mozilla/5.0"}, {"Origin", "http://rebind.example:3425"}} {
		if _, got := listed("rebind.example:3425", hdr...); slices.Contains(got, "magpie-image") {
			t.Errorf("a rebound page %v is given %v", hdr, got)
		}
	}
	if got := f.ran(); len(got) != 0 {
		t.Fatalf("ran for a page: %q", got)
	}
}

// Magpie Memory goes through the hub to another computer's caller by a
// gateway key the user let use it (access.Key.Memory, Niapyaya on X), as
// /mcp/magpie/memory answers it: listed and run. Another key, the key
// sent by a web page and the key once memory is taken away aren't given
// it, and it never runs for them.
func TestHubGivesMemoryToAKeyLetUseIt(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	t.Setenv("MAGPIE_TRUST_PROXY", "")
	servers := []HubServer{
		{Name: "magpie-memory", HereOnly: true, Program: true, Memory: true},
		{Name: "magpie-image", HereOnly: true, Program: true},
		{Name: "docs"},
	}
	var tools []HubTool
	for _, s := range servers {
		tools = append(tools, HubTool{Server: s.Name, Tool: "do", Spec: hubSpec("do")})
	}
	f := &fakeHub{on: true, tools: map[string][]HubTool{"": tools}, servers: map[string][]HubServer{"": servers}}
	withHub(t, f)
	h := lanGuard(New().Handler())
	keys, secrets := newCaller(t, "Remote box", "Friend")
	if _, err := access.Update("memory-key", access.Change{Key: keys[0].ID, Memory: true}); err != nil {
		t.Fatal(err)
	}
	const there = "192.0.2.7:4000"
	listed := func(hdr ...string) []string {
		t.Helper()
		m := readMCP(t, hubPostAt(h, HubMCPAll, there, toolsList, hdr...))
		var out []string
		for _, t := range m.Result.Tools {
			if t.Name != hubCodeTool { // the servers given; run_code is the router's own
				out = append(out, strings.TrimSuffix(t.Name, hubSep+"do"))
			}
		}
		slices.Sort(out)
		return out
	}
	given := []string{"Authorization", "Bearer " + secrets[0]}
	other := []string{"Authorization", "Bearer " + secrets[1]}
	page := append([]string{"Origin", "https://evil.example"}, given...)
	browser := append([]string{"User-Agent", "Mozilla/5.0 (Macintosh) Chrome/140"}, given...)
	if got, want := listed(given...), []string{"docs", "magpie-memory"}; !slices.Equal(got, want) {
		t.Errorf("the key let use memory is given %v, want %v", got, want)
	}
	m := readMCP(t, hubPostAt(h, HubMCPAll, there, toolsCall("magpie-memory"+hubSep+"do", `{}`), given...))
	if m.Error != nil || m.Result.IsError {
		t.Fatalf("memory for the key let use it: %+v", m)
	}
	if got := f.ran(); len(got) != 1 {
		t.Fatalf("ran %q, want magpie-memory once", got)
	}
	if got, want := listed(other...), []string{"docs"}; !slices.Equal(got, want) {
		t.Errorf("another key is given %v, want %v", got, want)
	}
	for _, auth := range [][]string{other, browser} {
		m := readMCP(t, hubPostAt(h, HubMCPAll, there, toolsCall("magpie-memory"+hubSep+"do", `{}`), auth...))
		if m.Error == nil && !m.Result.IsError {
			t.Errorf("memory ran for %v: %+v", auth, m)
		}
	}
	if w := hubPostAt(h, HubMCPAll, there, toolsList, page...); w.Code == http.StatusOK && strings.Contains(w.Body.String(), "magpie-memory") {
		t.Errorf("a page with the key is given memory: %s", w.Body.String())
	}
	if _, err := access.Update("memory-key", access.Change{Key: keys[0].ID}); err != nil {
		t.Fatal(err)
	}
	if got, want := listed(given...), []string{"docs"}; !slices.Equal(got, want) {
		t.Errorf("once taken away, the key is given %v, want %v", got, want)
	}
	if got := f.ran(); len(got) != 1 {
		t.Fatalf("memory ran for a caller not given it: %q", got)
	}
}

// A caller not given some of the servers is told in initialize which, why,
// and what lets them through (Passings_z on X: a held key from the host
// of a Docker magpie was given 54 of 157 tools and told nothing); a call
// of one by name says the same. A server the key may not use at all
// (access.Key.MCP) is only counted, never named. A caller given every
// server is told nothing.
func TestHubSaysWhatItHoldsBack(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	t.Setenv("MAGPIE_TRUST_PROXY", "")
	servers := []HubServer{
		{Name: "magpie-browser", HereOnly: true, Program: true, Keyed: true},
		{Name: "magpie-image", HereOnly: true, Program: true},
		{Name: "magpie-memory", Program: true, Memory: true},
		{Name: "shell", Program: true},
		{Name: "fs", Program: true},
		{Name: "docs"},
	}
	var tools []HubTool
	for _, s := range servers {
		tools = append(tools, HubTool{Server: s.Name, Tool: "do", Spec: hubSpec("do")})
	}
	f := &fakeHub{on: true, tools: map[string][]HubTool{"": tools}, servers: map[string][]HubServer{"": servers}}
	withHub(t, f)
	h := lanGuard(New().Handler())
	keys, secrets := newCaller(t, "Full", "Narrow", "Docs")
	if _, err := access.Update("models-key", access.Change{Key: keys[1].ID, Models: []string{"some/model"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := access.Update("mcp-key", access.Change{Key: keys[2].ID, MCP: []string{"docs"}}); err != nil {
		t.Fatal(err)
	}
	const there = "192.0.2.7:4000"
	const init = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`
	say := func(addr string, hdr ...string) string {
		t.Helper()
		var m struct{ Result struct{ Instructions string } }
		if err := json.Unmarshal(hubPostAt(h, HubMCPAll, addr, init, hdr...).Body.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		return m.Result.Instructions
	}
	auth := func(i int) []string { return []string{"Authorization", "Bearer " + secrets[i]} }
	if s := say(here); strings.Contains(s, "Not given") || strings.Contains(s, "left out") {
		t.Errorf("this computer is told of servers held back: %q", s)
	}
	narrow := say(there, auth(1)...)
	for _, want := range []string{
		"Not given to this caller: shell, fs. " + "They run as programs on the computer magpie runs on, and this caller's gateway key, from another computer, has a model, account or spend limit. A key with no such limit, or a connection from that computer, is given them.",
		"Not given to this caller: magpie-image. " + "It acts as the user of the computer magpie runs on, so only a caller on that computer is given it.",
		"Not given to this caller: magpie-memory. " + "A gateway key from another computer is given it only when its owner lets the key use memory.",
	} {
		if !strings.Contains(narrow, want) {
			t.Errorf("the held key isn't told %q:\n%s", want, narrow)
		}
	}
	full := say(there, auth(0)...)
	if strings.Contains(full, "Not given to this caller: shell") || !strings.Contains(full, "Not given to this caller: magpie-image. ") {
		t.Errorf("a full key from there is told:\n%s", full)
	}
	docs := say(there, auth(2)...)
	if !strings.Contains(docs, "may use only some MCP servers here; 5 more are left out.") {
		t.Errorf("the docs key isn't told how many are left out:\n%s", docs)
	}
	for _, s := range servers[1:5] {
		if strings.Contains(docs, s.Name) {
			t.Errorf("the docs key is told the name of %s, which it may not use:\n%s", s.Name, docs)
		}
	}
	m := readMCP(t, hubPostAt(h, HubMCPAll, there, toolsCall("shell"+hubSep+"do", `{}`), auth(1)...))
	if m.Error == nil || !strings.Contains(m.Error.Message, "the MCP server shell isn't given to this caller. "+"It runs as a program on the computer magpie runs on, and this caller's gateway key, from another computer, has a model, account or spend limit. A key with no such limit, or a connection from that computer, is given it.") {
		t.Errorf("a call of shell by the held key: %+v", m.Error)
	}
	if got := f.ran(); len(got) != 0 {
		t.Fatalf("ran for a caller not given them: %q", got)
	}
}

// magpie's own image, image recognition and web search servers in the
// Library are given to a caller on another computer by a gateway key, at
// the gateway's own routes (HubServer's Own): in Docker every caller is
// one (ZeroRay_1995 on X: magpie-image was never at /mcp/magpie/hub there).
// Each is listed as its route lists it to the key, a key held to some
// models is held to them there too, a tool turned off in the Library stays
// off, and the Library's program, which acts as this computer's own, never
// runs for such a caller. This computer is still given the program; a
// server whose route serves only this computer (sessions) stays held back,
// and a web page with the key is given none of them.
func TestHubGivesAKeyMagpiesOwnServersAtTheirRoutes(t *testing.T) {
	s, e := easeled(t)
	t.Cleanup(s.imageStore.running.Wait)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	t.Setenv("MAGPIE_TRUST_PROXY", "")
	servers := []HubServer{
		{Name: "magpie-image", HereOnly: true, Program: true, Own: ImageMCPPath},
		{Name: "magpie-web-search", Program: true, Own: SearchMCPPath, Off: []string{fetchMCPTool}},
		{Name: "magpie-sessions", HereOnly: true, Program: true},
		{Name: "docs"},
	}
	var tools []HubTool
	for _, sv := range servers {
		tools = append(tools, HubTool{Server: sv.Name, Tool: "do", Spec: hubSpec("do")})
	}
	f := &fakeHub{on: true, tools: map[string][]HubTool{"": tools}, servers: map[string][]HubServer{"": servers}}
	withHub(t, f)
	h := lanGuard(s.Handler())
	keys, secrets := newCaller(t, "Full", "Narrow")
	if _, err := access.Update("models-key", access.Change{Key: keys[1].ID, Models: []string{Drawer()}}); err != nil {
		t.Fatal(err)
	}
	const there = "192.0.2.7:4000"
	full := []string{"Authorization", "Bearer " + secrets[0]}
	narrow := []string{"Authorization", "Bearer " + secrets[1]}
	type listedTool struct {
		Name        string
		InputSchema struct {
			Properties map[string]struct{ Enum []string }
		}
	}
	list := func(addr string, hdr ...string) (names []string, byName map[string]listedTool) {
		t.Helper()
		w := hubPostAt(h, HubMCPAll, addr, toolsList, hdr...)
		var m struct{ Result struct{ Tools []listedTool } }
		if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
			t.Fatalf("%v: %s", err, w.Body.String())
		}
		byName = map[string]listedTool{}
		for _, x := range m.Result.Tools {
			if x.Name != hubCodeTool {
				names = append(names, x.Name)
				byName[x.Name] = x
			}
		}
		slices.Sort(names)
		return names, byName
	}
	away := []string{"docs__do", "magpie-image__" + GenerateImageTool, "magpie-image__" + GenerateVideoTool, "magpie-image__" + GenerationResultTool, "magpie-web-search__" + searchMCPTool}
	slices.Sort(away)
	if got, _ := list(there, full...); !slices.Equal(got, away) {
		t.Errorf("a full key from there is given %v, want %v", got, away)
	}
	got, byName := list(there, narrow...)
	if !slices.Equal(got, away) {
		t.Errorf("a held key from there is given %v, want %v", got, away)
	}
	if enum := byName["magpie-image__"+GenerateImageTool].InputSchema.Properties["model"].Enum; len(enum) != 1 || enum[0] != Drawer() {
		t.Errorf("the held key's image models through the hub: %v", enum)
	}
	if got, want := func() []string { g, _ := list(here); return g }(), []string{"docs__do", "magpie-image__do", "magpie-sessions__do", "magpie-web-search__do"}; !slices.Equal(got, want) {
		t.Errorf("this computer is given %v, want %v", got, want)
	}
	page := append([]string{"Origin", "https://evil.example"}, full...)
	if w := hubPostAt(h, HubMCPAll, there, toolsList, page...); w.Code == http.StatusOK && strings.Contains(w.Body.String(), "magpie-image") {
		t.Errorf("a page with the key is given magpie-image: %s", w.Body.String())
	}

	// drawn at the route, held to the key, for a call by its listed name
	m := readImageReply(t, hubPostAt(h, HubMCPAll, there, toolsCall("magpie-image__"+GenerateImageTool, `{"prompt":"a magpie"}`), narrow...))
	if m.Result.IsError || len(e.got("/v1/images/generations")) != 1 {
		t.Fatalf("drawn for the held key: %+v %v", m, e.got("/v1/images/generations"))
	}
	m = readImageReply(t, hubPostAt(h, HubMCPAll, there, toolsCall("magpie-image__"+GenerateImageTool, `{"prompt":"a magpie","model":"art/painter-image-preview"}`), narrow...))
	if !m.Result.IsError || !strings.Contains(m.Result.Content[0].Text, "may not use") || len(e.got("/v1/images/generations")) != 1 {
		t.Fatalf("a model the held key may not use: %+v", m)
	}
	// a tool turned off in the Library isn't run by its name either
	if r := readMCP(t, hubPostAt(h, HubMCPAll, there, toolsCall("magpie-web-search__"+fetchMCPTool, `{"url":"https://example.com"}`), full...)); r.Error == nil && !r.Result.IsError {
		t.Errorf("a tool turned off ran: %+v", r)
	}
	if got := f.ran(); len(got) != 0 {
		t.Fatalf("the Library's program ran for a caller from there: %q", got)
	}
	// here, the Library's own program runs, as before
	if r := readMCP(t, hubPostAt(h, HubMCPAll, here, toolsCall("magpie-image__do", `{}`))); r.Error != nil || r.Result.IsError {
		t.Fatalf("magpie-image here: %+v", r)
	}
	if got := f.ran(); len(got) != 1 || !strings.Contains(got[0], "magpie-image do") {
		t.Fatalf("ran here: %q", got)
	}

	const init = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`
	var said struct{ Result struct{ Instructions string } }
	if err := json.Unmarshal(hubPostAt(h, HubMCPAll, there, init, narrow...).Body.Bytes(), &said); err != nil {
		t.Fatal(err)
	}
	if s := said.Result.Instructions; !strings.Contains(s, "Not given to this caller: magpie-sessions. ") {
		t.Errorf("the held key isn't told sessions is held back:\n%s", s)
	}
	for _, line := range strings.Split(said.Result.Instructions, "\n") {
		if strings.Contains(line, "Not given") && (strings.Contains(line, "magpie-image") || strings.Contains(line, "magpie-web-search")) {
			t.Errorf("the held key is told: %s", line)
		}
	}
	if s := said.Result.Instructions; !strings.Contains(s, GenerateImageTool) {
		t.Errorf("the held key isn't told magpie-image's tools:\n%s", s)
	}
}

// PI-Desktop's MCP client is Electron's net.fetch (PI-Desktop 0.24,
// network-proxy.ts installMainFetch): with no origin given, Chromium sends
// Sec-Fetch-Site: none, Sec-Fetch-Mode: no-cors, Sec-Fetch-Dest: empty and
// the app's Mozilla/ agent, and the app can't take any of them off
// (Nameinvalid on Discord, #5522). With the hub key magpie wrote into its
// entry (HubKey) it is this computer's own agent and is given magpie-memory
// and magpie-sessions. Without the key, with a wrong one, from elsewhere,
// or with any Origin a browser can send, it is a page's and isn't.
func TestHubGivesPIDesktopItsHereOnlyServersByTheHubKey(t *testing.T) {
	fresh(t)
	t.Setenv("MAGPIE_ADDR", "")
	t.Setenv("MAGPIE_PUBLIC_URL", "")
	t.Setenv("MAGPIE_TRUST_PROXY", "")
	servers := []HubServer{
		{Name: "magpie-memory", HereOnly: true, Program: true, Memory: true},
		{Name: "magpie-sessions", HereOnly: true, Program: true},
		{Name: "docs"},
	}
	var tools []HubTool
	for _, s := range servers {
		tools = append(tools, HubTool{Server: s.Name, Tool: "do", Spec: hubSpec("do")})
	}
	f := &fakeHub{on: true, tools: map[string][]HubTool{"pi-desktop": tools}, servers: map[string][]HubServer{"pi-desktop": servers}}
	withHub(t, f)
	h := lanGuard(New().Handler())
	path := HubMCPPath + "pi-desktop"
	listed := func(addr string, hdr ...string) (int, []string) {
		t.Helper()
		w := hubPostAt(h, path, addr, toolsList, hdr...)
		if w.Code != http.StatusOK {
			return w.Code, nil
		}
		var out []string
		for _, x := range readMCP(t, w).Result.Tools {
			if x.Name != hubCodeTool { // the servers given; run_code is the router's own
				out = append(out, strings.TrimSuffix(x.Name, hubSep+"do"))
			}
		}
		slices.Sort(out)
		return w.Code, out
	}
	key := HubKey()
	if len(key) != 64 {
		t.Fatalf("hub key %q", key)
	}
	if key == SelfProof("magpie mcp hub key\x00") || key == SelfProof("magpie mcp hub key") {
		t.Fatal("the hub key is an answer GET /?self= gives anyone")
	}
	electron := []string{
		"User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) PI-Desktop/0.24.0 Chrome/140.0.7339.133 Electron/38.2.0 Safari/537.36",
		"Sec-Fetch-Site", "none", "Sec-Fetch-Mode", "no-cors", "Sec-Fetch-Dest", "empty",
	}
	keyed := append(slices.Clone(electron), HubKeyHeader, key)
	all := []string{"docs", "magpie-memory", "magpie-sessions"}
	if code, got := listed(here, keyed...); code != 200 || !slices.Equal(got, all) {
		t.Errorf("PI-Desktop with the hub key is given %d %v, want %v", code, got, all)
	}
	for _, name := range []string{"magpie-memory", "magpie-sessions"} {
		m := readMCP(t, hubPostAt(h, path, here, toolsCall(name+hubSep+"do", `{}`), keyed...))
		if m.Error != nil || m.Result.IsError {
			t.Errorf("%s for PI-Desktop with the hub key: %+v", name, m)
		}
	}
	if got := f.ran(); len(got) != 2 {
		t.Fatalf("ran %q, want magpie-memory and magpie-sessions", got)
	}
	pages := [][]string{
		electron, // no key
		append(slices.Clone(electron), HubKeyHeader, strings.Repeat("0", 64)),
		append(slices.Clone(electron), HubKeyHeader, SelfProof("magpie mcp hub key\x00")),
		{"Sec-Fetch-Site", "none", "Sec-Fetch-Mode", "navigate"},
		{"User-Agent", "Mozilla/5.0 (Macintosh) AppleWebKit/605.1.15 Safari/605.1.15"},
	}
	// every Origin a browser can send, each with the key too: a page's
	// POST always carries one, and with it the key lets nothing in
	for _, o := range []string{"null", "https://evil.example", "http://localhost:5173", "http://evil.localhost:3425", "http://tauri.localhost", "app://pi-desktop", "file://", "chrome-extension://abcdefghijklmnopabcdefghijklmnop"} {
		pages = append(pages,
			[]string{"Origin", o, "Sec-Fetch-Site", "cross-site", "Sec-Fetch-Mode", "cors"},
			append([]string{"Origin", o}, keyed...))
	}
	for _, hdr := range pages {
		// the hub's own rule, not only the guards in front of it
		r := httptest.NewRequest(http.MethodPost, path, nil)
		r.RemoteAddr, r.Host = here, "127.0.0.1:3425"
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		if !hubFromPage(r) {
			t.Errorf("hubFromPage(%v) = false", hdr)
		}
		if _, got := listed(here, hdr...); slices.Contains(got, "magpie-memory") || slices.Contains(got, "magpie-sessions") {
			t.Errorf("a page %v is given %v", hdr, got)
		}
		for _, name := range []string{"magpie-memory", "magpie-sessions"} {
			w := hubPostAt(h, path, here, toolsCall(name+hubSep+"do", `{}`), hdr...)
			if w.Code == http.StatusOK {
				if m := readMCP(t, w); m.Error == nil && !m.Result.IsError {
					t.Errorf("a page %v ran %s", hdr, name)
				}
			}
		}
	}
	// the key is this computer's: from another one, or through a proxy
	// here, it vouches for nothing
	const there = "192.0.2.7:4000"
	if _, got := listed(there, keyed...); slices.Contains(got, "magpie-memory") || slices.Contains(got, "magpie-sessions") {
		t.Errorf("the hub key from elsewhere is given %v", got)
	}
	if _, got := listed(here, append([]string{"X-Forwarded-For", "203.0.113.9"}, keyed...)...); slices.Contains(got, "magpie-memory") || slices.Contains(got, "magpie-sessions") {
		t.Errorf("the hub key through a proxy is given %v", got)
	}
	// a page rebound to 127.0.0.1 under its own name, key or none
	for _, hdr := range [][]string{electron, keyed} {
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(toolsList))
		r.RemoteAddr, r.Host = here, "rebind.example:3425"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		for i := 0; i+1 < len(hdr); i += 2 {
			r.Header.Set(hdr[i], hdr[i+1])
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code == http.StatusOK && strings.Contains(w.Body.String(), "magpie-memory") {
			t.Errorf("a rebound page %v is given memory: %s", hdr[len(hdr)-2:], w.Body.String())
		}
	}
	if got := f.ran(); len(got) != 2 {
		t.Fatalf("ran for a page: %q", got)
	}
}
