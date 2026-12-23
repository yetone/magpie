package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/artifact"
)

type fakePrimitivesHub struct {
	servers    []HubServer
	tools      []HubTool
	callErr    error
	reqHandler func(server, method string, params json.RawMessage) (json.RawMessage, error)
}

func (f *fakePrimitivesHub) On() bool                                { return true }
func (f *fakePrimitivesHub) Servers(string) []HubServer              { return f.servers }
func (f *fakePrimitivesHub) Tools(context.Context, string) []HubTool { return f.tools }
func (f *fakePrimitivesHub) Stop()                                   {}
func (f *fakePrimitivesHub) Prune()                                  {}
func (f *fakePrimitivesHub) Met(string)                              {}
func (f *fakePrimitivesHub) Version() string                         { return "1" }
func (f *fakePrimitivesHub) Call(_ context.Context, _, _, _ string, _ json.RawMessage) (json.RawMessage, error) {
	if f.callErr != nil {
		return nil, f.callErr
	}
	return json.RawMessage(`{"content":[{"type":"text","text":"ok"}]}`), nil
}
func (f *fakePrimitivesHub) Request(_ context.Context, _, server, method string, params json.RawMessage) (json.RawMessage, error) {
	return f.reqHandler(server, method, params)
}

func TestPhase17PageMCPResourcesPromptsAndOAuthHint(t *testing.T) {
	fresh(t)
	prevHub := MCPHub
	t.Cleanup(func() { MCPHub = prevHub })

	fh := &fakePrimitivesHub{
		servers: []HubServer{{Name: "docs-srv"}},
		tools:   []HubTool{{Server: "docs-srv", Tool: "search", Spec: map[string]json.RawMessage{"description": json.RawMessage(`"search"`)}}},
		reqHandler: func(server, method string, params json.RawMessage) (json.RawMessage, error) {
			switch method {
			case "resources/list":
				return json.RawMessage(`{"resources":[{"uri":"doc://guide","name":"Guide"}]}`), nil
			case "resources/read":
				return json.RawMessage(`{"contents":[{"uri":"doc://guide","text":"hello resource"}]}`), nil
			case "prompts/list":
				return json.RawMessage(`{"prompts":[{"name":"summarize"}]}`), nil
			case "prompts/get":
				b, _ := json.Marshal(map[string]any{
					"messages": []map[string]any{{
						"role":    "user",
						"content": map[string]any{"type": "text", "text": "Summarize: " + string(params)},
					}},
				})
				return json.RawMessage(b), nil
			default:
				return nil, errors.New("unexpected method " + method)
			}
		},
	}
	MCPHub = fh

	caps, err := artifact.ParseCapabilities(json.RawMessage(`{"mcp":{"servers":[{"server":"docs-srv","tools":["search"],"resources":true,"prompts":true}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	art, err := artifact.PublishPage(artifact.Publish{
		Page:         []byte("<!doctype html><title>MCP17</title><p>ok</p>"),
		Capabilities: caps,
	})
	if err != nil {
		t.Fatal(err)
	}
	stok, err := artifact.ShellToken(art.ID)
	if err != nil {
		t.Fatal(err)
	}
	h := New().Handler()

	postMCP := func(body map[string]any) *httptest.ResponseRecorder {
		body["t"] = stok
		body["allowed"] = map[string]any{"kind": "connector", "tools": []string{"search"}, "resources": true, "prompts": true}
		b, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3425"+ArtifactPagePath+art.ID+"/_api/mcp", strings.NewReader(string(b)))
		req.RemoteAddr = "127.0.0.1:54321"
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}

	// 1. resources/list & resources/read succeed for declared server.
	rrLR := postMCP(map[string]any{"op": "list_resources", "server": "docs-srv"})
	if rrLR.Code != http.StatusOK || !strings.Contains(rrLR.Body.String(), "doc://guide") {
		t.Fatalf("list_resources failed: %d %s", rrLR.Code, rrLR.Body.String())
	}
	rrRR := postMCP(map[string]any{"op": "read_resource", "server": "docs-srv", "uri": "doc://guide"})
	if rrRR.Code != http.StatusOK || !strings.Contains(rrRR.Body.String(), "hello resource") {
		t.Fatalf("read_resource failed: %d %s", rrRR.Code, rrRR.Body.String())
	}

	// 2. prompts/list & prompts/get succeed for declared server.
	rrLP := postMCP(map[string]any{"op": "list_prompts", "server": "docs-srv"})
	if rrLP.Code != http.StatusOK || !strings.Contains(rrLP.Body.String(), "summarize") {
		t.Fatalf("list_prompts failed: %d %s", rrLP.Code, rrLP.Body.String())
	}
	rrGP := postMCP(map[string]any{"op": "get_prompt", "server": "docs-srv", "prompt": "summarize", "input": map[string]any{"topic": "ai"}})
	if rrGP.Code != http.StatusOK || !strings.Contains(rrGP.Body.String(), "ai") {
		t.Fatalf("get_prompt failed: %d %s", rrGP.Code, rrGP.Body.String())
	}

	// 3. Undeclared server is refused 403 not_in_manifest.
	rrDeny := postMCP(map[string]any{"op": "list_resources", "server": "other-srv"})
	if rrDeny.Code != http.StatusForbidden || !strings.Contains(rrDeny.Body.String(), "not_in_manifest") {
		t.Fatalf("expected 403 not_in_manifest for undeclared server, got %d %s", rrDeny.Code, rrDeny.Body.String())
	}

	// 4. Remote server returning 401/OAuth error surfaces structured auth_required + reconnect hint.
	fh.callErr = errors.New("HTTP 401 Unauthorized: OAuth token expired")
	rrAuth := postMCP(map[string]any{"op": "call", "server": "docs-srv", "tool": "search", "input": map[string]any{}})
	if rrAuth.Code != http.StatusUnauthorized || !strings.Contains(rrAuth.Body.String(), `"auth_required"`) || !strings.Contains(rrAuth.Body.String(), `/#/library`) {
		t.Fatalf("expected 401 auth_required with reconnect hint, got %d %s", rrAuth.Code, rrAuth.Body.String())
	}
}
