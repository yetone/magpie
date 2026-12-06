package gateway

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/tidwall/gjson"
)

// textPartsAsString turns a Chat request's message content that is a list
// of plain text parts ([{"type":"text","text":"…"}]) into the string the
// parts say, for a request relayed as the client sent it. OpenAI's Chat
// API takes either for the same text, but a vendor's own OpenAI-compatible
// server may take a string alone: Shanghai AI Lab's Intern discovery API
// (a custom provider, Atria-Dawn, tim072844 on Discord) answered DeepSeek
// Harness, whose pi-ai sends every user message as such a list, with a
// validation error per message ("Input should be a valid string", 238 of
// them), and every turn failed. magpie's own Chat requests, built from
// another API, already send text as a string (buildChat).
//
// Only a list of text parts with nothing else in them is joined, with a
// newline between parts, as vLLM's chat template renders such a list: a
// part with an image, a file, a thinking part or a cache_control mark
// (OpenRouter's Claude cache points) keeps the whole list as it is. Every
// other byte of the body stays as sent, and a body with no such list
// comes back as it was.
func textPartsAsString(body []byte) []byte {
	if !bodyHasBytes(body, contentParts) && !bodyHasBytes(body, contentPartsSpace) {
		return body
	}
	msgs := topView(body, "messages") // every value kept is copied
	if !msgs.IsArray() {
		return body
	}
	type edit struct {
		at, n int
		s     []byte
	}
	var edits []edit
	msgs.ForEach(func(_, m gjson.Result) bool {
		if !m.IsObject() || !isList(m, "content") {
			return true
		}
		c := m.Get("content")
		if !c.IsArray() || c.Index <= 0 || c.Index+len(c.Raw) > len(body) || string(body[c.Index:c.Index+len(c.Raw)]) != c.Raw {
			return true
		}
		text, ok := plainTextParts(c)
		if !ok {
			return true
		}
		s, err := marshalPlain(text)
		if err != nil {
			return true
		}
		edits = append(edits, edit{c.Index, len(c.Raw), s})
		return true
	})
	if len(edits) == 0 {
		return body
	}
	out := make([]byte, 0, len(body))
	last := 0
	for _, e := range edits {
		out = append(out, body[last:e.at]...)
		out = append(out, e.s...)
		last = e.at + e.n
	}
	return append(out, body[last:]...)
}

// toolImagesFollowToolMessages moves image_url parts out of a relayed Chat
// tool message into a user message after its tool results, as buildChat
// sends a translated request's (seeLater). OpenAI's Chat API takes text
// alone in a tool message, and a backend behind OpenCode Go's endpoint
// holds it to that: 422 string_type at messages.N.tool.content.str on
// a screenshot a tool returned, so the turn failed over to another model
// and lost its cache (#8457).
//
// The tool message keeps its text as a string, with buildChat's note that
// the image follows; the images of one run of tool messages go, each
// after "[From the result of <tool> (tool call <id>):]", at the start of
// the user message right after the run, or in a user message of their own
// there. A list with any other part, or a part with any other field (a
// cache_control mark), stays as it is. A body with no image_url, or none
// in a tool message, comes back as it was.
func toolImagesFollowToolMessages(body []byte) []byte {
	if !bodyHas(body, `"image_url"`) {
		return body
	}
	msgs := topView(body, "messages") // every value kept is copied
	if !msgs.IsArray() {
		return body
	}
	var messages []gjson.Result
	names := map[string]string{}
	msgs.ForEach(func(_, m gjson.Result) bool {
		messages = append(messages, m)
		if stringAt(m, "role") == "assistant" {
			m.Get("tool_calls").ForEach(func(_, c gjson.Result) bool {
				if id := stringAt(c, "id"); id != "" {
					names[id] = stringAt(c.Get("function"), "name")
				}
				return true
			})
		}
		return true
	})
	type edit struct {
		at, n int
		s     []byte
	}
	var edits []edit
	for i := 0; i < len(messages); {
		if stringAt(messages[i], "role") != "tool" {
			i++
			continue
		}
		j := i
		var moved []json.RawMessage
		var toolEdits []edit
		for j < len(messages) && stringAt(messages[j], "role") == "tool" {
			m := messages[j]
			if !isList(m, "content") {
				j++
				continue
			}
			c := m.Get("content")
			call := m.Get("tool_call_id")
			text, images, ok := movableToolImages(c)
			if !ok || len(images) == 0 || call.Type != gjson.String || !rawAt(body, c) {
				j++
				continue
			}
			note := "[The tool returned an image; it follows in the next message.]"
			if n := len(images); n > 1 {
				note = fmt.Sprintf("[The tool returned %d images; they follow in the next message.]", n)
			}
			if strings.TrimSpace(text) != "" {
				text += "\n\n"
			}
			s, err := marshalPlain(text + note)
			if err != nil {
				j++
				continue
			}
			of := "tool call " + call.Str
			if name := names[call.Str]; name != "" {
				of = name + " (" + of + ")"
			}
			from, err := marshalPlain(struct {
				Type string `json:"type"`
				Text string `json:"text"`
			}{"text", "[From the result of " + of + ":]"})
			if err != nil {
				j++
				continue
			}
			toolEdits = append(toolEdits, edit{c.Index, len(c.Raw), s})
			moved = append(moved, from)
			moved = append(moved, images...)
			j++
		}
		if len(moved) == 0 {
			i = j
			continue
		}
		if j < len(messages) && stringAt(messages[j], "role") == "user" {
			c := messages[j].Get("content")
			parts, ok := appendUserContent(moved, c)
			if ok && rawAt(body, c) {
				if s, err := marshalPlain(parts); err == nil {
					edits = append(edits, toolEdits...)
					edits = append(edits, edit{c.Index, len(c.Raw), s})
					i = j
					continue
				}
			}
		}
		last := messages[j-1]
		if rawAt(body, last) {
			u, err := marshalPlain(map[string]any{"role": "user", "content": moved})
			if err == nil {
				at := last.Index + len(last.Raw)
				edits = append(edits, toolEdits...)
				edits = append(edits, edit{at, 0, append([]byte{','}, u...)})
			}
		}
		i = j
	}
	if len(edits) == 0 {
		return body
	}
	out := make([]byte, 0, len(body)+128)
	last := 0
	for _, e := range edits {
		if e.at < last || e.at > len(body) || e.at+e.n > len(body) {
			return body
		}
		out = append(out, body[last:e.at]...)
		out = append(out, e.s...)
		last = e.at + e.n
	}
	return append(out, body[last:]...)
}

