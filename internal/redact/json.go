package redact

import (
	"bytes"
	"encoding/json"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
)

// kept are the keys whose strings are left alone: ids, names and kinds the
// vendor needs as they are, and what is sealed or encoded (a thinking
// block's signature, reasoning's encrypted content, Copilot's
// reasoning_opaque, an image's data). A
// tool is named by its name and, for an MCP tool, its server's: a
// Responses function_call's namespace, an mcp_call's server_label,
// Anthropic's mcp_tool_use server_name. Codex checks a namespace against
// ^[a-zA-Z0-9_-]+$, so one with a word masked in it was a 400 on every turn
// that replayed the call (#3143).
var kept = map[string]bool{
	"signature": true, "encrypted_content": true, "data": true, "thoughtSignature": true, "thought_signature": true,
	"reasoning_opaque": true, "continuationToken": true, "continuation_token": true, "model": true, "id": true, "tool_use_id": true, "call_id": true, "item_id": true, "type": true, "role": true,
	"name": true, "namespace": true, "server_label": true, "server_name": true, "previous_response_id": true, "prompt_cache_key": true, "media_type": true, "mime_type": true,
	"mimeType": true, "url": true, "image_url": true, "file_id": true, "reasoning_effort": true, "effort": true,
	"stop_reason": true, "finish_reason": true, "status": true, "object": true, "event": true,
}

// keepIn is keep for a request's string at path, with its ids kept too.
// In a tool call's arguments (args) the keys are the tool's, not the
// vendor's: a "signature", "name" or "user_id" there holds what the agent
// wrote, so only an encoded data: value is kept. In what the agent defines
// for the vendor to check (defs: its tools, their schemas and grammars, the
// output's schema, the request's settings) only a description is masked:
// the rest is read by the vendor as structure, and a word masked inside a
// Lark grammar's rule name ("pd" in update_hunk) left a grammar the vendor
// turned away with 400 "Invalid lark grammar" (#1911).
func keepIn(path, key, s string, args, defs []string) bool {
	if dataURL(s) {
		return true
	}
	if under(path, args) {
		return false
	}
	if under(path, defs) {
		return key != "description"
	}
	return kept[key] || isID(key)
}

// dataURL says s is a file's encoded data, a base64 data: URL
// (data:image/png;base64,iVBOR…), which goes as written. Only that: a
// string that merely starts with "data:", a tool's output of a stream's
// events ("data: {…}") or a line the user wrote, is masked like any other
// (it went out as written before).
func dataURL[T string | []byte](s T) bool {
	const pre = "data:"
	if len(s) < len(pre) || string(s[:len(pre)]) != pre {
		return false
	}
	comma := -1
	for i := len(pre); i < len(s); i++ {
		c := s[i]
		if c == ',' {
			comma = i
			break
		}
		if !mediaTypeByte(c) {
			return false
		}
	}
	if comma < 0 || !strings.HasSuffix(string(s[len(pre):comma]), ";base64") {
		return false
	}
	for i := comma + 1; i < len(s); i++ {
		if !base64Byte(s[i]) {
			return false
		}
	}
	return true
}

func mediaTypeByte(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || strings.IndexByte("!#$&^_.+-/;=", c) >= 0
}

// base64Byte is a byte of standard or URL-safe base64, padding too.
func base64Byte(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '+' || c == '/' || c == '=' || c == '-' || c == '_'
}

// isID says a key holds an identifier the vendor matches against another:
// a tool result's tool_call_id against its call's id, an approval's
// approval_request_id against its request. A vendor's ids are its own
// letters and digits, and GLM's call_ and 19 digits can read as a bank
// card number; masked on one side only, the two no longer match.
func isID(key string) bool {
	return key == "id" || key == "ids" || strings.HasSuffix(key, "_id") || strings.HasSuffix(key, "_ids") ||
		strings.HasSuffix(key, "Id") || strings.HasSuffix(key, "Ids")
}

// signatureKeys are the keys of what a vendor seals the content beside it
// with: Anthropic's thinking signature, Gemini's thought signature,
// Responses' encrypted reasoning.
var signatureKeys = []string{"signature", "thoughtSignature", "thought_signature", "encrypted_content"}

// scan finds three kinds of objects in body. signed are those a vendor
// sealed with a signature: what is in them the vendor wrote and checks, so
// it goes back exactly as the vendor wrote it. args are a tool call's
// arguments (Anthropic's tool_use input, Gemini's functionCall args), whose
// keys are the tool's own, as are those of Gemini's functionResponse
// response, the structured result the tool gave; nothing in them counts
// as sealed. defs are what the agent defines for the vendor rather than
// says to the model (definitions).
var scanMarks = [][]byte{
	[]byte(`"signature"`), []byte(`"thoughtSignature"`), []byte(`"thought_signature"`), []byte(`"encrypted_content"`),
	[]byte(`"reasoning_opaque"`), []byte(`"functionCall"`), []byte(`"function_call"`),
	[]byte(`"functionResponse"`), []byte(`"function_response"`), []byte(`"arguments"`),
	[]byte(`tool_use"`), []byte(`_call"`),
	[]byte(`"tools"`), []byte(`"tool_choice"`), []byte(`"functions"`), []byte(`"toolConfig"`), []byte(`"tool_config"`),
	[]byte(`"response_format"`), []byte(`"text"`), []byte(`"reasoning"`), []byte(`"include"`),
	[]byte(`"output_format"`), []byte(`"output_config"`), []byte(`"generationConfig"`), []byte(`"generation_config"`),
	[]byte(`"stream_options"`), []byte(`"client_metadata"`), []byte(`\u`),
}

var defKeySet = map[string]bool{
	"tools": true, "tool_choice": true, "functions": true, "function_call": true,
	"toolConfig": true, "tool_config": true, "response_format": true, "text": true,
	"reasoning": true, "include": true, "output_format": true, "output_config": true,
	"generationConfig": true, "generation_config": true, "stream_options": true,
	"client_metadata": true,
}

// The scanMarks by where a quote sits in them, so hasScanMark reads the
// body once instead of once a mark (27 passes over a 4 MB body of
// screenshots that has none of them): markAt are those starting with a
// quote, by the byte after it; markEnd those ending at one without
// starting there; markElse the rest, looked for whole.
var markAt, markEnd, markElse = func() (at [256][][]byte, end, rest [][]byte) {
	for _, m := range scanMarks {
		switch {
		case len(m) > 1 && m[0] == '"':
			at[m[1]] = append(at[m[1]], m)
		case m[len(m)-1] == '"':
			end = append(end, m)
		default:
			rest = append(rest, m)
		}
	}
	return
}()

// hasScanMark reports whether body holds any of scanMarks: every mark
// with a quote in it is looked for at each quote, the others whole.
func hasScanMark(body []byte) bool {
	for _, m := range markElse {
		if bytes.Contains(body, m) {
			return true
		}
	}
	for i := bytes.IndexByte(body, '"'); i >= 0; {
		if i+1 < len(body) {
			for _, m := range markAt[body[i+1]] {
				if bytes.HasPrefix(body[i:], m) {
					return true
				}
			}
		}
		for _, m := range markEnd {
			if bytes.HasSuffix(body[:i+1], m) {
				return true
			}
		}
		j := bytes.IndexByte(body[i+1:], '"')
		if j < 0 {
			break
		}
		i += 1 + j
	}
	return false
}

func scan(body []byte) (signed, args, defs []string) {
	signed, args, defs, _ = scanPast(body, partsPast{})
	return signed, args, defs
}

// scanPast is scan, passing over the list elements at past, and whether it
// read all of body: where it didn't, it has nothing of any of it.
func scanPast(body []byte, past partsPast) (signed, args, defs []string, ok bool) {
	if !hasScanMark(body) {
		return nil, nil, nil, true
	}
	sc := byteScanner{in: body, past: past}
	end, ok := sc.scanValue(sc.ws(0), "", 0)
	if !ok || sc.ws(end) != len(body) {
		return nil, nil, nil, false
	}
	return sc.signed, sc.args, sc.defs, true
}

type byteScanner struct {
	in     []byte
	path   []byte
	signed []string
	args   []string
	defs   []string
	past   partsPast // the list elements passed over, those ahead
}

type memberSpan struct {
	k0, k1 int
	kEsc   bool
	v0, v1 int
}

func (s *byteScanner) ws(i int) int {
	for i < len(s.in) && (s.in[i] == ' ' || s.in[i] == '\t' || s.in[i] == '\n' || s.in[i] == '\r') {
		i++
	}
	return i
}

func scanStr(in []byte, i int) (end int, escaped, ok bool) {
	j := i + 1
	for j < len(in) {
		k := bytes.IndexByte(in[j:], '"')
		if k < 0 {
			return 0, false, false
		}
		q := j + k
		bs := 0
		for p := q - 1; p > i && in[p] == '\\'; p-- {
			bs++
		}
		if bs > 0 {
			escaped = true
		}
		if bs%2 == 0 {
			if !escaped {
				escaped = bytes.IndexByte(in[i+1:q], '\\') >= 0
			}
			return q + 1, escaped, true
		}
		j = q + 1
	}
	return 0, false, false
}

func hex4(b []byte) rune {
	if len(b) < 6 || b[0] != '\\' || b[1] != 'u' {
		return -1
	}
	var r rune
	for _, c := range b[2:6] {
		r <<= 4
		switch {
		case '0' <= c && c <= '9':
			r |= rune(c - '0')
		case 'a' <= c && c <= 'f':
			r |= rune(c - 'a' + 10)
		case 'A' <= c && c <= 'F':
			r |= rune(c - 'A' + 10)
		default:
			return -1
		}
	}
	return r
}

