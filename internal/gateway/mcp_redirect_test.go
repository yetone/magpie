package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/mcpauth/mcpauthtest"
)

// An MCP server magpie is signed in to that redirects to another origin:
// neither its token, the agent's headers nor the call goes there, and the
// agent isn't sent there itself.
func TestMCPProxyKeepsTheSignInAtItsServer(t *testing.T) {
	fresh(t)
	f := mcpauthtest.New(t)
	f.SignIn(t, "neon")
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		t.Errorf("%s %s reached the other host with %v: %s", r.Method, r.URL, r.Header, b)
	}))
	defer other.Close()
	gw := httptest.NewServer(New().Handler())
	defer gw.Close()
	for _, code := range []int{301, 302, 307, 308} {
		f.Redirect(code, other.URL+"/mcp?t=QUERYSECRET")
		for _, method := range []string{"POST", "GET"} {
			req, _ := http.NewRequest(method, gw.URL+"/mcp/neon", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call"}`))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "application/json, text/event-stream")
			req.Header.Set("Authorization", "Bearer "+Token)
			req.Header.Set("X-Team", "acme")
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(res.Body)
			res.Body.Close()
			if res.StatusCode != http.StatusBadGateway || res.Header.Get("Location") != "" || !strings.Contains(string(b), "the MCP server neon redirects to "+other.URL+"/mcp,") || strings.Contains(string(b), "QUERYSECRET") {
				t.Errorf("%s %d: %d %q %s", method, code, res.StatusCode, res.Header.Get("Location"), b)
			}
		}
	}
}
