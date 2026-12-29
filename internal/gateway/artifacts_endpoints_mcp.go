package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/yetone/magpie/internal/artifact"
	"github.com/yetone/magpie/internal/jsonlay"
)

// Agent MCP tool `artifact_endpoints` (non-always-loaded): lets agents inspect
// declared OpenAPI endpoints (`get_endpoints`), invoke them (`call_endpoint`),
// or execute isolated JS scripts against an artifact's db (`run_script`).

const artifactEndpointsTool = "artifact_endpoints"

// answerLaidMost is how long an answer that holds what a page or its
// endpoints gave may get by being laid out; a longer one is one line.
const answerLaidMost = 4 << 20

func artifactEndpointsToolDef(ref map[string]any) map[string]any {
	return map[string]any{
		"name":  artifactEndpointsTool,
		"title": "Artifact endpoints and scripts",
		"description": "Inspects and calls an artifact's endpoints capability, manages per-artifact secret env vars, runs declarative schedules, or runs an isolated JavaScript snippet against its db. " +
			"action: get_endpoints (OpenAPI spec + handler file), call_endpoint (invoke method + path + query/body), run_script (run JS code with db, env & args), list_env (list configured secret key names), set_env (set secret env map), delete_env (remove one env key), list_schedules (list schedules + recent run logs), run_schedule (run one named schedule now).",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"id":       ref,
				"action":   map[string]any{"type": "string", "enum": []string{"get_endpoints", "call_endpoint", "run_script", "list_env", "set_env", "delete_env", "list_schedules", "run_schedule"}},
				"version":  map[string]any{"type": "integer", "minimum": 1, "description": "Optional version number (default latest)"},
				"method":   map[string]any{"type": "string", "enum": []string{"GET", "POST", "PUT", "PATCH", "DELETE"}, "description": "HTTP method for call_endpoint"},
				"path":     map[string]any{"type": "string", "description": "Endpoint path starting with '/' for call_endpoint"},
				"query":    map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "Query string params for call_endpoint"},
				"body":     map[string]any{"description": "JSON request body for call_endpoint"},
				"code":     map[string]any{"type": "string", "description": "Async JS body for run_script (has db, args, env, console; return value is returned)"},
				"args":     map[string]any{"type": "object", "description": "Arguments exposed as `args` for run_script"},
				"env":      map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "Key-value secrets for set_env (empty string removes a key)"},
				"key":      map[string]any{"type": "string", "description": "Secret env key name for delete_env"},
				"schedule": map[string]any{"type": "string", "description": "Schedule name for run_schedule"},
			},
			"required": []string{"id", "action"},
		},
		"annotations": map[string]any{"readOnlyHint": false, "openWorldHint": false},
	}
}

func artifactEndpointsToolCall(ctx context.Context, rawArgs json.RawMessage) (string, error) {
	var in struct {
		ID       string            `json:"id"`
		Action   string            `json:"action"`
		Version  int               `json:"version"`
		Method   string            `json:"method"`
		Path     string            `json:"path"`
		Query    map[string]string `json:"query"`
		Body     any               `json:"body"`
		Code     string            `json:"code"`
		Args     json.RawMessage   `json:"args"`
		Env      map[string]string `json:"env"`
		Key      string            `json:"key"`
		Schedule string            `json:"schedule"`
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
		b, _ := jsonlay.Marshal(res, "  ", answerLaidMost)
		return string(b), nil

	case "run_script":
		if strings.TrimSpace(in.Code) == "" {
			return "", errors.New("run_script requires code")
		}
		res, err := artifact.RunEndpointScript(ctx, a.ID, v.N, in.Code, in.Args, who)
		if err != nil {
			return "", err
		}
		b, _ := jsonlay.Marshal(res, "  ", answerLaidMost)
		return string(b), nil

	case "list_env":
		keys, err := artifact.EndpointEnvKeys(a.ID)
		if err != nil {
			return "", err
		}
		b, _ := json.MarshalIndent(map[string]any{"id": a.ID, "keys": keys}, "", "  ")
		return string(b), nil

	case "set_env":
		if len(in.Env) == 0 {
			return "", errors.New("set_env requires env object")
		}
		keys, err := artifact.SetEndpointEnv(a.ID, in.Env)
		if err != nil {
			return "", err
		}
		b, _ := json.MarshalIndent(map[string]any{"id": a.ID, "keys": keys}, "", "  ")
		return string(b), nil

	case "delete_env":
		if strings.TrimSpace(in.Key) == "" {
			return "", errors.New("delete_env requires key")
		}
		deleted, err := artifact.DeleteEndpointEnv(a.ID, in.Key)
		if err != nil {
			return "", err
		}
		b, _ := json.MarshalIndent(map[string]any{"id": a.ID, "key": in.Key, "deleted": deleted}, "", "  ")
		return string(b), nil

	case "list_schedules":
		var spec *artifact.EndpointsConfig
		if raw, ok := v.Capabilities["endpoints"]; ok {
			spec, _ = artifact.ParseEndpointsConfig(raw)
		}
		logs, _ := artifact.EndpointScheduleLogs(a.ID)
		scheds := []artifact.EndpointSchedule{}
		if spec != nil && len(spec.Schedules) > 0 {
			scheds = spec.Schedules
		}
		b, _ := json.MarshalIndent(map[string]any{"id": a.ID, "schedules": scheds, "recentRuns": logs}, "", "  ")
		return string(b), nil

	case "run_schedule":
		if strings.TrimSpace(in.Schedule) == "" {
			return "", errors.New("run_schedule requires schedule name")
		}
		rec, res, err := artifact.RunEndpointSchedule(ctx, a.ID, v.N, in.Schedule, who)
		if err != nil {
			return "", err
		}
		b, _ := jsonlay.Marshal(map[string]any{"run": rec, "response": res}, "  ", answerLaidMost)
		return string(b), nil

	default:
		return "", fmt.Errorf("unknown action %q: use get_endpoints, call_endpoint, run_script, list_env, set_env, delete_env, list_schedules, or run_schedule", in.Action)
	}
}
