package gateway

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/yetone/magpie/internal/budget"
	"github.com/yetone/magpie/internal/lazyre"
	"github.com/yetone/magpie/internal/provider"
)

// A model may see an image the user gives it and still take a tool's
// output as text alone. xiaoyumuxi on Discord (Codex and pi, a provider
// they named "Deepseek 2"): a screenshot a tool returned, in a Responses
// function_call_output, was answered 400 invalid_request_error
// unsupported_input_content "Only text tool outputs are supported", and
// every later turn of the session failed the same way, the screenshot
// being in its history. The model is no text-only one (its list, or
// models.dev, says it sees), so nothing omitted the tool's image, and the
// words are not the ones imageRefused reads as a model turning an image
// away: the 400 ended the turn.
//
// Such a refusal (toolImageRefused) on a try whose body held a tool's
// image is remembered for the provider's model while the server runs
// (refuseToolImages), as a refused image is (refuseSight), and the same
// model is asked again at once with each tool's images moved out of its
// output into a user turn after it (toolImagesAsUserTurn), where the
// model sees them: the tool output says, in text, that they follow. Every
// later request to it goes that way from the start. The images are not
// omitted: the model asked for them, and it sees them in a user turn. One
// that turns them away there too is a model that takes no image, which
// imageRefused already reads, and it is given them omitted.
//
// A relayed Chat request has its tool messages' images moved the same way
// already, for every provider (toolImagesFollowToolMessages, #8457), and a
// translated one to a Chat API too (buildChat's seeLater); this is the
// same move for the other APIs a client speaks, in the client's own
// shape, so a translated request carries it to any API.

// toolImageRefusedWords are a vendor's words for a tool output that may
// hold text alone: "Only text tool outputs are supported" (the vendor's
// 400 above), and the same said of a tool result or tool message. Two
// more are the same refusal in other words, each with a user's report
// that the image went through in a user turn:
//   - "Requests ending with a model turn are not supported": a Gemini
//     model behind a Responses API (#5820, OpenCode Go's gemini-4-argon),
//     which takes a tool's image as part of the model's turn; #4069's
//     table has the same image in a user turn after it answered 200.
//   - "input/60/output: must be string": OpenCode Go's validator on a
//     function_call_output holding a lone image (#9361); a string output
//     is what the move leaves.
//
// Each is read only on a try whose body held a tool's image (hasToolImage).
var toolImageRefusedWords = lazyre.New(`(?i)only text tool (?:outputs?|results?|messages?|content) (?:is |are )?(?:supported|allowed|accepted)|tool (?:outputs?|results?|messages?)(?: content)? (?:must|can only|may only) (?:be|contain) (?:plain )?text\b|only text (?:content |parts? )?(?:is |are )?(?:supported|allowed|accepted) in tool (?:outputs?|results?|messages?)|requests ending with a model turn are not supported|\binput/\d+/output: must be string\b`)

// toolImageRefused is whether a failure was the vendor turning away an
// image in a tool's output, not every image (imageRefused).
func toolImageRefused(status int, body []byte) bool {
	switch status {
	case http.StatusBadRequest, http.StatusUnsupportedMediaType, http.StatusUnprocessableEntity:
	default:
		return false
	}
	return toolImageRefusedWords.Match(wordsOf(body))
}

// refuseToolImages records that pid's model turned away an image in a
// tool's output (Server.toolBlind).
func (s *Server) refuseToolImages(pid, model string) { s.toolBlind.Store(pid+"/"+model, true) }

// toolImagesRefused is whether pid's model turned away an image in a
// tool's output (refuseToolImages).
func (s *Server) toolImagesRefused(pid, model string) bool {
	_, ok := s.toolBlind.Load(pid + "/" + model)
	return ok
}

// hasToolImage is whether the body has an image a tool gave back.
func hasToolImage(proto provider.Protocol, body []byte) bool {
	found := errors.New("found")
	_, err := walkImagesIn(proto, body, false, func(im imageAt) (json.RawMessage, error) {
		if im.Tool {
			return nil, found
		}
		return nil, nil
	})
	return err == found
}

// toolImagesAsUserTurn is body with every image a tool gave back moved out
// of the tool's output into user content after it, each tool's headed
// "[From the result of <tool> (tool call <id>):]", and the output saying
// in text that it follows. Responses and Gemini get a user turn of their
// own after each run of tool outputs; Anthropic's go at the end of the
// user message holding the tool_result blocks, as tool results come
// first there; Chat's are toolImagesFollowToolMessages'. A body with no
// tool image, or one it can't read, comes back as it was.
func toolImagesAsUserTurn(proto provider.Protocol, body []byte) []byte {
	if !hasToolImage(proto, body) {
		return body
	}
	switch proto {
	case provider.Responses:
		return responsesToolImagesOut(body)
	case provider.Anthropic:
		return anthropicToolImagesOut(body)
	case provider.Gemini:
		return geminiToolImagesOut(body)
	case provider.Chat:
		return toolImagesFollowToolMessages(body)
	}
	return body
}

