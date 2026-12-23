package gateway

import "encoding/json"

// respItem is a message, a call or a call's result of the input
// buildResponses makes, written as the map of its fields would be. A map
// for each item and one for each text in it was a tenth of what a long
// conversation's request allocated, of a kind the collector has to look
// into, for a few fields whose names are known.
type respItem struct {
	kind   respKind
	name   string // a message's role, a call's tool
	callID string
	text   string     // a call's arguments, a result's text
	parts  []respPart // a message's, or a result's of text and images
}

type respKind uint8

const (
	respMessage respKind = iota
	respCall
	respOutput
)

// respPart is one part of an item's content: a text of a type, or what
// media holds (an image, a file, a sound).
type respPart struct {
	typ, text string
	media     map[string]any
}

// typ is the item's type in the API.
func (it *respItem) typ() string {
	switch it.kind {
	case respCall:
		return "function_call"
	case respOutput:
		return "function_call_output"
	}
	return "message"
}

// role is a message's role, "" for another item.
func (it *respItem) role() string {
	if it.kind == respMessage {
		return it.name
	}
	return ""
}

// size is how long appendTo's text is (jsonSize).
func (it *respItem) size() (int, bool) {
	switch it.kind {
	case respCall:
		return len(`{"arguments":,"call_id":,"name":,"type":"function_call"}`) +
			jsonStringSize(it.text) + jsonStringSize(it.callID) + jsonStringSize(it.name), true
	case respOutput:
		n, ok := jsonStringSize(it.text), true
		if it.parts != nil {
			n, ok = respPartsSize(it.parts)
		}
		return len(`{"call_id":,"output":,"type":"function_call_output"}`) + jsonStringSize(it.callID) + n, ok
	}
	n, ok := respPartsSize(it.parts)
	return len(`{"content":,"role":,"type":"message"}`) + n + jsonStringSize(it.name), ok
}

// appendTo appends the item as json.Marshal writes a map of its fields:
// the keys in order.
func (it *respItem) appendTo(dst []byte) (_ []byte, err error) {
	switch it.kind {
	case respCall:
		dst = appendJSONString(append(dst, `{"arguments":`...), it.text)
		dst = appendJSONString(append(dst, `,"call_id":`...), it.callID)
		dst = appendJSONString(append(dst, `,"name":`...), it.name)
		return append(dst, `,"type":"function_call"}`...), nil
	case respOutput:
		dst = appendJSONString(append(dst, `{"call_id":`...), it.callID)
		dst = append(dst, `,"output":`...)
		if it.parts == nil {
			dst = appendJSONString(dst, it.text)
		} else if dst, err = appendRespParts(dst, it.parts); err != nil {
			return dst, err
		}
		return append(dst, `,"type":"function_call_output"}`...), nil
	}
	if dst, err = appendRespParts(append(dst, `{"content":`...), it.parts); err != nil {
		return dst, err
	}
	dst = appendJSONString(append(dst, `,"role":`...), it.name)
	return append(dst, `,"type":"message"}`...), nil
}

// MarshalJSON is for a body json.Marshal writes whole (marshalBody).
func (it *respItem) MarshalJSON() ([]byte, error) { return it.appendTo(nil) }

func respPartsSize(parts []respPart) (int, bool) {
	n := 2 + max(len(parts)-1, 0)
	for i := range parts {
		if p := &parts[i]; p.media == nil {
			n += len(`{"text":,"type":}`) + jsonStringSize(p.text) + jsonStringSize(p.typ)
			continue
		}
		m, ok := jsonSize(parts[i].media)
		if !ok {
			return 0, false
		}
		n += m
	}
	return n, true
}

func appendRespParts(dst []byte, parts []respPart) (_ []byte, err error) {
	dst = append(dst, '[')
	for i := range parts {
		if i > 0 {
			dst = append(dst, ',')
		}
		p := &parts[i]
		if p.media != nil {
			if dst, err = appendJSONValue(dst, p.media); err != nil {
				return dst, err
			}
			continue
		}
		dst = appendJSONString(append(dst, `{"text":`...), p.text)
		dst = appendJSONString(append(dst, `,"type":`...), p.typ)
		dst = append(dst, '}')
	}
	return append(dst, ']'), nil
}

// respSlab makes a conversation's items and their parts, 64 to an array:
// an array of its own for each was an allocation a turn.
type respSlab struct {
	items []respItem
	parts []respPart
	open  int // where the parts of the item being made start
	// how many are still to be made, for the next array's size
	itemsLeft, partsLeft int
}

// newRespSlab is one for the messages ms, and the input for their items: a
// call or a result is one, and so is what a message says beside them, but
// for one that says something between two calls.
func newRespSlab(ms []Message) (*respSlab, []any) {
	s := &respSlab{}
	for i := range ms {
		said := 0
		for j := range ms[i].Parts {
			switch p := &ms[i].Parts[j]; p.Kind {
			case ToolCall:
				s.itemsLeft++
			case ToolResult:
				s.itemsLeft++
				if len(p.Images) > 0 {
					s.partsLeft += 1 + len(p.Images)
				}
			default:
				said = 1
				s.partsLeft++
			}
		}
		s.itemsLeft += said
	}
	return s, make([]any, 0, s.itemsLeft)
}

// respSlabMost is the most items, or parts, of one array (~5 KB).
const respSlabMost = 64

func (s *respSlab) item(it respItem) *respItem {
	if len(s.items) == cap(s.items) {
		s.items = make([]respItem, 0, min(respSlabMost, max(s.itemsLeft, 1)))
	}
	s.items = append(s.items, it)
	s.itemsLeft--
	return &s.items[len(s.items)-1]
}

// part adds p to the item being made.
func (s *respSlab) part(p respPart) {
	if len(s.parts) == cap(s.parts) {
		made := s.parts[s.open:]
		s.parts = append(make([]respPart, 0, len(made)+min(respSlabMost, max(s.partsLeft, 1))), made...)
		s.open = 0
	}
	s.parts = append(s.parts, p)
	s.partsLeft--
}

// made is the parts added since it was last called, nil for none: an item's
// own, capped at their end.
func (s *respSlab) made() []respPart {
	if s.open == len(s.parts) {
		return nil
	}
	ps := s.parts[s.open:len(s.parts):len(s.parts)]
	s.open = len(s.parts)
	return ps
}

// spend lets go of what the item holds, once it is written (marshalBody):
// its array lives as long as another item of it does.
func (it *respItem) spend() {
	clear(it.parts)
	*it = respItem{}
}

// joinedText is the strings of it one after another, as one JSON string
// where a body is written (jsonSize): a picture's data URL, which was a copy
// of the picture beside the one in the request and the one in the body.
type joinedText [4]string

// dataText is dataURL(p), not joined.
func dataText(p Part) *joinedText {
	if p.URL != "" && p.Data == "" {
		return &joinedText{p.URL}
	}
	return &joinedText{"data:", p.MediaType, ";base64,", p.Data}
}

func (t *joinedText) size() int {
	n := 2
	for _, s := range t {
		n += jsonStringSize(s) - 2
	}
	return n
}

func (t *joinedText) appendTo(dst []byte) []byte {
	dst = append(dst, '"')
	for _, s := range t {
		dst = appendJSONText(dst, s)
	}
	return append(dst, '"')
}

func (t *joinedText) MarshalJSON() ([]byte, error) { return t.appendTo(nil), nil }

var _, _ json.Marshaler = (*respItem)(nil), (*joinedText)(nil)
