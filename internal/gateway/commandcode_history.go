package gateway

import (
	"encoding/json"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// Command Code's Provider API serves other vendors' models on Responses by
// turning the request into chat, and it reads a custom tool call in the
// history only while the request offers tools: Codex's own compaction
// resends the whole conversation with `tools: []`, and 79 apply_patch and
// exec calls with their outputs came back 400 invalid_request_error, param
// "input", every time, so the thread could not be compacted
// (shiinakaze, magpie-community/plugins#2959, deepseek-v4.1-flash). The
// same calls as function calls, with nothing else changed, went through.
// The plugin writes them so itself (commandcode 0.1.38); this is the
// Provider API with a key.

// customCallsAsFunctions is a Responses request bound for Command Code's
// Provider API with its input's custom tool calls and their outputs written
// as function calls, the text a call carried as {"input": …}, as a
// translation writes them (responses_items.go). body itself where the
// request offers a tool, where the model is one of OpenAI's, which Command
// Code asks on OpenAI's own API, and for any other provider. An item's own
// id goes: it names the kind of item it was (ctc_…).
func customCallsAsFunctions(p provider.Provider, model string, body []byte) []byte {
	if !p.IsCommandCodeAPI() || strings.HasPrefix(strings.TrimPrefix(strings.ToLower(model), "openai/"), "gpt-") ||
		!bodyHas(body, `"custom_tool_call`) {
		return body
	}
	var q map[string]json.RawMessage
	if decodeJSONView(body, &q) != nil {
		return body
	}
	var tools []json.RawMessage
	if t, ok := q["tools"]; ok && (decodeJSONView(t, &tools) != nil || len(tools) > 0) {
		return body
	}
	input, isList := inputList(q["input"])
	if !isList {
		return body
	}
	out := make([]json.RawMessage, len(input))
	changed := false
	for i, raw := range input {
		out[i] = raw
		if !bodyHas(raw, `"custom_tool_call`) {
			continue
		}
		var it map[string]json.RawMessage
		if decodeJSONView(raw, &it) != nil {
			continue
		}
		switch rawString(it["type"]) {
		case "custom_tool_call":
			it["type"] = json.RawMessage(`"function_call"`)
			// plain, so a patch's < and & are not \u003c to the model
			args, _ := marshalPlain(map[string]string{"input": rawString(it["input"])})
			it["arguments"], _ = marshalPlain(string(args))
			delete(it, "input")
		case "custom_tool_call_output":
			it["type"] = json.RawMessage(`"function_call_output"`)
			it["output"] = textOutput(it["output"])
		default:
			continue
		}
		delete(it, "id")
		b, err := marshalPlain(it)
		if err != nil {
			return body
		}
		out[i], changed = b, true
	}
	if !changed {
		return body
	}
	b, _ := inputWith(body, q, out)
	return b
}

// textOutput is a tool output as one string where it holds text alone, and
// as it came where it holds anything else, such as a picture.
func textOutput(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || string(raw) == "null" {
		return json.RawMessage(`""`)
	}
	var parts []struct {
		Text *string `json:"text"`
	}
	if raw[0] != '[' || decodeJSONView(raw, &parts) != nil {
		return raw
	}
	var text strings.Builder
	for _, p := range parts {
		if p.Text == nil {
			return raw
		}
		text.WriteString(*p.Text)
	}
	b, err := marshalPlain(text.String())
	if err != nil {
		return raw
	}
	return b
}
