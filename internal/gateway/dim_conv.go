package gateway

import (
	"encoding/json"
	"strings"

	"github.com/yetone/magpie/internal/sessions"
)

// dimConv is the conversation of a request of Dim's (arcships/dim, agent
// id dim), which names no session: its header has none, and its body
// neither (no prompt_cache_key, no metadata). Before the user's words it
// sends messages of its runtime's as the user's (<dim-state> of the
// clients attached, the folder, the date, the skills, the sandbox), the
// same in every session of a folder and day, so the opening
// conversationID hashes is no session's own. The first text of the
// user's own is: Dim sends each request of a session with it, as it was
// typed, and keeps it as the session's first prompt, so the session's
// own file names the route (sessions.DimConv, its Convs; gui's
// convAgents). "" for another agent's, or a body with no words of the
// user's, which conversationID keys as before.
func dimConv(agent string, body []byte) string {
	if agent != "dim" {
		return ""
	}
	var m struct {
		Messages json.RawMessage `json:"messages"`
		Input    json.RawMessage `json:"input"`
		Contents json.RawMessage `json:"contents"`
	}
	if decodeJSONView(body, &m) != nil {
		return ""
	}
	items := elementsOf(m.Messages)
	if len(items) == 0 {
		items = elementsOf(m.Input)
	}
	if len(items) == 0 {
		items = elementsOf(m.Contents)
	}
	if len(items) == 0 {
		// Responses' input as a string: the user's words alone
		var s string
		if decodeJSONView(m.Input, &s) == nil && userWords(s) != "" {
			return sessions.DimConv(s)
		}
		return ""
	}
	for _, it := range items {
		var msg struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
			Parts   json.RawMessage `json:"parts"` // Gemini's
		}
		if decodeJSONView(it, &msg) != nil || msg.Role != "user" {
			continue
		}
		var s string
		if decodeJSONView(msg.Content, &s) == nil {
			if userWords(s) != "" {
				return sessions.DimConv(s)
			}
			continue
		}
		// a list of parts: Chat's, Messages' and Responses' text, or
		// Gemini's, one message each of Dim's or several merged into one
		for _, parts := range [][]json.RawMessage{elementsOf(msg.Content), elementsOf(msg.Parts)} {
			for _, p := range parts {
				var b struct {
					Type    string `json:"type"`
					Text    string `json:"text"`
					Thought bool   `json:"thought"`
				}
				if decodeJSONView(p, &b) != nil {
					continue
				}
				if (b.Type == "text" || b.Type == "input_text" || b.Type == "" && !b.Thought) && userWords(b.Text) != "" {
					return sessions.DimConv(b.Text)
				}
			}
		}
	}
	return ""
}

// dimRuntime says t, a user's text trimmed, is one Dim's runtime put in
// as the user's (sessions.DimRuntime: <dim-state …>, <dim-skill …>, …):
// no words of the user's, as userWords tells them.
func dimRuntime(t string) bool {
	return strings.HasPrefix(t, "<dim-") && sessions.DimRuntime(t)
}
