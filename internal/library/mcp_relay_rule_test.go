package library

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/access"
	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/mcpauth/mcpauthtest"
	"github.com/yetone/magpie/internal/settings"
)

// What the Library holds a caller on another computer to at a server
// magpie is signed in to: its headers with the variables put in, those of
// the account in use over its own, Authorization left to magpie's token;
// its tools turned off; and no server that is turned off, is for this
// computer only, or has another address than the one signed in to. With
// the Library unreadable no server is lent.
func TestRelayRule(t *testing.T) {
	sandbox(t)
	f := mcpauthtest.New(t)
	f.SignIn(t, "neon")
	lv := loginVars
	loginVars = func([]string) map[string]string { return nil }
	t.Cleanup(func() { loginVars = lv })
	t.Setenv("RELAY_RULE_ORG", "acme")

	if err := os.Remove(path()); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if rule, err := relayRule("neon"); err != nil || rule.Headers != nil || rule.Off != nil {
		t.Fatalf("no Library yet: %+v, %v", rule, err)
	}
	s := Server{Name: "neon", Transport: "http", URL: f.URL, Agents: []string{},
		Headers:       map[string]string{"X-Readonly": "true", "X-Org": "org-${RELAY_RULE_ORG}", "authorization": "Bearer mine", "X-Team": "own"},
		DisabledTools: []string{"delete_branch"},
		Accounts:      []Account{{ID: "w", Name: "Work", Headers: map[string]string{"x-team": "work"}}}, Account: "w"}
	ok(t)(SaveServer("", s))
	headers := func() (map[string]string, error) {
		t.Helper()
		rule, err := relayRule("neon")
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(rule.Off, []string{"delete_branch"}) {
			t.Errorf("tools turned off: %q", rule.Off)
		}
		return rule.Headers()
	}
	if h, err := headers(); err != nil || !maps.Equal(h, map[string]string{"X-Readonly": "true", "X-Org": "org-acme", "x-team": "work"}) {
		t.Errorf("headers: %v, %v", h, err)
	}
	os.Unsetenv("RELAY_RULE_ORG")
	if h, err := headers(); err == nil || !strings.Contains(err.Error(), "RELAY_RULE_ORG") {
		t.Errorf("a header whose variable isn't set: %v, %v", h, err)
	}
	if rule, err := relayRule("other"); err != nil || rule.Headers != nil {
		t.Errorf("a sign-in with no server of its name: %+v, %v", rule, err)
	}

	refused := func(what, why string) {
		t.Helper()
		if _, err := relayRule("neon"); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: %v", what, err)
		}
	}
	ok(t)(ServerOn("neon", false))
	refused("turned off", "turned off in magpie's Library")
	ok(t)(ServerOn("neon", true))
	if _, err := relayRule("neon"); err != nil {
		t.Errorf("on again: %v", err)
	}
	b, err := os.ReadFile(path())
	if err != nil {
		t.Fatal(err)
	}
	put := func(s string) {
		t.Helper()
		if err := os.WriteFile(path(), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put(strings.ReplaceAll(string(b), f.URL, "https://elsewhere.example/mcp"))
	refused("another address", "isn't signed in")
	put(string(b)[:len(b)/2])
	refused("a Library cut short", "can't be read")
	put("")
	if _, err := relayRule("neon"); err != nil {
		t.Errorf("an empty Library: %v", err)
	}
}

// A gateway key's holder on another computer gets at a server through
// magpie's sign-in what the user's Library says of it, and no more.
func TestRelayHoldsAnotherComputer(t *testing.T) {
	sandbox(t)
	f := mcpauthtest.New(t)
	f.Tools = []string{"run_sql", "delete_branch"}
	const set = "read_only=true"
	mcpauthtest.SignIn(t, "neon", f.URL+"?"+set)
	ok(t)(SaveServer("", Server{Name: "neon", Transport: "http", URL: f.URL + "?" + set, Agents: []string{},
		Headers: map[string]string{"X-Readonly": "true"}, DisabledTools: []string{"delete_branch"}}))
	st := settings.Load()
	st.LAN = true
	if err := settings.Save(st); err != nil {
		t.Fatal(err)
	}
	key, err := access.Update("add-key", access.Change{Name: "Laptop"})
	if err != nil {
		t.Fatal(err)
	}
	h := gateway.New().Front()
	ask := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/mcp/neon?read_only=false", strings.NewReader(body))
		r.RemoteAddr, r.Host = "192.168.1.9:50001", "192.168.1.10:3425"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		r.Header.Set("Authorization", "Bearer "+key)
		r.Header.Set("X-Readonly", "false")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	w := ask(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "run_sql") || strings.Contains(w.Body.String(), "delete_branch") {
		t.Errorf("tools/list: %d %s", w.Code, w.Body)
	}
	if f.SeenQuery != set || f.Seen.Get("X-Readonly") != "true" {
		t.Errorf("the server was asked with ?%s and X-Readonly %q", f.SeenQuery, f.Seen.Get("X-Readonly"))
	}
	f.Calls = nil
	if w := ask(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"delete_branch","arguments":{}}}`); !strings.Contains(w.Body.String(), "turned off in magpie's Library") {
		t.Errorf("a tool turned off: %d %s", w.Code, w.Body)
	}
	ok(t)(ServerOn("neon", false))
	if w := ask(`{"jsonrpc":"2.0","id":3,"method":"tools/list"}`); w.Code != http.StatusForbidden {
		t.Errorf("the server turned off: %d %s", w.Code, w.Body)
	}
	if len(f.Calls) != 0 {
		t.Errorf("what is turned off was asked of the server: %q", f.Calls)
	}
}
