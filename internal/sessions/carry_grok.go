package sessions

// Carrying a conversation over from and to Grok Build (@Crayon_CN on X).
//
// Read: chat_history.jsonl beside the session's updates, what Grok Build
// sends its model again when the session goes on. The user's words are
// what its <user_query> holds (the rest of such a line is Grok Build's own:
// the folder, its rules, the paths it saved pasted images under), with the
// images; a line with no prompt_index is its own context, as is a system or
// reasoning line. An answer's text, each tool call with its arguments and
// its tool_result. run_terminal_command is carried as a shell command. A
// tool's result says no error, so none is carried as one.
//
// Written: a new session folder, as Grok Build makes one
// (<grok dir>/sessions/<cwd, every byte but A-Z a-z 0-9 - . _ ~
// %-escaped>/<uuid v7>/), with the three files it and magpie need:
// summary.json (its id, cwd, title and current_model_id, without which
// `grok --resume` says the session doesn't exist), chat_history.jsonl,
// which it resumes from, and updates.jsonl, which its history view, and
// magpie's listing, read. No Grok system prompt or <user_info> is written:
// Grok Build puts its own in on resume. No turn_completed update is
// written, so nothing counts as spent. A shell command is its
// run_terminal_command call and result; any other call is the words the
// agent said. The model is the one Grok Build last went on with (the
// newest summary.json's current_model_id), else its config.toml's [models]
// default, else "default", which Grok Build takes as its own default.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/yetone/magpie/internal/edit"
)

// ---- reading Grok Build