// unquoteJSONString decodes a JSON string token raw (including surrounding quotes)
// with the same validity, surrogate-pair, and invalid-UTF-8 replacement behavior
// as encoding/json.Unmarshal into a string, without checkValid or extra copies.
func unquoteJSONString(raw []byte) (string, bool) {
	if len(raw) < 2 || raw[0] != '"' || raw[len(raw)-1] != '"' {
		return "", false
	}
	buf, ok := appendUnquoted(make([]byte, 0, len(raw)-2), raw[1:len(raw)-1])
	if !ok || len(buf) == 0 {
		return "", ok
	}
	return unsafe.String(unsafe.SliceData(buf), len(buf)), true
}

// appendUnquoted adds to buf what s, a string literal without its quotes,
// says.
func appendUnquoted(buf, s []byte) ([]byte, bool) {
	for r := 0; r < len(s); {
		start := r
		r = plainTo(s, r)
		if r > start {
			buf = append(buf, s[start:r]...)
			if r >= len(s) {
				break
			}
		}
		switch c := s[r]; {
		case c == '\\':
			r++
			if r >= len(s) {
				return buf, false
			}
			switch s[r] {
			case '"', '\\', '/':
				buf = append(buf, s[r])
				r++
			case 'b':
				buf = append(buf, '\b')
				r++
			case 'f':
				buf = append(buf, '\f')
				r++
			case 'n':
				buf = append(buf, '\n')
				r++
			case 'r':
				buf = append(buf, '\r')
				r++
			case 't':
				buf = append(buf, '\t')
				r++
			case 'u':
				rr := hex4(s[r-1:])
				if rr < 0 {
					return buf, false
				}
				r += 5
				if utf16.IsSurrogate(rr) {
					if dec := utf16.DecodeRune(rr, hex4(s[r:])); dec != unicode.ReplacementChar {
						r += 6
						buf = utf8.AppendRune(buf, dec)
						break
					}
					rr = unicode.ReplacementChar
				}
				buf = utf8.AppendRune(buf, rr)
			default:
				return buf, false
			}
		case c == '"', c < ' ':
			return buf, false
		default:
			rr, size := utf8.DecodeRune(s[r:])
			if rr == utf8.RuneError && size == 1 {
				buf = utf8.AppendRune(buf, unicode.ReplacementChar)
			} else {
				buf = append(buf, s[r:r+size]...)
			}
			r += size
		}
	}
	return buf, true
}

func validJSONStrBody(s []byte) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < ' ' {
			return false
		}
	}
	return validStringEscapes(s)
}

func decodeTokenStr(raw []byte, esc bool) (string, bool) {
	if !esc {
		return unsafe.String(unsafe.SliceData(raw[1:len(raw)-1]), len(raw)-2), true
	}
	return unquoteJSONString(raw)
}

// maxScanDepth is how deep a value may sit in the JSON read here, as deep as
// encoding/json reads. Every walk that goes into itself keeps to it: a body
// is a caller's or a vendor's, 30 MB of "[" is one too, and a Go stack that
// overflows ends the whole process, with nothing to recover it. What is
// nested deeper is no JSON to a walk, so it is masked, or put back, as text.
const maxScanDepth = 10000

func (s *byteScanner) skipValue(i int) (int, bool) {
	return s.skipValueDepth(i, 0, true)
}

func (s *byteScanner) skipValueFast(i int, depth int) (int, bool) {
	return s.skipValueDepth(i, depth, false)
}

func (s *byteScanner) skipValueDepth(i, depth int, checkEsc bool) (int, bool) {
	if i >= len(s.in) || depth > maxScanDepth {
		return i, false
	}
	switch s.in[i] {
	case '"':
		end, esc, ok := scanStr(s.in, i)
		if !ok {
			return i, false
		}
		if checkEsc && esc && !validStringEscapes(s.in[i+1:end-1]) {
			return i, false
		}
		return end, true
	case '{':
		i = s.ws(i + 1)
		if i < len(s.in) && s.in[i] == '}' {
			return i + 1, true
		}
		for {
			if i >= len(s.in) || s.in[i] != '"' {
				return i, false
			}
			end, esc, ok := scanStr(s.in, i)
			if !ok || (checkEsc && esc && !validStringEscapes(s.in[i+1:end-1])) {
				return i, false
			}
			i = s.ws(end)
			if i >= len(s.in) || s.in[i] != ':' {
				return i, false
			}
			i, ok = s.skipValueDepth(s.ws(i+1), depth+1, checkEsc)
			if !ok {
				return i, false
			}
			i = s.ws(i)
			if i < len(s.in) && s.in[i] == ',' {
				i = s.ws(i + 1)
				continue
			}
			if i < len(s.in) && s.in[i] == '}' {
				return i + 1, true
			}
			return i, false
		}
	case '[':
		i = s.ws(i + 1)
		if i < len(s.in) && s.in[i] == ']' {
			return i + 1, true
		}
		for {
			var ok bool
			i, ok = s.skipValueDepth(i, depth+1, checkEsc)
			if !ok {
				return i, false
			}
			i = s.ws(i)
			if i < len(s.in) && s.in[i] == ',' {
				i = s.ws(i + 1)
				continue
			}
			if i < len(s.in) && s.in[i] == ']' {
				return i + 1, true
			}
			return i, false
		}
	default:
		j := i
		for j < len(s.in) {
			c := s.in[j]
			if c == ',' || c == ']' || c == '}' || c == ' ' || c == '\t' || c == '\r' || c == '\n' {
				break
			}
			j++
		}
		if j == i || (checkEsc && !validLiteral(s.in[i:j])) {
			return i, false
		}
		return j, true
	}
}

func validStringEscapes(s []byte) bool {
	for i := 0; i < len(s); {
		k := bytes.IndexByte(s[i:], '\\')
		if k < 0 {
			return true
		}
		i += k + 1
		if i >= len(s) {
			return false
		}
		switch s[i] {
		case '"', '\\', '/', 'b', 'f', 'n', 'r', 't':
			i++
		case 'u':
			if i+5 > len(s) {
				return false
			}
			for _, h := range s[i+1 : i+5] {
				if !('0' <= h && h <= '9' || 'a' <= h && h <= 'f' || 'A' <= h && h <= 'F') {
					return false
				}
			}
			i += 5
		default:
			return false
		}
	}
	return true
}

func validLiteral(b []byte) bool {
	switch string(b) {
	case "true", "false", "null":
		return true
	}
	return json.Valid(b)
}

func (s *byteScanner) pushKey(k string) int {
	prev := len(s.path)
	s.path = appendKey(s.path, k)
	return prev
}

// appendKey is path with the key k after it, a dot between. A dot or a
// backslash in k goes escaped (\. and \\), so a key spelled like a path
// (a top-level "messages.0.content.0.thinking") is never the place it
// spells: read as that place, it took the exemption of what sits there,
// and its value went to the vendor unmasked.
func appendKey(path []byte, k string) []byte {
	if len(path) > 0 {
		path = append(path, '.')
	}
	if strings.IndexByte(k, '.') < 0 && strings.IndexByte(k, '\\') < 0 {
		return append(path, k...)
	}
	for i := 0; i < len(k); i++ {
		if k[i] == '.' || k[i] == '\\' {
			path = append(path, '\\')
		}
		path = append(path, k[i])
	}
	return path
}

func (s *byteScanner) pushIndex(n int) int {
	prev := len(s.path)
	if prev > 0 {
		s.path = append(s.path, '.')
	}
	s.path = strconv.AppendInt(s.path, int64(n), 10)
	return prev
}

