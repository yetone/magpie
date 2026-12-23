package gateway

import (
	"encoding/json"
	"fmt"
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

func resolveArtifactServerEndpoints(d artifact.MCPServerDecl, schemas bool) ([]artifactEndpointTool, bool) {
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
	var out []artifactEndpointTool
	for epPath, ops := range cfg.Paths {
		for method, rawOp := range ops {
			m := strings.ToUpper(method)
			name := artifactEndpointToolName(m, epPath, rawOp)
			if !slices.Contains(d.Tools, name) {
				continue
			}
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
			out = append(out, artifactEndpointTool{info: ti, method: m, path: epPath})
		}
	}
	return out, true
}

func artifactServerTools(d artifact.MCPServerDecl, schemas bool) ([]pageToolInfo, bool) {
	eps, ok := resolveArtifactServerEndpoints(d, schemas)
	if !ok {
		return nil, false
	}
	out := make([]pageToolInfo, 0, len(eps))
	for _, e := range eps {
		out = append(out, e.info)
	}
	return out, true
}

func (s *Server) handleArtifactMCPServer(w http.ResponseWriter, r *http.Request, callerArt *artifact.Artifact, d *artifact.MCPServerDecl, op, tool string, rawInput json.RawMessage, watch bool) {
	eps, ok := resolveArtifactServerEndpoints(*d, op == "describe")
	if !ok {
		artifactMCPError(w, http.StatusNotFound, "server_not_connected", d.Server, "target artifact "+d.Artifact+" is not found or does not declare endpoints", nil)
		return
	}
	var found *artifactEndpointTool
	for i := range eps {
		if eps[i].info.Name == tool {
			found = &eps[i]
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
	if len(rawInput) > 0 && string(rawInput) != "null" {
		_ = json.Unmarshal(rawInput, &inp)
	}
	if inp == nil {
		inp = map[string]any{}
	}
	reqPath := found.path
	if pm, ok := inp["params"].(map[string]any); ok {
		for k, v := range pm {
			reqPath = strings.ReplaceAll(reqPath, "{"+k+"}", fmt.Sprint(v))
		}
	}
	for k, v := range inp {
		if strings.Contains(reqPath, "{"+k+"}") {
			reqPath = strings.ReplaceAll(reqPath, "{"+k+"}", fmt.Sprint(v))
		}
	}
	query := map[string]string{}
	if qm, ok := inp["query"].(map[string]any); ok {
		for k, v := range qm {
			query[k] = fmt.Sprint(v)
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
	res, err := artifact.InvokeEndpoint(r.Context(), d.Artifact, 0, artifact.EndpointRequest{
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
