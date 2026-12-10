package gateway

import (
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// a 1x1 PNG
const saidPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8DwHwAFBQIAX8jx0gAAAABJRU5ErkJggg=="

// The reporter's request (iwinux on Discord, Pi Durable over /v1/messages):
// a bash call the user stopped, its result the harness's "aborted" error,
// then a message of the user's own, words and a screenshot.
const (
	abortedText           = "<harness>\n[error] Tool bash was aborted\n</harness>"
	afterAbortAsk         = "This is how it looks on busy state. Can you see the subtle difference?"
	abortedThenScreenshot = `{"model":"claude-sonnet-5","max_tokens":64,"messages":[` +
		`{"role":"user","content":"run sleep 60"},` +
		`{"role":"assistant","content":[{"type":"tool_use","id":"call-1","name":"bash","input":{"command":"sleep 60"}}]},` +
		`{"role":"user","content":[{"type":"tool_result","tool_use_id":"call-1","is_error":true,"content":[{"type":"text","text":"<harness>\n[error] Tool bash was aborted\n</harness>"}]}]},` +
		`{"role":"user","content":[{"type":"text","text":"` + afterAbortAsk + `"},{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + saidPNG + `"}}]}]}`
)

// A message of the user's own after a tool result, words and an image, is
// the user's: Claude Code is written it as their message, the image with
// the words, and the result is the tool's output alone. Read as the
// result's caption, the words were run into the aborted call's error and
// the image went with it, an MCP error answer, whose images Claude Code
// drops: the model never saw it.
func TestClaudeUsersImageAfterAResultIsTheirs(t *testing.T) {
	got, said, early := continuing(t, abortedThenScreenshot)
	if text := resultText(got); text != abortedText {
		t.Fatalf("call-1 was answered %q, want the tool's output alone", text)
	}
	for _, c := range got.Content {
		if c["type"] == "image" {
			t.Fatal("the user's image was handed over as the tool's")
		}
	}
	if !got.IsError {
		t.Fatal("the aborted call's result is no error any more")
	}
	if want := afterAbortAsk + "[image image/png]"; len(said) != 1 || said[0] != want {
		t.Fatalf("Claude Code was written %q, want the user's words and image as their message", said)
	}
	if early[0] {
		t.Fatal("call-1 was answered before Claude Code had the user's message")
	}
}

// pi-ai over Chat sends a tool's images in a user message of their own
// after the tool's ("Attached image(s) from tool result:"): they are the
// result's, handed over with it, and nothing is the user's.
func TestClaudePiToolImagesStayTheResults(t *testing.T) {
	body := `{"model":"claude-sonnet-5","messages":[` +
		`{"role":"user","content":"read the screenshot"},` +
		`{"role":"assistant","content":null,"tool_calls":[{"id":"call-1","type":"function","function":{"name":"read","arguments":"{}"}}]},` +
		`{"role":"tool","tool_call_id":"call-1","content":"Read image file [image/png]"},` +
		`{"role":"user","content":[{"type":"text","text":"Attached image(s) from tool result:"},{"type":"image_url","image_url":{"url":"data:image/png;base64,` + saidPNG + `"}}]}]}`
	got, said, _ := continuingIn(t, provider.Chat, body)
	images := 0
	for _, c := range got.Content {
		if c["type"] == "image" {
			images++
		}
	}
	if images != 1 {
		t.Fatalf("call-1 was answered with %d images, want the tool's one: %v", images, got.Content)
	}
	if text := resultText(got); !strings.HasPrefix(text, "Read image file [image/png]") {
		t.Fatalf("call-1 was answered %q", text)
	}
	if len(said) != 0 {
		t.Fatalf("the tool's image was told as the user's: %q", said)
	}
}

// Read before the results are handed over: the user's words and image
// after a result are theirs, pi's caption message is the tool's, and an
// image beside the results in their own message (Gemini's inlineData,
// Codex's view_image) is the tool's too.
func TestSaidWithResultsTellsTheUsersImageFromTheTools(t *testing.T) {
	call := Message{Role: "assistant", Parts: []Part{{Kind: ToolCall, ID: "t1", Name: "read"}}}
	result := Part{Kind: ToolResult, CallID: "t1", Text: "ok"}
	img := Part{Kind: Image, MediaType: "image/png", Data: saidPNG}
	for _, tc := range []struct {
		name   string
		msgs   []Message
		said   string
		images int // the user's
		tools  int // the result's
	}{
		{"the user's words and image", []Message{call, {Role: "user", Parts: []Part{result}}, {Role: "user", Parts: []Part{{Kind: Text, Text: "look"}, img}}}, "look", 1, 0},
		{"the user's words and image in the results' message", []Message{call, {Role: "user", Parts: []Part{result, {Kind: Text, Text: "look"}, img}}}, "look", 1, 0},
		{"pi's caption", []Message{call, {Role: "user", Parts: []Part{result}}, {Role: "user", Parts: []Part{{Kind: Text, Text: piToolImages}, img}}}, "", 0, 1},
		{"an image alone after the results", []Message{call, {Role: "user", Parts: []Part{result}}, {Role: "user", Parts: []Part{img}}}, "", 0, 1},
		{"an image beside the result", []Message{call, {Role: "user", Parts: []Part{result, img}}}, "", 0, 1},
	} {
		if said := saidWithResults(tc.msgs); said != tc.said {
			t.Errorf("%s: said %q, want %q", tc.name, said, tc.said)
		}
		if images := imagesWithResults(tc.msgs); len(images) != tc.images {
			t.Errorf("%s: %d images the user's, want %d", tc.name, len(images), tc.images)
		}
		run, fresh, _ := (&subscriptionBridge{calls: map[string]*subscriptionRun{"t1": {}}}).match(&Request{Messages: tc.msgs})
		if run == nil || len(fresh) != 1 {
			t.Fatalf("%s: no run found for the result", tc.name)
		}
		if len(fresh[0].Images) != tc.tools {
			t.Errorf("%s: the result has %d images, want %d", tc.name, len(fresh[0].Images), tc.tools)
		}
		if fresh[0].Text != "ok" && tc.said != "" {
			t.Errorf("%s: the user's words went into the result: %q", tc.name, fresh[0].Text)
		}
	}
}

// Claude Code keeps only the text of an MCP answer that is an error
// (Claude Code 2.1.316 throws it as McpToolCallError, its text items
// joined), so the images of a failed tool's result are answered as a
// result the tool says failed, for the model to see them.
func TestMCPErrorResultKeepsItsImages(t *testing.T) {
	img := Part{Kind: Image, MediaType: "image/png", Data: saidPNG}
	r := mcpResult(Part{Kind: ToolResult, CallID: "t1", IsError: true, Text: "the test failed", Images: []Part{img}})
	if r.IsError {
		t.Fatal("an error result's images went in an MCP error answer, whose images Claude Code drops")
	}
	if text := resultText(r); !strings.Contains(text, "the test failed") || !strings.Contains(strings.ToLower(text), "error") {
		t.Fatalf("the answer doesn't say the tool failed: %q", text)
	}
	if n := len(r.Content); n != 2 || r.Content[1]["type"] != "image" {
		t.Fatalf("the image isn't in the answer: %v", r.Content)
	}
	// a failed result of words alone stays an error
	if r := mcpResult(Part{Kind: ToolResult, CallID: "t1", IsError: true, Text: "aborted"}); !r.IsError || resultText(r) != "aborted" {
		t.Fatalf("a failed result of words: %+v", r)
	}
}
