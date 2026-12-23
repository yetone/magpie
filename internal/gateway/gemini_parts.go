package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"unicode/utf8"
)

// gemKind is what a geminiPart holds.
type gemKind uint8

const (
	gemText gemKind = iota
	gemMedia
	gemFile
	gemCall
	gemResponse
)

// geminiPart is one part of a turn sent to Gemini. It writes itself into
// the body (bodyItem), its keys in order as json.Marshal writes a map's.
type geminiPart struct {
	kind      gemKind
	ofTool    bool            // an image or a recording a tool returned; not written
	asGiven   bool            // args keep the order the client gave their keys in
	text      string          // what a text or a response says, media's base64, a file's URI
	name      string          // a function's name; of media or a file, its type
	id        string          // of a call or a response, left out when empty
	key       string          // what a response says its text under: output, result or error
	args      json.RawMessage // a call's
	signature string          // the thoughtSignature, left out when empty
}

// size is how long MarshalJSON's answer is, or a little more when args hold
// a key twice or an escape that is written shorter; false when args isn't
// valid JSON.
func (p *geminiPart) size() (int, bool) {
	n := 0
	switch p.kind {
	case gemText:
		n = len(`{"text":}`) + jsonStringSize(p.text)
	case gemMedia:
		n = len(`{"inlineData":{"data":,"mimeType":}}`) + jsonStringSize(p.text) + jsonStringSize(p.name)
	case gemFile:
		n = len(`{"fileData":{"fileUri":,"mimeType":}}`) + jsonStringSize(p.text) + jsonStringSize(p.name)
	case gemCall:
		m, ok := compactJSONSize(p.args)
		if !ok {
			return 0, false
		}
		n = len(`{"functionCall":{"args":,"name":}}`) + m + jsonStringSize(p.name)
		if p.id != "" {
			n += len(`,"id":`) + jsonStringSize(p.id)
		}
	case gemResponse:
		n = len(`{"functionResponse":{"name":,"response":{:}}}`) + jsonStringSize(p.name) + jsonStringSize(p.key) + jsonStringSize(p.text)
		if p.id != "" {
			n += len(`"id":,`) + jsonStringSize(p.id)
		}
	}
	if p.signature != "" {
		n += len(`,"thoughtSignature":`) + jsonStringSize(p.signature)
	}
	return n, true
}

func (p *geminiPart) append(dst []byte) []byte {
	switch p.kind {
	case gemText:
		dst = appendJSONString(append(dst, `{"text":`...), p.text)
	case gemMedia:
		dst = appendJSONString(append(dst, `{"inlineData":{"data":`...), p.text)
		dst = append(appendJSONString(append(dst, `,"mimeType":`...), p.name), '}')
	case gemFile:
		dst = appendJSONString(append(dst, `{"fileData":{"fileUri":`...), p.text)
		dst = append(appendJSONString(append(dst, `,"mimeType":`...), p.name), '}')
	case gemCall:
		dst = appendGeminiJSON(append(dst, `{"functionCall":{"args":`...), p.args, p.asGiven)
		if p.id != "" {
			dst = appendJSONString(append(dst, `,"id":`...), p.id)
		}
		dst = append(appendJSONString(append(dst, `,"name":`...), p.name), '}')
	case gemResponse:
		dst = append(dst, `{"functionResponse":{`...)
		if p.id != "" {
			dst = append(appendJSONString(append(dst, `"id":`...), p.id), ',')
		}
		dst = appendJSONString(append(dst, `"name":`...), p.name)
		dst = appendJSONString(append(dst, `,"response":{`...), p.key)
		dst = append(appendJSONString(append(dst, ':'), p.text), `}}`...)
	}
	if p.signature != "" {
		dst = appendJSONString(append(dst, `,"thoughtSignature":`...), p.signature)
	}
	return append(dst, '}')
}

// geminiTurn is one of the contents of a request to Gemini.
type geminiTurn struct {
	role     string
	parts    []geminiPart
	responds bool // a user's turn that holds a tool's response
}

func (t *geminiTurn) size() (int, bool) {
	n := len(`{"parts":[],"role":}`) + max(len(t.parts)-1, 0) + jsonStringSize(t.role)
	for i := range t.parts {
		m, ok := t.parts[i].size()
		if !ok {
			return 0, false
		}
		n += m
	}
	return n, true
}

func (t *geminiTurn) appendTo(dst []byte) ([]byte, error) {
	dst = append(dst, `{"parts":[`...)
	for i := range t.parts {
		if i > 0 {
			dst = append(dst, ',')
		}
		dst = t.parts[i].append(dst)
	}
	return append(appendJSONString(append(dst, `],"role":`...), t.role), '}'), nil
}

func (t *geminiTurn) spend() { *t = geminiTurn{} }

var errGeminiArgs = errors.New("a function call's arguments are not valid JSON")

