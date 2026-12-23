package sessions

import (
	"encoding/json"
	"strings"

	"github.com/yetone/magpie/internal/jsonread"
)

// cxItemLine is what codexContentOf reads of a response_item line.
type cxItemLine struct {
	Type, Role, Name string
	Arguments, Input string
	Output           string // what a tool answered (codexOutput)
	Content          string // the texts, a line each
	Summary          string // the texts, a paragraph each
	Command          string // the words, a space between
}

// cxItemOf reads a response_item line; !ok is a line that holds none.
//
// The line is read once (cxItemOnce). encoding/json checked it whole, stepped
// through it again for its members, copied a tool's output out of it, and
// checked and stepped through that once more: a sixth of the CPU of building
// the search index, whose lines are mostly tool output (#2278). What
// cxItemOnce isn't sure of is left to encoding/json (cxItemDecoded).
func cxItemOf(b []byte) (l cxItemLine, ok bool) {
	if l, ok = cxItemOnce(b); ok {
		return l, true
	}
	return cxItemDecoded(b)
}

// cxItemDecoded is cxItemOf by encoding/json.
func cxItemDecoded(b []byte) (cxItemLine, bool) {
	type text struct {
		Text string `json:"text"`
	}
	var l struct {
		Payload struct {
			Type      string          `json:"type"`
			Role      string          `json:"role"`
			Name      string          `json:"name"`
			Arguments string          `json:"arguments"`
			Input     string          `json:"input"`
			Output    json.RawMessage `json:"output"`
			Content   []text          `json:"content"`
			Summary   []text          `json:"summary"`
			Action    struct {
				Command []string `json:"command"`
			} `json:"action"`
		} `json:"payload"`
	}
	if json.Unmarshal(b, &l) != nil {
		return cxItemLine{}, false
	}
	texts := func(xs []text, sep string) string {
		var s []string
		for _, x := range xs {
			s = append(s, x.Text)
		}
		return strings.Join(s, sep)
	}
	p := &l.Payload
	return cxItemLine{
		Type: p.Type, Role: p.Role, Name: p.Name,
		Arguments: p.Arguments, Input: p.Input,
		Output:  codexOutput(p.Output),
		Content: texts(p.Content, "\n"),
		Summary: texts(p.Summary, "\n\n"),
		Command: strings.Join(p.Action.Command, " "),
	}, true
}

// cxItemOnce is cxItemDecoded in one pass over the line. It says !ok where
// encoding/json may read the line another way: a member given twice or in
// other letters (Type is type to it), a value of another kind, and what
// isn't valid JSON.
func cxItemOnce(b []byte) (l cxItemLine, ok bool) {
	r := &jsonread.Reader{B: b}
	str := func(s *string) bool {
		if r.Peek() == 'n' {
			return r.Word("null")
		}
		var ok bool
		*s, ok = r.String()
		return ok
	}
	texts := func(s *string, sep string) bool {
		if r.Peek() == 'n' {
			return r.Word("null")
		}
		var all []string
		ok := r.Array(func() bool {
			var one string
			seen := false
			ok := r.Object(func(name []byte) bool {
				if string(name) != "text" {
					return cxOtherName(name) && r.Skip()
				}
				twice := seen
				seen = true
				return !twice && str(&one)
			})
			all = append(all, one)
			return ok
		})
		*s = strings.Join(all, sep)
		return ok
	}
	command := func() bool {
		var all []string
		seen := false
		ok := r.Object(func(name []byte) bool {
			if string(name) != "command" {
				return cxOtherName(name) && r.Skip()
			}
			twice := seen
			seen = true
			return !twice && r.Array(func() bool {
				s, ok := r.String()
				all = append(all, s)
				return ok
			})
		})
		l.Command = strings.Join(all, " ")
		return ok
	}
	output := func() bool {
		if c := r.Peek(); c == '"' || c == 'n' {
			return str(&l.Output)
		}
		at := r.I
		if r.Peek() == '[' {
			if s, ok := cxItemsOnce(r); ok {
				l.Output = s
				return true
			}
			r.I = at
		}
		if !r.Skip() {
			return false
		}
		l.Output = codexOutput(b[at:r.I])
		return true
	}
	var seen [9]bool
	once := func(i int, read func() bool) bool {
		twice := seen[i]
		seen[i] = true
		return !twice && read()
	}
	member := func(name []byte) bool {
		switch string(name) {
		case "type":
			return once(0, func() bool { return str(&l.Type) })
		case "role":
			return once(1, func() bool { return str(&l.Role) })
		case "name":
			return once(2, func() bool { return str(&l.Name) })
		case "arguments":
			return once(3, func() bool { return str(&l.Arguments) })
		case "input":
			return once(4, func() bool { return str(&l.Input) })
		case "output":
			return once(5, output)
		case "content":
			return once(6, func() bool { return texts(&l.Content, "\n") })
		case "summary":
			return once(7, func() bool { return texts(&l.Summary, "\n\n") })
		case "action":
			return once(8, command)
		}
		return cxOtherName(name) && r.Skip()
	}
	r.Space()
	ok = r.Object(func(name []byte) bool {
		if string(name) != "payload" {
			return cxOtherName(name) && r.Skip()
		}
		// seen stays: a member in two payloads is one said twice
		return r.Object(member)
	})
	r.Space()
	if !ok || r.I != len(b) {
		return cxItemLine{}, false
	}
	return l, true
}

