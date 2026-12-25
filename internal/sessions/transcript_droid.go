package sessions

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Droid's conversation (droidFiles says where it keeps one): <id>.jsonl, a
// line an event, in order; a "message" one holds a message of Anthropic's
// blocks, and a compaction_state line a compaction's summary. Droid speaks
// as the user too, and marks what it wrote, as its own views leave it out:
// visibility "llm_only", hiddenFromUserViews, isUserVisible false, or a
// hook's (hookEventName). In a prompt typed, what it put in stands between
// tags of its own (droidTags). Who a prompt came from is in the message:
// sender (another session, an orchestrator or an agent) and
// userMessageSource (what it was sent through).
//
// A fork's file starts with the lines copied from its source; they are read
// too, as the conversation the fork goes on from, as Kimi's are.

type droidSaid struct {
	Type    string `json:"type"`
	Summary string `json:"summaryText"` // compaction_state's
	Message struct {
		Role       string          `json:"role"`
		Content    json.RawMessage `json:"content"`
		Visibility string          `json:"visibility"`
		Visible    *bool           `json:"isUserVisible"`
		Hidden     bool            `json:"hiddenFromUserViews"`
		Hook       string          `json:"hookEventName"`
		Model      string          `json:"modelId"`
		Source     string          `json:"userMessageSource"`
		Sender     struct {
			Kind string `json:"kind"`
		} `json:"sender"`
	} `json:"message"`
}

// droidTags are the tags Droid puts its own words in a prompt between, and
// takes out of it to show it.
var droidTags = []string{"system-reminder", "system-notification", "remote-delegation-instructions",
	"user-delegation-instructions", "slack-thread", "slack-image-manifest"}

var droidSpoken = [][]byte{[]byte(`"message"`), []byte(`"compaction_state"`)}

// droidTranscript tells add what a Droid session said, decoding only the
// lines keep says yes to.
func droidTranscript(path string, keep func([]byte) bool, add func(bool, Part) bool) error {
	names := map[string]string{}
	_, err := scanAt(path, 0, nil, func(b []byte, _, _ int64) bool {
		if len(b) > maxLine || !bytes.Contains(b, droidSpoken[0]) && !bytes.Contains(b, droidSpoken[1]) || keep != nil && !keep(b) {
			return true
		}
		var l droidSaid
		if json.Unmarshal(b, &l) != nil {
			return true
		}
		for _, p := range droidParts(l, names) {
			if !add(p.Role != "assistant", p) {
				return false
			}
		}
		return true
	})
	return err
}

func droidParts(l droidSaid, names map[string]string) []Part {
	m := l.Message
	switch {
	case l.Type == "compaction_state":
		return []Part{{Role: "user", Kind: "context", Text: l.Summary}}
	case l.Type != "message" || m.Role != "user" && m.Role != "assistant":
		return nil
	}
	own := m.Hidden || m.Visibility == "llm_only" || m.Hook != "" || m.Visible != nil && !*m.Visible
	parts := messageParts(m.Role, m.Model, m.Content, names, func(text string) []Part {
		switch {
		case own:
			return []Part{{Role: m.Role, Kind: "context", Text: text}}
		case m.Role == "user":
			return droidTyped(text)
		}
		return []Part{{Role: m.Role, Kind: "text", Text: text}}
	})
	if by := droidBy(m.Sender.Kind, m.Source); by != "" {
		for i := range parts {
			if parts[i].Role == "user" && parts[i].Kind != "context" {
				parts[i].By = by
			}
		}
	}
	return parts
}

// droidBy is what wrote a user message, "" for a person or one that
// doesn't say: another session, or where it was sent from when that isn't
// somewhere the user types (a headless `droid exec`, an automation, a chat
// others write in), as ccBy has it for Claude Code.
func droidBy(sender, source string) string {
	if sender != "" {
		return sender
	}
	switch source {
	case "", "web", "desktop", "cli_tui", "cli_acp", "sdk":
		return ""
	}
	return source
}

// droidTyped is a prompt's text as what was typed, and what Droid put in it.
func droidTyped(text string) []Part {
	var own []string
	for _, tag := range droidTags {
		open, shut := "<"+tag+">", "</"+tag+">"
		var left strings.Builder
		for rest := text; ; {
			before, in, ok := strings.Cut(rest, open)
			in, after, closed := strings.Cut(in, shut)
			if !ok || !closed {
				left.WriteString(rest)
				break
			}
			left.WriteString(before)
			own = append(own, open+in+shut)
			rest = after
		}
		text = left.String()
	}
	return []Part{{Role: "user", Kind: "context", Text: strings.Join(own, "\n")}, textPart("user", strings.TrimSpace(text))}
}