func (s *byteScanner) scanValue(i int, parentKey string, depth int) (int, bool) {
	if i >= len(s.in) || depth > maxScanDepth {
		return i, false
	}
	switch s.in[i] {
	case '{':
		i = s.ws(i + 1)
		if i < len(s.in) && s.in[i] == '}' {
			return i + 1, true
		}
		var stack [16]memberSpan
		members := stack[:0]
		var typ, role string
		var hasThoughtSigCamel, hasThoughtSigSnake, hasSig, hasEnc, hasOpaque, hasReasonText bool
		var rootDefSeen map[string]bool
		var rootTextIsObj bool
		lastInput := -1
		for {
			if i >= len(s.in) || s.in[i] != '"' {
				return i, false
			}
			k0 := i
			k1, kEsc, ok := scanStr(s.in, i)
			if !ok {
				return i, false
			}
			k, ok := decodeTokenStr(s.in[k0:k1], kEsc)
			if !ok {
				return i, false
			}
			i = s.ws(k1)
			if i >= len(s.in) || s.in[i] != ':' {
				return i, false
			}
			v0 := s.ws(i + 1)
			if v0 >= len(s.in) {
				return v0, false
			}
			var v1 int
			vc := s.in[v0]
			if vc == '"' {
				var vEsc bool
				v1, vEsc, ok = scanStr(s.in, v0)
				if !ok {
					return v0, false
				}
				switch k {
				case "type":
					typ, ok = decodeTokenStr(s.in[v0:v1], vEsc)
					if !ok {
						return v0, false
					}
				case "thoughtSignature":
					val, vok := decodeTokenStr(s.in[v0:v1], vEsc)
					if !vok {
						return v0, false
					}
					hasThoughtSigCamel = val != ""
				case "thought_signature":
					val, vok := decodeTokenStr(s.in[v0:v1], vEsc)
					if !vok {
						return v0, false
					}
					hasThoughtSigSnake = val != ""
				case "signature":
					val, vok := decodeTokenStr(s.in[v0:v1], vEsc)
					if !vok {
						return v0, false
					}
					hasSig = val != ""
				case "encrypted_content":
					val, vok := decodeTokenStr(s.in[v0:v1], vEsc)
					if !vok {
						return v0, false
					}
					hasEnc = val != ""
				case "reasoning_opaque":
					val, vok := decodeTokenStr(s.in[v0:v1], vEsc)
					if !vok {
						return v0, false
					}
					hasOpaque = val != ""
				case "role":
					role, ok = decodeTokenStr(s.in[v0:v1], vEsc)
					if !ok {
						return v0, false
					}
				default:
					if vEsc && !validStringEscapes(s.in[v0+1:v1-1]) {
						return v0, false
					}
				}
			} else {
				switch k {
				case "type":
					typ = ""
				case "thoughtSignature":
					hasThoughtSigCamel = false
				case "thought_signature":
					hasThoughtSigSnake = false
				case "signature":
					hasSig = false
				case "encrypted_content":
					hasEnc = false
				case "reasoning_opaque":
					hasOpaque = false
				case "role":
					role = ""
				}
				ok = false
				if depth == 0 {
					// what is in it is walked below
					v1, ok = s.past.valueEnd(v0)
				}
				if !ok {
					v1, ok = s.skipValueFast(v0, depth+1)
				}
				if !ok {
					return v0, false
				}
			}
			if k == "reasoning_text" {
				hasReasonText = true
			}
			if depth == 0 {
				if defKeySet[k] {
					if k == "text" {
						rootTextIsObj = vc == '{'
					} else {
						if rootDefSeen == nil {
							rootDefSeen = make(map[string]bool)
						}
						rootDefSeen[k] = true
					}
				}
				if k == "input" {
					if vc == '[' {
						lastInput = v0
					} else {
						lastInput = -1
					}
				}
			}
			// Only keep members that are containers (may hold nested objects)
			// or can be marked as toolArgs/response.
			if vc == '{' || vc == '[' || k == "input" || k == "arguments" || k == "action" || k == "operation" || k == "args" || k == "response" {
				members = append(members, memberSpan{k0, k1, kEsc, v0, v1})
			}
			i = s.ws(v1)
			if i < len(s.in) && s.in[i] == ',' {
				i = s.ws(i + 1)
				continue
			}
			if i < len(s.in) && s.in[i] == '}' {
				endObj := i + 1
				if depth == 0 {
					for _, dk := range defKeys {
						if dk == "text" {
							if rootTextIsObj {
								s.defs = append(s.defs, dk)
							}
						} else if rootDefSeen[dk] {
							s.defs = append(s.defs, dk)
						}
					}
					if lastInput >= 0 {
						s.scanDefItems(lastInput)
					}
				}
				isSealed := hasThoughtSigCamel || hasThoughtSigSnake || ((hasSig || hasEnc) && (typ == "thinking" || typ == "reasoning" || strings.HasPrefix(typ, "reasoning.")))
				if isSealed {
					s.signed = append(s.signed, string(s.path))
					return endObj, true
				}
				if hasOpaque && hasReasonText {
					prev := s.pushKey("reasoning_text")
					s.signed = append(s.signed, string(s.path))
					s.path = s.path[:prev]
				}
				for _, m := range members {
					k, _ := decodeTokenStr(s.in[m.k0:m.k1], m.kEsc)
					prev := s.pushKey(k)
					if toolArgs(typ, parentKey, k) || k == "response" && (parentKey == "functionResponse" || parentKey == "function_response") {
						s.args = append(s.args, string(s.path))
						s.path = s.path[:prev]
						continue
					}
					n0 := len(s.signed)
					if s.in[m.v0] == '{' || s.in[m.v0] == '[' {
						if _, ok := s.scanValue(m.v0, k, depth+1); !ok {
							s.path = s.path[:prev]
							return m.v0, false
						}
					}
					if s.in[m.v0] == '[' && depth == 2 {
						switch {
						case k == "content" && parentKey == "messages" && role == "assistant" && s.turnAt("messages."):
							if s.signedItem(n0) || bytes.Contains(s.in[m.v0:m.v1], []byte(`"redacted_thinking"`)) {
								s.signTurn(m.v0, false)
							}
						case k == "parts" && parentKey == "contents" && role == "model" && s.turnAt("contents."):
							if s.signedItem(n0) {
								s.signTurn(m.v0, true)
							}
						}
					}
					s.path = s.path[:prev]
				}
				return endObj, true
			}
			return i, false
		}
	case '[':
		i = s.ws(i + 1)
		if i < len(s.in) && s.in[i] == ']' {
			return i + 1, true
		}
		for n := 0; ; n++ {
			var ok bool
			if end, known := s.past.over(i); known > 0 {
				// known, with nothing of the scan's in them
				i, n, ok = end, n+known-1, true
			} else if i < len(s.in) && (s.in[i] == '{' || s.in[i] == '[') {
				prev := s.pushIndex(n)
				i, ok = s.scanValue(i, parentKey, depth+1)
				s.path = s.path[:prev]
			} else {
				i, ok = s.skipValue(i)
			}
			if !ok {
				return i, false
			}
			i = s.ws(i)
			if i < len(s.in) && s.in[i] == ',' {
				i = s.ws(i + 1)
				continue
			}
			if i < len(s.in) && s.in[i] == ']' {
				return i + 1, true
			}
			return i, false
		}
	default:
		return s.skipValue(i)
	}
}

func (s *byteScanner) scanDefItems(arrStart int) {
	i := s.ws(arrStart + 1)
	if i < len(s.in) && s.in[i] == ']' {
		return
	}
	past := s.past // the scan passes over them again
	for n := 0; i < len(s.in); n++ {
		if end, known := past.over(i); known > 0 {
			i, n = end, n+known-1
		} else {
			if s.in[i] == '{' {
				if typ := s.directType(i); defItems[typ] {
					s.defs = append(s.defs, "input."+strconv.Itoa(n)+".tools")
				}
			}
			var ok bool
			i, ok = s.skipValue(i)
			if !ok {
				return
			}
		}
		i = s.ws(i)
		if i < len(s.in) && s.in[i] == ',' {
			i = s.ws(i + 1)
			continue
		}
		return
	}
}

// A turn the vendor signed is checked whole, not only the block that
// carries the signature. A bridge that serves Gemini through Anthropic's
// API (anthropic-genai-bridge) holds a model turn's signature to where
// each of its text parts starts and ends, and a text beside the signed
// block with a value masked in it, a placeholder of another length, was
// turned away on that turn and every one after: 500 "Signed GenAI history
// no longer matches its text Part boundaries", or "contains content
// outside its Part layout" (#9566, _iryssss on X). So in an assistant
// message of the request's own messages (Anthropic), or a model turn of
// its own contents (Gemini), that holds a signed block, the text, the
// thinking and the tool calls beside it go as the vendor wrote them too:
// a tool_use's input (server and MCP tools' too), a Gemini part's
// functionCall args. The bridge signs a turn's tool calls with it: with
// every user and system message unmasked, the 10 values masked in a
// signed turn's tool_use(Write) input alone were turned away, 500 "...
// contains content outside its Part layout" (_iryssss on X, v0.1.6858).
// A tool call's input is the vendor's own words, as its text is. Values
// masked elsewhere in the request, and secrets masked before, still go as
// their placeholders there (MaskJSON's signed pass), as the vendor was
// sent them. Nothing else does: a user's turn, a turn with no signed
// block, a Gemini part with more than its call, and the same shapes deeper
// in a request are masked as ever. Responses' items beside encrypted
// reasoning are not a turn: OpenAI doesn't bind them to it.

