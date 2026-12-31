package gateway

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"

	"github.com/yetone/magpie/internal/jsonread"
	"github.com/yetone/magpie/internal/provider"
	"github.com/yetone/magpie/internal/settings"
)

const conciseOutputPrompt = "When you give the final answer, be concise: lead with the result and omit greetings, restatement of the request, process narration, and repeated summaries. Keep all code, commands, paths, URLs, numbers, caveats, assumptions, and necessary steps complete."

// System prompts magpie appends: the text the user gave one model in its
// Model settings (provider.ModelSystemPrompt, liucl on X), then the global
// final-answer rule when ConciseOutput is on (#8530). They go to every
// request for that model, whichever agent sends it, on every route that
// asks it (chat on each API, count_tokens), a signed-in account's and a
// plugin's included: they are added in the agent's own API before the
// request is translated or handed to a plugin's fetch.
//
// They are only ever added after what the agent says, never in its place and
// never before it, so an identity the agent's prompt starts with (Claude
// Code's) stays first and Codex's base_instructions are never changed:
//   - Anthropic: a text block after the last of system's blocks, or a
//     paragraph after a system that is one string; a request with none
//     gets the combined text as its system.
//   - Chat: a paragraph at the end of the last of the system (or
//     developer) messages the conversation starts with; a conversation
//     starting with none gets a system message of its own first.
//   - Responses: instructions are never changed; one developer message
//     containing them goes after the system and developer items input starts
//     with (first when there are none), the same place every turn, so the
//     prefix before it stays cached. A turn that goes on from a stored
//     response (previous_response_id still set) is left as it is: its
//     input is only the new items, and the message would pile up in the
//     stored conversation.
//   - Gemini: a part after systemInstruction's, or a systemInstruction of
//     its own.
//
// Prepending is not offered. A request with neither prompt is sent the body
// byte for byte as the agent wrote it. magpie's own asks (titles, the
// router's classifier, search and vision stand-ins) go without them: their
// replies are magpie's to read, in a shape the text could break.
func withModelSystem(r *http.Request, p provider.Provider, model string, from provider.Protocol, body []byte) []byte {
	if magpiesOwnAsk(r) {
		return body
	}
	var prompts []string
	if own := provider.ModelSystemPrompt(p.ID, model); own != "" {
		prompts = append(prompts, own)
	}
	if settings.Ref().ConciseOutput && !hasCallerVerbosity(from, body) {
		prompts = append(prompts, conciseOutputPrompt)
	}
	if len(prompts) == 0 {
		return body
	}
	return addSystem(from, body, strings.Join(prompts, "\n\n"))
}

// hasCallerVerbosity is whether the client asked for an output verbosity in
// its own API. That is the caller's final-answer instruction, so the global
// concise rule yields to it; a model's user-written system prompt is still
// added by withModelSystem.
func hasCallerVerbosity(from provider.Protocol, body []byte) bool {
	var value gjson.Result
	switch from {
	case provider.Chat:
		value = topGet(body, "verbosity")
	case provider.Responses:
		value = gjson.GetBytes(body, "text.verbosity")
	default:
		return false
	}
	return value.Type == gjson.String && strings.TrimSpace(value.String()) != ""
}

// magpiesOwnAsk says r is a request magpie makes of a model for itself.
func magpiesOwnAsk(r *http.Request) bool {
	if r == nil {
		return false
	}
	ctx := r.Context()
	if on, set := ctx.Value(agentTurnKey{}).(bool); set && !on {
		return true // ownAsk: search and vision stand-ins
	}
	if ctx.Value(titleCheckKey{}) != nil {
		return true // a title, in the shape it is read in
	}
	return r.UserAgent() == RouterAgent // the router's classifier
}

