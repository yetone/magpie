package gateway

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"

	"github.com/yetone/magpie/internal/tooldefaults"
)

// magpie's own servers in the Library (image, image recognition, web
// search) are programs that pass each call on to the gateway's own route
// as this computer's: given to a caller from elsewhere they would draw,
// look and search past its gateway key, so they were given to none
// (HubServer's HereOnly and Program), and in Docker, where every caller is
// from elsewhere, never at all (ZeroRay_1995 on X). A keyed caller from
// elsewhere is given the route itself instead (HubVisitor.Twin), in
// process: its tools as the route lists them to that key, and each call
// answered as the route answers it at its own address.

type hubOwnKey struct{}

// hubOwnAt is what a hub request reaches the gateway's own routes with:
// the gateway, and the request as it came.
type hubOwnAt struct {
	s *Server
	r *http.Request
}

// withHubOwn is ctx with r's own routes reachable (hubOwnTools).
func (s *Server) withHubOwn(ctx context.Context, r *http.Request) context.Context {
	return context.WithValue(ctx, hubOwnKey{}, hubOwnAt{s, r})
}

// ownRoute is the handler of the gateway's own route at path, nil for one
// a hub caller isn't given this way.
func (s *Server) ownRoute(path string) func(*http.Request, mcpMessage) (any, map[string]any) {
	switch path {
	case ImageMCPPath:
		return s.imageMCPCall
	case VisionMCPPath:
		return s.visionMCPCall
	case SearchMCPPath:
		return s.searchMCPCall
	}
	return nil
}

// hubOwnTools are sv's tools as its own route lists them to the request
// of ctx, but those turned off in the Library; none when ctx isn't a hub
// request's.
func hubOwnTools(ctx context.Context, sv HubServer) []HubTool {
	at, ok := ctx.Value(hubOwnKey{}).(hubOwnAt)
	if !ok {
		return nil
	}
	d := at.s.ownDefaults(at.r, sv.Own, sv.Defaults)
	var out []HubTool
	for _, spec := range at.s.ownList(at.r.WithContext(ctx), sv.Own) {
		var name string
		if json.Unmarshal(spec["name"], &name) != nil || name == "" || slices.Contains(sv.Off, name) {
			continue
		}
		out = append(out, HubTool{Server: sv.Name, Tool: name, Spec: d.Relax(name, spec), Wait: sv.Wait, Own: sv.Own, Defaults: sv.Defaults})
	}
	return out
}

// ownList are the tools the gateway's own route lists to r.
func (s *Server) ownList(r *http.Request, route string) []map[string]json.RawMessage {
	call := s.ownRoute(route)
	if call == nil {
		return nil
	}
	res, rpcErr := call(r, mcpMessage{JSONRPC: "2.0", ID: json.RawMessage(`1`), Method: "tools/list"})
	if rpcErr != nil {
		return nil
	}
	b, err := json.Marshal(res)
	if err != nil {
		return nil
	}
	var list struct {
		Tools []map[string]json.RawMessage `json:"tools"`
	}
	if json.Unmarshal(b, &list) != nil {
		return nil
	}
	return list.Tools
}

// ownDefaults are d, the Library's defaults for the server whose tools
// the route gives to r's caller, checked against what the route lists.
func (s *Server) ownDefaults(r *http.Request, route string, d tooldefaults.Tools) *tooldefaults.Server {
	return &tooldefaults.Server{Defaults: d, Args: func(ctx context.Context, tool string) tooldefaults.Args {
		for _, spec := range s.ownList(r.WithContext(ctx), route) {
			var name string
			if json.Unmarshal(spec["name"], &name) == nil && name == tool {
				return tooldefaults.Parse(spec["inputSchema"])
			}
		}
		return tooldefaults.Unknown
	}}
}

// hubOwnRun runs t at its own route for r, as the route runs a call made
// at its own address: held to r's gateway key, and with its model on this
// call's row.
func (s *Server) hubOwnRun(r *http.Request, t hubTool, args json.RawMessage) any {
	call := s.ownRoute(t.Own)
	if call == nil {
		return toolResult("The MCP server "+t.Server+" couldn't run "+t.Tool+": magpie has no route for it", true)
	}
	args, _ = s.ownDefaults(r, t.Own, t.Defaults).Fill(r.Context(), t.Tool, args)
	params, err := json.Marshal(map[string]any{"name": t.Tool, "arguments": args})
	if err != nil {
		return toolResult(err.Error(), true)
	}
	res, rpcErr := call(r, mcpMessage{JSONRPC: "2.0", ID: json.RawMessage(`1`), Method: "tools/call", Params: params})
	if rpcErr != nil {
		msg, _ := rpcErr["message"].(string)
		return toolResult("The MCP server "+t.Server+" couldn't run "+t.Tool+": "+msg, true)
	}
	return res
}