// cxItem1 is one of the items a tool answered with: words, or a picture
// as a data: URL, which may be megabytes.
type cxItem1 struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// cxItemsText is what a tool answered in items, as text; !ok when raw
// isn't such a list. A picture is [image], as in every other agent's
// (resultText): the line's own JSON was given whole, so a picture's
// base64 was shown, carried to another agent, and made hundreds of
// thousands of words of the search index.
func cxItemsText(raw []byte) (string, bool) {
	r := &jsonread.Reader{B: raw}
	if s, ok := cxItemsOnce(r); ok {
		if r.Space(); r.I == len(raw) {
			return s, true
		}
	}
	var items []cxItem1
	if json.Unmarshal(raw, &items) != nil {
		return "", false
	}
	return cxItemsJoined(items)
}

// cxItemsOnce is cxItemsText in one pass from where r is, which copies
// nothing of a picture; !ok where encoding/json may read it another way
// too.
func cxItemsOnce(r *jsonread.Reader) (string, bool) {
	var room [4]cxItem1
	items := room[:0]
	ok := r.Array(func() bool {
		var it cxItem1
		ok := r.Object(func(name []byte) (ok bool) {
			// the last of a member said twice, as encoding/json; a null,
			// which leaves the one before, is no string to String
			switch string(name) {
			case "type":
				it.Type, ok = r.String()
				return ok
			case "text":
				it.Text, ok = r.String()
				return ok
			}
			return cxOtherName(name) && r.Skip()
		})
		items = append(items, it)
		return ok
	})
	if !ok {
		return "", false
	}
	return cxItemsJoined(items)
}

// cxItemsJoined is the items' text, each on a line of its own; !ok when
// one doesn't say what it is.
func cxItemsJoined(items []cxItem1) (string, bool) {
	if len(items) == 1 && items[0].Type == "input_text" {
		return items[0].Text, true
	}
	size := 0
	for _, it := range items {
		size += max(len(it.Text), len("[image]")) + 1
	}
	var b strings.Builder
	b.Grow(size)
	for _, it := range items {
		text := it.Text
		switch it.Type {
		case "":
			return "", false
		case "input_text", "output_text", "text":
		case "input_image", "image":
			text = "[image]"
		default:
			if text == "" {
				text = "[" + it.Type + "]"
			}
		}
		if text == "" {
			continue
		}
		if s := b.String(); s != "" && s[len(s)-1] != '\n' {
			b.WriteByte('\n')
		}
		b.WriteString(text)
	}
	return b.String(), true
}

// cxOtherName says a member's name, which isn't one looked for, is another's to
// encoding/json too: one with an escape or a letter that isn't plain
// lowercase may be a name looked for written another way.
func cxOtherName(name []byte) bool {
	for _, c := range name {
		if c == '\\' || 'A' <= c && c <= 'Z' || c >= 0x80 {
			return false
		}
	}
	return true
}