// MarshalJSON is for a request of one turn, which marshalBody leaves to
// json.Marshal.
func (t geminiTurn) MarshalJSON() ([]byte, error) {
	n, ok := t.size()
	if !ok {
		return nil, errGeminiArgs
	}
	return t.appendTo(make([]byte, 0, n))
}

// hasResponse says whether a Gemini turn's parts hold a tool's response.
func hasResponse(parts []geminiPart) bool {
	return slices.ContainsFunc(parts, func(p geminiPart) bool { return p.kind == gemResponse })
}

// geminiTurns puts what the messages say in turns, their parts in arrays
// many turns share.
type geminiTurns struct {
	parts slab[geminiPart]
	turns []geminiTurn
}

func newGeminiTurns(ms []Message) *geminiTurns {
	// two more: the turns a history opens and ends with (buildCodeAssistSent)
	t := &geminiTurns{turns: make([]geminiTurn, 0, len(ms)+2)}
	for i := range ms {
		t.parts.left += len(ms[i].Parts)
	}
	return t
}

// add says parts as role: in the turn before when that is role's too, but
// for a user's, where a tool's responses and words are turns apart.
func (t *geminiTurns) add(role string, parts []geminiPart) {
	if len(parts) == 0 {
		return
	}
	responds := role == "user" && hasResponse(parts)
	if n := len(t.turns); n == 0 || t.turns[n-1].role != role || t.turns[n-1].responds != responds {
		t.end()
		t.turns = append(t.turns, geminiTurn{role: role, responds: responds})
	}
	for i := range parts {
		t.parts.add(parts[i])
	}
}

func (t *geminiTurns) end() {
	if run := t.parts.made(); run != nil {
		t.turns[len(t.turns)-1].parts = run
	}
}

// done are the turns, nil for none.
func (t *geminiTurns) done() []geminiTurn {
	if len(t.turns) == 0 {
		return nil
	}
	t.end()
	return t.turns
}

// callNames knows the name each call was made under.
type callNames struct {
	calls []callName
	byID  map[string]string // of the first known calls, once one was looked for far back
	known int
}

type callName struct{ id, name string }

func (c *callNames) add(id, name string) { c.calls = append(c.calls, callName{id, name}) }

// of is the name of the last call of id: nearly always one just made, so
// only the last few are looked through before a map is made of them all.
func (c *callNames) of(id string) string {
	for i := len(c.calls) - 1; i >= max(len(c.calls)-slabMost, 0); i-- {
		if c.calls[i].id == id {
			return c.calls[i].name
		}
	}
	if len(c.calls) <= slabMost {
		return ""
	}
	if c.byID == nil {
		c.byID = make(map[string]string, len(c.calls))
	}
	for ; c.known < len(c.calls); c.known++ {
		c.byID[c.calls[c.known].id] = c.calls[c.known].name
	}
	return c.byID[id]
}

// geminiTools are the functions a request to Gemini declares, as its tools
// list. It writes itself into the body.
type geminiTools struct {
	decls   []geminiDecl
	key     string // what a function's schema goes under
	asGiven bool   // the schemas keep the order the client gave their keys in
}

type geminiDecl struct {
	name, description string // no description is left out
	schema            json.RawMessage
}

func (t *geminiTools) size() (int, bool) {
	n := len(`[{"functionDeclarations":[]}]`) + max(len(t.decls)-1, 0)
	for i := range t.decls {
		d := &t.decls[i]
		m, ok := compactJSONSize(d.schema)
		if !ok {
			return 0, false
		}
		n += len(`{"name":,:}`) + jsonStringSize(d.name) + jsonStringSize(t.key) + m
		if d.description != "" {
			n += len(`"description":,`) + jsonStringSize(d.description)
		}
	}
	return n, true
}

func (t *geminiTools) appendTo(dst []byte) ([]byte, error) {
	dst = append(dst, `[{"functionDeclarations":[`...)
	for i := range t.decls {
		d := &t.decls[i]
		if i > 0 {
			dst = append(dst, ',')
		}
		dst = append(dst, '{')
		if d.description != "" {
			dst = append(appendJSONString(append(dst, `"description":`...), d.description), ',')
		}
		dst = appendJSONString(append(dst, `"name":`...), d.name)
		dst = append(appendJSONString(append(dst, ','), t.key), ':')
		dst = append(appendGeminiJSON(dst, d.schema, t.asGiven), '}')
	}
	return append(dst, `]}]`...), nil
}

func (t *geminiTools) spend() {}

var errGeminiSchema = errors.New("a tool's schema is not valid JSON")

func (t *geminiTools) MarshalJSON() ([]byte, error) {
	n, ok := t.size()
	if !ok {
		return nil, errGeminiSchema
	}
	return t.appendTo(make([]byte, 0, n))
}

// appendGeminiJSON appends raw, valid JSON a client gave: as the Gemini API
// and Vertex AI are sent it (appendSortedJSON), or, asGiven, as Code Assist
// is, compact with its keys where they were. A conversation's cached start
// is those bytes, so each keeps the order it always had.
func appendGeminiJSON(dst []byte, raw json.RawMessage, asGiven bool) []byte {
	if asGiven {
		return appendCompactJSON(dst, raw, true)
	}
	return appendSortedJSON(dst, raw)
}

