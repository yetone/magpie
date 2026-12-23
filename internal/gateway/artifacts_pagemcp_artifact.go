package gateway

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/yetone/magpie/internal/artifact"
)

// Artifact-backed MCP servers (`kind: "artifact"` / `capabilities.mcp.artifactServers`):
// turns another local artifact's declared OpenAPI `endpoints` into MCP tools
// callable via `claude.use("mcp")`.

type artifactEndpointTool struct {
	info   pageToolInfo
	method string
	path   string
}

func artifactEndpointToolName(method, epPath string, opSpec json.RawMessage) string {
	var op struct {
		OperationID string `json:"operationId"`
	}
	if len(opSpec) > 0 && json.Unmarshal(opSpec, &op) == nil && op.OperationID != "" {
		return hostNameChars.ReplaceAllString(op.OperationID, "_")
	}
	slug := strings.Trim(epPath, "/")
	if slug == "" {
		slug = "root"
	}
	slug = hostNameChars.ReplaceAllString(slug, "_")
	return strings.ToLower(method) + "_" + slug
}

// artifactServer is the artifact behind an artifact-backed server: the
// version its tools were read from, which a call runs too.
type artifactServer struct {
	version int
	cfg     *artifact.EndpointsConfig
	tools   []artifactEndpointTool
}

func resolveArtifactServerEndpoints(d artifact.MCPServerDecl, schemas bool) (*artifactServer, bool) {
	targetID := d.Artifact
	if targetID == "" {
		targetID = d.Server
	}
	art, err := artifact.Get(targetID)
	if err != nil {
		return nil, false
	}
	v := art.Latest()
	if v == nil || !v.Capabilities.Has("endpoints") {
		return nil, false
	}
	cfg, err := artifact.ParseEndpointsConfig(v.Capabilities["endpoints"])
	if err != nil {
		return nil, false
	}
	out := &artifactServer{version: v.N, cfg: cfg}
	// in order: of two endpoints with one name, the tool listed is the one
	// a call runs
	named := map[string]bool{}
	for _, epPath := range slices.Sorted(maps.Keys(cfg.Paths)) {
		ops := cfg.Paths[epPath]
		for _, method := range slices.Sorted(maps.Keys(ops)) {
			rawOp := ops[method]
			m := strings.ToUpper(method)
			name := artifactEndpointToolName(m, epPath, rawOp)
			if named[name] || !slices.Contains(d.Tools, name) {
				continue
			}
			named[name] = true
			var desc struct {
				Summary     string `json:"summary"`
				Description string `json:"description"`
			}
			_ = json.Unmarshal(rawOp, &desc)
			dText := desc.Summary
			if dText == "" {
				dText = desc.Description
			}
			if dText == "" {
				dText = m + " " + epPath
			}
			ro := m == http.MethodGet
			ann, _ := json.Marshal(map[string]bool{"readOnlyHint": ro})
			ti := pageToolInfo{Name: name, Description: dText, Annotations: ann}
			if schemas {
				ti.InputSchema = json.RawMessage(`{"type":"object","properties":{"params":{"type":"object"},"query":{"type":"object"},"body":{}}}`)
			}
			out.tools = append(out.tools, artifactEndpointTool{info: ti, method: m, path: epPath})
		}
	}
	return out, true
}

func artifactServerTools(d artifact.MCPServerDecl, schemas bool) ([]pageToolInfo, bool) {
	srv, ok := resolveArtifactServerEndpoints(d, schemas)
	if !ok {
		return nil, false
	}
	out := make([]pageToolInfo, 0, len(srv.tools))
	for _, e := range srv.tools {
		out = append(out, e.info)
	}
	return out, true
}

// endpointText is a parameter's value as a path or a query has it, not ok for
// one that isn't one value.
func endpointText(v any) (string, bool) {
	switch v := v.(type) {
	case string:
		return v, true
	case json.Number, bool:
		return fmt.Sprint(v), true
	}
	return "", false
}

func (s *Server) handleArtifactMCPServer(w http.ResponseWriter, r *http.Request, callerArt *artifact.Artifact, d *artifact.MCPServerDecl, op, tool string, rawInput json.RawMessage, watch bool) {
	srv, ok := resolveArtifactServerEndpoints(*d, op == "describe")
	if !ok {
		artifactMCPError(w, http.StatusNotFound, "server_not_connected", d.Server, "target artifact "+d.Artifact+" is not found or does not declare endpoints", nil)
		return
	}
	var found *artifactEndpointTool
	for i := range srv.tools {
		if srv.tools[i].info.Name == tool {
			found = &srv.tools[i]
			break
		}
	}
	if found == nil {
		artifactMCPError(w, http.StatusBadRequest, "bad_request", d.Server, d.Server+" does not expose tool "+tool, nil)
		return
	}
	if op == "describe" {
		writeJSON(w, http.StatusOK, found.info)
		return
	}
	if watch && found.method != http.MethodGet {
		artifactMCPError(w, http.StatusBadRequest, "bad_request", d.Server, tool+" changes things (readOnlyHint false): call it with callTool, never watch it", nil)
		return
	}
	if !artifactMCPCalls.allow(callerArt.ID) {
		artifactMCPError(w, http.StatusTooManyRequests, "rate_limited", d.Server, fmt.Sprintf("a page makes at most %d MCP calls a minute", artifactMCPMost), map[string]any{"retryable": true, "retryAfterMs": 10000})
		return
	}

	var inp map[string]any
	if len(rawInput) > 0 {
		dec := json.NewDecoder(bytes.NewReader(rawInput))
		dec.UseNumber() // an id of eight digits stays as it was written
		if err := dec.Decode(&inp); err != nil {
			artifactMCPError(w, http.StatusBadRequest, "bad_request", d.Server, "a tool's input is a JSON object", nil)
			return
		}
	}
	params, _ := inp["params"].(map[string]any)
	reqPath, err := artifact.EndpointPath(srv.cfg, found.method, found.path, func(name string) (string, bool) {
		if v, ok := params[name]; ok {
			return endpointText(v)
		}
		return endpointText(inp[name])
	})
	if err != nil {
		artifactMCPError(w, http.StatusBadRequest, "bad_request", d.Server, err.Error(), nil)
		return
	}
	query := map[string]string{}
	if qm, ok := inp["query"].(map[string]any); ok {
		for k, v := range qm {
			t, ok := endpointText(v)
			if !ok {
				artifactMCPError(w, http.StatusBadRequest, "bad_request", d.Server, "query's "+k+" is text, a number or true or false", nil)
				return
			}
			query[k] = t
		}
	}
	var body any
	if bv, has := inp["body"]; has {
		body = bv
	} else if found.method != http.MethodGet && len(inp) > 0 {
		body = inp
	}

	who, err := artifact.LocalViewer()
	if err != nil {
		artifactMCPError(w, http.StatusInternalServerError, "upstream_error", d.Server, err.Error(), nil)
		return
	}
	res, err := artifact.InvokeEndpoint(r.Context(), d.Artifact, srv.version, artifact.EndpointRequest{
		Method: found.method,
		Path:   reqPath,
		Query:  query,
		Body:   body,
	}, who)
	if err != nil {
		artifactMCPError(w, http.StatusBadGateway, "tool_error", d.Server, err.Error(), nil)
		return
	}
	b, _ := json.Marshal(res.Body)
	writeJSON(w, http.StatusOK, map[string]any{
		"annotations": found.info.Annotations,
		"result": map[string]any{
			"structuredContent": res.Body,
			"content":           []map[string]any{{"type": "text", "text": string(b)}},
			"isError":           res.Status >= 400,
		},
	})
}
