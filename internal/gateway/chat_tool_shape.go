package gateway

import (
	"encoding/json"

	"github.com/tidwall/gjson"
)

// A Chat Completions tool is {"type":"function","function":{name,
// description, parameters, strict}}. Some clients send theirs in another
// API's shape on the Chat route: MCP's {"name","description","inputSchema"}
// (ZCode, #2622), Anthropic's input_schema, a bare {"name","parameters"},
// or Responses' flat {"type":"function","name",…}. OpenAI and the strict
// Chat APIs turn every one of those away (SenseNova: "field Tools[0].Type
// invalid, should be set", "function cannot be empty"), and parseChat read
// no name from them, so a translated request offered a tool with none.

// shapeChatTools is a Chat request with each such tool in the Chat shape.
// A tool that already has its function object, a hosted tool (any other
// type), one with no name, and a request that doesn't parse are as they
// came; a tool's other fields stay beside its function.
func shapeChatTools(body []byte) []byte {
	if bodyIndex(body, `"tools"`) < 0 {
		return body
	}
	tools := topGet(body, "tools")
	if !tools.IsArray() {
		return body
	}
	need := false
	for _, t := range tools.Array() {
		if unshapedChatTool(t) {
			need = true
			break
		}
	}
	if !need {
		return body
	}
	var raw []json.RawMessage
	if json.Unmarshal([]byte(tools.Raw), &raw) != nil {
		return body
	}
	for i, t := range raw {
		if !unshapedChatTool(gjson.ParseBytes(t)) {
			continue
		}
		var m map[string]json.RawMessage
		if json.Unmarshal(t, &m) != nil {
			continue
		}
		fn := map[string]json.RawMessage{}
		for _, k := range []string{"name", "description", "strict"} {
			if v, ok := m[k]; ok {
				fn[k] = v
				delete(m, k)
			}
		}
		for _, k := range []string{"parameters", "inputSchema", "input_schema"} {
			if v, ok := m[k]; ok {
				if _, set := fn["parameters"]; !set {
					fn["parameters"] = v
				}
				delete(m, k)
			}
		}
		f, err := marshalPlain(fn)
		if err != nil {
			continue
		}
		m["type"] = json.RawMessage(`"function"`)
		m["function"] = f
		out, err := marshalPlain(m)
		if err != nil {
			continue
		}
		raw[i] = out
	}
	return withFields(body, map[string]any{"tools": raw})
}

// unshapedChatTool is whether t is a function tool with its name at the
// top rather than in a function object.
func unshapedChatTool(t gjson.Result) bool {
	if !t.IsObject() || t.Get("function").Exists() {
		return false
	}
	if typ := t.Get("type").String(); typ != "" && typ != "function" {
		return false
	}
	n := t.Get("name")
	return n.Type == gjson.String && n.String() != ""
}

// shapeChatChoice is a Chat request whose tool_choice names a function in
// Responses' flat shape, {"type":"function","name":…} (Cursor's, beside
// its flat tools), with the name nested as Chat's: OpenAI turns the flat
// one away, and parseChat read no name from it, so the model was left to
// choose.
func shapeChatChoice(body []byte) []byte {
	if !bodyHas(body, `"tool_choice"`) {
		return body
	}
	c := topGet(body, "tool_choice")
	if c.IsObject() && c.Get("type").String() == "allowed_tools" && !c.Get("allowed_tools").Exists() {
		// and a list of allowed tools, flat in the same way
		return withFields(body, map[string]any{"tool_choice": chatAllowedTools(json.RawMessage(c.Raw))})
	}
	if !c.IsObject() || c.Get("type").String() != "function" || c.Get("function").Exists() {
		return body
	}
	name := c.Get("name").String()
	if name == "" {
		return body
	}
	return withFields(body, map[string]any{"tool_choice": map[string]any{"type": "function", "function": map[string]string{"name": name}}})
}
