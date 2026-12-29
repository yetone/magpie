package provider

import (
	"bytes"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
)

// A relay writes its error, so it may hold any number of echoes: one of
// 2 MB with 100,000 of them, as fields of their own or each in a string, is
// read in the time one is, not the rest of it moved up for each.
func TestManyEchoesReadOnce(t *testing.T) {
	const n = 100_000
	for name, c := range map[string]struct{ body, want string }{
		"fields":  {`{"e":[` + strings.Repeat(`{"request_body":{}},`, n) + `0]}`, `{"e":[` + strings.Repeat(`{"request_body":null},`, n) + `0]}`},
		"strings": {`{"e":[` + strings.Repeat(`"request body: {",`, n) + `0]}`, `{"e":[` + strings.Repeat(`"",`, n) + `0]}`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			began := time.Now()
			got := Unechoed([]byte(c.body))
			most := 2 * time.Second
			if raceOn {
				most *= 10
			}
			if took := time.Since(began); took > most {
				t.Errorf("read in %v", took)
			}
			if string(got) != c.want {
				t.Errorf("%d bytes left, want %d", len(got), len(c.want))
			}
		})
	}
}

// Read in one go, a body comes to what it does with an echo cut at a time.
func TestEchoesCutAsOneByOne(t *testing.T) {
	parts := []string{`"`, `"`, `"`, `\`, `{`, `}`, `[`, `]`, `:`, `=`, `,`, ` `, "\n", `\n`, `\"`, `\r`, `x`, `_`, `q`, `Q`, `null`,
		`request`, `Request`, `request body`, `REQUEST PAYLOAD`, `requestBody`, `request_payload`, `re`, `quest body: {`,
		`"request_body":{}`, `"request_body":{"a":[1,"}"]}`, `"request_body": [`, `request body: {`, `request body\": {\"a\":1}`,
		`{"error":{"message":"`, `; request payload: {\"a\":\"b\"}"`, `"original_request_body" : [2]`}
	r := rand.New(rand.NewPCG(1, 2))
	cut := 0
	for range 200_000 {
		var b bytes.Buffer
		if r.IntN(3) > 0 {
			b.WriteString([]string{`{`, `[`, ` {"`, `{"a":"`}[r.IntN(4)])
		}
		for range 1 + r.IntN(12) {
			b.WriteString(parts[r.IntN(len(parts))])
		}
		body := b.String()
		want := string(unechoedPlain([]byte(body)))
		if got := string(Unechoed(b.Bytes())); got != want {
			t.Fatalf("%q\n got %q\nwant %q", body, got, want)
		}
		if b.String() != body {
			t.Fatalf("%q was written over: %q", body, b.String())
		}
		if want != body {
			cut++
		}
	}
	if cut < 20_000 {
		t.Fatalf("%d bodies had an echo to cut", cut)
	}
}

// unechoedPlain cuts one echo at a time and reads what is left again.
func unechoedPlain(body []byte) []byte {
	out := body
	copied := false
	for from := 0; ; {
		at, end, null := nextEchoPlain(out, from)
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
func nextEchoPlain(b []byte, from int) (at, end int, null bool) {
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
			if s, e, n, ok := echoAtPlain(b, start, after); ok {
				return s, e, n
			}
		}
	}
}

func echoAtPlain(b []byte, start, after int) (at, end int, null, ok bool) {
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
	if inJSONStringPlain(b, start) {
		// to the end of the string it is in, its closing quote kept
		return start, stringEnd(b, i), false, true
	}
	return start, len(b), false, true
}
func inJSONStringPlain(b []byte, at int) bool {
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
