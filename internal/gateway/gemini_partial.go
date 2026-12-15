package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
)

// With streamFunctionCallArguments, one call can span many parts. Only
// the first has to name it. A part can end a string, the call, or both.
// Keep the path to the last value, not the (possibly long) value itself.
type geminiPartialCall struct {
	id, name string
	path     []geminiArgLevel
	open     string // jsonPath of a string still arriving
}

type geminiArgLevel struct {
	key   string
	array bool
	index int
	seen  map[string]bool
}

type geminiPathSeg struct {
	key   string
	array bool
	index int
}

// streamsGeminiArgs is a request to model asking Google for its function
// call arguments in pieces: its client opted in (#9072), and the model is
// Gemini 3 or later but not 3.1 Flash-Lite, which Google says hasn't it.
// Where it goes is the caller's to judge: Vertex AI takes the field, and
// Google's Gemini API and Code Assist don't.
func streamsGeminiArgs(r *Request, model string) bool {
	return r.streamFunctionCallArguments && geminiGeneration(model) >= 3 &&
		!strings.Contains(strings.ToLower(model), "gemini-3.1-flash-lite")
}

var errGeminiArgument = errors.New("invalid streamed Gemini function argument")

func emptyGeminiArgs(raw json.RawMessage) bool {
	b := bytes.TrimSpace(raw)
	if len(b) == 0 || string(b) == "null" {
		return true
	}
	return len(b) >= 2 && b[0] == '{' && b[len(b)-1] == '}' && len(bytes.TrimSpace(b[1:len(b)-1])) == 0
}

func (d *codeAssistDecoder) functionCall(p gPart, emit func(Event)) error {
	f := p.FunctionCall
	// A relay can send null or an empty list alongside ordinary args.
	var pieces []gjson.Result
	if len(f.PartialArgs) != 0 && string(f.PartialArgs) != "null" {
		args := gjson.ParseBytes(f.PartialArgs)
		if !args.IsArray() {
			return errGeminiArgument
		}
		pieces = args.Array()
	}
	emptyArgs := emptyGeminiArgs(f.Args)
	if d.partial == nil {
		partial := f.WillContinue || len(pieces) != 0
		if partial && f.Name == "" {
			return errGeminiArgument
		}
		id := f.ID
		if id == "" {
			id = "call_" + newID()
		}
		d.tools = true
		// Its signature rides in the id, and comes back off it
		// (signedID, unsignCalls), as on chat (#687, #1445).
		emit(Event{Kind: KToolStart, ID: signedID(id, p.Signature), Name: toolOfCall(f.Name)})
		if !partial {
			if emptyArgs {
				emit(Event{Kind: KToolArgs, Text: "{}"})
			} else {
				emit(Event{Kind: KToolArgs, Text: string(f.Args)})
			}
			return nil
		}
		d.partial = &geminiPartialCall{id: f.ID, name: f.Name}
	}
	c := d.partial
	if (f.Name != "" && f.Name != c.name) || (f.ID != "" && f.ID != c.id) || !emptyArgs {
		return errGeminiArgument
	}
	var b []byte
	for _, arg := range pieces {
		var err error
		b, err = c.appendArg(b, arg)
		if err != nil {
			return err
		}
	}
	if !f.WillContinue {
		if c.open != "" {
			return errEndedShort
		}
		if len(c.path) == 0 {
			b = append(b, '{', '}')
		} else {
			b = c.closeTo(b, 0)
		}
		d.partial = nil
	}
	if len(b) > 0 {
		emit(Event{Kind: KToolArgs, Text: string(b)})
	}
	return nil
}

func (c *geminiPartialCall) appendArg(b []byte, arg gjson.Result) ([]byte, error) {
	path := arg.Get("jsonPath").Str
	more := arg.Get("willContinue")
	if more.Exists() && more.Type != gjson.True && more.Type != gjson.False {
		return nil, errGeminiArgument
	}
	if c.open != "" {
		if c.open != path {
			return nil, errGeminiArgument
		}
	} else {
		var err error
		// A substring from gjson can keep the whole chunk alive.
		b, err = c.next(b, strings.Clone(path))
		if err != nil {
			return nil, err
		}
	}
	s, n, v, null := arg.Get("stringValue"), arg.Get("numberValue"), arg.Get("boolValue"), arg.Get("nullValue")
	var values int
	for _, part := range []gjson.Result{s, n, v, null} {
		if part.Exists() {
			values++
		}
	}
	// Google can end a string with just its path and no value.
	if values == 0 && c.open != "" && !more.Bool() {
		c.open = ""
		return append(b, '"'), nil
	}
	if values != 1 || (more.Bool() || c.open != "") && s.Type != gjson.String {
		return nil, errGeminiArgument
	}
	switch {
	case s.Type == gjson.String:
		// Keep the original JSON escaping and only the outer quotes.
		raw := s.Raw
		if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' {
			return nil, errGeminiArgument
		}
		if c.open != "" {
			raw = raw[1:]
		}
		c.open = ""
		if more.Bool() {
			c.open = strings.Clone(path)
			raw = raw[:len(raw)-1]
		}
		return append(b, raw...), nil
	case n.Type == gjson.Number:
		return append(b, n.Raw...), nil
	case v.Type == gjson.True || v.Type == gjson.False:
		return append(b, v.Raw...), nil
	case null.Exists():
		return append(b, "null"...), nil
	}
	return nil, errGeminiArgument
}

