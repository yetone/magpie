package sessions

import (
	"bytes"
	"encoding/json"
	"strings"

	"github.com/yetone/magpie/internal/jsonread"
)

// ccSaidLine is what claudeContentOf reads of a user's or an assistant's
// line.
type ccSaidLine struct {
	Type                                         string
	IsMeta                                       bool
	Entrypoint, TurnOrigin, PromptSource, Origin string
	ID, Model                                    string
	Said                                         []ccSaid
}

// ccSaid is a block of a message, or its words when it is no more than
// words: "text", "thinking", "tool_use", "tool_result" or "image".
type ccSaid struct {
	Kind, Name, Text string
}

var ccTypeIs = []byte(`"type":`)

// ccSaidLineOf is a user's or an assistant's line, read; !ok for another, or
// one that isn't valid. Half the bytes of Claude Code's files are lines of
// other kinds (what it sent, what it attached), and each was searched twice
// from end to end for these two's names before it was let go: that took
// longer than passing over it as JSON, which says its type for certain.
func ccSaidLineOf(b []byte) (ccSaidLine, bool) {
	l, ok := ccSaidLineOnce(b)
	if !ok {
		if !bytes.Contains(b, ccUserLine) && !bytes.Contains(b, ccAssistant) {
			return l, false
		}
		l, ok = ccSaidLineDecoded(b)
	}
	return l, ok && l.said()
}

// said says whether l is a user's or an assistant's line.
func (l *ccSaidLine) said() bool { return l.Type == "user" || l.Type == "assistant" }

