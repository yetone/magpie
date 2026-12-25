package sessions

import (
	"encoding/json"
	"os"
	"strings"
)

// Cline's conversation (clineFiles says where it keeps one): <id>.messages.json,
// written anew whole, its messages in order, each of Anthropic's blocks and
// a file block of Cline's own. What was typed is wrapped:
//
//	<mode_notice>…</mode_notice>
//	<user_input mode="act">the words</user_input>
//
// with <user_command slash="team"> inside when a command was typed, and an
// attached file's text after it. Cline speaks as the user too, and marks
// what it wrote (its getUserRunSpan and resolveMessageDisplayRole): a
// message that starts no run of the user's (userRunSpan 0: a hook's words, a
// reminder), one shown as the system's, a status or an error (displayRole),
// a compaction's summary and its older notices (kind). Three prompts it
// sends as if typed are told by their words. All of those are context.

type clineSaid struct {
	Role      string          `json:"role"`
	Content   json.RawMessage `json:"content"`
	ModelInfo struct {
		ID string `json:"id"`
	} `json:"modelInfo"`
	Metadata struct {
		Kind        string `json:"kind"`
		DisplayRole string `json:"displayRole"`
		DisplayOnly bool   `json:"displayOnly"`
		UserRunSpan *int   `json:"userRunSpan"`
	} `json:"metadata"`
}

// own is whether Cline wrote the message, whoever's role it has.
func (m clineSaid) own() bool {
	md := m.Metadata
	switch strings.ToLower(strings.TrimSpace(md.DisplayRole)) {
	case "system", "status", "error":
		return true
	}
	switch md.Kind {
	case "compaction", "compaction_summary", "auto_compaction", "manual_compaction", "compaction_budget_emergency",
		"completion_reminder", "loop_detection_notice", "mistake_stop_notice", "recovery_notice":
		return true
	}
	return md.DisplayOnly
}

// typed is whether a text of a user's message was the user's: one that
// starts no run (userRunSpan 0) is Cline's reminder, or, in <user_input> as
// every prompt is, what the user sent while it worked.
func (m clineSaid) typed(text string) bool {
	span := m.Metadata.UserRunSpan
	return span == nil || *span != 0 || strings.Contains(text, "<user_input")
}

// messageBlock is a block of a message's content as Anthropic has it, which
// Cline and Droid keep, with a file block's path (Cline's).
type messageBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text"`
	Thinking  string          `json:"thinking"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Input     json.RawMessage `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	Content   json.RawMessage `json:"content"`
	Path      string          `json:"path"`
}

// messageBlocks are a message's content: blocks, or a string.
func messageBlocks(raw json.RawMessage) []messageBlock {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return []messageBlock{{Type: "text", Text: s}}
	}
	var blocks []messageBlock
	json.Unmarshal(raw, &blocks)
	return blocks
}

// messageParts are what a message of such blocks said: words tells a text
// block's parts. names are the calls shown so far, by their ids.
func messageParts(role, model string, content json.RawMessage, names map[string]string, words func(string) []Part) []Part {
	var parts []Part
	for _, b := range messageBlocks(content) {
		switch b.Type {
		case "text":
			parts = append(parts, words(b.Text)...)
		case "thinking":
			parts = append(parts, Part{Role: role, Kind: "thinking", Text: b.Thinking})
		case "tool_use":
			names[b.ID] = b.Name
			parts = append(parts, Part{Role: role, Kind: "tool_use", Name: b.Name, Text: pretty(b.Input)})
		case "tool_result":
			name := b.Name
			if name == "" {
				name = names[b.ToolUseID]
			}
			parts = append(parts, Part{Role: "tool", Kind: "tool_result", Name: name, Text: resultText(b.Content)})
		case "image":
			parts = append(parts, Part{Role: role, Kind: "image", Text: "[image]"})
		case "file":
			parts = append(parts, Part{Role: role, Kind: "context", Text: "[file] " + b.Path})
		}
	}
	for i := range parts {
		if parts[i].Role == "assistant" {
			parts[i].Model = model
		}
	}
	return parts
}

// clineTranscript tells add what a Cline session said. A file half written,
// or of another shape, says nothing this time.
func clineTranscript(path string, add func(bool, Part) bool) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var doc struct {
		Messages []json.RawMessage `json:"messages"`
	}
	if json.Unmarshal(b, &doc) != nil {
		return nil
	}
	names := map[string]string{}
	for _, raw := range doc.Messages {
		var m clineSaid
		if json.Unmarshal(raw, &m) != nil || m.Role != "user" && m.Role != "assistant" {
			continue
		}
		words := func(text string) []Part {
			switch {
			case m.own(), m.Role == "user" && !m.typed(text):
				return []Part{{Role: m.Role, Kind: "context", Text: text}}
			case m.Role == "user":
				return clineTyped(text)
			}
			return []Part{{Role: m.Role, Kind: "text", Text: text}}
		}
		for _, p := range messageParts(m.Role, m.ModelInfo.ID, m.Content, names, words) {
			if !add(p.Role != "assistant", p) {
				return nil
			}
		}
	}
	return nil
}

// clineTyped is a user message's text as what was typed, out of the tags
// Cline wraps it in, and what Cline put beside it.
func clineTyped(text string) []Part {
	context := func(s string) Part { return Part{Role: "user", Kind: "context", Text: s} }
	notices := strings.Join(clineNotice.FindAllString(text, -1), "\n")
	bare := strings.TrimSpace(clineNotice.ReplaceAllString(text, ""))
	said, after, ok := clineUnwrap(bare, "user_input")
	if in, rest, cmd := clineUnwrap(strings.TrimSpace(said), "user_command"); cmd && strings.TrimSpace(rest) == "" {
		said = in
	}
	switch {
	case strings.HasPrefix(said, "[TASK RESUMPTION]"),
		strings.HasPrefix(said, "System-delivered teammate async run updates:"),
		strings.TrimSpace(said) == "The user approved switching to act mode. Continue with the approved plan now.":
		return []Part{context(text)}
	case !ok:
		return []Part{context(notices), textPart("user", said)}
	}
	return []Part{context(notices), {Role: "user", Kind: "text", Text: said}, context(after)}
}

// clineUnwrap is what is in the tag a text begins with, and what follows
// it; the text itself when it begins with no such tag.
func clineUnwrap(text, tag string) (in, after string, ok bool) {
	if !strings.HasPrefix(text, "<"+tag+" ") && !strings.HasPrefix(text, "<"+tag+">") {
		return text, "", false
	}
	_, rest, open := strings.Cut(text, ">")
	in, after, shut := strings.Cut(rest, "</"+tag+">")
	if !open || !shut {
		return text, "", false
	}
	return in, after, true
}
