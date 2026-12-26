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
	"thinking", "enable_thinking", "reasoning", "cache_control"}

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
// and loses OpenAI's. What its messages and tools hold goes without what
// Mistral has no room for there too (mistralInsideFit). A body with none
// of them comes back as it is.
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
	return mistralInsideFit(body)
}

// mistralInsideFit is a Chat body bound for Mistral with each message and
// tool in the shape Mistral's schema has for it, which allows no other
// member inside them either: an agent's prompt cache marks (cache_control
// on a message, a content part, a tool call or a tool), which Alma puts
// beside the assistant's tool_calls and Mistral turned every later turn
// away for, 422 extra_forbidden (lumi__88 on X), and what an agent keeps
// on a message for itself, CodeBuddy's skipRun (#7639). Mistral's
// own cache goes by prompt_cache_key, which stays as it was.
func mistralInsideFit(body []byte) []byte {
	marks := bodyHas(body, `"cache_control"`) || bodyHas(body, `"extra_content"`)
	body = rewriteTopMember(body, "messages", func(msgs []byte) ([]byte, bool) {
		return rewriteElements(msgs, func(m []byte) ([]byte, bool) { return mistralMessageFit(m, marks) })
	})
	if !marks {
		return body
	}
	return rewriteTopMember(body, "tools", func(tools []byte) ([]byte, bool) {
		return rewriteElements(tools, withoutOthersMarks)
	})
}

// mistralMessageFit is one message without the members Mistral has no room
// for, and, with marks, its content parts and tool calls without theirs.
func mistralMessageFit(m []byte, marks bool) ([]byte, bool) {
	if m[0] != '{' {
		return m, false
	}
	role, _ := memberOf(m, "role")
	m, changed := withoutMembers(m, func(k, v []byte) bool { return !mistralMessageTakes(role, k, v) })
	if !marks {
		return m, changed
	}
	for _, list := range []string{"content", "tool_calls"} {
		var cut bool
		m, cut = rewriteMember(m, list, func(items []byte) ([]byte, bool) { return rewriteElements(items, withoutOthersMarks) })
		changed = changed || cut
	}
	return m, changed
}

// mistralMessageTakes reports whether member k of a message of this role
// goes to Mistral: what its message schemas have (a name on a tool's
// answer alone), and a member that holds something said or drawn (the
// refusal, the older function_call, audio, images), which Mistral's own
// answer tells the user about rather than magpie leaving it out unsaid.
func mistralMessageTakes(role, k, v []byte) bool {
	switch {
	case keyIs(k, "role"), keyIs(k, "content"), keyIs(k, "tool_calls"), keyIs(k, "tool_call_id"), keyIs(k, "prefix"):
		return true
	case keyIs(k, "name"):
		return keyIs(role, "tool")
	case keyIs(k, "refusal"), keyIs(k, "function_call"), keyIs(k, "audio"), keyIs(k, "images"):
		switch string(v) {
		case "null", `""`, "[]", "{}":
			return false
		}
		return true
	}
	return false
}

// withoutOthersMarks is a content part, a tool call or a tool, and the function
// in it, without what another vendor reads there: the prompt cache's mark
// and Gemini's signature of a call. Its text, arguments and parameters are
// the conversation's own and go as they came.
func withoutOthersMarks(el []byte) ([]byte, bool) {
	if el[0] != '{' {
		return el, false
	}
	mark := func(k, _ []byte) bool { return keyIs(k, "cache_control") || keyIs(k, "extra_content") }
	el, changed := withoutMembers(el, mark)
	el, inside := rewriteMember(el, "function", func(fn []byte) ([]byte, bool) {
		if fn[0] != '{' {
			return fn, false
		}
		return withoutMembers(fn, mark)
	})
	return el, changed || inside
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
