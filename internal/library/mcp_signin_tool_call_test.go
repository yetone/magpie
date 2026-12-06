package library

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/mcpauth"
	"github.com/yetone/magpie/internal/mcpauth/mcpauthtest"
)

// #7751: a server that lists its tools without a sign-in and asks for one
// only on tools/call, as Google Workspace's and Colab's do. Through the
// router, the call's 401 tells the agent to sign in in the Library, not
// the tool error its body holds; the Library's Sign in then works, and the
// next call goes through with magpie's token.
func TestSignInAfterAToolCallAsks(t *testing.T) {
	hubSandbox(t)
	f := mcpauthtest.New(t)
	f.OpenInitialize = true
	f.Tools = []string{"list_calendars"}
	ok(t)(SaveServer("", Server{Name: "gcal", Transport: "http", URL: f.URL, Agents: []string{"codex"}}))
	ok(t)(SetMCPHub(true))
	gw := httptest.NewServer(gateway.New().Handler())
	t.Cleanup(gw.Close)

	r := routerCall(t, gw.URL, "codex", "tools/list", map[string]any{})
	if b, _ := json.Marshal(r["result"]); !strings.Contains(string(b), "gcal__list_calendars") {
		t.Fatalf("tools/list before signing in: %s", b)
	}
	call := func() string {
		t.Helper()
		r := routerCall(t, gw.URL, "codex", "tools/call", map[string]any{"name": "gcal__list_calendars", "arguments": map[string]any{}})
		b, _ := json.Marshal(r)
		return string(b)
	}
	if got := call(); !strings.Contains(got, "asks for a sign-in") || !strings.Contains(got, "Library") || strings.Contains(got, "missing required authentication") {
		t.Fatalf("tools/call before signing in: %s", got)
	}

	st, err := SignInServer(t.Context(), "gcal")
	if err != nil {
		t.Fatalf("Sign in: %v", err)
	}
	resp, err := http.Get(st.URL)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if got, _ := mcpauth.Progress(st.ID); got.State != "done" {
		t.Fatalf("sign-in %s: %s", got.State, got.Error)
	}
	if rec, _ := mcpauth.Get("gcal"); rec.Resource != f.URL {
		t.Fatalf("signed in for %q, want the server's own resource %q", rec.Resource, f.URL)
	}
	if got := call(); !strings.Contains(got, `"ok"`) || strings.Contains(got, "isError") {
		t.Fatalf("tools/call after signing in: %s", got)
	}
}