// parseGeminiJSONPath parses a Google PartialArg jsonPath into dot/bracket
// object keys and canonical non-negative array indices (e.g. $.items[0].label,
// $['a.b'][0]). The root of a function call's arguments is always an object,
// so the first segment must be an object key.
func parseGeminiJSONPath(path string) ([]geminiPathSeg, bool) {
	if !strings.HasPrefix(path, "$") || len(path) < 2 {
		return nil, false
	}
	var segs []geminiPathSeg
	for i := 1; i < len(path); {
		switch path[i] {
		case '.':
			i++
			start := i
			for i < len(path) && path[i] != '.' && path[i] != '[' {
				if path[i] == ']' {
					return nil, false
				}
				i++
			}
			if i == start {
				return nil, false
			}
			segs = append(segs, geminiPathSeg{key: path[start:i]})
		case '[':
			i++
			if i >= len(path) {
				return nil, false
			}
			if path[i] == '"' || path[i] == '\'' {
				q := path[i]
				i++
				var sb strings.Builder
				closed := false
				for i < len(path) {
					ch := path[i]
					i++
					if ch == '\\' {
						if i >= len(path) {
							return nil, false
						}
						esc := path[i]
						i++
						switch esc {
						case '\\', '\'', '"':
							sb.WriteByte(esc)
						case 'n':
							sb.WriteByte('\n')
						case 'r':
							sb.WriteByte('\r')
						case 't':
							sb.WriteByte('\t')
						default:
							sb.WriteByte(esc)
						}
						continue
					}
					if ch == q {
						closed = true
						break
					}
					sb.WriteByte(ch)
				}
				if !closed || i >= len(path) || path[i] != ']' {
					return nil, false
				}
				i++
				segs = append(segs, geminiPathSeg{key: sb.String()})
			} else {
				start := i
				for i < len(path) && path[i] != ']' {
					if path[i] < '0' || path[i] > '9' {
						return nil, false
					}
					i++
				}
				if i == start || i >= len(path) || path[i] != ']' {
					return nil, false
				}
				raw := path[start:i]
				if len(raw) > 1 && raw[0] == '0' {
					return nil, false
				}
				idx, err := strconv.Atoi(raw)
				if err != nil || idx < 0 {
					return nil, false
				}
				i++
				segs = append(segs, geminiPathSeg{array: true, index: idx})
			}
		default:
			return nil, false
		}
	}
	if len(segs) == 0 || segs[0].array {
		return nil, false
	}
	return segs, true
}

// next moves between consecutive leaves of the argument object, e.g.
// $.items[0].name to $.items[1].name closes one object and opens the
// next in the same array. A gap in an array would change the indices.
func (c *geminiPartialCall) next(b []byte, path string) ([]byte, error) {
	segs, ok := parseGeminiJSONPath(path)
	if !ok {
		return nil, errGeminiArgument
	}
	i := 0
	for i < len(c.path) && i < len(segs) {
		p, s := c.path[i], segs[i]
		if p.array != s.array || (p.array && p.index != s.index) || (!p.array && p.key != s.key) {
			break
		}
		i++
	}
	if i == len(segs) || i > 0 && i == len(c.path) {
		// The same leaf twice, or a scalar where a container has to be.
		return nil, errGeminiArgument
	}
	b = c.closeTo(b, i+1)
	for _, seg := range segs[i:] {
		if i < len(c.path) {
			parent := &c.path[i]
			if seg.array != parent.array {
				return nil, errGeminiArgument
			}
			if seg.array {
				if seg.index != parent.index+1 {
					return nil, errGeminiArgument
				}
				parent.index = seg.index
			} else {
				// Reopening a finished key would silently replace its value.
				if parent.seen == nil {
					parent.seen = make(map[string]bool)
				}
				parent.seen[parent.key] = true
				if parent.seen[seg.key] {
					return nil, errGeminiArgument
				}
				parent.key = seg.key
			}
			b = append(b, ',')
		} else {
			if seg.array {
				if seg.index != 0 {
					return nil, errGeminiArgument
				}
				c.path = append(c.path, geminiArgLevel{array: true, index: 0})
				b = append(b, '[')
			} else {
				c.path = append(c.path, geminiArgLevel{key: seg.key})
				b = append(b, '{')
			}
		}
		if !seg.array {
			b = append(appendJSONString(b, seg.key), ':')
		}
		i++
	}
	return b, nil
}

func (c *geminiPartialCall) closeTo(b []byte, depth int) []byte {
	for len(c.path) > depth {
		last := len(c.path) - 1
		if c.path[last].array {
			b = append(b, ']')
		} else {
			b = append(b, '}')
		}
		c.path[last] = geminiArgLevel{}
		c.path = c.path[:last]
	}
	return b
}
