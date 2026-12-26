package provider

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/yetone/magpie/internal/jsonread"
)

// What signing a request reads off its body: the model, the last message's
// role, the cache key. A long conversation's body is a megabyte, and
// encoding/json goes through one three times, a byte at a time, to fill a
// struct of one field: once to check it whole, then to find and to pass over
// each member. Every request through a plugin spent 3.4 ms of its 23 there.
// Here it is read once, eight bytes at a time (jsonread). The answer is
// encoding/json's: what jsonread isn't sure of, a body that isn't JSON
// above all, is left to it.

// members reads body, a JSON object with nothing after it, handing member
// each of its top-level names with r at the value for it to read.
func members(body []byte, member func(r *jsonread.Reader, name []byte) bool) bool {
	r := jsonread.Reader{B: body}
	r.Space()
	if !r.Object(func(name []byte) bool { return member(&r, name) }) {
		return false
	}
	r.Space()
	return r.I == len(body)
}

// named is whether encoding/json reads the member written name into a field
// tagged tag: by its name, or by one that differs in case alone.
func named(name []byte, tag string) bool {
	if string(name) == tag {
		return true
	}
	if bytes.IndexByte(name, '\\') >= 0 {
		return strings.EqualFold(jsonread.Text(name), tag)
	}
	return bytes.EqualFold(name, []byte(tag))
}

// text reads the value r is at into s when it is a string, and passes over
// any other, which leaves a string field as it was.
func text(r *jsonread.Reader, s *string) bool {
	if r.Peek() != '"' {
		return r.Skip()
	}
	t, ok := r.String()
	if ok {
		*s = t
	}
	return ok
}

// bodyModel is the model a request asks for.
func bodyModel(body []byte) string {
	var model string
	if members(body, func(r *jsonread.Reader, name []byte) bool {
		if named(name, "model") {
			return text(r, &model)
		}
		return r.Skip()
	}) {
		return model
	}
	var v struct {
		Model string `json:"model"`
	}
	json.Unmarshal(body, &v)
	return v.Model
}

// cacheKey is a Responses request's prompt_cache_key, and the installation
// id Codex puts in its client_metadata.
func cacheKey(body []byte) (key, install string) {
	if members(body, func(r *jsonread.Reader, name []byte) bool {
		switch {
		case named(name, "prompt_cache_key"):
			return text(r, &key)
		case named(name, "client_metadata") && r.Peek() == '{':
			return r.Object(func(name []byte) bool {
				if named(name, "x-codex-installation-id") {
					return text(r, &install)
				}
				return r.Skip()
			})
		}
		return r.Skip()
	}) {
		return key, install
	}
	var v struct {
		Key  string `json:"prompt_cache_key"`
		Meta struct {
			Install string `json:"x-codex-installation-id"`
		} `json:"client_metadata"`
	}
	json.Unmarshal(body, &v)
	return v.Key, v.Meta.Install
}

// lastItem is the last of a request's messages, or of its input's items.
type lastItem struct {
	Role    string          `json:"role"`
	Type    string          `json:"type"`
	Content json.RawMessage `json:"content"`
}

// lastOf reads the array r is at for the last of its items, and how many it
// has. It isn't sure of an item that isn't an object, nor of a role or a
// type that isn't a string.
func lastOf(r *jsonread.Reader) (last lastItem, n int, ok bool) {
	ok = r.Array(func() bool {
		n++
		last = lastItem{}
		return r.Object(func(name []byte) bool {
			switch {
			case named(name, "role"):
				return r.Peek() == '"' && text(r, &last.Role)
			case named(name, "type"):
				return r.Peek() == '"' && text(r, &last.Type)
			case named(name, "content"):
				from := r.I
				if !r.Skip() {
					return false
				}
				last.Content = r.B[from:r.I]
				return true
			}
			return r.Skip()
		})
	})
	return last, n, ok
}

// lastRole is the role of the last message in a chat, Anthropic,
// Responses or Interactions request. Tool results are "tool" in
// Anthropic's, where they ride in a user message, and have none in
// Responses or Interactions.
func lastRole(body []byte) string {
	var message, item lastItem
	var messages, items int
	var talked, asked, said bool // messages, input and an input of the user's own text were read
	if !members(body, func(r *jsonread.Reader, name []byte) (ok bool) {
		switch {
		case named(name, "messages"):
			if talked {
				return false
			}
			talked = true
			message, messages, ok = lastOf(r)
			return ok
		case named(name, "input"):
			if asked {
				return false
			}
			asked = true
			if said = r.Peek() == '"'; said {
				return r.Skip()
			}
			item, items, ok = lastOf(r)
			return ok
		}
		return r.Skip()
	}) {
		return lastRoleDecoded(body)
	}
	switch {
	case messages > 0:
		return messageRole(message)
	case said:
		return "user"
	case items > 0:
		return itemRole(item)
	}
	return ""
}

// lastRoleDecoded is lastRole of a body lastRole isn't sure of.
func lastRoleDecoded(body []byte) string {
	var v struct {
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
		Input json.RawMessage `json:"input"`
	}
	if json.Unmarshal(body, &v) != nil {
		return ""
	}
	if len(v.Messages) > 0 {
		last := v.Messages[len(v.Messages)-1]
		return messageRole(lastItem{Role: last.Role, Content: last.Content})
	}
	var text string
	if json.Unmarshal(v.Input, &text) == nil {
		return "user"
	}
	var items []struct {
		Role string `json:"role"`
		Type string `json:"type"`
	}
	if json.Unmarshal(v.Input, &items) != nil || len(items) == 0 {
		return ""
	}
	last := items[len(items)-1]
	return itemRole(lastItem{Role: last.Role, Type: last.Type})
}

// messageRole is the role of a chat's or Anthropic's last message: "tool"
// for a user message that holds nothing but tool results.
func messageRole(last lastItem) string {
	var blocks []struct {
		Type string `json:"type"`
	}
	if last.Role != "user" || json.Unmarshal(last.Content, &blocks) != nil || len(blocks) == 0 {
		return last.Role
	}
	for _, b := range blocks {
		if b.Type != "tool_result" {
			return last.Role
		}
	}
	return "tool"
}

// itemRole is the role of the last item of an input.
func itemRole(last lastItem) string {
	// an Interactions request's steps: the user's input, or the results
	// of the model's calls, which have no role
	if last.Role == "" && last.Type == "user_input" {
		return "user"
	}
	return last.Role
}
