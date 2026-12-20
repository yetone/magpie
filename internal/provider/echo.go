package provider

import "bytes"

// Unechoed is an error body without the request it echoes: a relay that
// puts the whole request in its error, "…; request payload: {…}" in the
// message, or a "request_body" field beside it. That request is the
// conversation, the user's words and the model's, and any of them read
// as the vendor's: anthropic-genai-bridge's 500 "Signed GenAI history
// contains content outside its Part layout; request payload: {…}" came
// with ~590KB of the session, and its "credit" read as the account out
// of credit (failCredit) on the Routing page (_iryssss on X, v0.1.6858).
// Every classifier reads the body without it, APIError's and the
// gateway's; the error is shown and kept whole (the gateway's
// holdWriter.errRaw).
//
// An echo inside a JSON string is cut to the string's end, a field's
// value turns null, so a JSON body stays one (catalog.Words decodes it);
// in plain text it is cut to the end. A body with none is returned as it
// is, nothing allocated.
func Unechoed(body []byte) []byte {
	out := body
	copied := false
	for from := 0; ; {
		at, end, null := nextEcho(out, from)
		if at < 0 {
			return out
		}
		if !copied {
			out = append([]byte(nil), out...)
			copied = true
		}
		repl := []byte(nil)
		if null {
			repl = []byte("null")
		}
		out = append(out[:at], append(repl, out[end:]...)...)
		from = at + len(repl)
	}
}

// nextEcho finds the first echo in b at or after from: what to cut,
// [at, end), and whether a field's value is put back as null. It looks
// for each q (a rare letter; request's) and reads the words around it, so
// a body is read twice at IndexByte's pace, whatever its size.
func nextEcho(b []byte, from int) (at, end int, null bool) {
	nextOf := func(c byte, i int) int {
		if j := bytes.IndexByte(b[i:], c); j >= 0 {
			return i + j
		}
		return len(b)
	}
	if from+2 > len(b) {
		return -1, 0, false
	}
	l, u := nextOf('q', from+2), nextOf('Q', from+2)
	for {
		q := min(l, u)
		if q >= len(b) {
			return -1, 0, false
		}
		if q == l {
			l = nextOf('q', q+1)
		} else {
			u = nextOf('Q', q+1)
		}
		if start, after, ok := echoWord(b, q); ok {
			if s, e, n, ok := echoAt(b, start, after); ok {
				return s, e, n
			}
		}
	}
}

// echoWord says whether the q at b[q] is request's in "request payload",
// "request body", "request_payload", "requestBody" and the like, in
// either case: where the words start and end.
func echoWord(b []byte, q int) (start, after int, ok bool) {
	if q < 2 || q+5 > len(b) || !foldIs(b[q-2:q], "re") || !foldIs(b[q+1:q+5], "uest") {
		return 0, 0, false
	}
	i := q + 5
	if i < len(b) && (b[i] == ' ' || b[i] == '_') {
		i++
	}
	for _, w := range []string{"payload", "body"} {
		if i+len(w) <= len(b) && foldIs(b[i:i+len(w)], w) {
			return q - 2, i + len(w), true
		}
	}
	return 0, 0, false
}

// foldIs says b is w (lower case ASCII) in any case.
func foldIs(b []byte, w string) bool {
	if len(b) != len(w) {
		return false
	}
	for k := range len(w) {
		if c := b[k] | 0x20; c != w[k] {
			return false
		}
	}
	return true
}

// echoAt says whether the words at b[start:after] stand alone and are
// followed by a request: a separator, then a JSON object or array.
func echoAt(b []byte, start, after int) (at, end int, null, ok bool) {
	// standing alone: after a word's end or a JSON escape ("\nREQUEST
	// PAYLOAD"), "_" a field name's ("original_request_body")
	if start > 0 && isWordByte(b[start-1]) && b[start-1] != '_' && (start < 2 || b[start-2] != '\\') || after < len(b) && isWordByte(b[after]) {
		return 0, 0, false, false
	}
	i := after
	field := false
	switch {
	case i < len(b) && b[i] == '"':
		field, i = true, i+1
	case i+1 < len(b) && b[i] == '\\' && b[i+1] == '"':
		// a field of JSON written in a string: "request_body\":{…}"
		i += 2
	}
	i = skipSpace(b, i)
	if i >= len(b) || b[i] != ':' && b[i] != '=' {
		return 0, 0, false, false
	}
	i = skipSpace(b, i+1)
	if i >= len(b) || b[i] != '{' && b[i] != '[' {
		return 0, 0, false, false
	}
	if field {
		// "request_body": {…} in a JSON body: the value goes, as null
		if e, ok := jsonValueEnd(b, i); ok {
			return i, e, true, true
		}
		return i, len(b), false, true
	}
	if inJSONString(b, start) {
		// to the end of the string it is in, its closing quote kept
		return start, stringEnd(b, i), false, true
	}
	return start, len(b), false, true
}

func isWordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
}

// skipSpace is i past any space at b[i], written or escaped in a JSON
// string (\n, \t, \r).
func skipSpace(b []byte, i int) int {
	for i < len(b) {
		switch {
		case b[i] == ' ' || b[i] == '\t' || b[i] == '\n' || b[i] == '\r':
			i++
		case b[i] == '\\' && i+1 < len(b) && (b[i+1] == 'n' || b[i+1] == 't' || b[i+1] == 'r'):
			i += 2
		default:
			return i
		}
	}
	return i
}

// inJSONString says b is a JSON document and b[at] is inside one of its
// strings: an odd number of unescaped quotes before it.
func inJSONString(b []byte, at int) bool {
	first := skipSpace(b, 0)
	if first >= len(b) || b[first] != '{' && b[first] != '[' {
		return false
	}
	in := false
	for i := first; i < at; i++ {
		switch b[i] {
		case '\\':
			if in {
				i++
			}
		case '"':
			in = !in
		}
	}
	return in
}

// stringEnd is where the JSON string that b[from] is in ends: its closing
// quote, or the end of b.
func stringEnd(b []byte, from int) int {
	for i := from; i < len(b); i++ {
		switch b[i] {
		case '\\':
			i++
		case '"':
			return i
		}
	}
	return len(b)
}

// jsonValueEnd is the end of the JSON object or array at b[from].
func jsonValueEnd(b []byte, from int) (int, bool) {
	depth, in := 0, false
	for i := from; i < len(b); i++ {
		c := b[i]
		if in {
			switch c {
			case '\\':
				i++
			case '"':
				in = false
			}
			continue
		}
		switch c {
		case '"':
			in = true
		case '{', '[':
			depth++
		case '}', ']':
			if depth--; depth == 0 {
				return i + 1, true
			}
		}
	}
	return 0, false
}
