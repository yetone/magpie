package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/gateway"
	"github.com/yetone/magpie/internal/library"
)

// By agent's Remove (五斤二十一 on Discord: a client that tried every
// agent's address left a chip of each for good) posts
// servers/forget-remote: the agent on another computer is off the page's
// agents at once, in the answer and read again, and its server ticks go
// with it. One that isn't such an agent is refused.
func TestForgetRemoteAgentRoute(t *testing.T) {
	sandboxHome(t)
	h := Handler(nil, nil)
	post := func(path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		return rec
	}
	if _, err := library.SetMCPHub(true); err != nil {
		t.Fatal(err)
	}
	if rec := post("/api/library/servers/save", `{"old":"","server":{"name":"index","transport":"stdio","command":"/opt/index/mcp"}}`); rec.Code != http.StatusOK {
		t.Fatalf("save: %d %s", rec.Code, rec.Body)
	}
	gateway.MCPHub.Met("dsh")
	remote := func(v *library.View) bool {
		return slices.ContainsFunc(v.Agents, func(a library.AgentView) bool { return a.ID == "dsh" && a.Remote })
	}
	v, err := library.Read(nil)
	if err != nil || !remote(v) || !slices.Contains(v.Servers[0].Agents, "dsh") {
		t.Fatalf("dsh isn't recorded: %v", err)
	}

	rec := post("/api/library/servers/forget-remote", `{"agent":"dsh"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("forget-remote: %d %s", rec.Code, rec.Body)
	}
	var a mcpJSON
	if err := json.Unmarshal(rec.Body.Bytes(), &a); err != nil || a.Part != "mcp" || a.MCP == nil {
		t.Fatalf("the answer: %v %s", err, rec.Body)
	}
	if remote(a.MCP) || slices.Contains(a.MCP.Servers[0].Agents, "dsh") {
		t.Fatalf("dsh in the answer after Remove: %+v", a.MCP.Servers[0].Agents)
	}
	v, err = library.Read(nil)
	if err != nil || remote(v) || slices.Contains(v.Servers[0].Agents, "dsh") {
		t.Fatalf("dsh read again after Remove: %v", err)
	}
	if rec := post("/api/library/servers/forget-remote", `{"agent":"dsh"}`); rec.Code == http.StatusOK {
		t.Fatalf("dsh removed twice: %s", rec.Body)
	}
}
