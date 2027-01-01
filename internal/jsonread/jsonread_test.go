package jsonread

import (
	"encoding/json"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/testenv"
)

// read is a text's value as encoding/json has it, read with the Reader.
func read(r *Reader, depth int) (any, bool) {
	c := r.Peek()
	if (c == '{' || c == '[') && depth > MaxDepth {
		return nil, false
	}
	switch c {
	case '{':
		m := map[string]any{}
		ok := r.Object(func(name []byte) bool {
			v, ok := read(r, depth+1)
			m[Text(name)] = v
			return ok
		})
		return m, ok
	case '[':
		a := []any{}
		ok := r.Array(func() bool {
			v, ok := read(r, depth+1)
			a = append(a, v)
			return ok
		})
		return a, ok
	case '"':
		return r.String()
	case 't':
		return true, r.Word("true")
	case 'f':
		return false, r.Word("false")
	case 'n':
		return nil, r.Word("null")
	}
	n, ok := r.Number()
	return json.Number(n), ok
}

// whole says f reads all of text, white space around it aside.
func whole(text string, f func(r *Reader) bool) bool {
	r := &Reader{B: []byte(text)}
	r.Space()
	ok := f(r)
	r.Space()
	return ok && r.I == len(r.B)
}

// same holds the Reader to encoding/json on text: what it reads and what it
// refuses, keeping a value and skipping it.
func same(t *testing.T, text string) {
	t.Helper()
	var want any
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	valid := json.Valid([]byte(text))
	if valid && dec.Decode(&want) != nil {
		t.Fatalf("%q is valid and isn't decoded", text)
	}
	var got any
	if ok := whole(text, func(r *Reader) (ok bool) { got, ok = read(r, 1); return }); ok != valid {
		t.Fatalf("%.200q: read %v, valid %v", text, ok, valid)
	}
	if ok := whole(text, (*Reader).Skip); ok != valid {
		t.Fatalf("%.200q: skipped %v, valid %v", text, ok, valid)
	}
	if valid && !reflect.DeepEqual(got, want) {
		t.Fatalf("%.200q:\n got %#v\nwant %#v", text, got, want)
	}
}

// pieces are what strings are made of here: runs shorter and longer than the
// eight bytes read at once, every escape, surrogates whole and broken, and
// bytes that aren't UTF-8.
var pieces = []string{
	"a", "plain", "12345678", "a longer run of plain words, past eight", " ", "/", "~", "\x7f",
	"é", "世界", "😀", "\u2028", "\ufffd", "\ufeff",
	`\"`, `\\`, `\/`, `\b`, `\f`, `\n`, `\r`, `\t`,
	`\u0000`, `\u001f`, `\u0041`, `\u00e9`, `\u4e16`, `\uFFFD`, `\u2028`,
	`\ud83d\ude00`, `\uD83D\uDE00`, `\ud83d`, `\ude00`, `\ud83d\ud83d\ude00`, `\ud83d\n`, `\ud83d\u0041`,
	"\x80", "\xff", "\xc3", "\xc0\xbf", "\xed\xa0\x80", "\xe2\x80", "\xf0\x9f\x98",
}

// broken are pieces no string may hold.
var broken = []string{`\`, `\'`, `\x41`, `\u`, `\u12`, `\u12G4`, "\x00", "\x1f", "\n", "\t", `"`, `\U0041`}

func TestStringsAsEncodingJSON(t *testing.T) {
	for _, p := range append(append([]string{""}, pieces...), broken...) {
		for n := range 18 { // at every place of the eight bytes, and past them
			pad := strings.Repeat("x", n)
			same(t, `"`+pad+p+`"`)
			same(t, `"`+pad+p+pad+`"`)
			same(t, `"`+pad+p)
			same(t, `{"`+pad+p+`":["`+p+pad+`"]}`)
		}
	}
	r := rand.New(rand.NewPCG(1, 2278))
	for range 20000 {
		var b strings.Builder
		for range r.IntN(12) {
			b.WriteString(pieces[r.IntN(len(pieces))])
		}
		if r.IntN(8) == 0 {
			b.WriteString(broken[r.IntN(len(broken))])
			b.WriteString(pieces[r.IntN(len(pieces))])
		}
		same(t, `"`+b.String()+`"`)
	}
}

func TestValuesAsEncodingJSON(t *testing.T) {
	cases := []string{
		"", " ", "{", "}", "{}", " {} ", "[]", "[ ]", "[1,]", "[,1]", "[1 2]", "[1,2", "[}", "{]}", "{,}",
		`{"a":1}`, `{"a":1,}`, `{"a" 1}`, `{"a":}`, `{a:1}`, `{"a":1 "b":2}`, `{"a":1,"a":2}`, `{"a":1}}`,
		`{"":""}`, `{ "a" : [ 1 , { "b" : null } ] }`, "\v{}", "{}\v", "\x00",
		"0", "-0", "01", "-01", "1.", ".5", "-", "--1", "+1", "1e", "1e+", "1E-3", "-12.50e07", "0.5e+10", "0x10", "1_0", "NaN",
		"123456789012345678901234567890.123456789e-999",
		"true", "tru", "True", "falsey", "nulll", "nul", "null", "false", "t", "n",
	}
	for _, c := range cases {
		same(t, c)
		same(t, `{"v":`+c+`}`)
		same(t, `[`+c+`,`+c+`]`)
	}
	// as deep as it goes it reads what encoding/json reads; one deeper is
	// its caller's to hand on
	for _, open := range []string{"[", `{"a":`} {
		end := map[string]string{"[": "]", `{"a":`: "}"}[open]
		deep := func(n int) string { return strings.Repeat(open, n) + "1" + strings.Repeat(end, n) }
		same(t, deep(MaxDepth))
		if whole(deep(MaxDepth+1), (*Reader).Skip) {
			t.Fatalf("%q read past MaxDepth", open)
		}
	}
	// cut at every byte, and with each byte changed
	const text = ` {"k\u00e9":[1.5e3,"a\n😀\ud83d\ude00",{"n":null,"t":true}],"f":false} `
	for i := range len(text) {
		same(t, text[:i])
		for _, c := range "\"\\{}[]:,0a \x01\xff" {
			same(t, text[:i]+string(c)+text[i+1:])
		}
	}
}

// TestStringAllocatesOnce: a string is made once, about as large as it is.
func TestStringAllocatesOnce(t *testing.T) {
	line := strings.Repeat(`a line of code, \"quoted\"\n`, 4000) + strings.Repeat(`世\u4e16`, 100)
	b := []byte(`"` + line + `"`)
	var s string
	if n := testenv.AllocsPerRun(20, func() {
		s, _ = (&Reader{B: b}).String()
	}); n > 1 {
		t.Errorf("%v allocations for a string, want 1", n)
	}
	var want string
	if err := json.Unmarshal(b, &want); err != nil || s != want {
		t.Fatalf("read another string (%v)", err)
	}
}

func FuzzAsEncodingJSON(f *testing.F) {
	for _, p := range pieces {
		f.Add(`{"` + p + `":["` + p + `",1.5e3,null]}`)
	}
	f.Fuzz(func(t *testing.T, text string) {
		if strings.Count(text, "[")+strings.Count(text, "{") > MaxDepth {
			t.Skip()
		}
		same(t, text)
	})
}