// addSystem is body, in from's API, with text added after its system
// prompt (withModelSystem). A body it can't read, or with no place for
// it, is returned as it is; the edit is made in place in the bytes, the
// rest as the client wrote it.
func addSystem(from provider.Protocol, body []byte, text string) []byte {
	if text == "" || !jsonread.ValidBytes(body) || !gjson.ParseBytes(body).IsObject() {
		return body
	}
	switch from {
	case provider.Anthropic:
		return addSystemAnthropic(body, text)
	case provider.Chat:
		return addSystemChat(body, text)
	case provider.Responses:
		return addSystemResponses(body, text)
	case provider.Gemini:
		return addSystemGemini(body, text)
	}
	return body
}

func addSystemAnthropic(body []byte, text string) []byte {
	s := topGet(body, "system")
	switch {
	case !s.Exists():
		return withTopField(body, "system", noteQuoted(text))
	case s.Type == gjson.Null:
		return spliced(body, s, noteQuoted(text))
	case s.Type == gjson.String:
		return spliced(body, s, noteQuoted(withLine(s.String(), text)))
	case s.IsArray():
		if len(s.Array()) == 0 {
			return spliced(body, s, noteQuoted(text))
		}
		return appending(body, s, noteJSON(map[string]any{"type": "text", "text": "\n\n" + text})).in(body)
	}
	return body
}

func addSystemChat(body []byte, text string) []byte {
	msgs := topGet(body, "messages")
	if !msgs.IsArray() {
		return body
	}
	last := -1
	for i, m := range msgs.Array() {
		if !isSystemRole(m) {
			break
		}
		last = i
	}
	if last < 0 {
		return prepending(body, msgs, noteJSON(map[string]any{"role": "system", "content": text})).in(body)
	}
	c := gjson.GetBytes(body, "messages."+strconv.Itoa(last)+".content")
	switch {
	case c.Type == gjson.String:
		return spliced(body, c, noteQuoted(withLine(c.String(), text)))
	case c.IsArray():
		return appending(body, c, noteJSON(map[string]any{"type": "text", "text": "\n\n" + text})).in(body)
	case c.Type == gjson.Null:
		return spliced(body, c, noteQuoted(text))
	}
	return body
}

func addSystemResponses(body []byte, text string) []byte {
	if topGet(body, "previous_response_id").String() != "" {
		return body
	}
	in := topGet(body, "input")
	dev := noteJSON(map[string]any{"type": "message", "role": "developer", "content": []any{map[string]any{"type": "input_text", "text": text}}})
	if in.Type == gjson.String {
		user := noteJSON(map[string]any{"role": "user", "content": in.String()})
		return spliced(body, in, []byte("["+string(dev)+","+string(user)+"]"))
	}
	if !in.IsArray() {
		return body
	}
	last := -1
	for i, item := range in.Array() {
		if !isSystemRole(item) || (item.Get("type").Exists() && item.Get("type").String() != "message") {
			break
		}
		last = i
	}
	if last < 0 {
		return prepending(body, in, dev).in(body)
	}
	after := gjson.GetBytes(body, "input."+strconv.Itoa(last))
	if !at(body, after) {
		return body
	}
	return insertAt(body, after.Index+len(after.Raw), ","+string(dev))
}

func addSystemGemini(body []byte, text string) []byte {
	part := noteJSON(map[string]any{"parts": []any{map[string]any{"text": text}}})
	for _, key := range []string{"systemInstruction", "system_instruction"} {
		si := topGet(body, key)
		if !si.Exists() || si.Type == gjson.Null {
			continue
		}
		parts := si.Get("parts")
		switch {
		case parts.IsArray() && len(parts.Array()) > 0:
			return appending(body, parts, noteJSON(map[string]any{"text": "\n\n" + text})).in(body)
		case parts.IsArray():
			return appending(body, parts, noteJSON(map[string]any{"text": text})).in(body)
		}
		return body
	}
	for _, key := range []string{"systemInstruction", "system_instruction"} {
		if si := topGet(body, key); si.Type == gjson.Null && si.Exists() {
			return spliced(body, si, part)
		}
	}
	return withTopField(body, "systemInstruction", part)
}
