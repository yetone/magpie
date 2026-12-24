package gateway

import (
	"bytes"
	"encoding/json"

	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// A model that won't go on from a conversation ending with the
// assistant's message (#1447). OpenCode Go's Claude models refuse one,
// "This model does not support assistant message prefill. The
// conversation must end with a user message.", as Volcengine's Agent Plan
// does, "The last message cannot be from the assistant for a model that
// does not support prefill", and Gemini on Vertex AI's, "Requests ending
// with a model turn are not supported" (yycsyu; Gemini's own requests never
// end so: buildCodeAssistSent). The same providers' other models take it, so
// the refusal is remembered for that model on that provider and API, in
// unfit, and nowhere else.
//
// Such a conversation reaches the upstream two ways. magpie's own
// continuation of a reply cut mid-way (continuation.go) is not asked of
// that model again: the reply ends with the cut's own error, as it did
// before continuations, not with the refusal. A conversation the client
// sent ending with the assistant's message, which OpenAI's Chat and
// Responses APIs read as a turn already said, not one to go on from
// (Request.LastIsTurn), is asked with a user turn after it, as the
// refusal says: the conversation the model takes, answered after the
// assistant's message as an OpenAI upstream answers it. An Anthropic
// client's prefill is the client's own ask, and gets the refusal as
// Anthropic itself answers it.
// A request built in Gemini's own shape is the exception: every upstream
// of it turns the model's turn last away, so it never goes out so
// (buildCodeAssistSent, modelLastAsk).

// prefillRefusal is an upstream's refusal of a conversation ending with
// the assistant's message.
var prefillRefusal = lazyre.New(`(?i)does not support (?:assistant message )?prefill|requests ending with a model turn are not supported`)

// prefillRefused is how unfit remembers a provider's model refusing a
// conversation ending with the assistant's message.
func prefillRefused(model string) string { return "prefill\x00" + model }

// refusesPrefill says whether an upstream's answer refuses a prefill.
func refusesPrefill(status int, body []byte) bool {
	return badRequest(status) && prefillRefusal.Match(body)
}

// continueText is the user turn asked after a conversation the client
// ended with the assistant's message, for a model that takes no prefill.
const continueText = "Continue."

// compactLastText is that user turn when the conversation is an agent
// compacting it with the ask in the system prompt (compacting): "Continue."
// there reads as going on with the task, and the summary isn't written.
const compactLastText = "Write the summary of the conversation above that the system prompt asks for."

// modelLastAsk is the user turn put after a conversation ending with the
// model's turn, for an upstream that takes none (buildCodeAssistSent).
func modelLastAsk(r *Request) string {
	if compacting(r) {
		return compactLastText
	}
	return continueText
}

// endsWithAssistant says whether r's conversation ends with the
// assistant's message rather than a call it made: what a prefill is.
func (r *Request) endsWithAssistant() bool {
	n := len(r.Messages)
	if n == 0 || r.Messages[n-1].Role != "assistant" {
		return false
	}
	for _, p := range r.Messages[n-1].Parts {
		if p.Kind == ToolCall {
			return false
		}
	}
	return true
}

// userLast is r with a user turn after its last, the assistant's,
// message.
func (r *Request) userLast() *Request {
	q := *r
	q.Messages = append(q.Messages[:len(q.Messages):len(q.Messages)], Message{Role: "user", Parts: []Part{{Kind: Text, Text: continueText}}})
	return &q
}

// prefillBody is a relayed request body rewritten so it does not end with
// an assistant/model turn, for Chat, Responses, and Gemini; Anthropic's
// prefill is the client's own ask and is left as sent.
func prefillBody(proto provider.Protocol, body []byte) ([]byte, bool) {
	switch proto {
	case provider.Chat:
		return userLastBody(true, body)
	case provider.Responses:
		return userLastBody(false, body)
	case provider.Gemini:
		return geminiUserLastBody(body)
	default:
		return body, false
	}
}

// userLastBody is a Chat or Responses request relayed as it is, with a
// user turn after its last message when that is the assistant's; false
// when it isn't.
func userLastBody(chat bool, body []byte) ([]byte, bool) {
	var m map[string]json.RawMessage
	if decodeJSONView(body, &m) != nil {
		return body, false
	}
	field := "input"
	if chat {
		field = "messages"
	}
	var items []json.RawMessage
	if decodePart(m[field], &items, shareRaw) != nil || len(items) == 0 {
		return body, false
	}
	var last struct {
		Type      string            `json:"type"`
		Role      string            `json:"role"`
		ToolCalls []json.RawMessage `json:"tool_calls"`
	}
	decodePart(items[len(items)-1], &last, shareRaw)
	if last.Role != "assistant" || last.Type != "" && last.Type != "message" || len(last.ToolCalls) > 0 {
		return body, false
	}
	var turn any = map[string]any{"type": "message", "role": "user", "content": []map[string]string{{"type": "input_text", "text": continueText}}}
	if chat {
		turn = map[string]string{"role": "user", "content": continueText}
	}
	t, _ := json.Marshal(turn)
	m[field], _ = json.Marshal(append(items, t))
	out, err := json.Marshal(m)
	if err != nil {
		return body, false
	}
	return out, true
}

// geminiUserLastBody is a Gemini request relayed as the client sent it,
// made to end with the user's turn when it ends with the model's and that
// content makes no call: Vertex AI turns such contents away ("Requests
// ending with a model turn are not supported"), and a translated request
// never goes out so (modelLastAsk). Antigravity sends its tools' results
// as "model" (#650), and after a background task the task's report as
// text beside them (#8872): the results go in a user turn, what follows
// them in another (Vertex AI takes a response beside text as two turns,
// #1533), and what came before them stays the model's. A model turn with
// no result is followed by continueText. False when the body is unchanged.
func geminiUserLastBody(body []byte) ([]byte, bool) {
	var m map[string]json.RawMessage
	if decodeJSONView(body, &m) != nil {
		return body, false
	}
	var contents []json.RawMessage
	if decodePart(m["contents"], &contents, shareRaw) != nil || len(contents) == 0 {
		return body, false
	}
	var last struct {
		Role  string            `json:"role"`
		Parts []json.RawMessage `json:"parts"`
	}
	if decodePart(contents[len(contents)-1], &last, shareRaw) != nil || last.Role != "model" {
		return body, false
	}
	type content struct {
		Role  string            `json:"role"`
		Parts []json.RawMessage `json:"parts"`
	}
	var before, results, after []json.RawMessage
	hasRaw := func(raw json.RawMessage) bool { return len(raw) > 0 && !bytes.Equal(raw, []byte("null")) }
	for _, raw := range last.Parts {
		var p struct {
			FunctionCall     json.RawMessage `json:"functionCall"`
			FunctionCallS    json.RawMessage `json:"function_call"`
			FunctionResponse json.RawMessage `json:"functionResponse"`
			FunctionRespS    json.RawMessage `json:"function_response"`
		}
		decodePart(raw, &p, shareRaw)
		switch {
		case hasRaw(p.FunctionCall) || hasRaw(p.FunctionCallS):
			return body, false // the model's call, answered next
		case hasRaw(p.FunctionResponse) || hasRaw(p.FunctionRespS):
			results = append(results, raw)
		case len(results) == 0:
			before = append(before, raw)
		default:
			after = append(after, raw)
		}
	}
	var turns []content
	if len(results) == 0 {
		text, _ := json.Marshal(map[string]string{"text": continueText})
		turns = []content{{"user", []json.RawMessage{text}}}
	} else {
		contents = contents[:len(contents)-1]
		if len(before) > 0 {
			turns = append(turns, content{"model", before})
		}
		turns = append(turns, content{"user", results})
		if len(after) > 0 {
			turns = append(turns, content{"user", after})
		}
	}
	for _, c := range turns {
		b, err := json.Marshal(c)
		if err != nil {
			return body, false
		}
		contents = append(contents[:len(contents):len(contents)], b)
	}
	m["contents"], _ = json.Marshal(contents)
	out, err := json.Marshal(m)
	if err != nil {
		return body, false
	}
	return out, true
}