// toolImagesNote is what a tool output says in place of its n images.
func toolImagesNote(n int) string {
	if n > 1 {
		return fmt.Sprintf("[The tool returned %d images; they follow in the next message.]", n)
	}
	return "[The tool returned an image; it follows in the next message.]"
}

// toolImagesHead heads a tool's images where they are moved to. The name
// is said once in the request, on the call, and here at every result with
// an image, so one longer than a name is cut (budget.Name).
func toolImagesHead(name, id string) string {
	name = budget.Name(name)
	of := "tool call " + id
	switch {
	case id == "" && name == "":
		of = "a tool call"
	case id == "":
		of = name
	case name != "":
		of = name + " (" + of + ")"
	}
	return "[From the result of " + of + ":]"
}

// withTurns is the request with its turns under key replaced.
func withTurns(request map[string]json.RawMessage, key string, turns []json.RawMessage, body []byte) []byte {
	raw, err := marshalPlain(turns)
	if err != nil {
		return body
	}
	request[key] = raw
	out, err := marshalPlain(request)
	if err != nil {
		return body
	}
	return out
}

func responsesToolImagesOut(body []byte) []byte {
	var request map[string]json.RawMessage
	if decodeJSONView(body, &request) != nil {
		return body
	}
	var items []json.RawMessage
	if decodeJSONView(request["input"], &items) != nil {
		return body
	}
	names := map[string]string{}
	out := make([]json.RawMessage, 0, len(items)+1)
	var moved []json.RawMessage
	changed := false
	flush := func() {
		if len(moved) == 0 {
			return
		}
		if u, err := marshalPlain(map[string]any{"type": "message", "role": "user", "content": moved}); err == nil {
			out = append(out, u)
		}
		moved = nil
	}
	for _, raw := range items {
		var item map[string]json.RawMessage
		if decodeJSONView(raw, &item) != nil {
			flush()
			out = append(out, raw)
			continue
		}
		var kind, call string
		decodeJSON(item["type"], &kind)
		decodeJSON(item["call_id"], &call)
		if kind == "function_call" || kind == "custom_tool_call" {
			var name string
			decodeJSON(item["name"], &name)
			names[call] = name
		}
		if kind != "function_call_output" && kind != "custom_tool_call_output" {
			flush()
			out = append(out, raw)
			continue
		}
		output, images, ok := responsesOutputImagesOut(item["output"])
		if !ok {
			out = append(out, raw)
			continue
		}
		item["output"] = output
		b, err := marshalPlain(item)
		head, herr := marshalPlain(map[string]string{"type": "input_text", "text": toolImagesHead(names[call], call)})
		if err != nil || herr != nil {
			out = append(out, raw)
			continue
		}
		out = append(out, b)
		moved = append(moved, head)
		moved = append(moved, images...)
		changed = true
	}
	flush()
	if !changed {
		return body
	}
	return withTurns(request, "input", out, body)
}

// responsesOutputImagesOut is a tool output list with its input_image
// parts taken out, and those parts; the output is a string when the rest
// is plain input_text. ok is false for an output with no image.
func responsesOutputImagesOut(raw json.RawMessage) (json.RawMessage, []json.RawMessage, bool) {
	var parts []json.RawMessage
	if decodeJSONView(raw, &parts) != nil {
		return raw, nil, false
	}
	var kept, images []json.RawMessage
	var texts []string
	plain := true
	for _, p := range parts {
		var part map[string]json.RawMessage
		if decodeJSONView(p, &part) != nil {
			kept, plain = append(kept, p), false
			continue
		}
		var kind, text string
		decodeJSON(part["type"], &kind)
		switch {
		case kind == "input_image":
			images = append(images, append(json.RawMessage(nil), p...))
			continue
		case kind == "input_text" && len(part) == 2 && decodeJSON(part["text"], &text) == nil:
			texts = append(texts, text)
		default:
			plain = false
		}
		kept = append(kept, p)
	}
	if len(images) == 0 {
		return raw, nil, false
	}
	note := toolImagesNote(len(images))
	if plain {
		text := strings.Join(texts, "\n")
		if strings.TrimSpace(text) != "" {
			text += "\n\n"
		}
		s, err := marshalPlain(text + note)
		if err != nil {
			return raw, nil, false
		}
		return s, images, true
	}
	n, err := marshalPlain(map[string]string{"type": "input_text", "text": note})
	if err != nil {
		return raw, nil, false
	}
	s, err := marshalPlain(append(kept, n))
	if err != nil {
		return raw, nil, false
	}
	return s, images, true
}

