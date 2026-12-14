package gateway

import (
	"encoding/json"
	"slices"
	"strings"
)

// zenShellTool is a Bash tool that can accept OpenCode's shell calls
type zenShellTool struct {
	name     string
	props    map[string]struct{ Type string }
	required []string
}

func zenShellStand(t Tool) *zenShellTool {
	if !strings.EqualFold(t.Name, "Bash") {
		return nil
	}
	if !zenShellSimple(t.Schema, "type", "properties", "required", "additionalProperties", "description", "title", "$schema", "$id", "$comment") {
		return nil
	}
	var schema struct {
		Type       string
		Properties map[string]json.RawMessage
		Required   []string
	}
	if json.Unmarshal(t.Schema, &schema) != nil || schema.Type != "object" {
		return nil
	}
	props := map[string]struct{ Type string }{}
	types := map[string]string{"command": "string", "description": "string", "workdir": "string", "timeout": "integer", "background": "boolean", "run_in_background": "boolean"}
	for name, raw := range schema.Properties {
		want, known := types[name]
		if !known {
			continue
		}
		if !zenShellSimple(raw, "type", "description", "title", "default", "examples", "$comment") {
			return nil
		}
		var prop struct{ Type string }
		if json.Unmarshal(raw, &prop) != nil || prop.Type != want && !(name == "timeout" && prop.Type == "number") {
			return nil
		}
		props[name] = prop
	}
	if props["command"].Type != "string" {
		return nil
	}
	for _, name := range schema.Required {
		if types[name] == "" || name == "workdir" || props[name].Type == "" {
			return nil
		}
	}
	return &zenShellTool{name: t.Name, props: props, required: schema.Required}
}

// zenShellSimple accepts only schema fields the stand-in understands, so
// a condition or a constrained value cannot make its calls invalid
func zenShellSimple(raw json.RawMessage, allowed ...string) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return false
	}
	for name := range fields {
		if !slices.Contains(allowed, name) {
			return false
		}
	}
	return true
}

// upstream removes Bash-only parameters from a historical call
func (s *zenShellTool) upstream(raw json.RawMessage) json.RawMessage {
	var args map[string]json.RawMessage
	if json.Unmarshal(raw, &args) != nil || args == nil {
		return raw
	}
	out := map[string]json.RawMessage{}
	for _, name := range []string{"command", "workdir", "timeout", "background"} {
		if value, ok := args[name]; ok {
			out[name] = value
		}
	}
	if value, ok := args["run_in_background"]; ok {
		out["background"] = value
	}
	b, _ := json.Marshal(out)
	return b
}

// downstream gives Bash only its own parameters, supplying the required
// labels and defaults that OpenCode's optional shell parameters can omit
func (s *zenShellTool) downstream(raw string) string {
	var args map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &args) != nil || args == nil {
		return raw
	}
	out := map[string]json.RawMessage{}
	for _, name := range []string{"command", "description", "workdir", "timeout", "background"} {
		if value, ok := args[name]; ok && s.props[name].Type != "" {
			out[name] = value
		}
	}
	if s.props["workdir"].Type == "" {
		var dir, command string
		if json.Unmarshal(args["workdir"], &dir) == nil && dir != "" && json.Unmarshal(args["command"], &command) == nil {
			out["command"], _ = json.Marshal("cd -- '" + strings.ReplaceAll(dir, "'", `'"'"'`) + "' && " + command)
		}
	}
	if s.props["run_in_background"].Type != "" {
		if value, ok := args["background"]; ok {
			out["run_in_background"] = value
		}
	}
	defaults := map[string]json.RawMessage{"description": json.RawMessage(`"Run a shell command"`), "timeout": json.RawMessage(`120000`), "background": json.RawMessage(`false`), "run_in_background": json.RawMessage(`false`)}
	for name, value := range defaults {
		if _, ok := out[name]; !ok && slices.Contains(s.required, name) {
			out[name] = value
		}
	}
	b, _ := json.Marshal(out)
	return string(b)
}
