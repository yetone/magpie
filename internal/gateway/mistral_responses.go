package gateway

import (
	"bytes"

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
//     keep one.

// mistralToolsOff reports whether a Responses body offers a tool
// Mistral's Responses API doesn't take: any but a function, or a namespace
// whose tools are functions.
func mistralToolsOff(body []byte) bool {
	tools, _, ok := topMember(body, "tools")
	return ok && otherThanFunctions(tools)
}

// otherThanFunctions reports whether raw, a list of tools, has one that
// isn't a function or a namespace of functions.
func otherThanFunctions(raw []byte) (found bool) {
	if len(raw) == 0 || raw[0] != '[' {
		return false
	}
	eachElement(raw, func(t []byte) bool {
		typ, _ := stringBytes(memberOrNil(t, "type"))
		switch string(typ) {
		case "function":
		case "namespace":
			found = otherThanFunctions(memberOrNil(t, "tools"))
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
	return body
}
