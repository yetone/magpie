package gateway

import (
	"bytes"
	"strings"
)

// Mistral's Chat Completions turn away a field they don't know: their
// ChatCompletionRequest has additionalProperties false
// (https://docs.mistral.ai/openapi.yaml), and Mistral answers 422 "Extra
// inputs are not permitted", now as a plain message naming the field,
// "store: Extra inputs are not permitted" with code 3051, where it used
// to list each one as extra_forbidden. Its error glossary names the case:
// "a field the endpoint doesn't accept, such as `store` sent by some
// OpenAI clients". DeepSeek Harness's pi-ai sends every OpenAI-compatible
// endpoint store false, with max_completion_tokens (CyberCaius on
// Discord), and that new shape wasn't read as the refusal of an optional
// field, so the request was never asked again without it.
//
// A Chat request bound for Mistral, relayed or translated, goes without
// the OpenAI fields its schema has no room for, from the first ask
// (mistralChatFit), as its Responses requests go without the values that
// schema refuses (mistralResponsesFit). Every other byte goes as it came.

// mistralChatRefused are OpenAI's Chat Completions fields, and the thinking
// switches of other vendors' agents, that Mistral's ChatCompletionRequest
// doesn't have. What it takes of OpenAI's (metadata, parallel_tool_calls,
// prompt_cache_key, service_tier, reasoning_effort, response_format,
// logprobs, top_logprobs, n, prediction, stop) goes as it came, and so
// does stream_options, which its schema doesn't list but every streamed
// Chat translation has sent Mistral since its usage came back.
//
// Nothing Mistral stored is lost with store: a Responses client that
// names an earlier response is given it whole by magpie
// (prev_response.go), which never asks Mistral to keep one, and a Chat
// request has no earlier response to name.
var mistralChatRefused = []string{"store", "user", "safety_identifier", "prompt_cache_retention", "prompt_cache_options",
	"verbosity", "logit_bias", "modalities", "audio", "web_search_options", "functions", "function_call",
	"thinking", "enable_thinking", "reasoning"}

// mistralChatRenamed are OpenAI's names for what Mistral's Chat
// Completions take under their own: the reply's length is max_tokens
// there, and the seed random_seed.
var mistralChatRenamed = [...]struct{ from, to string }{
	{"max_completion_tokens", "max_tokens"},
	{"seed", "random_seed"},
}

// mistralChatFit is a Chat body bound for Mistral without the fields it
// would turn away (mistralChatRefused), OpenAI's names for its own given
// as its (mistralChatRenamed): a request that names both keeps Mistral's
// and loses OpenAI's. A body with none of them comes back as it is.
func mistralChatFit(body []byte) []byte {
	for _, f := range mistralChatRefused {
		if bodyHas(body, `"`+f+`"`) {
			body = withoutTopMember(body, f)
		}
	}
	for _, r := range mistralChatRenamed {
		if !bodyHas(body, `"`+r.from+`"`) {
			continue
		}
		if topGet(body, r.to).Exists() {
			body = withoutTopMember(body, r.from)
			continue
		}
		body = withTopKeyRenamed(body, r.from, r.to)
	}
	return body
}

// withTopKeyRenamed is body with its top-level member from named to, in
// place, so every other byte keeps its place. A body without that member,
// or whose member can't be found as written, comes back as it is.
func withTopKeyRenamed(body []byte, from, to string) []byte {
	v := topGet(body, from)
	if !v.Exists() || v.Index <= 0 || v.Index > len(body) {
		return body
	}
	// the key is the last string before its value: only a colon and
	// spaces lie between them
	k := `"` + from + `"`
	key := bytes.LastIndex(body[:v.Index], []byte(k))
	if key < 0 || strings.Trim(string(body[key+len(k):v.Index]), " \t\r\n:") != "" {
		return body
	}
	out := make([]byte, 0, len(body)+len(to)-len(from))
	out = append(out, body[:key]...)
	out = append(out, `"`+to+`"`...)
	return append(out, body[key+len(k):]...)
}