// ccSaidLineDecoded is ccSaidLineOf by encoding/json.
func ccSaidLineDecoded(b []byte) (ccSaidLine, bool) {
	var l struct {
		Type         string          `json:"type"`
		IsMeta       bool            `json:"isMeta"`
		Entrypoint   string          `json:"entrypoint"`
		TurnOrigin   string          `json:"turnOrigin"`
		PromptSource string          `json:"promptSource"`
		Origin       json.RawMessage `json:"origin"`
		Message      struct {
			ID      string          `json:"id"`
			Model   string          `json:"model"`
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(b, &l) != nil {
		return ccSaidLine{}, false
	}
	return ccSaidLine{
		Type: l.Type, IsMeta: l.IsMeta,
		Entrypoint: l.Entrypoint, TurnOrigin: l.TurnOrigin, PromptSource: l.PromptSource,
		Origin: ccOriginKind(l.Origin),
		ID:     l.Message.ID, Model: l.Message.Model,
		Said: ccSaidDecoded(l.Message.Content),
	}, true
}

// ccSaidDecoded is a message's content, which is words, or blocks.
func ccSaidDecoded(raw json.RawMessage) []ccSaid {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return []ccSaid{{Kind: "text", Text: text}}
	}
	var blocks []struct {
		Type     string          `json:"type"`
		Text     string          `json:"text"`
		Thinking string          `json:"thinking"`
		Name     string          `json:"name"`
		Input    json.RawMessage `json:"input"`
		Content  json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return nil
	}
	var said []ccSaid
	for _, b := range blocks {
		switch b.Type {
		case "text":
			said = append(said, ccSaid{Kind: b.Type, Text: b.Text})
		case "thinking":
			said = append(said, ccSaid{Kind: b.Type, Text: b.Thinking})
		case "tool_use":
			said = append(said, ccSaid{Kind: b.Type, Name: b.Name, Text: pretty(b.Input)})
		case "tool_result":
			said = append(said, ccSaid{Kind: b.Type, Text: resultText(b.Content)})
		case "image":
			said = append(said, ccSaid{Kind: b.Type})
		}
	}
	return said
}

// ccSaidLineOnce is ccSaidLineDecoded in one pass over the line. It says !ok
// where encoding/json may read the line another way: a member given twice or
// in other letters (Type is type to it), a value of another kind, and what
// isn't valid JSON. The message of a line of another kind is passed over
// once its type is known. Claude Code writes a tool's answer twice, the second time
// for its own use (toolUseResult), and a picture in base64: both are passed
// over and copied nowhere.
func ccSaidLineOnce(b []byte) (l ccSaidLine, ok bool) {
	r := &jsonread.Reader{B: b}
	var seen, inside uint
	r.Space()
	ok = r.Object(func(name []byte) bool {
		switch string(name) {
		case "type":
			// with a space by its colon, it isn't found as ccUserLine is
			return ccOnce(&seen, 0) && bytes.HasSuffix(b[:r.I], ccTypeIs) && ccString(r, &l.Type)
		case "isMeta":
			return ccOnce(&seen, 1) && ccBool(r, &l.IsMeta)
		case "entrypoint":
			return ccOnce(&seen, 2) && ccString(r, &l.Entrypoint)
		case "turnOrigin":
			return ccOnce(&seen, 3) && ccString(r, &l.TurnOrigin)
		case "promptSource":
			return ccOnce(&seen, 4) && ccString(r, &l.PromptSource)
		case "origin":
			at := r.I
			if !ccOnce(&seen, 5) || !r.Skip() {
				return false
			}
			l.Origin = ccOriginKind(b[at:r.I])
			return true
		case "message":
			if !ccOnce(&seen, 6) {
				return false
			}
			if l.Type != "" && !l.said() {
				return r.Skip()
			}
			if r.Peek() == 'n' {
				return r.Word("null")
			}
			return r.Object(func(name []byte) bool {
				switch string(name) {
				case "id":
					return ccOnce(&inside, 0) && ccString(r, &l.ID)
				case "model":
					return ccOnce(&inside, 1) && ccString(r, &l.Model)
				case "content":
					return ccOnce(&inside, 2) && ccSaidOnce(r, &l.Said)
				}
				return ccOtherName(name, "id", "model", "content") && r.Skip()
			})
		}
		return ccOtherName(name, "type", "isMeta", "entrypoint", "turnOrigin", "promptSource", "origin", "message") && r.Skip()
	})
	r.Space()
	if !ok || r.I != len(b) {
		return ccSaidLine{}, false
	}
	return l, true
}

// ccSaidOnce is ccSaidDecoded from where r is.
func ccSaidOnce(r *jsonread.Reader, said *[]ccSaid) bool {
	if r.Peek() != '[' {
		var text string
		if !ccString(r, &text) {
			return false
		}
		*said = []ccSaid{{Kind: "text", Text: text}}
		return true
	}
	return r.Array(func() bool {
		if r.Peek() == 'n' {
			return r.Word("null")
		}
		// a block's type is as often its first member as not, so each member
		// is read as it comes: where a value starts is all that is kept of
		// one that is copied only for the type it goes with
		var kind, name, text, thinking string
		var input []byte
		content := -1
		var seen uint
		ok := r.Object(func(member []byte) bool {
			switch string(member) {
			case "type":
				return ccOnce(&seen, 0) && ccString(r, &kind)
			case "text":
				return ccOnce(&seen, 1) && ccString(r, &text)
			case "thinking":
				return ccOnce(&seen, 2) && ccString(r, &thinking)
			case "name":
				return ccOnce(&seen, 3) && ccString(r, &name)
			case "input":
				at := r.I
				if !ccOnce(&seen, 4) || !r.Skip() {
					return false
				}
				input = r.B[at:r.I]
				return true
			case "content":
				content = r.I
				return ccOnce(&seen, 5) && r.Skip()
			}
			return ccOtherName(member, "type", "text", "thinking", "name", "input", "content") && r.Skip()
		})
		if !ok {
			return false
		}
		switch kind {
		case "text":
			*said = append(*said, ccSaid{Kind: "text", Text: text})
		case "thinking":
			*said = append(*said, ccSaid{Kind: "thinking", Text: thinking})
		case "tool_use":
			*said = append(*said, ccSaid{Kind: "tool_use", Name: name, Text: pretty(input)})
		case "tool_result":
			answer := ""
			if content >= 0 {
				answer = ccResultText(r.B, content)
			}
			*said = append(*said, ccSaid{Kind: "tool_result", Text: answer})
		case "image":
			*said = append(*said, ccSaid{Kind: "image"})
		}
		return true
	})
}

// ccResultText is resultText of the value at a place in a text that is known
// to be valid JSON up to its end.
func ccResultText(b []byte, at int) string {
	r := &jsonread.Reader{B: b, I: at}
	var text string
	if r.Peek() != '[' {
		if ccString(r, &text) {
			return text
		}
	} else {
		var room [4]string
		out := room[:0]
		if r.Array(func() bool {
			var kind, text string
			var seen uint
			ok := r.Object(func(name []byte) bool {
				switch string(name) {
				case "type":
					return ccOnce(&seen, 0) && ccString(r, &kind)
				case "text":
					return ccOnce(&seen, 1) && ccString(r, &text)
				}
				return ccOtherName(name, "type", "text") && r.Skip()
			})
			switch kind {
			case "text":
				out = append(out, text)
			case "image":
				out = append(out, "[image]")
			}
			return ok
		}) {
			return strings.Join(out, "\n")
		}
	}
	r.I = at
	if !r.Skip() {
		return ""
	}
	return resultText(b[at:r.I])
}

// ccString reads a string, or a null, which leaves s as it is.
func ccString(r *jsonread.Reader, s *string) (ok bool) {
	if r.Peek() == 'n' {
		return r.Word("null")
	}
	*s, ok = r.String()
	return ok
}

// ccBool reads true or false, or a null, which leaves v as it is.
func ccBool(r *jsonread.Reader, v *bool) bool {
	switch r.Peek() {
	case 't':
		*v = true
		return r.Word("true")
	case 'f':
		*v = false
		return r.Word("false")
	}
	return r.Word("null")
}

// ccOnce says a member is given for the first time, and that it was.
func ccOnce(seen *uint, member uint) bool {
	twice := *seen&(1<<member) != 0
	*seen |= 1 << member
	return !twice
}

// ccOtherName says a member's name isn't one of those looked for to
// encoding/json either, which reads a name in any case: Claude Code's own
// names have capitals (toolUseResult), so a name is held against each.
func ccOtherName(name []byte, looked ...string) bool {
	for _, c := range name {
		if c == '\\' || c >= 0x80 {
			return false
		}
	}
	for _, l := range looked {
		if len(l) == len(name) && strings.EqualFold(l, string(name)) {
			return false
		}
	}
	return true
}
