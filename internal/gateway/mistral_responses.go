package gateway

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/yetone/magpie/internal/provider"
)

// Mistral's Responses API (provider/mistral_responses.go: a Studio key's
// alone) takes less than OpenAI's, as its client-python CreateResponseRequest
// says and https://docs.mistral.ai/api/endpoint/responses: "Only
// client-executed function tools are supported", and "Responses are not
// stored". A Responses request is relayed there as it came where it fits;
// where it doesn't, it goes the way a request a vendor refused goes from
// then on, from the first ask, since Mistral's schema says so already:
//
//   - a tool other than a function or a namespace of them (Codex's custom
//     apply_patch and exec, web_search, local_shell, a tool search) is
//     translated on the same API, the custom ones offered as functions
//     (custom_tool.go), the rest left out as a Chat translation leaves
//     them;
//   - an input item other than a message, a function call, its output or
//     reasoning (a custom tool's call, an agent_message, a compaction) is
//     translated the same way (input_kinds.go);
//   - more images than Mistral takes in one request (mistralMaxImages)
//     go on Chat, where the oldest are left out (mistral_images.go);
//   - a value of store, background, truncation or top_logprobs Mistral's
//     schema has no room for (it takes store false, background false,
//     truncation "disabled", top_logprobs 0) is left out of the body, and
//     its reasoning names the effort alone, without the summary Codex
//     asks for (mistralResponsesFit), relayed or translated. Nothing it
//     held was kept: a client that names a previous response is given it
//     whole by magpie (prev_response.go), which never asks Mistral to
//     keep one;
//   - a reasoning item with encrypted_content (OpenAI's, the ChatGPT
//     backend's, a routing group's earlier member's: Mistral seals none
//     of its own) goes without it, its words as the reasoning_text
//     content Mistral's own items carry, and one with no words goes
//     (mistralPlainReasoning). Mistral turns the seal away, whatever it
//     is, on every request that holds one: "Reasoning items with
//     encrypted_content are not supported; replay reasoning as plaintext
//     content" (422, jtbbtnt54249 on X).

// mistralToolsOff reports whether a Responses body offers a tool
// Mistral's Responses API doesn't take: any but a function, or a namespace
// whose tools are functions.
func mistralToolsOff(body []byte) bool {
	tools, _, ok := topMember(body, "tools")
	return ok && otherThanFunctions(tools, namespacesDeep)
}

// otherThanFunctions reports whether raw, a list of tools, has one that
// isn't a function or a namespace of functions, deep namespaces down.
func otherThanFunctions(raw []byte, deep int) (found bool) {
	if deep < 0 {
		return true
	}
	if len(raw) == 0 || raw[0] != '[' {
		return false
	}
	eachElement(raw, func(t []byte) bool {
		typ, _ := stringBytes(memberOrNil(t, "type"))
		switch string(typ) {
		case "function":
		case "namespace":
			found = otherThanFunctions(memberOrNil(t, "tools"), deep-1)
		default:
			found = true
		}
		return !found
	})
	return found
}

// mistralImagesOver reports whether a Responses body carries more images
// than Mistral takes in one request, counted as mistralImageLimit counts
// a Chat body's: a mention in text counts too, and sends the request to
// Chat, where it is counted part by part.
func mistralImagesOver(body []byte) bool {
	return bytes.Count(body, []byte(`"input_image"`)) > mistralMaxImages
}

// mistralResponsesFit is a Responses body bound for Mistral without the
// fields whose values its schema refuses: store but false or null,
// background but false, truncation but "disabled", top_logprobs but 0 or
// null. Every other byte goes as it came, and a body with none of them
// comes back as it is.
func mistralResponsesFit(p provider.Provider, body []byte) []byte {
	if !p.MistralResponses() {
		return body
	}
	for _, f := range [...]struct {
		name string
		fits func(raw []byte) bool
	}{
		{"store", func(raw []byte) bool { return string(raw) == "false" || string(raw) == "null" }},
		{"background", func(raw []byte) bool { return string(raw) == "false" }},
		{"truncation", func(raw []byte) bool { return string(raw) == `"disabled"` }},
		{"top_logprobs", func(raw []byte) bool { return string(raw) == "0" || string(raw) == "null" }},
	} {
		if !bodyHas(body, `"`+f.name+`"`) {
			continue
		}
		if raw, found, ok := topMember(body, f.name); ok && found && !f.fits(bytes.TrimSpace(raw)) {
			body = withoutTopMember(body, f.name)
		}
	}
	// its reasoning names an effort alone: the summary Codex asks for
	// (and a translation asks for, buildResponses) has no place there
	if bodyHas(body, `"reasoning"`) {
		if raw, found, ok := topMember(body, "reasoning"); ok && found && bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
			effort := memberOrNil(raw, "effort")
			others := false
			eachMember(raw, func(k, _ []byte) bool {
				others = !keyIs(k, "effort")
				return !others
			})
			if others {
				r := []byte("{}")
				if effort != nil {
					r = append(append([]byte(`{"effort":`), effort...), '}')
				}
				body = withMembers(body, map[string][]byte{"reasoning": r})
			}
		}
	}
	if bodyHas(body, `"encrypted_content"`) {
		body = mistralPlainReasoning(body)
	}
	return body
}

// mistralPlainReasoning is a Responses body whose reasoning items carry
// no encrypted_content, which Mistral refuses: an item that has its words
// goes with them as plaintext content (reasoning_text), its text else its
// summaries, as Mistral writes its own; one with nothing but the seal
// goes, as Mistral's error asks. Every other item, and a body with no
// sealed reasoning, goes byte for byte.
func mistralPlainReasoning(body []byte) []byte {
	var q map[string]json.RawMessage
	if decodeJSONView(body, &q) != nil {
		return body
	}
	items, isList := inputList(q["input"])
	if !isList {
		return body
	}
	out, changed := make([]json.RawMessage, 0, len(items)), false
	for _, raw := range items {
		typ, _ := stringBytes(memberOrNil(raw, "type"))
		enc := bytes.TrimSpace(memberOrNil(raw, "encrypted_content"))
		if string(typ) != "reasoning" || len(enc) == 0 || string(enc) == "null" {
			out = append(out, raw)
			continue
		}
		changed = true
		var it struct {
			Summary []rText `json:"summary"`
			Content []rText `json:"content"`
		}
		var m map[string]json.RawMessage
		if decodeJSON(raw, &it) != nil || decodeJSON(raw, &m) != nil {
			continue
		}
		// its text, else its summaries; content Mistral takes as it is
		// (reasoning_text with words in each part) goes as it came
		var said []string
		plain := len(it.Content) > 0
		for _, p := range it.Content {
			if p.Type != "reasoning_text" || p.Text == "" {
				plain = false
			}
			if (p.Type == "reasoning_text" || p.Type == "text") && p.Text != "" {
				said = append(said, p.Text)
			}
		}
		if len(said) == 0 {
			plain = false
			for _, p := range it.Summary {
				if p.Text != "" {
					said = append(said, p.Text)
				}
			}
		}
		if len(said) == 0 {
			continue // nothing but the seal
		}
		delete(m, "encrypted_content")
		if !plain {
			m["content"], _ = json.Marshal([]rText{{Type: "reasoning_text", Text: strings.Join(said, "\n\n")}})
		}
		b, err := marshalJSON(m)
		if err != nil {
			continue
		}
		out = append(out, b)
	}
	if !changed {
		return body
	}
	q["input"], _ = marshalJSON(out)
	b, err := marshalJSON(q)
	if err != nil {
		return body
	}
	return b
}