type grokChatLine struct {
	Type            string          `json:"type"`
	Content         json.RawMessage `json:"content"`
	PromptIndex     *int            `json:"prompt_index"`
	SyntheticReason string          `json:"synthetic_reason"`
	ToolCalls       []struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"tool_calls"`
	ToolCallID string `json:"tool_call_id"`
}

type grokChatPart struct {
	Type string `json:"type"`
	Text string `json:"text"`
	URL  string `json:"url"`
}

// grokCarryItems reads the chat history beside a Grok Build session's
// updates.jsonl.
func grokCarryItems(path string) ([]carryItem, error) {
	var items []carryItem
	err := eachLine(filepath.Join(filepath.Dir(path), "chat_history.jsonl"), func(b []byte) {
		var l grokChatLine
		if json.Unmarshal(b, &l) != nil || l.SyntheticReason != "" {
			return
		}
		switch l.Type {
		case "user":
			if it, ok := grokUserItem(l); ok {
				items = append(items, it)
			}
		case "assistant":
			if text := grokText(l.Content); strings.TrimSpace(text) != "" {
				items = append(items, carryItem{Kind: "assistant", Text: text})
			}
			for _, c := range l.ToolCalls {
				it := carryItem{Kind: "call", Name: c.Name, ID: c.ID, Input: pretty(json.RawMessage(c.Arguments))}
				if c.Name == "run_terminal_command" {
					var a struct {
						Command string `json:"command"`
					}
					if json.Unmarshal([]byte(c.Arguments), &a) == nil {
						it.Shell = a.Command
					}
				}
				items = append(items, it)
			}
		case "tool_result":
			items = append(items, carryItem{Kind: "result", ID: l.ToolCallID, Text: grokText(l.Content)})
		}
		// system and reasoning stay behind: see the top
	})
	return items, err
}

// grokText is a line's content: a string, or its text parts.
func grokText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []grokChatPart
	json.Unmarshal(raw, &parts)
	var words []string
	for _, p := range parts {
		if p.Type == "text" {
			words = append(words, p.Text)
		}
	}
	return strings.Join(words, "\n")
}

// grokUserItem is a user line's prompt: what its <user_query> holds, and
// its images.
func grokUserItem(l grokChatLine) (carryItem, bool) {
	if l.PromptIndex == nil {
		return carryItem{}, false
	}
	it := carryItem{Kind: "user"}
	var parts []grokChatPart
	if json.Unmarshal(l.Content, &parts) != nil {
		var s string
		if json.Unmarshal(l.Content, &s) != nil {
			return carryItem{}, false
		}
		parts = []grokChatPart{{Type: "text", Text: s}}
	}
	var words []string
	for _, p := range parts {
		switch p.Type {
		case "text":
			if q, ok := grokQuery(p.Text); ok {
				words = append(words, q)
			}
		case "image":
			if strings.HasPrefix(p.URL, "data:") {
				it.Images = append(it.Images, p.URL)
			}
		}
	}
	it.Text = strings.Join(words, "\n\n")
	return it, strings.TrimSpace(it.Text) != "" || len(it.Images) > 0
}

// grokQuery is what a prompt's <user_query> holds; text with none is the
// user's as it is, unless it is one of Grok Build's own tags.
func grokQuery(text string) (string, bool) {
	_, rest, ok := strings.Cut(text, "<user_query>")
	if !ok {
		t := strings.TrimSpace(text)
		return text, t != "" && !strings.HasPrefix(t, "<")
	}
	q, _, _ := strings.Cut(rest, "</user_query>")
	q = strings.TrimSuffix(strings.TrimPrefix(q, "\n"), "\n")
	return q, true
}

// ---- writing Grok Build

// grokFolder is a working directory as Grok Build names its sessions'
// folder: every byte but A-Z a-z 0-9 - . _ ~ %-escaped.
func grokFolder(cwd string) string {
	var b strings.Builder
	for i := 0; i < len(cwd); i++ {
		c := cwd[i]
		if 'A' <= c && c <= 'Z' || 'a' <= c && c <= 'z' || '0' <= c && c <= '9' || strings.IndexByte("-._~", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// grokModel is the model a carried session names: the one Grok Build last
// went on with, else its configured default, else "default".
func grokModel(dir string) string {
	paths, _ := filepath.Glob(filepath.Join(dir, "sessions", "*", "*", "summary.json"))
	var newest time.Time
	model := ""
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil || !st.ModTime().After(newest) {
			continue
		}
		var s struct {
			Model string `json:"current_model_id"`
		}
		if b, err := os.ReadFile(p); err == nil && json.Unmarshal(b, &s) == nil && s.Model != "" {
			newest, model = st.ModTime(), s.Model
		}
	}
	if model != "" {
		return model
	}
	var cfg struct {
		Models struct {
			Default string `toml:"default"`
		} `toml:"models"`
	}
	if b, err := os.ReadFile(filepath.Join(dir, "config.toml")); err == nil && edit.UnmarshalTOML(b, &cfg) == nil && cfg.Models.Default != "" {
		return cfg.Models.Default
	}
	return "default"
}

// writeGrokCarry writes items as a new Grok Build session of the folder
// cwd under dir.
func writeGrokCarry(dir, cwd, title string, items []carryItem, now time.Time) (CarryResult, error) {
	u, err := uuid.NewV7()
	if err != nil {
		return CarryResult{}, err
	}
	id := u.String()
	folder := filepath.Join(dir, "sessions", grokFolder(cwd), id)
	if strings.TrimSpace(title) == "" {
		title = "Carried over"
	}
	var chat, updates [][]byte
	event := 0
	update := func(at time.Time, upd ord) {
		if at.IsZero() {
			at = now
		}
		event++
		updates = append(updates, jsonLine(o("timestamp", at.Unix(), "method", "session/update", "params", o(
			"sessionId", id, "update", upd, "_meta", o("eventId", fmt.Sprintf("%s-%d", id, event), "agentTimestampMs", at.UnixMilli())))))
	}
	say := func(at time.Time, text string) {
		chat = append(chat, jsonLine(o("type", "assistant", "content", text)))
		update(at, o("sessionUpdate", "agent_message_chunk", "content", o("type", "text", "text", text)))
	}
	prompt := 0
	first := now
	for i, it := range items {
		if i == 0 && !it.Time.IsZero() {
			first = it.Time
		}
		switch it.Kind {
		case "user":
			content := []any{o("type", "text", "text", "<user_query>\n"+it.Text+"\n</user_query>")}
			update(it.Time, o("sessionUpdate", "user_message_chunk", "content", o("type", "text", "text", it.Text), "_meta", o("promptIndex", prompt)))
			for _, img := range it.Images {
				mt, data, ok := splitDataURL(img)
				if !ok {
					continue
				}
				content = append(content, o("type", "image", "url", img))
				update(it.Time, o("sessionUpdate", "user_message_chunk", "content", o("type", "image", "data", data, "mimeType", mt), "_meta", o("promptIndex", prompt)))
			}
			chat = append(chat, jsonLine(o("type", "user", "content", content, "prompt_index", prompt)))
			prompt++
		case "assistant":
			say(it.Time, it.Text)
		case "call":
			if it.Shell == "" {
				say(it.Time, it.note())
				continue
			}
			command := it.Shell
			if it.Workdir != "" && it.Workdir != cwd {
				command = "cd " + shellQuote(it.Workdir) + " && " + command
			}
			callID := "call_" + randHex(12)
			args := o("command", command, "description", grokDescription(command))
			chat = append(chat, jsonLine(o("type", "assistant", "content", "", "tool_calls", []any{
				o("id", callID, "name", "run_terminal_command", "arguments", string(jsonLine(args)))})))
			update(it.Time, o("sessionUpdate", "tool_call", "toolCallId", callID, "title", "run_terminal_command", "rawInput", args,
				"_meta", o("x.ai/tool", o("version", 1, "name", "run_terminal_command", "kind", "execute", "namespace", "grok_build", "label", "Run Command", "read_only", false))))
			out := it.Result
			if !it.Done {
				out = "[no output was recorded]"
			}
			chat = append(chat, jsonLine(o("type", "tool_result", "tool_call_id", callID, "content", out)))
			status := "completed"
			if it.IsError {
				status = "failed"
			}
			update(it.Time, o("sessionUpdate", "tool_call_update", "toolCallId", callID, "status", status,
				"content", []any{o("type", "content", "content", o("type", "text", "text", out))}))
		}
	}
	stamp := func(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000000Z") }
	summary := o("info", o("id", id, "cwd", cwd), "session_summary", title,
		"created_at", stamp(first), "updated_at", stamp(now), "last_active_at", stamp(now),
		"num_messages", len(updates), "num_chat_messages", len(chat),
		"current_model_id", grokModel(dir), "chat_format_version", 1, "generated_title", title)
	// updates.jsonl last: magpie lists a session by it, so it is listed
	// once the rest is there
	for _, f := range []struct {
		name  string
		lines [][]byte
	}{{"chat_history.jsonl", chat}, {"summary.json", [][]byte{jsonLine(summary)}}, {"updates.jsonl", updates}} {
		if err := writeNew(filepath.Join(folder, f.name), f.lines); err != nil {
			return CarryResult{}, err
		}
	}
	return CarryResult{Agent: "grok", ID: id, Path: filepath.Join(folder, "updates.jsonl")}, nil
}

// grokDescription is the description a run_terminal_command call needs:
// the command's first line, cut short.
func grokDescription(command string) string {
	d, _, _ := strings.Cut(strings.TrimSpace(command), "\n")
	if r := []rune(d); len(r) > 60 {
		d = string(r[:60]) + "…"
	}
	return "Run " + d
}