// sortedJSON is raw as appendSortedJSON writes it, and raw itself when it
// isn't valid JSON, for json.Marshal to turn away.
func sortedJSON(raw json.RawMessage) json.RawMessage {
	n, ok := compactJSONSize(raw)
	if !ok {
		return raw
	}
	return appendSortedJSON(make([]byte, 0, n), raw)
}

// sortedDeepest is how deep appendSortedJSON goes by itself: it looks
// through an object once for each object around it.
const sortedDeepest = 64

// appendSortedJSON appends raw, valid JSON, as json.Marshal writes the maps
// that decoding it makes: compact, each object's keys in order and once,
// with the last value it gave, and its numbers as they are. The keys went
// so to Google before the request was built without decoding it, and a
// change of their order would make a conversation's cached start another.
func appendSortedJSON(dst []byte, raw json.RawMessage) []byte {
	i := skipJSONSpace(raw, 0)
	from := len(dst)
	if out, ok := appendSortedValue(dst, raw[i:skipJSONValue(raw, i)], 0); ok {
		return out
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) == nil {
		if b, err := json.Marshal(v); err == nil {
			return append(dst[:from], b...)
		}
	}
	return appendCompactJSON(dst[:from], raw, true)
}

// keyedValue is where a member of an object is in its JSON.
type keyedValue struct {
	name               []byte // the key as it is read
	key, colon, at, to int    // the key's start and end, the value's start and end
}

// appendSortedValue is appendSortedJSON of one value with no space around
// it; false when it goes deeper than sortedDeepest.
func appendSortedValue(dst, v []byte, depth int) ([]byte, bool) {
	if depth > sortedDeepest {
		return dst, false
	}
	switch v[0] {
	case '"':
		return appendSortedString(dst, v), true
	case '[':
		dst = append(dst, '[')
		for i := skipJSONSpace(v, 1); v[i] != ']'; {
			to := skipJSONValue(v, i)
			var ok bool
			if dst, ok = appendSortedValue(dst, v[i:to], depth+1); !ok {
				return dst, false
			}
			if i = skipJSONSpace(v, to); v[i] == ',' {
				dst = append(dst, ',')
				i = skipJSONSpace(v, i+1)
			}
		}
		return append(dst, ']'), true
	case '{':
	default:
		return append(dst, v...), true
	}
	var few [16]keyedValue
	ms, sorted := few[:0], true
	for i := skipJSONSpace(v, 1); v[i] != '}'; {
		m := keyedValue{key: i, colon: skipJSONString(v, i)}
		m.name, _ = keyName(v[i:m.colon])
		m.at = skipJSONSpace(v, skipJSONSpace(v, m.colon)+1)
		m.to = skipJSONValue(v, m.at)
		if n := len(ms); n > 0 && bytes.Compare(ms[n-1].name, m.name) > 0 {
			sorted = false
		}
		ms = append(ms, m)
		if i = skipJSONSpace(v, m.to); v[i] == ',' {
			i = skipJSONSpace(v, i+1)
		}
	}
	if !sorted {
		slices.SortStableFunc(ms, func(a, b keyedValue) int { return bytes.Compare(a.name, b.name) })
	}
	dst = append(dst, '{')
	first := true
	for i, m := range ms {
		if i+1 < len(ms) && bytes.Equal(m.name, ms[i+1].name) {
			continue
		}
		if !first {
			dst = append(dst, ',')
		}
		first = false
		dst = append(appendSortedString(dst, v[m.key:m.colon]), ':')
		var ok bool
		if dst, ok = appendSortedValue(dst, v[m.at:m.to], depth+1); !ok {
			return dst, false
		}
	}
	return append(dst, '}'), true
}

// appendSortedString appends q, a JSON string, as json.Marshal writes the
// string it holds.
func appendSortedString(dst, q []byte) []byte {
	if escapedAsMarshaled(q) {
		return appendHTMLEscaped(dst, q)
	}
	s, _ := unquoteJSON(q)
	return appendJSONString(dst, s)
}

// escapedAsMarshaled says that json.Marshal writes the string q holds as q,
// but for the characters appendHTMLEscaped escapes. A \u escape is nearly
// always another way to write one, and is not looked into further than
// those json.Marshal makes itself of <, > and &.
func escapedAsMarshaled(q []byte) bool {
	if bytes.IndexByte(q, '\\') < 0 {
		return utf8.Valid(q)
	}
	for i := 0; i < len(q); i++ {
		if q[i] != '\\' {
			continue
		}
		i++
		switch q[i] {
		case '/':
			return false
		case 'u':
			switch string(q[i+1 : i+5]) {
			case "003c", "003e", "0026":
			default:
				return false
			}
		}
	}
	return utf8.Valid(q)
}
