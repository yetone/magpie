package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/yetone/magpie/internal/artifact"
)

// Agent MCP tool `artifact_endpoints` (non-always-loaded): lets agents inspect
// declared OpenAPI endpoints (`get_endpoints`), invoke them (`call_endpoint`),
// or execute isolated JS scripts against an artifact's db (`run_script`).

const artifactEndpointsTool = "artifact_endpoints"

func artifactEndpointsToolDef(ref map[string]any) map[string]any {
	return map[string]any{
		"name":  artifactEndpointsTool,
		"title": "Artifact endpoints and scripts",
		"description": "Inspects and calls an artifact's endpoints capability or runs an isolated JavaScript snippet against its db. " +
			"action: get_endpoints (OpenAPI spec + handler file), call_endpoint (invoke method + path + query/body), run_script (run JS code with db & args).",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"id":      ref,
				"action":  map[string]any{"type": "string", "enum": []string{"get_endpoints", "call_endpoint", "run_script"}},
				"version": map[string]any{"type": "integer", "minimum": 1, "description": "Optional version number (default latest)"},
				"method":  map[string]any{"type": "string", "enum": []string{"GET", "POST", "PUT", "PATCH", "DELETE"}, "description": "HTTP method for call_endpoint"},
				"path":    map[string]any{"type": "string", "description": "Endpoint path starting with '/' for call_endpoint"},
				"query":   map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "Query string params for call_endpoint"},
				"body":    map[string]any{"description": "JSON request body for call_endpoint"},
				"code":    map[string]any{"type": "string", "description": "Async JS body for run_script (has db, args, console; return value is returned)"},
				"args":    map[string]any{"type": "object", "description": "Arguments exposed as `args` for run_script"},
			},
			"required": []string{"id", "action"},
		},
		"annotations": map[string]any{"readOnlyHint": false, "openWorldHint": false},
	}
}

func artifactEndpointsToolCall(ctx context.Context, rawArgs json.RawMessage) (string, error) {
	var in struct {
		ID      string            `json:"id"`
		Action  string            `json:"action"`
		Version int               `json:"version"`
		Method  string            `json:"method"`
		Path    string            `json:"path"`
		Query   map[string]string `json:"query"`
		Body    any               `json:"body"`
		Code    string            `json:"code"`
		Args    json.RawMessage   `json:"args"`
	}
	if err := json.Unmarshal(rawArgs, &in); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	id, refVer, ok := ArtifactRef(in.ID)
	if !ok {
		return "", errors.New("id must be a valid artifact id or URL")
	}
	if in.Version <= 0 {
		in.Version = refVer
	}
	a, err := artifact.Get(id)
	if err != nil {
		return "", err
	}
	v := a.Version(in.Version)
	if v == nil {
		return "", artifact.ErrNotFound
	}
	who, err := artifact.LocalViewer()
	if err != nil {
		return "", err
	}
	who.Agent = true

	switch strings.ToLower(strings.TrimSpace(in.Action)) {
	case "get_endpoints":
		var spec *artifact.EndpointsConfig
		if raw, ok := v.Capabilities["endpoints"]; ok {
			spec, _ = artifact.ParseEndpointsConfig(raw)
		}
		handlerName, _, herr := artifact.EndpointHandlerFile(a, v.N)
		out := map[string]any{
			"id":          a.ID,
			"version":     v.N,
			"declared":    v.Capabilities.Has("endpoints"),
			"openapi":     spec,
			"handlerFile": handlerName,
			"hasHandler":  herr == nil,
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		return string(b), nil

	case "call_endpoint":
		if strings.TrimSpace(in.Path) == "" {
			return "", errors.New("call_endpoint requires path")
		}
		res, err := artifact.InvokeEndpoint(ctx, a.ID, v.N, artifact.EndpointRequest{
			Method: in.Method,
			Path:   in.Path,
			Query:  in.Query,
			Body:   in.Body,
		}, who)
		if err != nil {
			return "", err
		}
		b, _ := json.MarshalIndent(res, "", "  ")
		return string(b), nil

	case "run_script":
		if strings.TrimSpace(in.Code) == "" {
			return "", errors.New("run_script requires code")
		}
		res, err := artifact.RunEndpointScript(ctx, a.ID, v.N, in.Code, in.Args, who)
		if err != nil {
			return "", err
		}
		b, _ := json.MarshalIndent(res, "", "  ")
		return string(b), nil

	default:
		return "", fmt.Errorf("unknown action %q: use get_endpoints, call_endpoint, or run_script", in.Action)
	}
}