// movableToolImages reads a tool content list made only of exact text and
// image_url parts. It gives the text as a tool message gives it, and the
// raw image parts to follow. A marked or unknown part keeps the list.
func movableToolImages(c gjson.Result) (string, []json.RawMessage, bool) {
	if !c.IsArray() {
		return "", nil, false
	}
	var texts []string
	var images []json.RawMessage
	ok := true
	c.ForEach(func(_, p gjson.Result) bool {
		if !p.IsObject() {
			ok = false
			return false
		}
		kind := p.Get("type")
		var text, image gjson.Result
		fields := 0
		p.ForEach(func(k, v gjson.Result) bool {
			fields++
			switch k.Str {
			case "type":
				return true
			case "text":
				text = v
				return true
			case "image_url":
				image = v
				return true
			default:
				ok = false
				return false
			}
		})
		if !ok || kind.Type != gjson.String || fields != 2 {
			ok = false
			return false
		}
		switch kind.Str {
		case "text":
			if text.Type != gjson.String {
				ok = false
				return false
			}
			texts = append(texts, text.Str)
		case "image_url":
			if !image.Exists() {
				ok = false
				return false
			}
			images = append(images, append(json.RawMessage(nil), p.Raw...))
		default:
			ok = false
			return false
		}
		return true
	})
	return strings.Join(texts, "\n"), images, ok
}

// appendUserContent puts moved tool image parts before a user message's
// own string or list content, as buildChat does. A content of another
// shape cannot be merged.
func appendUserContent(moved []json.RawMessage, c gjson.Result) ([]json.RawMessage, bool) {
	parts := append([]json.RawMessage(nil), moved...)
	switch {
	case !c.Exists() || c.Type == gjson.Null:
		return parts, true
	case c.Type == gjson.String:
		s, err := marshalPlain(struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}{"text", c.Str})
		if err != nil {
			return nil, false
		}
		return append(parts, s), true
	case c.IsArray():
		ok := true
		c.ForEach(func(_, p gjson.Result) bool {
			if len(p.Raw) == 0 {
				ok = false
				return false
			}
			parts = append(parts, append(json.RawMessage(nil), p.Raw...))
			return true
		})
		return parts, ok
	default:
		return nil, false
	}
}

func stringAt(v gjson.Result, key string) string {
	r := v.Get(key)
	if r.Type != gjson.String {
		return ""
	}
	return r.Str
}

// isList says whether member key of object m is a list, without reading
// the member: m.Get(key) unescapes a string whole, so every tool output of
// a relayed Chat request was copied twice (by toolImagesFollowToolMessages
// and textPartsAsString) only to be passed by as a string, ~35 MB of a 10 MB
// agent turn (precis1onz on X, in a 512 MiB container). A path through
// a string ends there unread, and "#" is a list's length.
func isList(m gjson.Result, key string) bool {
	return m.Get(key + ".#").Exists()
}

func rawAt(body []byte, r gjson.Result) bool {
	return r.Index >= 0 && r.Index+len(r.Raw) <= len(body) &&
		string(body[r.Index:r.Index+len(r.Raw)]) == r.Raw
}

// plainTextParts is the text of a content list whose every part is
// {"type":"text","text":"…"} and nothing more, its parts joined by a
// newline; ok is false for an empty list or any other part.
func plainTextParts(c gjson.Result) (string, bool) {
	var texts []string
	ok := true
	c.ForEach(func(_, p gjson.Result) bool {
		if !p.IsObject() {
			ok = false
			return false
		}
		isText, hasText := false, false
		p.ForEach(func(k, v gjson.Result) bool {
			switch k.Str {
			case "type":
				isText = v.Type == gjson.String && v.Str == "text"
			case "text":
				hasText = v.Type == gjson.String
				if hasText {
					texts = append(texts, v.Str)
				}
			default:
				isText = false
				return false
			}
			return isText || k.Str == "text"
		})
		ok = isText && hasText
		return ok
	})
	if !ok || len(texts) == 0 {
		return "", false
	}
	return strings.Join(texts, "\n"), true
}
