package gateway

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strings"
)

// Cursor's agent, on a model set up with the user's own OpenAI API key and
// base URL, sends a Responses request to /chat/completions and reads the
// reply as Chat's: `input` (a "messages": [] or null beside it), flat
// function tools, `reasoning`, `text`, `include`, `store` (Anotiaww on X;
// LiteLLM serves Cursor the same way, keyed on the messages' content, not
// on whether the key is there). readChat read none of it: a Messages or
// Responses upstream was asked with no conversation at all, and a Chat one
// was handed Responses' fields it doesn't take.
//
// chatFromResponses writes such a body as the Chat request it means, for
// every route after it to read as any Chat client's: instructions as the
// system message, each input item as its message (a call as an assistant's
// tool call, its output as a tool message, a reasoning item's text as the
// next assistant message's reasoning_content), tools and tool_choice in
// Chat's shape (a custom tool kept as it came, chat_custom_tool.go), and
// reasoning.effort, text.verbosity, text.format and max_output_tokens as
// Chat names them. Sealed reasoning (encrypted_content) is left out: only
// the API that sealed it reads it, and a Chat client is given none back.

// responsesShaped reports whether a Chat body is a Responses request: an
// input, and no messages with anything in them.
func responsesShaped(body []byte) bool {
	if !bodyHas(body, `"input"`) {
		return false
	}
	in, found, ok := topMember(body, "input")
	if !found || !ok || len(in) == 0 || string(in) == "null" {
		return false
	}
	msgs, found, ok := topMember(body, "messages")
	if !ok {
		return false
	}
	if !found || string(msgs) == "null" {
		return true
	}
	empty := true
	if len(msgs) > 0 && msgs[0] == '[' {
		eachElement(msgs, func([]byte) bool {
			empty = false
			return false
		})
	} else {
		empty = false
	}
	return empty
}

// responsesOnChat are the fields of a Responses request that have no
// counterpart in Chat, or one chatFromResponses writes in their place.
var responsesOnChat = map[string]bool{
	"input": true, "messages": true, "instructions": true, "include": true,
	"store": true, "truncation": true, "prompt_cache_retention": true,
	"reasoning": true, "text": true, "tools": true, "tool_choice": true,
	"max_output_tokens": true, "background": true, "max_tool_calls": true,
	"previous_response_id": true, "conversation": true, "context_management": true,
}

// chatFromResponses is a Responses-shaped Chat body (responsesShaped)
// written as a Chat request; an error says what it holds that a Chat
// request can't, for a 400.
func chatFromResponses(body []byte) ([]byte, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(body, &top); err != nil {
		return nil, err
	}
	for _, k := range []string{"previous_response_id", "conversation"} {
		if v := top[k]; len(v) > 0 && string(v) != "null" && string(v) != `""` {
			return nil, fmt.Errorf("%s names a stored conversation, which magpie keeps none of on /v1/chat/completions; send the whole conversation in input with store false", k)
		}
	}
	out := map[string]json.RawMessage{}
	for k, v := range top {
		if !responsesOnChat[k] {
			out[k] = v
		}
	}
	msgs, err := rcMessages(top["instructions"], top["input"])
	if err != nil {
		return nil, err
	}
	out["messages"] = rcJSON(msgs)
	if tools := rcTools(top["tools"]); len(tools) > 0 {
		out["tools"] = rcJSON(tools)
		if c := rcChoice(top["tool_choice"]); c != nil {
			out["tool_choice"] = c
		}
	}
	var reasoning struct {
		Effort string `json:"effort"`
	}
	if json.Unmarshal(top["reasoning"], &reasoning) == nil && reasoning.Effort != "" && out["reasoning_effort"] == nil {
		out["reasoning_effort"] = rcJSON(reasoning.Effort)
	}
	var text struct {
		Verbosity string          `json:"verbosity"`
		Format    json.RawMessage `json:"format"`
	}
	if json.Unmarshal(top["text"], &text) == nil {
		if text.Verbosity != "" && out["verbosity"] == nil {
			out["verbosity"] = rcJSON(text.Verbosity)
		}
		if f := rcFormat(text.Format); f != nil && out["response_format"] == nil {
			out["response_format"] = f
		}
	}
	if v := top["max_output_tokens"]; len(v) > 0 && string(v) != "null" && out["max_completion_tokens"] == nil && out["max_tokens"] == nil {
		out["max_completion_tokens"] = v
	}
	return json.Marshal(out)
}

func rcJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// rsItem is an input item of a Responses request, as much of it as a Chat
// message holds.
type rsItem struct {
	Type      string          `json:"type"`
	Role      string          `json:"role"`
	Content   json.RawMessage `json:"content"`
	CallID    string          `json:"call_id"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments string          `json:"arguments"`
	Input     *string         `json:"input"`
	Output    json.RawMessage `json:"output"`
	Summary   []struct {
		Text string `json:"text"`
	} `json:"summary"`
}

// rcMessages is a Responses request's instructions and input as
// Chat messages.
func rcMessages(instructions, input json.RawMessage) ([]map[string]any, error) {
	var msgs []map[string]any
	var sys string
	if json.Unmarshal(instructions, &sys) == nil && strings.TrimSpace(sys) != "" {
		msgs = append(msgs, map[string]any{"role": "system", "content": sys})
	}
	var one string
	if json.Unmarshal(input, &one) == nil {
		return append(msgs, map[string]any{"role": "user", "content": one}), nil
	}
	var items []rsItem
	if err := json.Unmarshal(input, &items); err != nil {
		return nil, fmt.Errorf("input is neither text nor a list of items: %v", err)
	}
	// think is the reasoning read since the last assistant message, for
	// the next one; calls are the open assistant message's tool calls
	var think strings.Builder
	var open map[string]any
	assistant := func() map[string]any {
		if open == nil {
			open = map[string]any{"role": "assistant", "content": nil}
			msgs = append(msgs, open)
		}
		if think.Len() > 0 {
			open["reasoning_content"] = think.String()
			think.Reset()
		}
		return open
	}
	call := func(id, name, args string) {
		m := assistant()
		calls, _ := m["tool_calls"].([]map[string]any)
		m["tool_calls"] = append(calls, map[string]any{"id": id, "type": "function",
			"function": map[string]any{"name": name, "arguments": args}})
	}
	for i, it := range items {
		typ := it.Type
		if typ == "" && it.Role != "" {
			typ = "message"
		}
		switch typ {
		case "message":
			if it.Role == "assistant" {
				open = nil
				m := assistant()
				if t := rcText(it.Content); t != "" {
					m["content"] = t
				}
				continue
			}
			open = nil
			content, err := rcParts(it.Content)
			if err != nil {
				return nil, fmt.Errorf("input[%d]: %v", i, err)
			}
			role := it.Role
			if role == "" {
				role = "user"
			}
			msgs = append(msgs, map[string]any{"role": role, "content": content})
		case "function_call":
			call(cmp.Or(it.CallID, it.ID), it.Name, it.Arguments)
		case "custom_tool_call":
			// its input as the one argument the tool is offered as
			// taking (customSchema), whatever the input looks like
			in := ""
			if it.Input != nil {
				in = *it.Input
			}
			call(cmp.Or(it.CallID, it.ID), it.Name, string(rcJSON(map[string]string{"input": in})))
		case "function_call_output", "custom_tool_call_output":
			open = nil
			out, err := rcToolOutput(it.Output)
			if err != nil {
				return nil, fmt.Errorf("input[%d]: %v", i, err)
			}
			msgs = append(msgs, map[string]any{"role": "tool", "tool_call_id": it.CallID, "content": out})
		case "reasoning":
			// its text, for the assistant message after it; a sealed
			// one's encrypted_content only the API that sealed it reads
			t := rcText(it.Content)
			if t == "" {
				var s []string
				for _, p := range it.Summary {
					if p.Text != "" {
						s = append(s, p.Text)
					}
				}
				t = strings.Join(s, "\n\n")
			}
			if t != "" {
				if think.Len() > 0 {
					think.WriteString("\n\n")
				}
				think.WriteString(t)
			}
		default:
			return nil, fmt.Errorf("input[%d] is a %q item, which /v1/chat/completions can't carry; send this request on /v1/responses", i, typ)
		}
	}
	return msgs, nil
}

// rcText is a content's text: a string, or its text parts joined.
func rcText(content json.RawMessage) string {
	var s string
	if json.Unmarshal(content, &s) == nil {
		return s
	}
	var parts []struct {
		Type    string `json:"type"`
		Text    string `json:"text"`
		Refusal string `json:"refusal"`
	}
	json.Unmarshal(content, &parts)
	var b strings.Builder
	for _, p := range parts {
		b.WriteString(p.Text)
		b.WriteString(p.Refusal)
	}
	return b.String()
}

// rcParts is a user, system or developer message's content in
// Chat's parts: text as text, an image as image_url, a file as file.
func rcParts(content json.RawMessage) (any, error) {
	var s string
	if json.Unmarshal(content, &s) == nil {
		return s, nil
	}
	var parts []struct {
		Type     string          `json:"type"`
		Text     string          `json:"text"`
		ImageURL json.RawMessage `json:"image_url"`
		FileID   string          `json:"file_id"`
		Detail   string          `json:"detail"`
		FileData string          `json:"file_data"`
		Filename string          `json:"filename"`
		FileURL  string          `json:"file_url"`
	}
	if err := json.Unmarshal(content, &parts); err != nil {
		return nil, fmt.Errorf("content is neither text nor a list of parts: %v", err)
	}
	var out []map[string]any
	for _, p := range parts {
		switch p.Type {
		case "input_text", "output_text", "text":
			out = append(out, map[string]any{"type": "text", "text": p.Text})
		case "input_image":
			u, detail := imageURL(p.ImageURL)
			if u == "" {
				return nil, fmt.Errorf("an image by file_id can't be sent on /v1/chat/completions; send it as a URL or data URL")
			}
			img := map[string]any{"url": u}
			if detail = cmp.Or(p.Detail, detail); detail != "" {
				img["detail"] = detail
			}
			out = append(out, map[string]any{"type": "image_url", "image_url": img})
		case "input_file":
			if p.FileData == "" {
				return nil, fmt.Errorf("a file by file_id or file_url can't be sent on /v1/chat/completions; send its file_data")
			}
			out = append(out, map[string]any{"type": "file", "file": map[string]any{"file_data": p.FileData, "filename": p.Filename}})
		default:
			return nil, fmt.Errorf("a %q part can't be sent on /v1/chat/completions", p.Type)
		}
	}
	return out, nil
}

// rcToolOutput is a call's output as a tool message's content: its
// text, or its parts (text and images) as Chat's.
func rcToolOutput(output json.RawMessage) (any, error) {
	var s string
	if json.Unmarshal(output, &s) == nil {
		return s, nil
	}
	if len(output) == 0 || string(output) == "null" {
		return "", nil
	}
	return rcParts(output)
}

// rcTools is a Responses request's tools in Chat's shape: a
// function nested under function, a custom tool as it came (readChat reads
// it flat), and a tool of any other kind (Responses' own, run by OpenAI)
// left out, as no Chat API runs it.
func rcTools(raw json.RawMessage) []json.RawMessage {
	var tools []json.RawMessage
	if json.Unmarshal(raw, &tools) != nil {
		return nil
	}
	var out []json.RawMessage
	for _, t := range tools {
		var f struct {
			Type        string          `json:"type"`
			Name        string          `json:"name"`
			Description string          `json:"description"`
			Parameters  json.RawMessage `json:"parameters"`
			Strict      *bool           `json:"strict"`
			Function    json.RawMessage `json:"function"`
		}
		if json.Unmarshal(t, &f) != nil {
			continue
		}
		switch {
		case f.Type == "custom":
			out = append(out, t)
		case f.Type == "function" && len(f.Function) > 0:
			out = append(out, t)
		case f.Type == "function" && f.Name != "":
			fn := map[string]any{"name": f.Name}
			if f.Description != "" {
				fn["description"] = f.Description
			}
			if len(f.Parameters) > 0 && string(f.Parameters) != "null" {
				fn["parameters"] = f.Parameters
			}
			if f.Strict != nil {
				fn["strict"] = *f.Strict
			}
			out = append(out, rcJSON(map[string]any{"type": "function", "function": fn}))
		}
	}
	return out
}

// rcChoice is a Responses tool_choice in Chat's shape: a word
// as it is, a named function nested, a custom tool as it came, and a list
// of allowed tools as Chat's, still held to them (#12146); anything else
// leaves the choice to the model.
func rcChoice(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var word string
	if json.Unmarshal(raw, &word) == nil {
		return raw
	}
	var c struct {
		Type     string          `json:"type"`
		Name     string          `json:"name"`
		Function json.RawMessage `json:"function"`
	}
	if json.Unmarshal(raw, &c) != nil {
		return nil
	}
	switch {
	case c.Type == "allowed_tools":
		return chatAllowedTools(raw)
	case c.Type == "function" && len(c.Function) > 0, c.Type == "custom":
		return raw
	case c.Type == "function" && c.Name != "":
		return rcJSON(map[string]any{"type": "function", "function": map[string]string{"name": c.Name}})
	}
	return nil
}

// rcFormat is text.format as Chat's response_format: a JSON
// schema nested under json_schema, json_object as it is, text as none.
func rcFormat(raw json.RawMessage) json.RawMessage {
	var f struct {
		Type        string          `json:"type"`
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Schema      json.RawMessage `json:"schema"`
		Strict      *bool           `json:"strict"`
	}
	if json.Unmarshal(raw, &f) != nil {
		return nil
	}
	switch f.Type {
	case "json_object":
		return rcJSON(map[string]string{"type": "json_object"})
	case "json_schema":
		s := map[string]any{"name": cmp.Or(f.Name, "response")}
		if f.Description != "" {
			s["description"] = f.Description
		}
		if len(f.Schema) > 0 {
			s["schema"] = f.Schema
		}
		if f.Strict != nil {
			s["strict"] = *f.Strict
		}
		return rcJSON(map[string]any{"type": "json_schema", "json_schema": s})
	}
	return nil
}