func anthropicToolImagesOut(body []byte) []byte {
	var request map[string]json.RawMessage
	if decodeJSONView(body, &request) != nil {
		return body
	}
	var turns []json.RawMessage
	if decodeJSONView(request["messages"], &turns) != nil {
		return body
	}
	names := map[string]string{}
	changed := false
	for i, raw := range turns {
		var turn map[string]json.RawMessage
		if decodeJSONView(raw, &turn) != nil {
			continue
		}
		var blocks []json.RawMessage
		if decodeJSONView(turn["content"], &blocks) != nil {
			continue
		}
		var moved []json.RawMessage
		for j, rawBlock := range blocks {
			var block map[string]json.RawMessage
			if decodeJSONView(rawBlock, &block) != nil {
				continue
			}
			var kind string
			decodeJSON(block["type"], &kind)
			if kind == "tool_use" {
				var id, name string
				decodeJSON(block["id"], &id)
				decodeJSON(block["name"], &name)
				names[id] = name
				continue
			}
			if kind != "tool_result" {
				continue
			}
			var inner []json.RawMessage
			if decodeJSONView(block["content"], &inner) != nil {
				continue
			}
			var kept, images []json.RawMessage
			for _, b := range inner {
				var ib map[string]json.RawMessage
				var ik string
				if decodeJSONView(b, &ib) == nil {
					decodeJSON(ib["type"], &ik)
				}
				if ik == "image" {
					images = append(images, append(json.RawMessage(nil), b...))
					continue
				}
				kept = append(kept, b)
			}
			if len(images) == 0 {
				continue
			}
			var id string
			decodeJSON(block["tool_use_id"], &id)
			note, err := marshalPlain(map[string]string{"type": "text", "text": toolImagesNote(len(images))})
			head, herr := marshalPlain(map[string]string{"type": "text", "text": toolImagesHead(names[id], id)})
			content, cerr := marshalPlain(append(kept, note))
			if err != nil || herr != nil || cerr != nil {
				continue
			}
			block["content"] = content
			b, err := marshalPlain(block)
			if err != nil {
				continue
			}
			blocks[j] = b
			moved = append(moved, head)
			moved = append(moved, images...)
		}
		if len(moved) == 0 {
			continue
		}
		content, err := marshalPlain(append(blocks, moved...))
		if err != nil {
			continue
		}
		turn["content"] = content
		b, err := marshalPlain(turn)
		if err != nil {
			continue
		}
		turns[i] = b
		changed = true
	}
	if !changed {
		return body
	}
	return withTurns(request, "messages", turns, body)
}

func geminiToolImagesOut(body []byte) []byte {
	var request map[string]json.RawMessage
	if decodeJSONView(body, &request) != nil {
		return body
	}
	var turns []json.RawMessage
	if decodeJSONView(request["contents"], &turns) != nil {
		return body
	}
	out := make([]json.RawMessage, 0, len(turns)+1)
	changed := false
	for _, raw := range turns {
		var turn map[string]json.RawMessage
		var parts []json.RawMessage
		if decodeJSONView(raw, &turn) != nil || decodeJSONView(turn["parts"], &parts) != nil {
			out = append(out, raw)
			continue
		}
		var moved []json.RawMessage
		for j, rawPart := range parts {
			var part map[string]json.RawMessage
			var fr map[string]json.RawMessage
			if decodeJSONView(rawPart, &part) != nil || len(part["functionResponse"]) == 0 || decodeJSONView(part["functionResponse"], &fr) != nil {
				continue
			}
			var inner []json.RawMessage
			if decodeJSONView(fr["parts"], &inner) != nil {
				continue
			}
			var kept, images []json.RawMessage
			for _, b := range inner {
				var ib map[string]json.RawMessage
				if decodeJSONView(b, &ib) == nil {
					if _, isImage := imageSrc(provider.Gemini, "", ib, false); isImage {
						images = append(images, append(json.RawMessage(nil), b...))
						continue
					}
				}
				kept = append(kept, b)
			}
			if len(images) == 0 {
				continue
			}
			var name, id string
			decodeJSON(fr["name"], &name)
			decodeJSON(fr["id"], &id)
			if len(kept) == 0 {
				delete(fr, "parts")
			} else if k, err := marshalPlain(kept); err == nil {
				fr["parts"] = k
			} else {
				continue
			}
			f, err := marshalPlain(fr)
			head, herr := marshalPlain(map[string]string{"text": toolImagesHead(name, id)})
			if err != nil || herr != nil {
				continue
			}
			part["functionResponse"] = f
			p, err := marshalPlain(part)
			if err != nil {
				continue
			}
			parts[j] = p
			moved = append(moved, head)
			moved = append(moved, images...)
		}
		if len(moved) == 0 {
			out = append(out, raw)
			continue
		}
		ps, err := marshalPlain(parts)
		if err != nil {
			out = append(out, raw)
			continue
		}
		turn["parts"] = ps
		t, err := marshalPlain(turn)
		u, uerr := marshalPlain(map[string]any{"role": "user", "parts": moved})
		if err != nil || uerr != nil {
			out = append(out, raw)
			continue
		}
		out = append(out, t, u)
		changed = true
	}
	if !changed {
		return body
	}
	return withTurns(request, "contents", out, body)
}
