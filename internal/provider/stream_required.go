package provider

import (
	"encoding/json"

	"github.com/yetone/magpie/internal/lazyre"
)

// A backend that only streams (claude-relay-service's Responses endpoint,
// like Codex's own ChatGPT backend) turns a request without stream:true
// away with a 400: "Stream must be set to true" (Cyrus_4433 on X: every
// model of a CRS relay red in the editor's test).
//
// A probe with a body that still doesn't stream asks once more when it
// hears this. A provider held whole (StreamOff) is never asked streamed.
var streamRequired = lazyre.New(`(?i)\bstream(ing)?\b[^.\n]{0,40}\b(must|need|needs|should|has to|have to)\b[^.\n]{0,30}\b(true|enabled|on)\b|\b(must|need|needs|should|has to|have to)\s+(be\s+streamed|use\s+stream(ing)?)\b|\bonly\s+(supports?|accepts?|allows?|serves?)\s+(requests\s+(with|in)\s+)?stream|\brequires?\s+stream|\bstream(ing)?\s+(is\s+)?(required|mandatory)\b|\bnon[- ]?stream(ing)?\b[^.\n]{0,40}\b(not\s+(supported|allowed|available|enabled)|unsupported|disabled|disallowed|forbidden)\b|\b(does\s+not|doesn't|do\s+not|don't|cannot|can't)\s+support\s+non[- ]?stream(ing)?\b|\bstream\s*[:=]\s*false\b[^.\n]{0,40}\b(not\s+(supported|allowed)|unsupported|invalid|disabled)\b|不支持非流式|仅支持流式|只支持流式|必须(?:开启|使用|启用|为)流式|非流式(?:请求)?不支持|禁止非流式|(?:需要|请)(?:开启|使用|启用)流式`)

// StreamRequired is whether a 400's words say the request must ask for a
// stream.
func StreamRequired(msg []byte) bool { return streamRequired.Match(msg) }

// WithStream is body, a JSON object that doesn't ask for a stream, asking
// for one, and whether it changed. Its other fields keep their bytes.
func WithStream(body []byte) ([]byte, bool) {
	var m map[string]json.RawMessage
	if json.Unmarshal(body, &m) != nil || m == nil || streams(body) {
		return body, false
	}
	m["stream"] = json.RawMessage("true")
	out, err := json.Marshal(m)
	if err != nil {
		return body, false
	}
	return out, true
}
