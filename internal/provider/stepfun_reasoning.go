package provider

import (
	"bytes"
	"encoding/json"

	"github.com/tidwall/gjson"
)

// WithStepFunReasoningFormat is body with reasoning_format
// "deepseek-style" added for step-5 and step-5-preview Chat Completions
// requests to StepFun's official API, so they answer reasoning in
// reasoning_content, the field conventional Chat Completions clients read,
// instead of StepFun's default "reasoning" (#8408). A value already in the
// body (the client's, or the user's Extra body, applied before) stays as
// it is, as do messages and every other field.
func (p Provider) WithStepFunReasoningFormat(body []byte, to Protocol) []byte {
	if to != Chat || stepFunChatSite(p) == "" || !json.Valid(body) {
		return body
	}
	switch gjson.GetBytes(body, "model").String() {
	case "step-5", "step-5-preview":
	default:
		return body
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil || fields == nil {
		return body
	}
	if _, set := fields["reasoning_format"]; set {
		return body
	}
	open := bytes.IndexByte(body, '{')
	next := open + 1
	for next < len(body) && (body[next] == ' ' || body[next] == '\t' || body[next] == '\r' || body[next] == '\n') {
		next++
	}
	field := []byte(`"reasoning_format":"deepseek-style"`)
	if next < len(body) && body[next] != '}' {
		field = append(field, ',')
	}
	out := make([]byte, 0, len(body)+len(field))
	out = append(out, body[:open+1]...)
	out = append(out, field...)
	out = append(out, body[open+1:]...)
	return out
}
