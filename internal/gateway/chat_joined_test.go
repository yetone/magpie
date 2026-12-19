package gateway

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/codexsummary"
)

// Codex's request after a compaction, as Codex 0.179 sent it in a sandbox:
// its environment, the user's messages kept, magpie's compaction item and
// the user's newest message, each a message of its own. On a Chat upstream
// (a plugin such as agy-tui, a relay) they go as one user message, and the
// messages in it are apart, a blank line between them, the summary a
// paragraph of its own before the newest message. They ran into one
// another before ("…PINEAPPLESECOND…", "SUMMARY-OF-WORKTHIRD…"), so the
// model read the summary and the user's ask as one (GoldenLoaf12h on X).
func TestJoinedMessagesApartOnChat(t *testing.T) {
	summary := "Progress: the parser is fixed.\nNext: run the tests."
	user := func(parts ...string) map[string]any {
		var c []map[string]any
		for _, p := range parts {
			c = append(c, map[string]any{"type": "input_text", "text": p})
		}
		return map[string]any{"type": "message", "role": "user", "content": c}
	}
	env := "<environment_context>\n  <cwd>/work</cwd>\n</environment_context>"
	body, _ := json.Marshal(map[string]any{"model": "gemini-3.1-pro", "input": []any{
		map[string]any{"type": "message", "role": "developer", "content": []map[string]any{{"type": "input_text", "text": "You are a coding agent."}}},
		user("FIRST remember PINEAPPLE"),
		user(env),
		user("SECOND beta"),
		map[string]any{"type": "compaction", "id": "cmp_1", "encrypted_content": codexsummary.Encrypted(summary)},
		// one message of two parts: its parts go as they are, joined
		user("THIRD gamma", " (and more)"),
	}})
	in, _ := codexInputAs(body, true, false)
	r, err := parseResponses(in)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Messages []struct {
			Role    string `json:"role"`
			Content any    `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(buildChat(r, "gemini-3.1-pro", "", false), &out); err != nil {
		t.Fatal(err)
	}
	var users []string
	for _, m := range out.Messages {
		if m.Role == "user" {
			s, ok := m.Content.(string)
			if !ok {
				t.Fatalf("user content = %#v, want a string", m.Content)
			}
			users = append(users, s)
		}
	}
	if len(users) != 1 {
		t.Fatalf("user messages = %q, want one (some chat templates refuse two in a row)", users)
	}
	want := strings.Join([]string{"FIRST remember PINEAPPLE", env, "SECOND beta",
		codexsummary.Prefix + "\n" + summary, "THIRD gamma (and more)"}, "\n\n")
	if users[0] != want {
		t.Fatalf("user message =\n%q\nwant\n%q", users[0], want)
	}
}

// A user message joined after tool results, or an image's, needs no line
// before it: the results go as tool messages, and the image is a part of
// its own.
func TestJoinedMessageAfterResultsHasNoLeadingBlank(t *testing.T) {
	body, _ := json.Marshal(map[string]any{"model": "m", "input": []any{
		map[string]any{"type": "message", "role": "user", "content": []map[string]any{{"type": "input_text", "text": "read it"}}},
		map[string]any{"type": "function_call", "call_id": "c1", "name": "read", "arguments": `{}`},
		map[string]any{"type": "function_call_output", "call_id": "c1", "output": "the file"},
		map[string]any{"type": "message", "role": "user", "content": []map[string]any{{"type": "input_text", "text": "now fix it"}}},
	}})
	r, err := parseResponses(body)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Messages []map[string]any `json:"messages"`
	}
	if err := json.Unmarshal(buildChat(r, "m", "", false), &out); err != nil {
		t.Fatal(err)
	}
	last := out.Messages[len(out.Messages)-1]
	if last["role"] != "user" || last["content"] != "now fix it" {
		t.Fatalf("last message = %#v, want the user's words as written", last)
	}
}

// With an image among them the user messages go as a list of parts, and
// a joined message's text starts with the blank line; the mark that put
// it there is never sent.
func TestJoinedMessagesApartInParts(t *testing.T) {
	text := func(s string) map[string]any {
		return map[string]any{"type": "message", "role": "user", "content": []map[string]any{{"type": "input_text", "text": s}}}
	}
	body, _ := json.Marshal(map[string]any{"model": "m", "input": []any{
		text("FIRST"),
		text("SECOND"),
		map[string]any{"type": "message", "role": "user", "content": []map[string]any{{"type": "input_image", "image_url": "data:image/png;base64,iVBORw0KGgo="}}},
	}})
	r, err := parseResponses(body)
	if err != nil {
		t.Fatal(err)
	}
	built := buildChat(r, "m", "", false)
	if strings.Contains(string(built), `apart`) {
		t.Fatalf("the mark was sent: %s", built)
	}
	var out struct {
		Messages []struct {
			Role    string           `json:"role"`
			Content []map[string]any `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(built, &out); err != nil {
		t.Fatalf("%v: %s", err, built)
	}
	if len(out.Messages) != 1 || len(out.Messages[0].Content) != 3 {
		t.Fatalf("messages = %s, want one user message of three parts", built)
	}
	c := out.Messages[0].Content
	if c[0]["text"] != "FIRST" || c[1]["text"] != "\n\nSECOND" || c[2]["type"] != "image_url" {
		t.Fatalf("parts = %#v", c)
	}
}
