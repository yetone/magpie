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
//
// It is read once, however many echoes it holds: a relay writes it, and one
// of 100,000 in 2 MB had the rest moved up, and the text before read again,
// for each.
func Unechoed(body []byte) []byte {
	var out []byte
	kept := 0 // where what follows the last echo cut starts
	doc := docStrings(body)
	l, u := -1, -1
	for {
		// each q (a rare letter; request's), and the words around it: a
		// body is read twice at IndexByte's pace, whatever its size
		if l < kept+2 {
			l = nextByte(body, 'q', kept+2)
		}
		if u < kept+2 {
			u = nextByte(body, 'Q', kept+2)
		}
		q := min(l, u)
		if q >= len(body) {
			break
		}
		if q == l {
			l = nextByte(body, 'q', q+1)
		} else {
			u = nextByte(body, 'Q', q+1)
		}
		start, after, ok := echoWord(body, q)
		if !ok || kept > 0 && start == kept {
			// (one right behind a value put back as null doesn't stand alone)
			continue
		}
		at, field, ok := echoAt(body, start, after)
		if !ok {
			continue
		}
		out = append(out, body[kept:at]...)
		inside := doc.at(at)
		end := len(body)
		if field {
			// "request_body": {…} in a JSON body: the value goes, as null
			if e, ok := jsonValueEnd(body, at); ok {
				out, end = append(out, "null"...), e
			}
		} else if inside {
			// to the end of the string it is in, its closing quote kept
			end = stringEnd(body, at)
		}
		kept = end
		doc.skip(end)
	}
	if kept == 0 {
		return body
	}
	return append(out, body[kept:]...)
}

// nextByte is where c next stands in b from i on, len(b) for nowhere.
func nextByte(b []byte, c byte, i int) int {
	if i < len(b) {
		if j := bytes.IndexByte(b[i:], c); j >= 0 {
			return i + j
		}
	}
	return len(b)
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
// followed by a request: a separator, then a JSON object or array. The echo
// starts at at: a field's value, or the words themselves.
func echoAt(b []byte, start, after int) (at int, field, ok bool) {
	// standing alone: after a word's end or a JSON escape ("\nREQUEST
	// PAYLOAD"), "_" a field name's ("original_request_body")
	if start > 0 && isWordByte(b[start-1]) && b[start-1] != '_' && (start < 2 || b[start-2] != '\\') || after < len(b) && isWordByte(b[after]) {
		return 0, false, false
	}
	i := after
	switch {
	case i < len(b) && b[i] == '"':
		field, i = true, i+1
	case i+1 < len(b) && b[i] == '\\' && b[i+1] == '"':
		// a field of JSON written in a string: "request_body\":{…}"
		i += 2
	}
	i = skipSpace(b, i)
	if i >= len(b) || b[i] != ':' && b[i] != '=' {
		return 0, false, false
	}
	i = skipSpace(b, i+1)
	if i >= len(b) || b[i] != '{' && b[i] != '[' {
		return 0, false, false
	}
	if field {
		return i, true, true
	}
	return start, false, true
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

// docString follows a JSON document's strings from its start on, each byte
// read once: whether what stands at a place is inside of one, an odd number
// of unescaped quotes before it. Nothing is, in a body that is no JSON.
type docString struct {
	b       []byte
	i       int
	in, esc bool
}

func docStrings(b []byte) docString {
	first := skipSpace(b, 0)
	if first >= len(b) || b[first] != '{' && b[first] != '[' {
		return docString{}
	}
	return docString{b: b, i: first}
}

// at reads on to b[at] and says whether that is inside a string.
func (d *docString) at(at int) bool {
	for ; d.i < min(at, len(d.b)); d.i++ {
		switch c := d.b[d.i]; {
		case d.esc:
			d.esc = false
		case c == '\\':
			d.esc = d.in
		case c == '"':
			d.in = !d.in
		}
	}
	return d.in
}

// skip passes over what is cut, up to b[to].
func (d *docString) skip(to int) { d.i = max(d.i, to) }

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