// turnAt says the scanner's path, less the key it is under now, is the
// request's own messages or contents at an index: prefix and digits.
func (s *byteScanner) turnAt(prefix string) bool {
	p := s.path
	if i := bytes.LastIndexByte(p, '.'); i >= 0 {
		p = p[:i]
	}
	if !bytes.HasPrefix(p, []byte(prefix)) || len(p) == len(prefix) {
		return false
	}
	for _, c := range p[len(prefix):] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// signedItem says a path signed since the n-th is an item of the array at
// the scanner's path: a block of the turn is sealed (or so the scan
// thought: signTurn reads each by the turn's protocol). An assistant turn
// with none costs no more than it did.
func (s *byteScanner) signedItem(n int) bool {
	for _, p := range s.signed[n:] {
		if len(p) <= len(s.path)+1 || p[:len(s.path)] != string(s.path) || p[len(s.path)] != '.' {
			continue
		}
		digits := true
		for _, c := range []byte(p[len(s.path)+1:]) {
			if c < '0' || c > '9' {
				digits = false
				break
			}
		}
		if digits {
			return true
		}
	}
	return false
}

// turnBlock is what signTurn reads of a block of a turn.
type turnBlock struct {
	typ            string
	text, thinking bool   // a string under that key
	input          bool   // a tool call's input (Anthropic)
	call           string // the key of a Gemini part's function call
	sealed         bool   // signed itself
	onlyText       bool   // a Gemini part with nothing but its text and a thought flag
	onlyCall       bool   // a Gemini part with nothing but its function call and a thought flag
}

// signTurn adds to the signed paths the text, thinking and tool calls'
// input of the blocks of a turn (the array at arrStart, at the scanner's
// path) when one of them is signed: Anthropic's thinking with its
// signature, or redacted_thinking with its data; a Gemini part with a
// thought signature (gemini).
func (s *byteScanner) signTurn(arrStart int, gemini bool) {
	var blocks []turnBlock
	signedTurn := false
	if !s.eachItem(arrStart, func(i int) bool {
		b := turnBlock{onlyText: s.in[i] == '{', onlyCall: s.in[i] == '{'}
		if s.in[i] == '{' {
			var sig, data bool
			if !s.eachMember(i, func(k string, v0, v1 int) bool {
				str := s.in[v0] == '"'
				full := str && v1-v0 > 2
				switch k {
				case "type":
					b.onlyText, b.onlyCall = false, false
					if str {
						b.typ, _ = decodeTokenStr(s.in[v0:v1], bytes.IndexByte(s.in[v0:v1], '\\') >= 0)
					}
				case "text":
					b.text = str
					b.onlyCall = false
				case "thinking":
					b.thinking = str
					b.onlyText, b.onlyCall = false, false
				case "signature":
					sig = full
					b.onlyText, b.onlyCall = false, false
				case "data":
					data = full
					b.onlyText, b.onlyCall = false, false
				case "thoughtSignature", "thought_signature":
					b.sealed = b.sealed || gemini && full
					b.onlyText, b.onlyCall = false, false
				case "input":
					b.input = true
					b.onlyText, b.onlyCall = false, false
				case "functionCall", "function_call":
					if s.in[v0] == '{' && b.call == "" {
						b.call = k
					} else {
						b.onlyCall = false
					}
					b.onlyText = false
				case "thought":
				default:
					b.onlyText, b.onlyCall = false, false
				}
				return true
			}) {
				return false
			}
			if !gemini {
				b.sealed = b.typ == "thinking" && sig || b.typ == "redacted_thinking" && data
			}
		}
		signedTurn = signedTurn || b.sealed
		blocks = append(blocks, b)
		return true
	}) || !signedTurn {
		return
	}
	for n, b := range blocks {
		var key, sub string
		switch {
		case b.sealed:
			continue // signed whole already
		case gemini && b.onlyText && b.text:
			key = "text"
		case gemini && b.onlyCall && b.call != "":
			key, sub = b.call, "args"
		case !gemini && b.typ == "text" && b.text:
			key = "text"
		case !gemini && b.typ == "thinking" && b.thinking:
			key = "thinking"
		case !gemini && strings.HasSuffix(b.typ, "tool_use") && b.input:
			key = "input"
		default:
			continue
		}
		at := s.pushIndex(n)
		s.pushKey(key)
		if sub != "" {
			s.pushKey(sub)
		}
		s.signed = append(s.signed, string(s.path))
		s.path = s.path[:at]
	}
}

// eachItem calls fn with where each item of the array at arrStart starts,
// while fn says to go on. It says whether it read the array whole.
func (s *byteScanner) eachItem(arrStart int, fn func(i int) bool) bool {
	i := s.ws(arrStart + 1)
	if i < len(s.in) && s.in[i] == ']' {
		return true
	}
	for i < len(s.in) {
		if !fn(i) {
			return false
		}
		end, ok := s.skipValue(i)
		if !ok {
			return false
		}
		i = s.ws(end)
		if i < len(s.in) && s.in[i] == ',' {
			i = s.ws(i + 1)
			continue
		}
		return i < len(s.in) && s.in[i] == ']'
	}
	return false
}

// eachMember calls fn with each member's key and where its value starts
// and ends, in the object at objStart, while fn says to go on. It says
// whether it read the object whole.
func (s *byteScanner) eachMember(objStart int, fn func(k string, v0, v1 int) bool) bool {
	i := s.ws(objStart + 1)
	if i < len(s.in) && s.in[i] == '}' {
		return true
	}
	for i < len(s.in) && s.in[i] == '"' {
		k1, kEsc, ok := scanStr(s.in, i)
		if !ok {
			return false
		}
		k, ok := decodeTokenStr(s.in[i:k1], kEsc)
		if !ok {
			return false
		}
		i = s.ws(k1)
		if i >= len(s.in) || s.in[i] != ':' {
			return false
		}
		v0 := s.ws(i + 1)
		v1, ok := s.skipValue(v0)
		if !ok || !fn(k, v0, v1) {
			return false
		}
		i = s.ws(v1)
		if i < len(s.in) && s.in[i] == ',' {
			i = s.ws(i + 1)
			continue
		}
		return i < len(s.in) && s.in[i] == '}'
	}
	return false
}

func (s *byteScanner) directType(objStart int) string {
	i := s.ws(objStart + 1)
	if i < len(s.in) && s.in[i] == '}' {
		return ""
	}
	var typ string
	for i < len(s.in) && s.in[i] == '"' {
		k1, kEsc, ok := scanStr(s.in, i)
		if !ok {
			return ""
		}
		k, ok := decodeTokenStr(s.in[i:k1], kEsc)
		if !ok {
			return ""
		}
		i = s.ws(k1)
		if i >= len(s.in) || s.in[i] != ':' {
			return ""
		}
		v0 := s.ws(i + 1)
		if k == "type" {
			if v0 < len(s.in) && s.in[v0] == '"' {
				v1, vEsc, ok := scanStr(s.in, v0)
				if !ok {
					return ""
				}
				typ, _ = decodeTokenStr(s.in[v0:v1], vEsc)
				i = v1
			} else {
				typ = ""
				var ok bool
				i, ok = s.skipValue(v0)
				if !ok {
					return ""
				}
			}
		} else {
			var ok bool
			i, ok = s.skipValue(v0)
			if !ok {
				return ""
			}
		}
		i = s.ws(i)
		if i < len(s.in) && s.in[i] == ',' {
			i = s.ws(i + 1)
			continue
		}
		break
	}
	return typ
}

// toolArgs says the value under k, in an object of type t under key, is
// what the model wrote for a tool to run, in any protocol: Anthropic's
// input of every *_tool_use (tool_use, server_tool_use, mcp_tool_use),
// a Responses *_call's arguments, input, action or operation
// (function_call, mcp_call, custom_tool_call, tool_search_call,
// local_shell_call, computer_call, apply_patch_call), a Chat Completions
// or Ollama tool call's function.arguments, and Gemini's functionCall
// args (and a legacy Chat function_call's arguments). Counted only for tool_use and server_tool_use, an mcp_tool_use's
// input had the protocol's key names (url, data, *_id) kept as written,
// a phone, a card and a key among them.
func toolArgs(t, key, k string) bool {
	switch {
	case strings.HasSuffix(t, "tool_use"):
		return k == "input"
	case strings.HasSuffix(t, "_call"):
		return k == "arguments" || k == "input" || k == "action" || k == "operation"
	case key == "function" || key == "functionCall" || key == "function_call":
		return k == "arguments" || k == "args"
	}
	return false
}

// defKeys are the request's own keys whose values the agent defines for the
// vendor to read as structure, in every protocol an agent sends: the tools
// (Anthropic, Chat Completions, Responses, Gemini) and the choice among
// them, the output's schema (Chat's response_format, Responses' text,
// Anthropic's output_format and output_config, Gemini's generationConfig),
// Responses' reasoning and include, how the reply streams
// (stream_options, whose reasoning_summary_delivery the vendor checks is
// "sequential" or "sequential_cutoff", #3144), and the client's ids that
// no model reads (client_metadata: Codex's installation, session, thread,
// turn and window, as a JSON string in x-codex-turn-metadata, which the
// vendor and magpie's own sessions match a turn by).
var defKeys = []string{
	"tools", "tool_choice", "functions", "function_call", "toolConfig", "tool_config",
	"response_format", "text", "reasoning", "include", "output_format", "output_config",
	"generationConfig", "generation_config", "stream_options", "client_metadata",
}

// defItems are the Responses input items that carry tools: Responses
// Lite's additional_tools, which Codex sends its tools in in place of the
// request's tools, and a tool search's output, the tools it found.
var defItems = map[string]bool{"additional_tools": true, "tool_search_output": true}

// definitions are the paths in a request v at which the agent defines
// rather than says: the request's own defKeys, and the tools of its
// defItems. Only where they sit in the protocol counts: a "tools" or
// "text" key deeper in, in a message or a tool call's arguments, is what
// the agent or the model wrote.
func definitions(v any) []string {
	m, _ := v.(map[string]any)
	if m == nil {
		return nil
	}
	var defs []string
	for _, k := range defKeys {
		if _, ok := m[k]; !ok {
			continue
		}
		if k == "text" {
			// Responses' text is the output's settings; a prompt's text
			// (a completion's, a Gemini contents part's) is a string
			if _, ok := m[k].(map[string]any); !ok {
				continue
			}
		}
		defs = append(defs, k)
	}
	items, _ := m["input"].([]any)
	for i, it := range items {
		if im, _ := it.(map[string]any); im != nil {
			if t, _ := im["type"].(string); defItems[t] {
				defs = append(defs, join(join("input", strconv.Itoa(i)), "tools"))
			}
		}
	}
	return defs
}

// sealed says x is a block the vendor signed: a part with Gemini's thought
// signature, or a thinking or reasoning block with Anthropic's signature or
// Responses' encrypted content. Another object with a key of that name
// (a text block, the request itself) holds the agent's words.
func sealed(x map[string]any) bool {
	t, _ := x["type"].(string)
	for _, k := range signatureKeys {
		if s, _ := x[k].(string); s == "" {
			continue
		}
		if k == "thoughtSignature" || k == "thought_signature" ||
			t == "thinking" || t == "reasoning" || strings.HasPrefix(t, "reasoning.") {
			return true
		}
	}
	return false
}

// under says path is in one of the objects at roots.
func under(path string, roots []string) bool {
	for _, r := range roots {
		if r == "" || path == r || len(path) > len(r) && path[len(r)] == '.' && path[:len(r)] == r {
			return true
		}
	}
	return false
}

const (
	flagSigned uint8 = 1 << iota
	flagArgs
	flagDefs
)

type rootIndex struct {
	rootFlags uint8
	exact     map[string]uint8
	prefix    map[string]uint8
}

func buildRootIndex(signed, args, defs []string) rootIndex {
	var ri rootIndex
	add := func(list []string, bit uint8) {
		for _, r := range list {
			if r == "" {
				ri.rootFlags |= bit
				continue
			}
			if ri.exact == nil {
				ri.exact = make(map[string]uint8, len(signed)+len(args)+len(defs))
				ri.prefix = make(map[string]uint8, (len(signed)+len(args)+len(defs))*2)
			}
			ri.exact[r] |= bit
			ri.prefix[""] |= bit
			for i := 0; i < len(r); i++ {
				if r[i] == '.' {
					ri.prefix[r[:i]] |= bit
				}
			}
		}
	}
	add(signed, flagSigned)
	add(args, flagArgs)
	add(defs, flagDefs)
	return ri
}

func keepFlags(flags uint8, key, s string) bool {
	if dataURL(s) {
		return true
	}
	if flags&flagArgs != 0 {
		return false
	}
	if flags&flagDefs != 0 {
		return key != "description"
	}
	return kept[key] || isID(key)
}

func skipKeyEarly(flags uint8, key string) bool {
	if flags&flagArgs != 0 {
		return false
	}
	if flags&flagDefs != 0 {
		return key != "description"
	}
	return kept[key] || isID(key)
}

// walk calls fn with every string value in the JSON document b — its path
// (keys and indexes joined by dots, or pathOver for a long one) and the key
// it is under — and writes what fn returns in its place. Everything else is
// kept byte for byte, and b comes back as it is if nothing changed; if it
// isn't JSON, ok is false.
func walk(b []byte, fn func(path, key, s string) string) (out []byte, ok bool) {
	w := walker{in: b, fn: fn}
	i, good := w.value(w.ws(0), "", "", 0)
	if !good || w.ws(i) != len(b) {
		return b, false
	}
	if w.last == 0 {
		return b, true
	}
	w.out.Write(b[w.last:])
	out = w.out.Bytes()
	if cap(out)-len(out) > len(out)/8 {
		// placeholders longer than what they stand for grew it past the
		// room made for it: held as it is, a doubled buffer (#3383)
		out = bytes.Clone(out)
	}
	return out, true
}

// walkNoPath is walk for callers that do not use the dotted path.
// Unescaped key and s values alias b via unsafe.String and must not be
// retained past fn's return.
func walkNoPath(b []byte, fn func(key, s string) string) (out []byte, ok bool) {
	w := walkerNoPath{in: b, fn: fn}
	i, good := w.value(w.ws(0), "", 0)
	if !good || w.ws(i) != len(b) {
		return b, false
	}
	if w.last == 0 {
		return b, true
	}
	w.out.Write(b[w.last:])
	out = w.out.Bytes()
	if cap(out)-len(out) > len(out)/8 {
		out = bytes.Clone(out)
	}
	return out, true
}

type walkerNoPath struct {
	in   []byte
	out  bytes.Buffer
	last int
	fn   func(key, s string) string
}

func (w *walkerNoPath) ws(i int) int {
	for i < len(w.in) && (w.in[i] == ' ' || w.in[i] == '\t' || w.in[i] == '\n' || w.in[i] == '\r') {
		i++
	}
	return i
}

func (w *walkerNoPath) value(i int, key string, depth int) (int, bool) {
	if i >= len(w.in) || depth > maxScanDepth {
		return i, false
	}
	switch w.in[i] {
	case '{':
		i = w.ws(i + 1)
		if i < len(w.in) && w.in[i] == '}' {
			return i + 1, true
		}
		for {
			if i >= len(w.in) || w.in[i] != '"' {
				return i, false
			}
			end, esc, ok := scanStr(w.in, i)
			if !ok {
				return i, false
			}
			var k string
			if !esc {
				raw := w.in[i+1 : end-1]
				k = unsafe.String(unsafe.SliceData(raw), len(raw))
			} else if k, ok = unquoteJSONString(w.in[i:end]); !ok {
				return i, false
			}
			i = w.ws(end)
			if i >= len(w.in) || w.in[i] != ':' {
				return i, false
			}
			if i, ok = w.value(w.ws(i+1), k, depth+1); !ok {
				return i, false
			}
			i = w.ws(i)
			if i < len(w.in) && w.in[i] == ',' {
				i = w.ws(i + 1)
				continue
			}
			if i < len(w.in) && w.in[i] == '}' {
				return i + 1, true
			}
			return i, false
		}
	case '[':
		i = w.ws(i + 1)
		if i < len(w.in) && w.in[i] == ']' {
			return i + 1, true
		}
		for {
			var ok bool
			if i, ok = w.value(i, key, depth+1); !ok {
				return i, false
			}
			i = w.ws(i)
			if i < len(w.in) && w.in[i] == ',' {
				i = w.ws(i + 1)
				continue
			}
			if i < len(w.in) && w.in[i] == ']' {
				return i + 1, true
			}
			return i, false
		}
	case '"':
		end, esc, ok := scanStr(w.in, i)
		if !ok {
			return i, false
		}
		var s string
		if !esc {
			raw := w.in[i+1 : end-1]
			s = unsafe.String(unsafe.SliceData(raw), len(raw))
		} else if s, ok = unquoteJSONString(w.in[i:end]); !ok {
			return i, false
		}
		if t := w.fn(key, s); t != s {
			if w.out.Cap() == 0 {
				w.out.Grow(len(w.in) + len(w.in)/16 + 64)
			}
			w.out.Write(w.in[w.last:i])
			w.out.WriteByte('"')
			writeJSONEscaped(&w.out, t)
			w.out.WriteByte('"')
			w.last = end
		}
		return end, true
	default:
		j := i
		for j < len(w.in) {
			c := w.in[j]
			if c == ',' || c == ']' || c == '}' || c == ' ' || c == '\t' || c == '\r' || c == '\n' {
				break
			}
			j++
		}
		if j == i {
			return i, false
		}
		return j, true
	}
}

type walker struct {
	in   []byte
	out  bytes.Buffer
	last int
	fn   func(path, key, s string) string
	bare func(path, key, raw string) // a number, true, false or null, when set
}

func (w *walker) ws(i int) int {
	for i < len(w.in) && (w.in[i] == ' ' || w.in[i] == '\t' || w.in[i] == '\n' || w.in[i] == '\r') {
		i++
	}
	return i
}

func join(path, k string) string {
	if path == "" {
		return k
	}
	return path + "." + k
}

// A walk tells the path of each string, a copy of every key above it: with
// one key of a megabyte over many strings, or 10,000 arrays in one another,
// the copies took the size of the reply times over, and a vendor's or a
// relay's reply of 12 MB ended the process for want of memory. A path of
// more than pathMost bytes or pathDeep steps is pathOver, and so is all
// under it: the paths looked for here are short ones ("type",
// "choices.0.delta.content"), and a string at pathOver is of no text a
// stream goes on with (pieces.of).
const (
	pathMost = 256
	pathDeep = 32
	pathOver = "\x00"
)

// down is the path of k in what is at path, which is depth steps down.
func (w *walker) down(path, k string, depth int) string {
	if path == pathOver || depth >= pathDeep || len(path)+1+len(k) > pathMost {
		return pathOver
	}
	return join(path, k)
}

// str is the end of the string literal that starts at i.
func (w *walker) str(i int) (end int, escaped, ok bool) {
	return scanStr(w.in, i)
}

// walkFlags walks b's strings, giving fn each one the masks let through,
// and adds to edits each string fn changed, in b's order. It writes
// nothing: MaskJSON's walks are all walked over the body as it came and
// written once, at the end, by withEdits. Each walk wrote a copy of the
// whole body before, regrown when placeholders made it longer, and the
// next walk walked that copy and wrote it again. A string an earlier walk
// changed is in prior (in b's order): fn is given its text as that walk
// left it, and what fn makes of it is put in place of that edit, as when
// the walk read the earlier one's copy.
func walkFlags(b []byte, ri *rootIndex, onlyMask, excludeMask uint8, log walkLog, fn func(flags uint8, key, s string) string) bool {
	w := flagWalker{in: b, ri: ri, onlyMask: onlyMask, excludeMask: excludeMask, fn: fn, walkLog: log}
	i, good := w.value(w.ws(0), "", ri.rootFlags, 0)
	return good && w.ws(i) == len(b)
}

// strEdit is the string literal at b[start:end] to be written as t.
type strEdit struct {
	start, end int
	t          string
}

// withEdits is b with each edit's string literal written as its text, in
// one buffer of the length that takes. With no edits it is b.
func withEdits(b []byte, edits []strEdit) []byte {
	if len(edits) == 0 {
		return b
	}
	slices.SortFunc(edits, func(x, y strEdit) int { return x.start - y.start })
	n := len(b)
	for _, e := range edits {
		n += 2 + jsonEscapedLen(e.t) - (e.end - e.start)
	}
	out := bytes.NewBuffer(make([]byte, 0, n))
	last := 0
	for _, e := range edits {
		out.Write(b[last:e.start])
		out.WriteByte('"')
		writeJSONEscaped(out, e.t)
		out.WriteByte('"')
		last = e.end
	}
	out.Write(b[last:])
	return out.Bytes()
}

// jsonEscapedLen is how long writeJSONEscaped writes s.
func jsonEscapedLen(s string) int {
	n := len(s)
	b := unsafe.Slice(unsafe.StringData(s), len(s))
	for i := plainTo(b, 0); i < len(s); i = plainTo(b, i) {
		if c := s[i]; c < utf8.RuneSelf {
			switch c {
			case '\\', '"', '\b', '\f', '\n', '\r', '\t':
				n++
			default:
				n += 5 // \u00XX
			}
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			n += 5 // \ufffd for 1 byte
		} else if r == '\u2028' || r == '\u2029' {
			n += 6 - size
		}
		i += size
	}
	return n
}

// walkLog is what a walk is given of the walks before it, and keeps for
// the walks after.
type walkLog struct {
	prior []strEdit  // strings an earlier walk changed, ahead of this one
	edits *[]strEdit // the strings this walk changes
	// read: every string the walk gives fn, as fn is given it; texts: those
	// of a walk before over the same strings (the same masks), given fn
	// again in place of unescaping each a second time
	read  *[]string
	texts []string
	// past: the messages nothing was found in before, passed over; pass is
	// told of what is found in the others
	past partsPast
	pass *cleanPass
}

type flagWalker struct {
	in []byte
	walkLog
	path        []byte
	ri          *rootIndex
	onlyMask    uint8
	excludeMask uint8
	fn          func(flags uint8, key, s string) string
}

func (w *flagWalker) canSkipContainer(flags uint8) bool {
	if w.onlyMask != 0 && flags&w.onlyMask == 0 && w.ri.prefix[string(w.path)]&w.onlyMask == 0 {
		return true
	}
	if w.excludeMask&flagSigned != 0 && flags&flagSigned != 0 {
		return true
	}
	if w.excludeMask&flagDefs != 0 && flags&flagDefs != 0 && flags&flagArgs == 0 && w.ri.prefix[string(w.path)]&flagArgs == 0 {
		return true
	}
	return false
}

func (w *flagWalker) ws(i int) int {
	for i < len(w.in) && (w.in[i] == ' ' || w.in[i] == '\t' || w.in[i] == '\n' || w.in[i] == '\r') {
		i++
	}
	return i
}

func (w *flagWalker) skip(i int) (int, bool) {
	if end, ok := w.past.valueEnd(i); ok {
		return end, true
	}
	sc := byteScanner{in: w.in}
	return sc.skipValue(i)
}

func (w *flagWalker) value(i int, key string, flags uint8, depth int) (int, bool) {
	if i >= len(w.in) || depth > maxScanDepth {
		return i, false
	}
	if end, known := w.past.over(i); known > 0 {
		return end, true // the whole of a member: a list's are passed there
	}
	if w.ri.exact != nil && len(w.path) > 0 {
		flags |= w.ri.exact[string(w.path)]
	}
	switch w.in[i] {
	case '{':
		if w.canSkipContainer(flags) {
			return w.skip(i)
		}
		i = w.ws(i + 1)
		if i < len(w.in) && w.in[i] == '}' {
			return i + 1, true
		}
		for {
			if i >= len(w.in) || w.in[i] != '"' {
				return i, false
			}
			end, esc, ok := scanStr(w.in, i)
			if !ok {
				return i, false
			}
			k, ok := decodeTokenStr(w.in[i:end], esc)
			if !ok {
				return i, false
			}
			i = w.ws(end)
			if i >= len(w.in) || w.in[i] != ':' {
				return i, false
			}
			prev := len(w.path)
			if w.ri.exact != nil {
				w.path = appendKey(w.path, k)
			}
			i, ok = w.value(w.ws(i+1), k, flags, depth+1)
			w.path = w.path[:prev]
			if !ok {
				return i, false
			}
			i = w.ws(i)
			if i < len(w.in) && w.in[i] == ',' {
				i = w.ws(i + 1)
				continue
			}
			if i < len(w.in) && w.in[i] == '}' {
				return i + 1, true
			}
			return i, false
		}
	case '[':
		if w.canSkipContainer(flags) {
			return w.skip(i)
		}
		i = w.ws(i + 1)
		if i < len(w.in) && w.in[i] == ']' {
			return i + 1, true
		}
		for n := 0; ; n++ {
			if end, known := w.past.over(i); known > 0 {
				i, n = end, n+known-1
			} else {
				prev := len(w.path)
				if w.ri.exact != nil {
					if prev > 0 {
						w.path = append(w.path, '.')
					}
					w.path = strconv.AppendInt(w.path, int64(n), 10)
				}
				var ok bool
				i, ok = w.value(i, key, flags, depth+1)
				w.path = w.path[:prev]
				if !ok {
					return i, false
				}
			}
			i = w.ws(i)
			if i < len(w.in) && w.in[i] == ',' {
				i = w.ws(i + 1)
				continue
			}
			if i < len(w.in) && w.in[i] == ']' {
				return i + 1, true
			}
			return i, false
		}
	case '"':
		end, esc, ok := scanStr(w.in, i)
		if !ok {
			return i, false
		}
		skip := (w.onlyMask != 0 && flags&w.onlyMask == 0) ||
			(w.excludeMask&flagSigned != 0 && flags&flagSigned != 0) ||
			(w.excludeMask&flagDefs != 0 && flags&flagDefs != 0 && flags&flagArgs == 0) ||
			skipKeyEarly(flags, key) ||
			dataURL(w.in[i+1:end-1])
		if skip {
			if esc && !validJSONStrBody(w.in[i+1:end-1]) {
				return i, false
			}
			return end, true
		}
		for len(w.prior) > 0 && w.prior[0].start < i {
			w.prior = w.prior[1:]
		}
		if len(w.prior) > 0 && w.prior[0].start == i {
			// changed by an earlier walk, which read it whole: as it
			// left it
			e := &w.prior[0]
			e.t = w.fn(flags, key, e.t)
			if w.pass != nil {
				w.pass.touch(i)
			}
			return end, true
		}
		var s string
		if len(w.texts) > 0 {
			s, w.texts = w.texts[0], w.texts[1:]
		} else if !esc {
			s = string(w.in[i+1 : end-1])
		} else if s, ok = unquoteJSONString(w.in[i:end]); !ok {
			return i, false
		}
		if w.read != nil {
			*w.read = append(*w.read, s)
		}
		t := w.fn(flags, key, s)
		if t != s && w.edits != nil {
			*w.edits = append(*w.edits, strEdit{i, end, t})
		}
		if w.pass != nil && (w.pass.found || t != s) {
			w.pass.touch(i)
		}
		return end, true
	default:
		j := i
		for j < len(w.in) {
			c := w.in[j]
			if c == ',' || c == ']' || c == '}' || c == ' ' || c == '\t' || c == '\r' || c == '\n' {
				break
			}
			j++
		}
		if j == i {
			return i, false
		}
		return j, true
	}
}

func (w *walker) value(i int, path, key string, depth int) (int, bool) {
	if i >= len(w.in) || depth > maxScanDepth {
		return i, false
	}
	switch c := w.in[i]; c {
	case '{':
		i = w.ws(i + 1)
		if i < len(w.in) && w.in[i] == '}' {
			return i + 1, true
		}
		for {
			if i >= len(w.in) || w.in[i] != '"' {
				return i, false
			}
			end, esc, ok := w.str(i)
			if !ok {
				return i, false
			}
			var k string
			if !esc {
				k = string(w.in[i+1 : end-1])
			} else if k, ok = unquoteJSONString(w.in[i:end]); !ok {
				return i, false
			}
			i = w.ws(end)
			if i >= len(w.in) || w.in[i] != ':' {
				return i, false
			}
			if i, ok = w.value(w.ws(i+1), w.down(path, k, depth), k, depth+1); !ok {
				return i, false
			}
			i = w.ws(i)
			if i < len(w.in) && w.in[i] == ',' {
				i = w.ws(i + 1)
				continue
			}
			if i < len(w.in) && w.in[i] == '}' {
				return i + 1, true
			}
			return i, false
		}
	case '[':
		i = w.ws(i + 1)
		if i < len(w.in) && w.in[i] == ']' {
			return i + 1, true
		}
		for n := 0; ; n++ {
			var ok bool
			// an array's strings are under the key the array is
			if i, ok = w.value(i, w.down(path, strconv.Itoa(n), depth), key, depth+1); !ok {
				return i, false
			}
			i = w.ws(i)
			if i < len(w.in) && w.in[i] == ',' {
				i = w.ws(i + 1)
				continue
			}
			if i < len(w.in) && w.in[i] == ']' {
				return i + 1, true
			}
			return i, false
		}
	case '"':
		end, esc, ok := w.str(i)
		if !ok {
			return i, false
		}
		var s string
		if !esc {
			s = string(w.in[i+1 : end-1])
		} else if s, ok = unquoteJSONString(w.in[i:end]); !ok {
			return i, false
		}
		if t := w.fn(path, key, s); t != s {
			if w.out.Cap() == 0 {
				// the masked body is about the body's size: grown by
				// doubling, its buffer was up to twice that, held as the
				// request's body while it streams (#3383)
				w.out.Grow(len(w.in) + len(w.in)/16 + 64)
			}
			w.out.Write(w.in[w.last:i])
			w.out.WriteByte('"')
			writeJSONEscaped(&w.out, t)
			w.out.WriteByte('"')
			w.last = end
		}
		return end, true
	default:
		j := i
		for j < len(w.in) && !strings.ContainsRune(",]} \t\r\n", rune(w.in[j])) {
			j++
		}
		if j == i {
			return i, false
		}
		if w.bare != nil {
			w.bare(path, key, string(w.in[i:j]))
		}
		return j, true
	}
}

// writeJSONEscaped writes s as it goes between the quotes of a JSON string,
// matching json.Encoder with SetEscapeHTML(false).
func writeJSONEscaped(b *bytes.Buffer, s string) {
	const hex = "0123456789abcdef"
	start := 0
	sb := unsafe.Slice(unsafe.StringData(s), len(s))
	for i := plainTo(sb, 0); i < len(s); i = plainTo(sb, i) {
		if c := s[i]; c < utf8.RuneSelf {
			b.WriteString(s[start:i])
			switch c {
			case '\\', '"':
				b.WriteByte('\\')
				b.WriteByte(c)
			case '\b':
				b.WriteString(`\b`)
			case '\f':
				b.WriteString(`\f`)
			case '\n':
				b.WriteString(`\n`)
			case '\r':
				b.WriteString(`\r`)
			case '\t':
				b.WriteString(`\t`)
			default:
				b.WriteString(`\u00`)
				b.WriteByte(hex[c>>4])
				b.WriteByte(hex[c&0xF])
			}
			i++
			start = i
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			b.WriteString(s[start:i])
			b.WriteString(`\ufffd`)
			i++
			start = i
			continue
		}
		if r == '\u2028' || r == '\u2029' {
			b.WriteString(s[start:i])
			b.WriteString(`\u202`)
			b.WriteByte(hex[r&0xF])
			i += size
			start = i
			continue
		}
		i += size
	}
	b.WriteString(s[start:])
}

// jsonEscape is s as it goes between the quotes of a JSON string.
func jsonEscape(s string) string {
	var b bytes.Buffer
	b.Grow(len(s))
	writeJSONEscaped(&b, s)
	return b.String()
}

// namedSecret says a string under a field named for a secret holds one,
// whatever the value looks like: the rules judge a value by its shape, the
// name by what a field so called carries (#2946) — {"api_key": "…"} with a
// value no rule knows, an AKIA under access_key_id, a bearer token under
// "Authorization". A short value, one that stands for a variable (${PASS},
// <token>, ****), and a moment (a token's expiry,
// access_token_expires_at, dchaofei #5002) are left alone. It is asked
// only of a tool call's arguments and a tool's structured result (args),
// whose keys are the tool's: a key the vendor's protocol names
// (Anthropic's mcp_servers[].authorization_token, a tool's own settings)
// is the vendor's to read, and masked by its name, it would no longer
// work.
func namedSecret(key, s string) bool {
	return key != "" && len(s) >= 8 && !variableLike(s) && !timestampValue(s) && !mathValue(s) && !charClassValue(s) && SecretName(key) && !keyOfCode(key, s)
}

// MaskJSON masks the strings of a request body, and says how many values
// it masked. A body that isn't JSON is masked as text.
//
// In a tool call's arguments and a tool's structured result (args), a
// field named for a secret has its value masked by its name, with secret
// masking on (#2946). Anywhere else a key is the protocol's, and a value
// is judged by its shape alone. What
// a vendor sealed with a signature (a thinking block, Gemini's
// thoughts, Responses' encrypted reasoning) is checked by the vendor
// against the text it wrote, so it goes back as written: the values
// masked elsewhere in the request become their placeholders again, which
// is what the vendor wrote where the agent reads the value (Restore), as
// do the secrets masked before (knownSpans), and nothing else in it is
// touched. Masked by the rules instead, a value the
// vendor wrote as a placeholder in other words around it ("the password
// is {{SECRET_…}}") went back as the value itself, and what the vendor
// wrote of its own that looks like an email or a phone number went as a
// placeholder: either way the text no longer matched its signature, and
// Anthropic answers 400 "Invalid `signature` in `thinking` block".
func MaskJSON(body []byte, o Options) ([]byte, int) {
	o.sent = true
	o.keys = takeKeys()
	defer giveKeys(o.keys)
	if pass := cleanOf(body, &o); pass != nil {
		if out, n, ok := maskJSON(body, o, pass); ok {
			return out, n
		}
	}
	out, n, _ := maskJSON(body, o, nil)
	return out, n
}

// maskJSON is MaskJSON, passing over the messages pass knows nothing is in
// and remembering those it finds nothing in (cleanmemo.go). It says no,
// with nothing masked yet, where what it passes over may be masked by what
// is in the rest; pass may be nil, and then it always masks.
func maskJSON(body []byte, o Options, pass *cleanPass) ([]byte, int, bool) {
	var past, plain partsPast
	if pass != nil {
		past, plain = pass.past, pass.plain
	}
	signed, args, defs, whole := scanPast(body, plain)
	ri := buildRootIndex(signed, args, defs)
	if pass != nil {
		if !whole || !pass.asScanned(&ri) {
			return nil, 0, false
		}
		o.touched = &pass.found
	}
	masked := func(flags uint8, key, s string) bool {
		return !keepFlags(flags, key, s) && flags&flagSigned == 0
	}
	// What the agent defines (its tools' and schemas' descriptions) is
	// masked by the rules alone, as with the model off: it is the agent's
	// or a tool server's text, the same in every request, and no one's
	// conversation. Read by the model it was most of a request's text,
	// 52,577 of Claude Code 2.1.296's 67,532 bytes, and on a 4-core
	// server the first request waited out the gateway's 2 minutes while
	// the model read it (niuniu_8964 on X); on three real Claude Code
	// requests the model masked nothing there the rules didn't.
	defsO := o
	defsO.Model = nil
	defsO.ExtraModels = nil
	// the strings the model's walk read, for the walk that masks them
	var read []string
	if o.Model != nil || len(o.ExtraModels) > 0 {
		// the model is asked once, for all of the request's texts
		var texts []string
		if ok := walkFlags(body, &ri, 0, flagSigned|flagDefs, walkLog{read: &read, past: past}, func(flags uint8, key, s string) string {
			if masked(flags, key, s) && flags&flagDefs == 0 {
				texts = append(texts, s)
			}
			return s
		}); ok {
			if pass != nil && o.Personal && o.NamesByModel && len(declaredChineseNames(texts)) > 0 {
				// a name one of them declares is masked in all of them
				if len(past.runs) > 0 {
					return nil, 0, false
				}
				pass = nil
			}
			o = withModel(o, texts)
		} else {
			read = nil
		}
	}
	total := 0
	var seen []seenValue
	put := func(kind, v string) string {
		p := o.put()(kind, v)
		seen = append(seen, seenValue{v, p, kind})
		return p
	}
	// the definitions after the rest, so a value the model found in what
	// is said is masked in them too, as known
	var edits, defEdits []strEdit
	ok := walkFlags(body, &ri, 0, flagSigned|flagDefs, walkLog{edits: &edits, texts: read, past: past, pass: pass}, func(flags uint8, key, s string) string {
		if dataURL(s) || flags&flagSigned != 0 {
			return s
		}
		if o.Secrets && flags&flagArgs != 0 && namedSecret(key, s) {
			o.touch()
			if o.allows("SECRET", s) {
				return s
			}
			act := o.Actions["SECRET"]
			if act != Warn && act != Block {
				act = ""
			}
			h := Hit{Kind: "SECRET", By: ByRule, Action: act}
			h.Head, h.Len = Hint("SECRET", s)
			if act == Warn {
				if o.Seen != nil {
					h.Placeholder = tag("SECRET", s)
					o.Seen(h)
				}
				return s
			}
			p := put("SECRET", s)
			total++
			if o.Seen != nil {
				h.Placeholder = p
				o.Seen(h)
			}
			return p
		}
		if !masked(flags, key, s) || flags&flagDefs != 0 {
			return s
		}
		so := o
		so.args = flags&flagArgs != 0 || key == "arguments"
		so.usccField = so.args && o.covers("uscc") && usccKey(key)
		t, n := mask(s, so, put, asJSON(key, ""))
		total += n
		return t
	})
	if ok && len(defs) > 0 {
		ok = walkFlags(body, &ri, flagDefs, flagSigned, walkLog{prior: edits, edits: &defEdits, past: past, pass: pass}, func(flags uint8, key, s string) string {
			if !masked(flags, key, s) || flags&flagDefs == 0 {
				return s
			}
			t, n := mask(s, defsO, put, asJSON(key, ""))
			total += n
			return t
		})
	}
	if !ok {
		t, n := Mask(string(body), o)
		return []byte(t), n, true
	}
	if pass != nil && !o.unread() {
		pass.keep(signed)
	}
	edits = append(edits, defEdits...)
	if len(signed) == 0 {
		return withEdits(body, edits), total, true
	}
	var remask *remasker
	if len(seen) > 0 {
		remask = remaskerOf(seen)
	}
	curKey := key()
	signedEdits := edits[len(edits):]
	if walkFlags(body, &ri, flagSigned, 0, walkLog{edits: &signedEdits, past: plain}, func(flags uint8, key, s string) string {
		if keepFlags(flags, key, s) || flags&flagSigned == 0 {
			return s
		}
		t, n := maskSigned(s, remask, curKey, o)
		total += n
		return t
	}) {
		edits = append(edits, signedEdits...)
	}
	return withEdits(body, edits), total, true
}

// maskSigned is s, a text of a turn the vendor signed, with each value
// magpie put back in it as its placeholder again: one masked elsewhere in
// the request (remask), and a secret masked before though nothing else in
// this request has it now (the turn that brought it was compacted away).
// A value the vendor can write of its own (couldBeTheVendors) goes as its
// placeholder only where magpie put it back (putBackAt): elsewhere it is
// the vendor's own word and goes as written. A password a rule took from
// user:pass@host is in "the root *pass*" a word, and a turn written before
// the value was ever masked has none of it put back (_iryssss on X,
// v0.1.6896). Not personal data from before: a number or an address the
// vendor wrote of its own can be one masked in another conversation
// (13800138000 is in many).
func maskSigned(s string, remask *remasker, curKey []byte, o Options) (string, int) {
	ko := Options{Secrets: o.Secrets, Route: o.Route, keys: o.keys}
	known, judged := sentPeek(sentSigned, s, ko)
	if !judged && len(s) >= minKnown {
		if _, before := sentPeek(sentSignedAsBefore, s, ko); before || asSentBefore(s, remask, ko) {
			if !before {
				sentMark(sentSignedAsBefore, s, ko)
			}
			return maskSignedAsBefore(s, remask, ko, o)
		}
	}
	at := func(a, b int) bool { return !couldBeTheVendors(s[a:b]) || putBackAt(curKey, s, a, b) }
	var swaps []swap
	if remask != nil {
		swaps = remask.find(s, at)
	}
	if !judged {
		known = sentSpans(sentSigned, s, ko, func() []span {
			return slices.DeleteFunc(knownSpans(s, ko), func(f span) bool { return !at(f.start, f.end) })
		})
	}
	n := 0
	t := s
	if len(swaps) > 0 {
		n = 1
		t, known = swapIn(s, swaps, known)
	}
	t, m := apply(t, known, o.put(), o)
	return t, n + m
}

// A signed text an earlier magpie sent goes as it went then, values the
// vendor can write of its own and put back with no record of it included:
// judged afresh, a turn of a conversation going on across the update
// whose user name or password magpie put back went with the value, and
// its signature broke. That magpie swapped in each value masked elsewhere
// where it stood alone (remask), then kept the known values of what that
// made under sentKnown.
func anyWhere(a, b int) bool { return true }

func signedAsBefore(s string, remask *remasker) string {
	if remask == nil {
		return s
	}
	swaps := remask.find(s, anyWhere)
	if len(swaps) == 0 {
		return s
	}
	t, _ := swapIn(s, swaps, nil)
	return t
}

func asSentBefore(s string, remask *remasker, ko Options) bool {
	return sentHad(sentKnown, signedAsBefore(s, remask), ko)
}

func maskSignedAsBefore(s string, remask *remasker, ko, o Options) (string, int) {
	t := signedAsBefore(s, remask)
	n := 0
	if t != s {
		n = 1
	}
	t, m := apply(t, sentSpans(sentKnown, t, ko, func() []span { return knownSpans(t, ko) }), o.put(), o)
	return t, n + m
}

// couldBeTheVendors says v is a value a vendor can write of its own: a
// word ("pass", "rder"), or a short number ("5432"). Only where magpie put
// one back is it masked again in a signed text. Any other (a key, an
// address, a mixed password, a name of two words) the vendor can only have
// written where it was sent the placeholder, so it goes as one wherever it
// stands alone, as it went before, record or not: a turn restored before
// put-backs were recorded, or whose record was let go, still goes as the
// vendor signed it.
func couldBeTheVendors(v string) bool {
	if v == "" {
		return false
	}
	letters, digits := true, true
	for _, r := range v {
		letters = letters && unicode.IsLetter(r)
		digits = digits && r >= '0' && r <= '9'
	}
	return letters || digits && len(v) <= 6
}

// swap is a value at s[a:b] going as its placeholder p.
type swap struct {
	a, b int
	p    string
}

// swapIn is s with swaps made, and known where it is in that: none of
// them inside a swap.
func swapIn(s string, swaps []swap, known []span) (string, []span) {
	var b strings.Builder
	b.Grow(len(s) + len(swaps)*16)
	last := 0
	for _, sw := range swaps {
		b.WriteString(s[last:sw.a])
		b.WriteString(sw.p)
		last = sw.b
	}
	b.WriteString(s[last:])
	var out []span
	for _, f := range known {
		shift, in := 0, false
		for _, sw := range swaps {
			if sw.a < f.end && f.start < sw.b {
				in = true
				break
			}
			if sw.b <= f.start {
				shift += len(sw.p) - (sw.b - sw.a)
			}
		}
		if !in {
			f.start += shift
			f.end += shift
			out = append(out, f)
		}
	}
	return b.String(), out
}

type seenValue struct{ v, p, kind string }

// remasker puts a placeholder back for each value masked elsewhere in a
// request, in what the vendor signed: where magpie put the value back in
// place of the placeholder the vendor wrote (putBackAt), and it stands
// alone as its kind is taken (standsAlone, as a known value is), never
// inside a word. Swapped in anywhere, a password of four letters a rule
// took from user:pass@host went into ordinary words of five earlier
// thinking blocks, none of them ever masked, and broke each one's
// signature (_iryssss on X, v0.1.6858); swapped in wherever it stood
// alone, into the vendor's own "the root *pass*" (v0.1.6896). No length
// floor: a short value the vendor was sent as its placeholder still goes
// as one.
type remasker struct {
	first [256]bool
	by    [256][]seenValue // by first byte, the longest first
}

func remaskerOf(seen []seenValue) *remasker {
	r := &remasker{}
	have := map[string]bool{}
	for _, sv := range seen {
		if sv.v == "" || have[sv.v] {
			continue
		}
		have[sv.v] = true
		c := sv.v[0]
		r.first[c] = true
		r.by[c] = append(r.by[c], sv)
	}
	for c := range r.by {
		if l := r.by[c]; len(l) > 1 {
			sort.SliceStable(l, func(i, j int) bool { return len(l[i].v) > len(l[j].v) })
		}
	}
	return r
}

// find is where each value of r stands alone in s and at says magpie put
// it back, from the left, the longest where two start at one place.
func (r *remasker) find(s string, at func(a, b int) bool) []swap {
	var out []swap
	for i := 0; i < len(s); {
		hit := -1
		if r.first[s[i]] {
			for k, sv := range r.by[s[i]] {
				if strings.HasPrefix(s[i:], sv.v) && standsAlone(sv.kind, s, i, i+len(sv.v)) && at(i, i+len(sv.v)) {
					hit = k
					break
				}
			}
		}
		if hit < 0 {
			i++
			continue
		}
		sv := r.by[s[i]][hit]
		out = append(out, swap{i, i + len(sv.v), sv.p})
		i += len(sv.v)
	}
	return out
}

// asJSON says a string under key holds JSON text of its own, so a value
// put back in it goes in escaped: a tool call's arguments, as a whole or
// streamed in pieces.
func asJSON(key, eventType string) bool {
	return key == "arguments" || key == "partial_json" || key == "delta" && strings.Contains(eventType, "arguments")
}

// typeOf is the type a JSON object says it is, wherever its "type" is
// among its keys. Read as the keys came, a Responses
// function_call_arguments.delta whose "delta" came before its "type", as
// a Go map writes them, had its value put back unescaped: a password
// with a quote in it ended the arguments' string there, and the arguments
// the agent put together were JSON no longer.
func typeOf(data []byte) string {
	typ := ""
	walk(data, func(path, _, s string) string {
		if path == "type" {
			typ = s
		}
		return s
	})
	return typ
}

// RestoreJSON puts the values back in a response body.
func RestoreJSON(body []byte) []byte { return restoreJSON(nil, body, false, nil, nil) }

// restoreJSON is RestoreJSON, with g, put and unresolved as restore has
// them, and each URL left without a value when urls is set (Writer.KeepURLs).
func restoreJSON(g *given, body []byte, urls bool, put map[string]int, unresolved *int) []byte {
	// an answer with no "{{" has no placeholder to count, so it is never
	// walked for the count alone
	if !heldIn(g, body) && !hasShapes(viewOf(body)) && (unresolved == nil || !bytes.Contains(body, []byte("{{"))) {
		return body
	}
	typ := typeOf(body)
	out, ok := walk(body, func(path, key, s string) string {
		if urls && urlValue(key, s) {
			return valueless(g, s)
		}
		return restore(g, s, asJSON(key, typ), put, unresolved)
	})
	if !ok {
		return []byte(restore(g, string(body), false, put, unresolved))
	}
	return out
}

// heldIn says b may have a placeholder of a value held, in any of the
// ways Restore takes one back: a kind, _ and the 8 of its hash, in any
// case, with its braces or without. Looked for "{{" alone, a whole reply
// whose model wrote PERSON_kb32hzkg or {PERSON_kb32hzkg} kept it, while a
// stream had it put back.
func heldIn(g *given, b []byte) bool {
	mu.RLock()
	defer mu.RUnlock()
	if len(values) == 0 {
		return false
	}
	for i := 0; ; {
		j := bytes.IndexByte(b[i:], '_')
		if j < 0 {
			return false
		}
		i += j + 1
		if g.miscopiedHeld(b, i) {
			return true
		}
		z := i + 8
		if z > len(b) || z < len(b) && isWordByte(b[z]) || !lettersDigits(b[i:z]) {
			continue
		}
		if base32Lower(b[i:z]) {
			hash := strings.ToLower(string(b[i:z]))
			for k := range kinds {
				if n := len(k); i-1 >= n && strings.EqualFold(string(b[i-1-n:i-1]), k) {
					if _, ok := values["{{"+strings.ToUpper(k)+"_"+hash+"}}"]; ok {
						return true
					}
				}
			}
		}
		// as a model read it off an image: a 1 for an l (lookalike)
		if g.lookHeld(b, i) {
			return true
		}
	}
}

// lettersDigits says b is letters and digits only.
func lettersDigits(b []byte) bool {
	for _, c := range b {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
			return false
		}
	}
	return true
}

// base32Lower says b is of the letters a placeholder's hash has, in
// either case.
func base32Lower(b []byte) bool {
	for _, c := range b {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '2' && c <= '7') {
			return false
		}
	}
	return true
}
