package gateway

import (
	"encoding/json"
	"slices"

	"github.com/yetone/magpie/internal/lazyre"
)

// A Responses API that knows OpenAI's first input items alone — messages,
// function calls, their outputs and reasoning — turns away a request
// carrying any other: a local Qwen server answers a Codex subagent's turn
// 400 "Unsupported input item: agent_message" (cyberestro on X), the item
// MultiAgentV2 hands a subagent its task in, Command Code's answers
// "unsupported_input_item" (#5181, #5259), and hy4-openai's
// "input[261].type must be one of: message, …" (#8008). A relay sends Codex's items as
// they came, so every such turn failed. The request is then translated
// on the same API, which reads an agent_message as the user's turn, a
// custom tool call as a function call, and leaves out what has no
// counterpart; and so from then on for that model, as a custom tool
// turned away is (custom_tool.go). The words are inputKindWords, which
// the compaction's summary ask reads too (inputKindRefused): that ask is
// left to its own way on, the conversation as text (inCompaction).

// inputKindsRefused is how unfit remembers model turning away input
// items other than the first ones.
func inputKindsRefused(model string) string { return "input kinds\x00" + model }

// unnamedInput reports whether b is Command Code's refusal of the input as
// a whole, "The provider rejected this request (type:
// invalid_request_error, param: input)." or "(code: invalid_value, param:
// input)", in place of what the vendor behind it said. Codex's
// agent_message, item_reference and custom tool calls come back so, and the
// same conversation without them is answered (Edward4226 and xgelila on
// #5181). The provider's name before it is the user's to change, so it
// isn't looked at. An error with a code of its own (invalid_image) says
// what it is about.
func unnamedInput(b []byte) bool {
	if !unnamedInputWords.Match(wordsOf(b)) {
		return false
	}
	switch topGet(b, "error").Get("code").String() {
	case "", "invalid_request_error", "invalid_value":
		return true
	}
	return false
}

var unnamedInputWords = lazyre.New(`(?i)the provider rejected this request \((?:type: invalid_request_error|code: invalid_value), param: input(?:\[\d+\](?:\.type)?)?\)`)

// hasAgentMessage reports whether a Responses body's input carries the item
// a Codex subagent is handed its task in.
func hasAgentMessage(body []byte) bool {
	return bodyHas(body, `"agent_message"`) && slices.Contains(inputTypes(body), "agent_message")
}

// hasOtherItem reports whether a Responses body's input carries an item
// other than a message, a function call, its output or reasoning.
func hasOtherItem(body []byte) bool {
	for _, t := range inputTypes(body) {
		switch t {
		case "", "message", "function_call", "function_call_output", "reasoning":
		default:
			return true
		}
	}
	return false
}

// inputTypes is the type of each item in a Responses body's input.
func inputTypes(body []byte) []string {
	if !bodyHas(body, `"input"`) {
		return nil
	}
	var q struct {
		Input json.RawMessage `json:"input"`
	}
	if decodeJSONView(body, &q) != nil {
		return nil
	}
	var items []struct {
		Type string `json:"type"`
	}
	if decodePart(q.Input, &items, shareRaw) != nil {
		return nil
	}
	types := make([]string, len(items))
	for i, it := range items {
		types[i] = it.Type
	}
	return types
}
