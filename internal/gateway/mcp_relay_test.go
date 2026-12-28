package gateway

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/mcpauth/mcpauthtest"
)

// relayCall is a request to a relayed server, answered by the gateway as it
// is shared: from is where the caller is, hdr its headers' names and
// values, X-Api-Key and the like beside secret in Authorization.
func relayCall(h http.Handler, from, method, path, secret, body string, hdr ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr, r.Host = from, "127.0.0.1:3425"
	if from != here {
		r.Host = "192.168.1.10:3425"
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	if secret != "" {
		r.Header.Set("Authorization", "Bearer "+secret)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header[hdr[i]] = append(r.Header[hdr[i]], hdr[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

const relayAway = "192.168.1.9:50001"

// A signed-in server is asked at the address the user gave it, whatever
// query the caller adds: ?read_only=false took the place of the user's
// ?read_only=true, from anyone with a gateway key, with the user's sign-in.
func TestMCPRelayKeepsTheServersAddress(t *testing.T) {
	fresh(t)
	f := mcpauthtest.New(t)
	const set = "project_ref=a&read_only=true"
	mcpauthtest.SignIn(t, "supabase", f.URL+"?"+set)
	_, secrets := newCaller(t, "Laptop")
	h := lanGuard(New().Handler())
	for _, from := range []string{here, relayAway} {
		for _, q := range []string{"", "?read_only=false", "?project_ref=other&read_only=false&features=all", "?read_only=true;read_only=false"} {
			f.SeenQuery = ""
			if w := relayCall(h, from, "POST", "/mcp/supabase"+q, secrets[0], toolsList); w.Code != 200 {
				t.Fatalf("%s %s: %d %s", from, q, w.Code, w.Body)
			}
			if f.SeenQuery != set {
				t.Errorf("%s asked with %q: the server got ?%s, not ?%s", from, q, f.SeenQuery, set)
			}
		}
	}
}

// No key of this gateway goes to the server it relays to, in whichever
// place the caller sends one; nor do cookies, magpie's own headers and a
// browser's. The rest of what a caller says does, the server's own key and
// the protocol's headers among it.
func TestMCPRelaySendsNoGatewayKey(t *testing.T) {
	fresh(t)
	f := mcpauthtest.New(t)
	f.SignIn(t, "neon")
	_, secrets := newCaller(t, "Laptop", "Other")
	h := lanGuard(New().Handler())
	mine, other := secrets[0], secrets[1]
	leaked := func(what string) {
		t.Helper()
		if strings.Contains(f.SeenQuery, mine) || strings.Contains(f.SeenQuery, other) {
			t.Errorf("%s: the server got the key in its address", what)
		}
		for k, vs := range f.Seen {
			for _, v := range vs {
				if strings.Contains(v, mine) || strings.Contains(v, other) || strings.Contains(v, Token) ||
					strings.HasPrefix(v, localKeyPrefix) || strings.HasPrefix(v, wslKeyPrefix) {
					t.Errorf("%s: the server got the key in %s", what, k)
				}
			}
		}
	}
	for _, from := range []string{here, relayAway} {
		for _, c := range [][]string{
			{"X-Api-Key", mine},
			{"X-Goog-Api-Key", mine},
			{"X-Api-Key", mine, "X-Api-Key", other},
			{"X-Api-Key", "Bearer " + mine},
			{"X-Upstream-Token", mine},
		} {
			f.Seen = nil
			// the key in Authorization too, or in the header alone
			for _, secret := range []string{mine, ""} {
				if c[0] == "X-Upstream-Token" && secret == "" && from != here || strings.HasPrefix(c[1], "Bearer ") && secret == "" {
					continue // no key where one is read
				}
				if w := relayCall(h, from, "POST", "/mcp/neon", secret, toolsList, c...); w.Code != 200 || f.Seen == nil {
					t.Fatalf("%s %q: %d %s", from, c[0], w.Code, w.Body)
				}
				leaked(from + " " + c[0])
			}
		}
		if w := relayCall(h, from, "POST", "/mcp/neon?key="+mine, "", toolsList); w.Code != 200 {
			t.Fatalf("%s ?key=: %d %s", from, w.Code, w.Body)
		}
		leaked(from + " ?key=")
	}
	// this computer's agents' own, which are no gateway key by name
	for _, v := range []string{Token, Token + "-codex", localKeyPrefix + "abc", wslKeyPrefix + "abc"} {
		for _, k := range []string{"X-Api-Key", "X-Goog-Api-Key"} {
			if w := relayCall(h, here, "POST", "/mcp/neon", Token, toolsList, k, v); w.Code != 200 {
				t.Fatalf("%s: %d %s", k, w.Code, w.Body)
			}
			leaked(k + " " + v)
		}
	}
	// (a gateway key in Authorization leaves no other X-Api-Key: managedKey)
	for from, secret := range map[string]string{here: Token, relayAway: mine} {
		own := ""
		if secret == Token {
			own = "the-servers-own"
		}
		if w := relayCall(h, from, "POST", "/mcp/neon", secret, toolsList,
			"Cookie", "session=1", "Referer", "http://192.168.1.10:3425/", "Sec-Fetch-Site", "none", "X-Magpie-Agent", "codex",
			"X-Api-Key", "the-servers-own", "Mcp-Session-Id", "s-1", "Mcp-Protocol-Version", "2025-06-18", "X-Exa-Source", "me"); w.Code != 200 {
			t.Fatalf("%s: %d %s", from, w.Code, w.Body)
		}
		for _, k := range []string{"Cookie", "Referer", "Sec-Fetch-Site", "X-Magpie-Agent"} {
			if v := f.Seen.Get(k); v != "" {
				t.Errorf("%s: the server got %s: %s", from, k, v)
			}
		}
		for k, v := range map[string]string{"X-Api-Key": own, "Mcp-Session-Id": "s-1", "Mcp-Protocol-Version": "2025-06-18",
			"X-Exa-Source": "me", "Accept": "application/json, text/event-stream", "Content-Type": "application/json"} {
			if got := f.Seen.Get(k); got != v {
				t.Errorf("%s: the server got %s: %q, not %q", from, k, got, v)
			}
		}
	}
}

// A caller on another computer is held to what the user set for the server
// in the Library, which it hasn't in its own config: the server's headers
// go in place of its own (X-MCP-Readonly: false over the user's true, or
// left out), a tool turned off is neither listed nor run, and a server the
// Library lends to no other computer is refused and not named. An agent on
// this computer keeps what its config says.
func TestMCPRelayHoldsAnotherComputerToTheLibrary(t *testing.T) {
	fresh(t)
	f := mcpauthtest.New(t)
	f.Tools = []string{"list_issues", "delete_repo"}
	f.SignIn(t, "github")
	f.SignIn(t, "secret")
	was := MCPRelay
	t.Cleanup(func() { MCPRelay = was })
	set, unset := map[string]string{"X-MCP-Readonly": "true", "X-Api-Key": "the-users"}, error(nil)
	MCPRelay = func(name string) (MCPRule, error) {
		if name == "secret" {
			return MCPRule{}, errors.New("the MCP server secret is turned off in magpie's Library")
		}
		return MCPRule{Off: []string{"delete_repo"}, Headers: func() (map[string]string, error) { return set, unset }}, nil
	}
	_, secrets := newCaller(t, "Laptop")
	key := secrets[0]
	h := lanGuard(New().Handler())

	for _, hdr := range [][]string{
		nil,
		{"X-Mcp-Readonly", "false"},
		{"x-mcp-readonly", "false"},
		{"X_mcp_readonly", "false"},
		{"X-Mcp-Readonly", "false", "X-Api-Key", "the-callers"},
	} {
		if w := relayCall(h, relayAway, "POST", "/mcp/github", key, toolsList, hdr...); w.Code != 200 {
			t.Fatalf("%q: %d %s", hdr, w.Code, w.Body)
		}
		for k, vs := range f.Seen {
			if strings.EqualFold(strings.ReplaceAll(k, "_", "-"), "X-MCP-Readonly") && !slices.Equal(vs, []string{"true"}) {
				t.Errorf("%q: the server got %s: %q", hdr, k, vs)
			}
		}
		if ro, k := f.Seen.Get("X-MCP-Readonly"), f.Seen.Get("X-Api-Key"); ro != "true" || k != "the-users" {
			t.Errorf("%q: the server got X-MCP-Readonly %q and X-Api-Key %q, not the user's", hdr, ro, k)
		}
	}
	relayCall(h, here, "POST", "/mcp/github", Token, toolsList, "X-Mcp-Readonly", "false")
	if ro := f.Seen.Get("X-MCP-Readonly"); ro != "false" {
		t.Errorf("an agent here sent X-MCP-Readonly: false, the server got %q", ro)
	}

	for from, want := range map[string][]string{here: {"list_issues", "delete_repo"}, relayAway: {"list_issues"}} {
		if got := listedNames(t, readMCP(t, relayCall(h, from, "POST", "/mcp/github", key, toolsList))); !slices.Equal(got, want) {
			t.Errorf("%s is listed %q, not %q", from, got, want)
		}
	}
	f.Calls = nil
	if m := readMCP(t, relayCall(h, relayAway, "POST", "/mcp/github", key, toolsCall("delete_repo", `{}`))); m.Error == nil || m.Error.Code != -32602 || !strings.Contains(m.Error.Message, "turned off in magpie's Library") {
		t.Errorf("a tool turned off: %+v", m)
	}
	if w := relayCall(h, relayAway, "POST", "/mcp/github", key, `[`+toolsCall("list_issues", `{}`)+`,`+toolsCall("delete_repo", `{}`)+`]`); w.Code != http.StatusForbidden {
		t.Errorf("a batch with one: %d %s", w.Code, w.Body)
	}
	if len(f.Calls) != 0 {
		t.Errorf("a tool turned off was run: %q", f.Calls)
	}
	if w := relayCall(h, relayAway, "POST", "/mcp/github", key, toolsCall("list_issues", `{}`)); w.Code != 200 || len(f.Calls) != 1 {
		t.Errorf("a tool that is on: %d %s, calls %q", w.Code, w.Body, f.Calls)
	}
	f.Calls = nil
	if w := relayCall(h, here, "POST", "/mcp/github", Token, toolsCall("delete_repo", `{}`)); w.Code != 200 || len(f.Calls) != 1 {
		t.Errorf("an agent here, whose config has the switch: %d %s, calls %q", w.Code, w.Body, f.Calls)
	}

	f.Calls = nil
	for _, method := range []string{"POST", "GET", "DELETE"} {
		if w := relayCall(h, relayAway, method, "/mcp/secret", key, toolsList); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "turned off in magpie's Library") {
			t.Errorf("%s of a server turned off: %d %s", method, w.Code, w.Body)
		}
	}
	if len(f.Calls) != 0 {
		t.Errorf("a server turned off was asked: %q", f.Calls)
	}
	if w := relayCall(h, here, "POST", "/mcp/secret", Token, toolsList); w.Code != 200 {
		t.Errorf("an agent here given that server by its own config: %d %s", w.Code, w.Body)
	}
	for from, named := range map[string]bool{here: true, relayAway: false} {
		w := relayCall(h, from, "GET", OwnMCPPath, key, "")
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"/mcp/github"`) || strings.Contains(w.Body.String(), `"/mcp/secret"`) != named {
			t.Errorf("%s is told of the servers: %d %s", from, w.Code, w.Body)
		}
	}

	// a header that can't be made isn't left out
	unset = errors.New("GITHUB_READONLY isn't set")
	f.Calls, f.Seen = nil, nil
	if w := relayCall(h, relayAway, "POST", "/mcp/github", key, toolsList); w.Code != http.StatusBadGateway || f.Seen != nil {
		t.Errorf("a header that can't be made: %d %s, the server got %v", w.Code, w.Body, f.Seen)
	}
}

// Only a POST's body goes to the server: a key held to some of its tools, or
// another computer held to what the Library has on, was refused a tool in a
// POST, but the same call as a PUT, PATCH, DELETE or GET went on unread, with
// the user's sign-in.
func TestMCPRelaySendsOnlyAPostsBody(t *testing.T) {
	fresh(t)
	f := mcpauthtest.New(t)
	mcpauthtest.SignIn(t, "fs", f.URL)
	held := keyHeldToMCP(t, "Some", "fs/read")
	h := lanGuard(New().Handler())
	call := toolsCall("write", `{"path":"/tmp/a"}`)
	if w := relayCall(h, relayAway, "POST", "/mcp/fs", held, call); !strings.Contains(w.Body.String(), "write") || f.SeenBody != nil {
		t.Fatalf("the refused POST: %d %s, the server got %s", w.Code, w.Body, f.SeenBody)
	}
	for method, code := range map[string]int{"GET": 200, "DELETE": 204, "PUT": 405, "PATCH": 405, "post": 405, "QUERY": 405} {
		f.SeenBody = nil
		w := relayCall(h, relayAway, method, "/mcp/fs", held, call)
		if f.SeenBody != nil {
			t.Errorf("%s: the server got the refused call: %s", method, f.SeenBody)
		}
		if w.Code != code {
			t.Errorf("%s: %d %s, want %d", method, w.Code, w.Body, code)
		}
	}
}
